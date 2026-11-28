package httpx

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"veri/internal/core"
)

func TestDoStreamSuccessKeepAliveAndEarlyStop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "text/event-stream" {
			t.Errorf("expected Accept text/event-stream, got %q", r.Header.Get("Accept"))
		}
		if r.Header.Get("X-Custom") != "yes" {
			t.Errorf("missing custom header")
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("X-Request-Id", "stream-req-1")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)

		// 发送多轮 keep-alive，验证空闲计时器会被持续重置而不会误超时。
		for range 3 {
			_, _ = fmt.Fprint(w, ": keep-alive\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(35 * time.Millisecond)
		}
		_, _ = fmt.Fprint(w, "event: delta\ndata: {\"text\":\"hi\"}\n\n")
		_, _ = fmt.Fprint(w, "event: done\ndata: {\"done\":true}\n\n")
		_, _ = fmt.Fprint(w, "event: trailing\ndata: {\"ignored\":true}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer srv.Close()

	client, err := NewAPIClient(Options{})
	if err != nil {
		t.Fatal(err)
	}
	var events []SSEEvent
	resp, err := client.DoStream(t.Context(), newTestKeyPool("k1"), NewGate(2, 0), StreamSpec{
		ProviderName: "demo",
		Method:       http.MethodPost,
		URL:          srv.URL,
		Timeout:      2 * time.Second,
		IdleTimeout:  80 * time.Millisecond,
		AuthHeader:   "Authorization",
		AuthPrefix:   "Bearer ",
		Headers:      map[string]string{"X-Custom": "yes"},
		Body:         map[string]any{"stream": true},
	}, func(ev SSEEvent) error {
		events = append(events, ev)
		if ev.Event == "done" {
			return ErrStopStream
		}
		return nil
	})
	if err != nil {
		t.Fatalf("DoStream failed: %v", err)
	}
	if resp.RequestID != "stream-req-1" || len(events) != 2 || events[0].Event != "delta" || events[1].Event != "done" {
		t.Fatalf("unexpected stream result: resp=%+v events=%+v", resp, events)
	}
}

func TestDoStreamIdleTimeoutAndTotalTimeout(t *testing.T) {
	// 空闲超时：推送首个事件后挂起
	var idleHits atomic.Int32
	idleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		idleHits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "data: first\n\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer idleSrv.Close()

	client, err := NewAPIClient(Options{})
	if err != nil {
		t.Fatal(err)
	}
	var gotFirst bool
	_, err = client.DoStream(t.Context(), newTestKeyPool("k1,k2"), NewGate(2, 0), StreamSpec{
		ProviderName: "idle",
		Method:       http.MethodPost,
		URL:          idleSrv.URL,
		Timeout:      2 * time.Second,
		IdleTimeout:  60 * time.Millisecond,
		AuthHeader:   "Authorization",
		AuthPrefix:   "Bearer ",
	}, func(ev SSEEvent) error {
		gotFirst = string(ev.Data) == "first"
		return nil
	})
	se := core.AsError(err)
	if !gotFirst || se.Code != core.CodeUpstreamTimeout || !strings.Contains(se.Message, "idle") || idleHits.Load() != 1 {
		t.Fatalf("expected single-hit idle timeout, gotFirst=%v hits=%d err=%+v", gotFirst, idleHits.Load(), se)
	}

	// 总超时：持续发送 keep-alive 但超过总超时
	var totalHits atomic.Int32
	totalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		totalHits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
				_, _ = fmt.Fprint(w, ": keep-alive\n\n")
				if flusher != nil {
					flusher.Flush()
				}
			}
		}
	}))
	defer totalSrv.Close()

	_, err = client.DoStream(t.Context(), newTestKeyPool("k1,k2"), NewGate(2, 0), StreamSpec{
		ProviderName: "total",
		Method:       http.MethodPost,
		URL:          totalSrv.URL,
		Timeout:      120 * time.Millisecond,
		IdleTimeout:  500 * time.Millisecond,
		AuthHeader:   "Authorization",
		AuthPrefix:   "Bearer ",
	}, func(SSEEvent) error { return nil })
	se = core.AsError(err)
	if se.Code != core.CodeUpstreamTimeout || strings.Contains(se.Message, "idle") || totalHits.Load() != 1 {
		t.Fatalf("expected single-hit total timeout, hits=%d err=%+v", totalHits.Load(), se)
	}
}

