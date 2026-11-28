package httpx

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"veri/internal/core"
	"veri/internal/keypool"
)

func marshalRequestBody(providerName string, body any) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, core.WrapError(core.CodeInternal, "failed to marshal request JSON", err).WithProvider(providerName)
	}
	return encoded, nil
}

func validateKeyPool(providerName string, pool *keypool.Pool, requireKey bool) error {
	if requireKey && (pool == nil || pool.Size() == 0) {
		return core.NewError(core.CodeAuthFailed, fmt.Sprintf("missing API key for %s", providerName)).
			WithProvider(providerName)
	}
	return nil
}

func acquireAttemptKey(pool *keypool.Pool, requireKey bool, attempt int, excludeKeyID int, pendingLease **keypool.Lease) (lease keypool.Lease, ok bool) {
	if !requireKey {
		return keypool.Lease{}, true
	}
	if *pendingLease != nil {
		lease = **pendingLease
		*pendingLease = nil
		return lease, true
	}
	lease, ok = pool.Acquire(excludeKeyID)
	if !ok && attempt > 0 {
		return keypool.Lease{}, false
	}
	return lease, ok
}

func buildAPIRequest(
	ctx context.Context,
	providerName string,
	method string,
	rawURL string,
	bodyBytes []byte,
	accept string,
	headers map[string]string,
	authHeader string,
	authPrefix string,
	keyValue string,
) (*http.Request, error) {
	var bodyReader io.Reader
	if bodyBytes != nil {
		bodyReader = bytes.NewReader(bodyBytes)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return nil, core.WrapError(core.CodeInvalidArgument, "failed to create HTTP request", err).WithProvider(providerName)
	}
	if bodyBytes != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if accept != "" {
		httpReq.Header.Set("Accept", accept)
	}
	for k, v := range headers {
		httpReq.Header.Set(k, v)
	}
	if authHeader != "" {
		httpReq.Header.Set(authHeader, authPrefix+keyValue)
	}
	return httpReq, nil
}

func classifyErrorResponse(providerName string, status int, headers http.Header, body []byte, classifyErr ErrorClassifier) *core.Error {
	var classified *core.Error
	if classifyErr != nil {
		classified = classifyErr(status, headers, body)
	}
	if classified == nil {
		classified = ClassifyHTTPError(providerName, status, body)
	}
	return classified.WithProvider(providerName).WithStatus(status)
}

func reportKeyFailure(pool *keypool.Pool, requireKey bool, leaseID int, code core.Code, retryAfter time.Duration) {
	if !requireKey || pool == nil {
		return
	}
	switch code {
	case core.CodeRateLimited:
		pool.ReportRateLimited(leaseID, retryAfter)
	case core.CodeInsufficientBalance:
		pool.ReportInsufficientBalance(leaseID)
	case core.CodeAuthFailed:
		pool.ReportAuthFailed(leaseID)
	}
}

// decideRetryOnce 依据计费安全红线决定是否切换同池备用 Key 或对明确未扣费瞬态状态码重试 1 次。
func decideRetryOnce(
	ctx context.Context,
	logger *slog.Logger,
	pool *keypool.Pool,
	requireKey bool,
	leaseID int,
	providerName string,
	status int,
	headers http.Header,
	classified *core.Error,
	retryAfter time.Duration,
	now time.Time,
) (nextLease *keypool.Lease, excludeKeyID int, shouldRetry bool) {
	// 存在同池其他可用 Key 时立即切换备用 Key 重试 1 次，不重复拨动游标。
	if requireKey && pool.Size() > 1 &&
		(classified.Code == core.CodeRateLimited || classified.Code == core.CodeInsufficientBalance || classified.Code == core.CodeAuthFailed) {
		if alt, hasOther := pool.Acquire(leaseID); hasOther {
			if logger != nil {
				logger.DebugContext(ctx, "provider_key_failover", "provider", providerName, "code", string(classified.Code))
			}
			return &alt, leaseID, true
		}
	}
	// 上游显式要求长冷却（超出单次重试等待封顶）或单 Key 限流无短 Retry-After 提示时直接返回交由路由层回退。
	if retryAfter > maxRetryWait || (classified.Code == core.CodeRateLimited && requireKey && retryAfter <= 0) {
		return nil, -1, false
	}
	// 仅对上游明确未扣费且分类为可重试的瞬时状态码重试最多 1 次（防止 HTTP 429 承载余额耗尽等终止性业务错误时被误重放）。
	if classified.Retryable && ShouldRetryStatus(status) {
		delay := RetryDelay(headers.Get("Retry-After"), now)
		if classified.Code == core.CodeRateLimited && retryAfter > 0 {
			delay = min(retryAfter, maxRetryWait) + 5*time.Millisecond
		}
		if logger != nil {
			logger.DebugContext(ctx, "provider_retry", "provider", providerName, "status", status, "delay_ms", delay.Milliseconds())
		}
		if sleepErr := SleepContext(ctx, delay); sleepErr != nil {
			return nil, -1, false
		}
		return nil, -1, true
	}
	return nil, -1, false
}

func extractRequestID(h http.Header) string {
	for _, k := range []string{"X-Request-Id", "Request-Id", "X-Trace-Id"} {
		if v := strings.TrimSpace(h.Get(k)); v != "" {
			return v
		}
	}
	return ""
}

func exhaustedKeyPoolError(providerName string, reason keypool.ExhaustReason) *core.Error {
	switch reason {
	case keypool.ExhaustAuthFailed, keypool.ExhaustEmpty:
		return core.NewError(core.CodeAuthFailed, fmt.Sprintf("all API keys for %s failed authentication", providerName)).
			WithProvider(providerName)
	case keypool.ExhaustBalance:
		return core.NewError(core.CodeInsufficientBalance, fmt.Sprintf("API key balance or quota exhausted for %s (in cooldown)", providerName)).
			WithProvider(providerName)
	default:
		return core.NewError(core.CodeRateLimited, fmt.Sprintf("all API keys for %s are rate-limited and cooling down", providerName)).
			WithProvider(providerName)
	}
}
