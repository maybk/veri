package httpx

import (
	"context"
	"net/http"
	"strings"
	"time"

	"veri/internal/core"
	"veri/internal/keypool"
	"veri/internal/textnorm"
)

// ErrorClassifier 将上游 HTTP 响应体分类为结构化 *core.Error。
type ErrorClassifier func(status int, headers http.Header, body []byte) *core.Error

// RequestSpec 描述一次向厂商固定 API 发起的请求参数。
type RequestSpec struct {
	ProviderName string
	Method       string
	URL          string
	Timeout      time.Duration
	AuthHeader   string
	AuthPrefix   string
	Headers      map[string]string
	Body         any
	ClassifyErr  ErrorClassifier
	// InspectBody 允许对 HTTP 2xx 响应体做应用层错误分类（如腾讯云 HTTP 200 内嵌 Response.Error）。
	InspectBody ErrorClassifier
}

// Response 包含成功读取的上游 HTTP 响应体与追踪 ID。
type Response struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
	RequestID  string
}

// DoJSON 执行一次经并发/QPS 门控、KeyPool 轮询冷却与计费安全单次重试保护的 API 调用。
func (c *Client) DoJSON(ctx context.Context, pool *keypool.Pool, gate *Gate, spec RequestSpec) (*Response, error) {
	release, err := gate.Acquire(ctx)
	if err != nil {
		return nil, core.AsError(err).WithProvider(spec.ProviderName)
	}
	defer release()

	bodyBytes, err := marshalRequestBody(spec.ProviderName, spec.Body)
	if err != nil {
		return nil, err
	}

	requireKey := spec.AuthHeader != ""
	if err := validateKeyPool(spec.ProviderName, pool, requireKey); err != nil {
		return nil, err
	}

	excludeKeyID := -1
	var pendingLease *keypool.Lease
	for attempt := range 2 {
		lease, ok := acquireAttemptKey(pool, requireKey, attempt, excludeKeyID, &pendingLease)
		if !ok {
			if attempt > 0 {
				break
			}
			return nil, exhaustedKeyPoolError(spec.ProviderName, pool.DiagnoseExhaustion())
		}

		reqCtx := ctx
		var cancel context.CancelFunc
		if spec.Timeout > 0 {
			reqCtx, cancel = context.WithTimeout(ctx, spec.Timeout)
		}

		httpReq, reqErr := buildAPIRequest(
			reqCtx,
			spec.ProviderName,
			spec.Method,
			spec.URL,
			bodyBytes,
			"application/json",
			spec.Headers,
			spec.AuthHeader,
			spec.AuthPrefix,
			lease.Value,
		)
		if reqErr != nil {
			if cancel != nil {
				cancel()
			}
			return nil, reqErr
		}

		resp, doErr := c.Do(httpReq)
		if doErr != nil {
			if cancel != nil {
				cancel()
			}
			// 计费安全红线：请求已发出但未收到响应（读超时、连接中断）时严禁同源自动重放。
			return nil, core.AsError(doErr).WithProvider(spec.ProviderName)
		}

		respBody, readErr := ReadBodyLimited(resp, DefaultAPIResponseMaxBytes)
		_ = resp.Body.Close()
		if cancel != nil {
			cancel()
		}
		if readErr != nil {
			return nil, core.AsError(readErr).WithProvider(spec.ProviderName)
		}

		reqID := extractRequestID(resp.Header)
		var classified *core.Error
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if spec.InspectBody != nil {
				classified = spec.InspectBody(resp.StatusCode, resp.Header, respBody)
			}
			if classified == nil {
				if requireKey {
					pool.ReportSuccess(lease.ID)
				}
				return &Response{
					StatusCode: resp.StatusCode,
					Headers:    resp.Header,
					Body:       respBody,
					RequestID:  reqID,
				}, nil
			}
			classified = classified.WithProvider(spec.ProviderName).WithStatus(resp.StatusCode)
		} else {
			classified = classifyErrorResponse(spec.ProviderName, resp.StatusCode, resp.Header, respBody, spec.ClassifyErr)
		}

		now := time.Now()
		retryAfter := ParseRetryAfter(resp.Header.Get("Retry-After"), now)
		reportKeyFailure(pool, requireKey, lease.ID, classified.Code, retryAfter)

		if attempt == 0 {
			nextLease, nextExclude, shouldRetry := decideRetryOnce(
				ctx, c.logger, pool, requireKey, lease.ID,
				spec.ProviderName, resp.StatusCode, resp.Header, classified, retryAfter, now,
			)
			if shouldRetry {
				pendingLease = nextLease
				excludeKeyID = nextExclude
				continue
			}
		}
		return nil, classified
	}

	return nil, exhaustedKeyPoolError(spec.ProviderName, pool.DiagnoseExhaustion())
}