func TestDoStreamBillingSafetyRetryAndNoReplayAfterHeaders(t *testing.T) {
	client, err := NewAPIClient(Options{})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 429 发生在 2xx 之前：允许切换备用 Key 重试 1 次
	var rlHits atomic.Int32
	rlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rlHits.Add(1)
		if r.Header.Get("Authorization") == "Bearer bad" {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate_limit"}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "data: ok\n\n")
	}))
	defer rlSrv.Close()

	var got string
	if _, err := client.DoStream(t.Context(), newTestKeyPool("bad,good"), NewGate(2, 0), StreamSpec{
		ProviderName: "failover",
		Method:       http.MethodPost,
		URL:          rlSrv.URL,
		AuthHeader:   "Authorization",
		AuthPrefix:   "Bearer ",
	}, func(ev SSEEvent) error {
		got = string(ev.Data)
		return nil
	}); err != nil || got != "ok" || rlHits.Load() != 2 {
		t.Fatalf("expected pre-stream key failover, got=%q hits=%d err=%v", got, rlHits.Load(), err)
	}

	// 2. 2xx 响应后流中途被服务端强断（劫持关闭）：严禁重放
	var dropHits atomic.Int32
	dropSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		dropHits.Add(1)
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("hijacker unsupported")
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
		_, _ = rw.WriteString("c\r\ndata: part1\n\r\n")
		_ = rw.Flush()
		// 故意不写 0\r\n\r\n 终止块，直接关连接制造 unexpected EOF。
	}))
	defer dropSrv.Close()

	_, err = client.DoStream(t.Context(), newTestKeyPool("k1,k2"), NewGate(2, 0), StreamSpec{
		ProviderName: "drop",
		Method:       http.MethodPost,
		URL:          dropSrv.URL,
		AuthHeader:   "Authorization",
		AuthPrefix:   "Bearer ",
	}, func(SSEEvent) error { return nil })
	if core.AsError(err).Code != core.CodeUpstreamUnavailable || dropHits.Load() != 1 {
		t.Fatalf("abrupt stream break must fail without replay, hits=%d err=%v", dropHits.Load(), err)
	}
}

