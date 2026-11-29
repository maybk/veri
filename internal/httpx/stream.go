package httpx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"veri/internal/core"
	"veri/internal/keypool"
)

// ErrStopStream 可由流式事件回调返回，用于指示已收到终止事件并优雅结束读取（视为成功）。
var ErrStopStream = errors.New("stop stream")

type streamStopError struct {
	err error
}

func (e *streamStopError) Error() string {
	if e == nil || e.err == nil {
		return ErrStopStream.Error()
	}
	return e.err.Error()
}

func (e *streamStopError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

// StopStreamWithError 可由流式事件回调在收到 HTTP 2xx 流内应用层错误事件后返回：
// DoStream 将立即优雅停止读流、绝不重放、不调用 pool.ReportSuccess，按错误码上报 KeyPool 冷却，
// 并同时返回含 HTTP 元信息（RequestID 等）的 *StreamResponse 与解包后的 *core.Error。
func StopStreamWithError(err error) error {
	if err == nil {
		return ErrStopStream
	}
	return &streamStopError{err: err}
}

var (
	errStreamIdleTimeout = errors.New("stream idle timeout")
	errStreamTooLarge    = errors.New("stream exceeded maximum allowed bytes")
)

// StreamSpec 描述一次向厂商固定 API 发起的 SSE 流式请求参数。
type StreamSpec struct {
	ProviderName  string
	Method        string
	URL           string
	Timeout       time.Duration // 整次请求总超时，0 表示跟随调用方 ctx
	IdleTimeout   time.Duration // 连续无字节到达的空闲超时，<= 0 使用 DefaultStreamIdleTimeout
	MaxBytes      int64         // 单次流累计字节上限，<= 0 使用 DefaultStreamMaxBytes
	MaxEventBytes int64         // 单条 SSE 事件字节上限，<= 0 使用 DefaultStreamMaxEventBytes
	AuthHeader    string
	AuthPrefix    string
	Headers       map[string]string
	Body          any
	ClassifyErr   ErrorClassifier
	// InspectBody 在上游意外返回 2xx 非 SSE 响应体（如 200 JSON 错误包）时执行应用层错误分类。
	InspectBody ErrorClassifier
}

// StreamResponse 包含已完成流式调用的 HTTP 元信息与追踪 ID。
type StreamResponse struct {
	StatusCode int
	Headers    http.Header
	RequestID  string
}

// DoStream 执行一次经并发/QPS 门控、KeyPool 轮询冷却、空闲超时与计费安全保护的 SSE 流式 API 调用。
// 仅在收到明确未扣费 HTTP 错误状态（或切换同池备用 Key）且尚未进入 2xx 流时最多重试 1 次；
// 一旦收到 2xx 响应头，任何流中断、超时或事件回调错误绝不重放。
func (c *Client) DoStream(
	ctx context.Context,
	pool *keypool.Pool,
	gate *Gate,
	spec StreamSpec,
	onEvent func(SSEEvent) error,
) (*StreamResponse, error) {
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

	idleTimeout := spec.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = DefaultStreamIdleTimeout
	}
	maxBytes := spec.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultStreamMaxBytes
	}
	maxEventBytes := spec.MaxEventBytes
	if maxEventBytes <= 0 {
		maxEventBytes = DefaultStreamMaxEventBytes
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
		var cancelTotal context.CancelFunc
		if spec.Timeout > 0 {
			reqCtx, cancelTotal = context.WithTimeout(ctx, spec.Timeout)
		}
		streamCtx, cancelStream := context.WithCancelCause(reqCtx)

		httpReq, reqErr := buildAPIRequest(
			streamCtx,
			spec.ProviderName,
			spec.Method,
			spec.URL,
			bodyBytes,
			"text/event-stream",
			spec.Headers,
			spec.AuthHeader,
			spec.AuthPrefix,
			lease.Value,
		)
		if reqErr != nil {
			cancelStream(nil)
			if cancelTotal != nil {
				cancelTotal()
			}
			return nil, reqErr
		}
		if httpReq.Header.Get("Cache-Control") == "" {
			httpReq.Header.Set("Cache-Control", "no-cache")
		}

		var wroteHeaders atomic.Bool
		trace := &httptrace.ClientTrace{WroteHeaders: func() { wroteHeaders.Store(true) }}
		resp, doErr := c.Do(httpReq.WithContext(httptrace.WithClientTrace(streamCtx, trace)))
		if doErr != nil {
			cancelStream(nil)
			if cancelTotal != nil {
				cancelTotal()
			}
			se := core.AsError(doErr).WithProvider(spec.ProviderName)
			// 请求头开始写入后收不到响应时，上游可能已受理。
			if wroteHeaders.Load() && se.Code != core.CodeBlockedByPolicy {
				se = se.WithPossibleCharge()
			}
			return nil, se
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			respBody, readErr := ReadBodyLimited(resp, DefaultAPIResponseMaxBytes)
			_ = resp.Body.Close()
			cancelStream(nil)
			if cancelTotal != nil {
				cancelTotal()
			}
			if readErr != nil {
				return nil, core.AsError(readErr).WithProvider(spec.ProviderName)
			}
			classified := classifyErrorResponse(spec.ProviderName, resp.StatusCode, resp.Header, respBody, spec.ClassifyErr)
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

		// 收到 2xx 后进入流读取阶段：绝不再重试。
		streamResp := &StreamResponse{
			StatusCode: resp.StatusCode,
			Headers:    resp.Header,
			RequestID:  extractRequestID(resp.Header),
		}
		if !isSSEContentType(resp.Header.Get("Content-Type")) {
			respBody, readErr := ReadBodyLimited(resp, DefaultAPIResponseMaxBytes)
			_ = resp.Body.Close()
			cancelStream(nil)
			if cancelTotal != nil {
				cancelTotal()
			}
			if readErr != nil {
				return streamResp, core.AsError(readErr).WithProvider(spec.ProviderName).WithStatus(resp.StatusCode).WithPossibleCharge()
			}
			if spec.InspectBody != nil {
				if classified := spec.InspectBody(resp.StatusCode, resp.Header, respBody); classified != nil {
					classified = classified.WithProvider(spec.ProviderName).WithStatus(resp.StatusCode)
					reportKeyFailure(pool, requireKey, lease.ID, classified.Code, 0)
					// 兼容中转常以 HTTP 200 JSON 返回鉴权、余额、限流或参数拒单：明确未受理，允许冷却换源而不误标已计费。
					if isExplicitUnbilledError(classified.Code) {
						return nil, classified
					}
					return streamResp, classified.WithPossibleCharge()
				}
			}
			return streamResp, core.NewError(
				core.CodeUpstreamBadResponse,
				fmt.Sprintf("unexpected non-SSE Content-Type %q from upstream", strings.TrimSpace(resp.Header.Get("Content-Type"))),
			).WithProvider(spec.ProviderName).WithStatus(resp.StatusCode).WithPossibleCharge()
		}

		streamErr := consumeSSEStream(ctx, reqCtx, streamCtx, cancelStream, resp.Body, idleTimeout, maxBytes, maxEventBytes, spec.ProviderName, onEvent)
		_ = resp.Body.Close()
		cancelStream(nil)
		if cancelTotal != nil {
			cancelTotal()
		}

		if streamErr != nil {
			innerErr := streamErr
			if stopErr, ok := errors.AsType[*streamStopError](streamErr); ok && stopErr.err != nil {
				innerErr = stopErr.err
			}
			se := core.AsError(innerErr).WithProvider(spec.ProviderName).WithStatus(resp.StatusCode).WithPossibleCharge()
			reportKeyFailure(pool, requireKey, lease.ID, se.Code, 0)
			return streamResp, se
		}
		if requireKey {
			pool.ReportSuccess(lease.ID)
		}
		return streamResp, nil
	}

	return nil, exhaustedKeyPoolError(spec.ProviderName, pool.DiagnoseExhaustion())
}