// ClassifyHTTPError 提供标准的 HTTP 状态码到 core.Error 映射基线。
func ClassifyHTTPError(providerName string, status int, body []byte) *core.Error {
	return ClassifyHTTPErrorWithMessage(providerName, status, "", body)
}

// ClassifyHTTPErrorWithMessage 使用已解析错误消息（为空时自动截取响应片段）映射 HTTP 状态码。
func ClassifyHTTPErrorWithMessage(providerName string, status int, message string, body []byte) *core.Error {
	snippet := textnorm.CleanInline(textnorm.TruncateRunes(message, 200))
	if snippet == "" {
		snippet = textnorm.CleanInline(textnorm.TruncateRunes(string(body), 160))
	}
	if snippet == "" {
		snippet = http.StatusText(status)
	}
	switch {
	case status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity:
		return core.NewError(core.CodeInvalidArgument, snippet).WithProvider(providerName).WithStatus(status)
	case status == http.StatusUnauthorized:
		return core.NewError(core.CodeAuthFailed, snippet).WithProvider(providerName).WithStatus(status)
	case status == http.StatusPaymentRequired:
		return core.NewError(core.CodeInsufficientBalance, snippet).WithProvider(providerName).WithStatus(status)
	case status == http.StatusForbidden:
		return core.NewError(core.CodeBlockedByPolicy, snippet).WithProvider(providerName).WithStatus(status)
	case status == http.StatusNotFound:
		return core.NewError(core.CodeContentUnavailable, snippet).WithProvider(providerName).WithStatus(status)
	case status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout:
		return core.NewError(core.CodeUpstreamTimeout, snippet).WithProvider(providerName).WithStatus(status)
	case status == http.StatusTooManyRequests:
		return core.NewError(core.CodeRateLimited, snippet).WithProvider(providerName).WithStatus(status)
	case status >= 500:
		return core.NewError(core.CodeUpstreamUnavailable, snippet).WithProvider(providerName).WithStatus(status)
	default:
		return core.NewError(core.CodeUpstreamBadResponse, snippet).WithProvider(providerName).WithStatus(status)
	}
}

// ErrorMessageOrStatus 在消息非空时返回清洗后的消息，否则回退为标准 HTTP 状态文本。
func ErrorMessageOrStatus(msg string, status int) string {
	if msg != "" {
		return msg
	}
	return http.StatusText(status)
}

// RemainingBudget 计算上游请求应申报的剩余超时预算：取 ctx 截止剩余时间与 fallback 的较小值，
// 并在预算充裕时扣减 reserve 以便上游在本地超时前优雅返回。
func RemainingBudget(ctx context.Context, fallback, reserve time.Duration) time.Duration {
	budget := fallback
	if ctx != nil {
		if dl, ok := ctx.Deadline(); ok {
			if rem := time.Until(dl); rem > 0 && (budget <= 0 || rem < budget) {
				budget = rem
			}
		}
	}
	if budget <= 0 {
		return 0
	}
	if reserve > 0 && budget > reserve+time.Second {
		budget -= reserve
	}
	return budget
}

// LooksLikeChallengeMessage 判断上游抓取错误文本是否指向反爬校验、人机验证或 403 拦截。
func LooksLikeChallengeMessage(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return false
	}
	for _, guard := range []string{"captcha", "challenge", "cloudflare", "forbidden", "403", "bot"} {
		if strings.Contains(lower, guard) {
			return true
		}
	}
	return false
}

// LooksLikeNotFoundMessage 判断上游抓取错误码或错误文本是否指向目标页 404/410 不存在（排除含挑战词的误判）。
func LooksLikeNotFoundMessage(code, rawMsg string) bool {
	lower := strings.ToLower(strings.TrimSpace(rawMsg))
	if LooksLikeChallengeMessage(lower) {
		return false
	}
	upperCode := strings.ToUpper(strings.TrimSpace(code))
	return strings.Contains(upperCode, "NOT_FOUND") ||
		strings.Contains(upperCode, "NOTFOUND") ||
		strings.Contains(lower, "404") ||
		strings.Contains(lower, "410") ||
		strings.Contains(lower, "not found") ||
		strings.Contains(lower, "does not exist")
}