func TestDoStreamMaxBytesNonSSEAndCancel(t *testing.T) {
	client, err := NewAPIClient(Options{})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 累计字节超限
	bigSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		for range 20 {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", strings.Repeat("x", 64))
		}
	}))
	defer bigSrv.Close()

	_, err = client.DoStream(t.Context(), newTestKeyPool("k1"), NewGate(2, 0), StreamSpec{
		ProviderName: "big",
		Method:       http.MethodPost,
		URL:          bigSrv.URL,
		MaxBytes:     256,
		AuthHeader:   "Authorization",
		AuthPrefix:   "Bearer ",
	}, func(SSEEvent) error { return nil })
	if core.AsError(err).Code != core.CodeUpstreamBadResponse {
		t.Fatalf("expected oversize stream -> upstream_bad_response, got %v", err)
	}

	// 2. HTTP 200 返回非 SSE（如 application/json 内嵌错误）：InspectBody 生效且不重试
	var jsonHits atomic.Int32
	jsonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		jsonHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"error":{"message":"content blocked"}}`))
	}))
	defer jsonSrv.Close()

	_, err = client.DoStream(t.Context(), newTestKeyPool("k1,k2"), NewGate(2, 0), StreamSpec{
		ProviderName: "nonsse",
		Method:       http.MethodPost,
		URL:          jsonSrv.URL,
		AuthHeader:   "Authorization",
		AuthPrefix:   "Bearer ",
		InspectBody: func(_ int, _ http.Header, body []byte) *core.Error {
			if strings.Contains(string(body), "content blocked") {
				return core.NewError(core.CodeBlockedByPolicy, "blocked")
			}
			return nil
		},
	}, func(SSEEvent) error { return nil })
	if core.AsError(err).Code != core.CodeBlockedByPolicy || jsonHits.Load() != 1 {
		t.Fatalf("expected non-SSE 200 InspectBody error without retry, hits=%d err=%v", jsonHits.Load(), err)
	}

	// 3. 调用方主动取消 Context
	ctx, cancel := context.WithCancel(t.Context())
	cancelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "data: start\n\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer cancelSrv.Close()

	_, err = client.DoStream(ctx, newTestKeyPool("k1"), NewGate(2, 0), StreamSpec{
		ProviderName: "cancel",
		Method:       http.MethodPost,
		URL:          cancelSrv.URL,
		AuthHeader:   "Authorization",
		AuthPrefix:   "Bearer ",
	}, func(SSEEvent) error {
		cancel()
		return nil
	})
	se := core.AsError(err)
	if se.Code != core.CodeUpstreamTimeout || se.Retryable {
		t.Fatalf("expected non-retryable canceled error, got %+v", se)
	}
}

func TestDoStreamStopStreamWithErrorCoolsKeyPoolWithoutReplay(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Request-Id", "req-midstream-429")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "event: error\ndata: {\"type\":\"rate_limit_error\",\"message\":\"too many requests\"}\n\n")
		_, _ = fmt.Fprint(w, "event: trailing\ndata: ignored\n\n")
	}))
	defer srv.Close()

	client, err := NewAPIClient(Options{})
	if err != nil {
		t.Fatal(err)
	}
	pool := newTestKeyPool("k1,k2")
	var seenEvents int
	resp, err := client.DoStream(t.Context(), pool, NewGate(2, 0), StreamSpec{
		ProviderName: "demo",
		Method:       http.MethodPost,
		URL:          srv.URL,
		AuthHeader:   "Authorization",
		AuthPrefix:   "Bearer ",
	}, func(_ SSEEvent) error {
		seenEvents++
		return StopStreamWithError(core.NewError(core.CodeRateLimited, "stream rate limited"))
	})
	se := core.AsError(err)
	if se.Code != core.CodeRateLimited {
		t.Fatalf("expected rate_limited error, got %+v", se)
	}
	if resp == nil || resp.RequestID != "req-midstream-429" {
		t.Fatalf("expected StreamResponse with RequestID preserved, got %+v", resp)
	}
	if hits.Load() != 1 || seenEvents != 1 {
		t.Fatalf("expected no replay and immediate stop, hits=%d seen=%d", hits.Load(), seenEvents)
	}
	// k1 已被冷却，下次 Acquire 应跳过 k1 直接拿到 k2。
	nextLease, ok := pool.Acquire(-1)
	if !ok || nextLease.Value != "k2" {
		t.Fatalf("expected k1 cooled down and k2 acquired, got ok=%v lease=%+v", ok, nextLease)
	}
}

func TestShouldRetryStatusIncludes529Overloaded(t *testing.T) {
	if !ShouldRetryStatus(529) {
		t.Fatal("expected HTTP 529 overloaded to be retryable")
	}
	if ShouldRetryStatus(http.StatusBadRequest) || ShouldRetryStatus(http.StatusUnauthorized) {
		t.Fatal("400/401 must never be retryable")
	}
}

func TestLimitedStreamReaderCapsReadSlice(t *testing.T) {
	var maxReadLen int
	src := readerFunc(func(p []byte) (int, error) {
		if len(p) > maxReadLen {
			maxReadLen = len(p)
		}
		for i := range p {
			p[i] = 'a'
		}
		return len(p), nil
	})
	lr := &limitedStreamReader{r: src, maxBytes: 100}
	buf := make([]byte, 32*1024)
	n, err := lr.Read(buf)
	if err == nil || n != 101 || maxReadLen != 101 {
		t.Fatalf("expected clamped read to maxBytes+1 (101), got n=%d maxReadLen=%d err=%v", n, maxReadLen, err)
	}
	if !errors.Is(StopStreamWithError(nil), ErrStopStream) {
		t.Fatal("StopStreamWithError(nil) should return ErrStopStream")
	}
	var nilStop *streamStopError
	if nilStop.Error() != ErrStopStream.Error() || nilStop.Unwrap() != nil {
		t.Fatalf("unexpected nil streamStopError behavior")
	}
	wrapped := StopStreamWithError(core.NewError(core.CodeRateLimited, "rate limit"))
	if !strings.Contains(wrapped.Error(), "rate limit") || errors.Unwrap(wrapped) == nil {
		t.Fatalf("unexpected wrapped StopStreamWithError: %v", wrapped)
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestAPIClientCrossOriginRedirectStripsCustomGatewayHeaders(t *testing.T) {
	var seenAuth, seenGateway, seenAccept string
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		seenGateway = r.Header.Get("cf-aig-authorization")
		seenAccept = r.Header.Get("Accept")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer targetSrv.Close()

	// 不同端口即构成跨源（host:port 不同）
	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetSrv.URL+"/landed", http.StatusFound)
	}))
	defer redirectSrv.Close()

	client, err := NewAPIClient(Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.DoJSON(t.Context(), newTestKeyPool("sk-test-secret"), NewGate(2, 0), RequestSpec{
		ProviderName: "demo",
		Method:       http.MethodGet,
		URL:          redirectSrv.URL + "/start",
		AuthHeader:   "Authorization",
		AuthPrefix:   "Bearer ",
		Headers: map[string]string{
			"cf-aig-authorization": "Bearer cf-secret-token",
			"Accept":               "application/json",
		},
	})
	if err != nil {
		t.Fatalf("DoJSON across redirect failed: %v", err)
	}
	if seenAuth != "" || seenGateway != "" {
		t.Fatalf("cross-origin redirect leaked sensitive headers: auth=%q gateway=%q", seenAuth, seenGateway)
	}
	if seenAccept != "application/json" {
		t.Fatalf("expected safe Accept header preserved, got %q", seenAccept)
	}
}