func consumeSSEStream(
	parentCtx context.Context,
	totalCtx context.Context,
	streamCtx context.Context,
	cancelStream context.CancelCauseFunc,
	body io.Reader,
	idleTimeout time.Duration,
	maxBytes int64,
	maxEventBytes int64,
	providerName string,
	onEvent func(SSEEvent) error,
) error {
	idle := newIdleTimeoutReader(body, idleTimeout, func() {
		cancelStream(errStreamIdleTimeout)
	})
	defer idle.Stop()

	limited := &limitedStreamReader{r: idle, maxBytes: maxBytes}
	sse := NewSSEReader(limited, maxEventBytes)

	for {
		ev, err := sse.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return classifyStreamReadError(parentCtx, totalCtx, streamCtx, providerName, maxBytes, err)
		}
		if onEvent != nil {
			if cbErr := onEvent(ev); cbErr != nil {
				if errors.Is(cbErr, ErrStopStream) {
					return nil
				}
				return cbErr
			}
		}
	}
}

func classifyStreamReadError(
	parentCtx context.Context,
	totalCtx context.Context,
	streamCtx context.Context,
	providerName string,
	maxBytes int64,
	err error,
) error {
	if se, ok := errors.AsType[*core.Error](err); ok {
		return se.WithProvider(providerName)
	}
	if errors.Is(err, errStreamTooLarge) {
		return core.NewError(
			core.CodeUpstreamBadResponse,
			fmt.Sprintf("SSE stream exceeded maximum allowed size (%d bytes)", maxBytes),
		).WithProvider(providerName)
	}
	if errors.Is(context.Cause(streamCtx), errStreamIdleTimeout) {
		return core.NewError(core.CodeUpstreamTimeout, "SSE stream idle timeout waiting for upstream data").
			WithProvider(providerName)
	}
	if parentCtx != nil && errors.Is(parentCtx.Err(), context.Canceled) {
		return core.WrapError(core.CodeUpstreamTimeout, "SSE stream canceled", parentCtx.Err()).
			WithProvider(providerName).
			WithRetryable(false)
	}
	if errors.Is(err, context.DeadlineExceeded) || (totalCtx != nil && errors.Is(totalCtx.Err(), context.DeadlineExceeded)) {
		return core.WrapError(core.CodeUpstreamTimeout, "SSE stream timed out", err).
			WithProvider(providerName)
	}
	return core.WrapError(core.CodeUpstreamUnavailable, "upstream SSE stream interrupted", err).
		WithProvider(providerName)
}

func isSSEContentType(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	mediaType, _, err := mime.ParseMediaType(trimmed)
	if err != nil {
		return strings.HasPrefix(strings.ToLower(trimmed), "text/event-stream")
	}
	return strings.EqualFold(mediaType, "text/event-stream")
}

// idleTimeoutReader 包装流读取器，在连续 idleTimeout 未收到任何字节（含注释行）时触发超时回调。
type idleTimeoutReader struct {
	r       io.Reader
	timeout time.Duration
	mu      sync.Mutex
	timer   *time.Timer
	stopped bool
}

func newIdleTimeoutReader(r io.Reader, timeout time.Duration, onTimeout func()) *idleTimeoutReader {
	ir := &idleTimeoutReader{
		r:       r,
		timeout: timeout,
	}
	if timeout > 0 {
		ir.timer = time.AfterFunc(timeout, onTimeout)
	}
	return ir
}

func (ir *idleTimeoutReader) Read(p []byte) (int, error) {
	n, err := ir.r.Read(p)
	if n > 0 {
		ir.reset()
	}
	return n, err
}

func (ir *idleTimeoutReader) reset() {
	ir.mu.Lock()
	if !ir.stopped && ir.timer != nil {
		ir.timer.Reset(ir.timeout)
	}
	ir.mu.Unlock()
}

func (ir *idleTimeoutReader) Stop() {
	ir.mu.Lock()
	ir.stopped = true
	if ir.timer != nil {
		ir.timer.Stop()
	}
	ir.mu.Unlock()
}

type limitedStreamReader struct {
	r        io.Reader
	maxBytes int64
	read     int64
}

func isExplicitUnbilledError(code core.Code) bool {
	switch code {
	case core.CodeAuthFailed,
		core.CodeInsufficientBalance,
		core.CodeRateLimited,
		core.CodeInvalidArgument,
		core.CodeNotEnabled:
		return true
	default:
		return false
	}
}

func (l *limitedStreamReader) Read(p []byte) (int, error) {
	if l.read > l.maxBytes {
		return 0, errStreamTooLarge
	}
	rem := l.maxBytes - l.read
	limit := safeAddOne(rem)
	if int64(len(p)) > limit {
		p = p[:limit]
	}
	n, err := l.r.Read(p)
	l.read += int64(n)
	if l.read > l.maxBytes {
		return n, errStreamTooLarge
	}
	return n, err
}
