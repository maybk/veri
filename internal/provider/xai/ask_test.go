package xai

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/spec"
)

type progressRecorder struct {
	events []string
}

func (r *progressRecorder) Progress(stage core.AskStage, detail string) {
	r.events = append(r.events, string(stage)+":"+detail)
}

func loadFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return string(b)
}

func TestAskWebQuickFixtureAndRequestContract(t *testing.T) {
	fixture := loadFixture(t, "ask_web_quick.sse")
	var gotReq responsesReq
	var gotCustomHeader string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			http.NotFound(w, r)
			return
		}
		gotCustomHeader = r.Header.Get("X-Relay-Token")
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &gotReq); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, fixture)
	}))
	defer srv.Close()

	client, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p, enabled, err := New(Options{
		Keys:    []string{"sk-xai-test"},
		BaseURL: srv.URL,
		Headers: map[string]string{"X-Relay-Token": "relay-secret"},
	}, client)
	if err != nil || !enabled {
		t.Fatalf("New: enabled=%v err=%v", enabled, err)
	}
	p.nowFn = func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }

	rec := &progressRecorder{}
	out, err := p.Ask(context.Background(), &core.AskRequest{
		Question: "Go 1.27 有什么变化？",
		Depth:    core.AskDepthQuick,
		Filters:  core.Filters{Sites: []string{"go.dev"}},
	}, rec)
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}

	if gotCustomHeader != "relay-secret" {
		t.Fatalf("custom header = %q, want relay-secret", gotCustomHeader)
	}
	if gotReq.Model != DefaultQuickModel || gotReq.Store || !gotReq.Stream || gotReq.MaxTurns != DefaultQuickMaxTurns {
		t.Fatalf("unexpected req: %+v", gotReq)
	}
	if gotReq.Reasoning == nil || gotReq.Reasoning.Effort != "low" {
		t.Fatalf("expected quick reasoning.effort=low, got %+v", gotReq.Reasoning)
	}
	if len(gotReq.Tools) != 1 || gotReq.Tools[0].Type != "web_search" || gotReq.Tools[0].Filters == nil || len(gotReq.Tools[0].Filters.AllowedDomains) != 1 || gotReq.Tools[0].Filters.AllowedDomains[0] != "go.dev" {
		t.Fatalf("unexpected web_search tool: %+v", gotReq.Tools)
	}

	if !strings.Contains(out.Text, "[1][2]") || strings.Contains(out.Text, "[[1]]") {
		t.Fatalf("unexpected normalized text: %q", out.Text)
	}
	if len(out.Citations) != 3 {
		t.Fatalf("citations = %+v, want 3 (2 cited + 1 consulted)", out.Citations)
	}
	if out.Cost == nil || out.Cost.Micros != 48043 || out.Cost.Estimated {
		t.Fatalf("cost = %+v", out.Cost)
	}
	if out.Usage == nil || out.Usage.InputTokens != 1200 || out.Usage.CachedTokens != 256 || out.Usage.ReasoningTokens != 110 {
		t.Fatalf("usage = %+v", out.Usage)
	}
	if len(rec.events) < 3 {
		t.Fatalf("expected thinking/searching/answering progress events, got %v", rec.events)
	}
}

func TestAskXSearchHalfOpenDatesAndHandles(t *testing.T) {
	fixture := loadFixture(t, "ask_x_search.sse")
	var gotReq responsesReq

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotReq)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, fixture)
	}))
	defer srv.Close()

	client, _ := httpx.NewAPIClient(httpx.Options{})
	p, _, err := New(Options{Keys: []string{"sk-xai"}, BaseURL: srv.URL}, client)
	if err != nil {
		t.Fatal(err)
	}

	fresh := &core.Freshness{
		After:  time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		Before: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC),
	}
	out, err := p.Ask(context.Background(), &core.AskRequest{
		Question: "Recent @golang posts",
		Depth:    core.AskDepthDeep,
		Filters:  core.Filters{Freshness: fresh},
		Options: map[string]string{
			spec.OptXAISources: "x",
			spec.OptXAIHandles: "@golang,go",
		},
	}, nil)
	if err != nil {
		t.Fatalf("Ask x_search: %v", err)
	}
	if gotReq.Model != DefaultDeepModel || gotReq.MaxTurns != 0 {
		t.Fatalf("deep req model=%q max_turns=%d", gotReq.Model, gotReq.MaxTurns)
	}
	if len(gotReq.Tools) != 1 || gotReq.Tools[0].Type != "x_search" {
		t.Fatalf("tools = %+v", gotReq.Tools)
	}
	xt := gotReq.Tools[0]
	if xt.FromDate != "2026-11-01" || xt.ToDate != "2026-11-29" {
		t.Fatalf("dates = %s..%s, want half-open 2026-11-01..2026-11-29", xt.FromDate, xt.ToDate)
	}
	if len(xt.AllowedXHandles) != 2 || xt.AllowedXHandles[0] != "golang" {
		t.Fatalf("handles = %v", xt.AllowedXHandles)
	}
	if len(out.Citations) != 1 || out.Citations[0].Source != "x" || out.Usage.ToolCalls["x_posts_fetched"] != 5 {
		t.Fatalf("out = %+v", out)
	}
}

func TestAskIncompleteFailedRelayAndAuthErrors(t *testing.T) {
	client, _ := httpx.NewAPIClient(httpx.Options{})

	t.Run("incomplete max_output_tokens", func(t *testing.T) {
		fx := loadFixture(t, "ask_incomplete.sse")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, fx)
		}))
		defer srv.Close()
		p, _, _ := New(Options{Keys: []string{"sk-x"}, BaseURL: srv.URL}, client)
		out, err := p.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil)
		if err != nil || !out.Truncated || len(out.Warnings) == 0 {
			t.Fatalf("incomplete: out=%+v err=%v", out, err)
		}
	})

	t.Run("stream failed", func(t *testing.T) {
		fx := loadFixture(t, "ask_failed.sse")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, fx)
		}))
		defer srv.Close()
		p, _, _ := New(Options{Keys: []string{"sk-x"}, BaseURL: srv.URL}, client)
		out, err := p.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil)
		if err == nil || core.AsError(err).Code != core.CodeUpstreamUnavailable {
			t.Fatalf("expected upstream_unavailable, got %v", err)
		}
		if out == nil || out.Usage == nil || out.Usage.InputTokens != 200 {
			t.Fatalf("expected usage preserved on stream error, got %+v", out)
		}
	})

	t.Run("relay without ticks or annotations", func(t *testing.T) {
		fx := loadFixture(t, "ask_relay_no_ticks.sse")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, fx)
		}))
		defer srv.Close()
		p, _, _ := New(Options{Keys: []string{"sk-x"}, BaseURL: srv.URL}, client)
		out, err := p.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil)
		if err != nil {
			t.Fatalf("relay err: %v", err)
		}
		if out.Cost != nil {
			t.Fatalf("expected nil cost on relay without ticks, got %+v", out.Cost)
		}
		if !strings.Contains(out.Text, "Relay summary [1]") || !strings.Contains(out.Text, "[[9]](https://ignored.example.com)") {
			t.Fatalf("unexpected relay text: %q", out.Text)
		}
		if len(out.Citations) != 1 || out.Citations[0].URL != "https://go.dev/doc/go1.27" {
			t.Fatalf("unexpected relay citations: %+v", out.Citations)
		}
	})

	t.Run("http 401 auth error", func(t *testing.T) {
		fx := loadFixture(t, "error_auth.json")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, fx)
		}))
		defer srv.Close()
		p, _, _ := New(Options{Keys: []string{"sk-x"}, BaseURL: srv.URL}, client)
		_, err := p.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil)
		if err == nil || core.AsError(err).Code != core.CodeAuthFailed {
			t.Fatalf("expected auth_failed, got %v", err)
		}
	})
}

func TestAskValidationEdgeCasesRefusalFilterEOFAndUnicodeClean(t *testing.T) {
	client, _ := httpx.NewAPIClient(httpx.Options{})
	pBase, _, err := New(Options{Keys: []string{"sk-x"}, BaseURL: "https://api.x.ai/v1"}, client)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 空问题
	if _, err := pBase.Ask(context.Background(), &core.AskRequest{Question: "   "}, nil); core.AsError(err).Code != core.CodeInvalidArgument {
		t.Fatalf("expected invalid_argument for empty question, got %v", err)
	}

	// 2. 非法选项或渠道冲突必须标记 NoFallback（不触发回退）
	badOptCases := []struct {
		name string
		opts map[string]string
	}{
		{"invalid_sources", map[string]string{spec.OptXAISources: "web,reddit"}},
		{"handles_without_x", map[string]string{spec.OptXAISources: "web", spec.OptXAIHandles: "golang"}},
		{"exclude_handles_without_x", map[string]string{spec.OptXAISources: "web", spec.OptXAIExcludeHandles: "spam"}},
		{"mutex_handles", map[string]string{spec.OptXAIHandles: "a", spec.OptXAIExcludeHandles: "b"}},
		{"empty_handles", map[string]string{spec.OptXAIHandles: "@, ,"}},
		{"too_many_handles", map[string]string{spec.OptXAIExcludeHandles: "h1,h2,h3,h4,h5,h6,h7,h8,h9,h10,h11,h12,h13,h14,h15,h16,h17,h18,h19,h20,h21"}},
		{"invalid_max_turns_zero", map[string]string{spec.OptXAIMaxTurns: "0"}},
		{"invalid_max_turns_nonint", map[string]string{spec.OptXAIMaxTurns: "abc"}},
	}
	for _, tc := range badOptCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := pBase.Ask(context.Background(), &core.AskRequest{Question: "q", Options: tc.opts}, nil)
			se := core.AsError(err)
			if se.Code != core.CodeInvalidArgument || !se.NoFallback || core.ShouldFallback(err) {
				t.Fatalf("%s: expected non-fallback invalid_argument, got %+v", tc.name, se)
			}
		})
	}

	// 3. FilterHints 与渠道解析场景：
	//    - 同时传入 Sites 与 ExcludeSites 时优先下发 AllowedDomains（不再报错），由提示约束兜底黑名单；
	//    - web,x 组合同时透传 web 域名与 x 日期；
	//    - 超过 5 个域名或带路径前缀时安全省略 web_search.filters；
	//    - 仅传白名单 xai.handles（无 -s）收窄为仅 x_search 并透传日期；同时传 -s 与 handles 保留双渠道；
	//    - 配置仅 web 但传入黑名单 xai.exclude_handles 时自动附带 x_search。
	t.Run("filter_hints_and_channel_resolution", func(t *testing.T) {
		fresh := &core.Freshness{
			After:  time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
			Before: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
		}
		var reqMu sync.Mutex
		var gotReqs []responsesReq
		lastReq := func() responsesReq {
			reqMu.Lock()
			defer reqMu.Unlock()
			return gotReqs[len(gotReqs)-1]
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			var rq responsesReq
			_ = json.Unmarshal(raw, &rq)
			reqMu.Lock()
			gotReqs = append(gotReqs, rq)
			reqMu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r-fh\",\"model\":\"grok-4\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"ok\"}]}],\"usage\":{\"input_tokens\":5,\"output_tokens\":2}}}\n\n")
		}))
		defer srv.Close()

		pDef, _, err := New(Options{Keys: []string{"sk-x"}, BaseURL: srv.URL}, client)
		if err != nil {
			t.Fatal(err)
		}
		// (a) web,x 显式组合 + Sites + ExcludeSites + Freshness：web 优先用 AllowedDomains，x 用日期区间
		_, err = pDef.Ask(context.Background(), &core.AskRequest{
			Question: "q",
			Filters: core.Filters{
				Sites:        []string{"go.dev"},
				ExcludeSites: []string{"spam.example"},
				Freshness:    fresh,
			},
			Options: map[string]string{spec.OptXAISources: "web,x"},
		}, nil)
		if err != nil {
			t.Fatalf("web,x FilterHints ask failed: %v", err)
		}
		reqA := lastReq()
		if len(reqA.Tools) != 2 || reqA.Tools[0].Type != "web_search" || reqA.Tools[0].Filters == nil ||
			len(reqA.Tools[0].Filters.AllowedDomains) != 1 || len(reqA.Tools[0].Filters.ExcludedDomains) != 0 ||
			reqA.Tools[1].Type != "x_search" || reqA.Tools[1].FromDate != "2026-11-01" || reqA.Tools[1].ToDate != "2026-11-21" {
			t.Fatalf("unexpected web,x FilterHints tools: %+v", reqA.Tools)
		}

		// (b) 带路径或超 5 个域名时仍收窄为 web，但不向 web_search 发送非法 filters
		_, err = pDef.Ask(context.Background(), &core.AskRequest{
			Question: "q",
			Filters:  core.Filters{Sites: []string{"go.dev/blog"}},
		}, nil)
		if err != nil {
			t.Fatalf("path site ask failed: %v", err)
		}
		reqB := lastReq()
		if len(reqB.Tools) != 1 || reqB.Tools[0].Type != "web_search" || reqB.Tools[0].Filters != nil {
			t.Fatalf("path domain must narrow to web and omit native filters: %+v", reqB.Tools)
		}

		// (c) 默认 web,x 仅传白名单 xai.handles（含重复 @、空格与搭配 -x）+ Freshness：对称收窄为仅 x_search 并原生下发日期
		_, err = pDef.Ask(context.Background(), &core.AskRequest{
			Question: "q",
			Filters:  core.Filters{ExcludeSites: []string{"spam.example"}, Freshness: fresh},
			Options:  map[string]string{"XAI_HANDLES": "@ golang, @@Go, golang"},
		}, nil)
		if err != nil {
			t.Fatalf("default + handles narrow ask failed: %v", err)
		}
		reqC := lastReq()
		if len(reqC.Tools) != 1 || reqC.Tools[0].Type != "x_search" ||
			len(reqC.Tools[0].AllowedXHandles) != 2 || reqC.Tools[0].AllowedXHandles[0] != "golang" || reqC.Tools[0].AllowedXHandles[1] != "Go" ||
			reqC.Tools[0].FromDate != "2026-11-01" || reqC.Tools[0].ToDate != "2026-11-21" {
			t.Fatalf("expected narrowed x_search only with cleaned handles & dates, got %+v", reqC.Tools)
		}

		// (d) 同时传 -s 与 xai.handles / xai.exclude_handles：保留 web_search + x_search 双渠道并各自应用原生过滤
		_, err = pDef.Ask(context.Background(), &core.AskRequest{
			Question: "q",
			Filters:  core.Filters{Sites: []string{"go.dev"}},
			Options:  map[string]string{spec.OptXAIHandles: "@golang"},
		}, nil)
		if err != nil {
			t.Fatalf("sites + handles ask failed: %v", err)
		}
		reqD := lastReq()
		if len(reqD.Tools) != 2 || reqD.Tools[0].Type != "web_search" || reqD.Tools[0].Filters == nil ||
			len(reqD.Tools[0].Filters.AllowedDomains) != 1 || reqD.Tools[1].Type != "x_search" ||
			len(reqD.Tools[1].AllowedXHandles) != 1 || reqD.Tools[1].AllowedXHandles[0] != "golang" {
			t.Fatalf("expected combined web_search + x_search tools, got %+v", reqD.Tools)
		}

		_, err = pDef.Ask(context.Background(), &core.AskRequest{
			Question: "q",
			Filters:  core.Filters{Sites: []string{"go.dev"}},
			Options:  map[string]string{spec.OptXAIExcludeHandles: "spambot"},
		}, nil)
		if err != nil {
			t.Fatalf("sites + exclude_handles ask failed: %v", err)
		}
		reqD2 := lastReq()
		if len(reqD2.Tools) != 2 || reqD2.Tools[0].Type != "web_search" || reqD2.Tools[0].Filters == nil ||
			len(reqD2.Tools[0].Filters.AllowedDomains) != 1 || reqD2.Tools[1].Type != "x_search" ||
			len(reqD2.Tools[1].ExcludedXHandles) != 1 || reqD2.Tools[1].ExcludedXHandles[0] != "spambot" {
			t.Fatalf("expected combined web_search + x_search with exclude_handles, got %+v", reqD2.Tools)
		}

		// (e) 仅配置 web 的实例：收到白名单 xai.handles 收窄为仅 x_search；收到黑名单 xai.exclude_handles 保留 web 并附带 x_search
		pWeb, _, err := New(Options{Keys: []string{"sk-x"}, BaseURL: srv.URL, Sources: []string{spec.XAISourceWeb}}, client)
		if err != nil {
			t.Fatal(err)
		}
		_, err = pWeb.Ask(context.Background(), &core.AskRequest{
			Question: "q",
			Options:  map[string]string{spec.OptXAIHandles: "@golang"},
		}, nil)
		if err != nil {
			t.Fatalf("web-only + handles ask failed: %v", err)
		}
		reqE1 := lastReq()
		if len(reqE1.Tools) != 1 || reqE1.Tools[0].Type != "x_search" || len(reqE1.Tools[0].AllowedXHandles) != 1 || reqE1.Tools[0].AllowedXHandles[0] != "golang" {
			t.Fatalf("expected web-only + handles narrowed to x_search only, got %+v", reqE1.Tools)
		}

		_, err = pWeb.Ask(context.Background(), &core.AskRequest{
			Question: "q",
			Options:  map[string]string{spec.OptXAIExcludeHandles: "spambot"},
		}, nil)
		if err != nil {
			t.Fatalf("web-only + exclude_handles ask failed: %v", err)
		}
		reqE2 := lastReq()
		if len(reqE2.Tools) != 2 || reqE2.Tools[0].Type != "web_search" || reqE2.Tools[1].Type != "x_search" ||
			len(reqE2.Tools[1].ExcludedXHandles) != 1 || reqE2.Tools[1].ExcludedXHandles[0] != "spambot" {
			t.Fatalf("expected web-only + exclude_handles to keep web_search and add x_search, got %+v", reqE2.Tools)
		}
	})

	// 4. exclude_sites、max_turns 覆盖与 Unicode 隐形字符清洗（默认 web,x 保留双工具并在 web_search 应用黑名单）
	t.Run("exclude_sites_max_turns_and_unicode_clean", func(t *testing.T) {
		var gotReq responsesReq
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &gotReq)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r-clean\",\"model\":\"grok-4\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"Clean\u200b\U000e0041 text.\"}]}],\"usage\":{\"input_tokens\":10,\"output_tokens\":5}}}\n\n")
		}))
		defer srv.Close()
		p, _, _ := New(Options{Keys: []string{"sk-x"}, BaseURL: srv.URL}, client)
		out, err := p.Ask(context.Background(), &core.AskRequest{
			Question: "q",
			Timeout:  5 * time.Second,
			Filters:  core.Filters{ExcludeSites: []string{"spam.example"}},
			Options:  map[string]string{spec.OptXAIMaxTurns: "3"},
		}, nil)
		if err != nil {
			t.Fatalf("Ask failed: %v", err)
		}
		if gotReq.MaxTurns != 3 || len(gotReq.Tools) != 2 || gotReq.Tools[0].Type != "web_search" || gotReq.Tools[0].Filters == nil || len(gotReq.Tools[0].Filters.ExcludedDomains) != 1 || gotReq.Tools[1].Type != "x_search" {
			t.Fatalf("unexpected request: %+v", gotReq)
		}
		if out.Text != "Clean text." {
			t.Fatalf("invisible unicode characters not stripped: %q", out.Text)
		}
	})

	// 4.5 前导空白不得导致注解码点偏移错位，且 extractCost 不依赖 CoreUsage 调用顺序
	t.Run("leading_whitespace_preserves_annotation_offsets_and_cost_order_independent", func(t *testing.T) {
		// "\n\nGo 1.27 " = 10 runes; "[[1]](https://go.dev/doc)" = 25 runes -> [10, 35)
		sse := "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r-lead\",\"model\":\"grok-4\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"\\n\\nGo 1.27 [[1]](https://go.dev/doc) released.\",\"annotations\":[{\"type\":\"url_citation\",\"url\":\"https://go.dev/doc\",\"start_index\":10,\"end_index\":35}]}]}],\"usage\":{\"input_tokens\":10,\"output_tokens\":5,\"cost_in_usd_ticks\":25000000}}}\n\n"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, sse)
		}))
		defer srv.Close()

		p, _, _ := New(Options{Keys: []string{"sk-x"}, BaseURL: srv.URL}, client)
		out, err := p.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil)
		if err != nil {
			t.Fatalf("Ask leading whitespace failed: %v", err)
		}
		if out.Text != "Go 1.27 [1] released." {
			t.Fatalf("annotation offsets shifted by leading whitespace: got %q", out.Text)
		}
		if out.Cost == nil || out.Cost.Micros != 2500 {
			t.Fatalf("unexpected cost: %+v", out.Cost)
		}

		// 直接验证 state.extractCost() 在未调用 CoreUsage() 前即可独立解析账单
		st := newAskStreamState(nil)
		_ = st.handleEvent(httpx.SSEEvent{
			Event: "response.completed",
			Data:  []byte(`{"type":"response.completed","response":{"id":"r-ord","usage":{"input_tokens":1,"output_tokens":1,"cost_in_usd_ticks":150000}}}`),
		})
		c := st.extractCost()
		if c == nil || c.Micros != 15 || c.Estimated {
			t.Fatalf("extractCost must not depend on CoreUsage side effect, got %+v", c)
		}

		// 验证 onXAIUsageExt 工具映射、缺失 ticks 容错与 X/Web 来源分类
		rawUsage := []byte(`{"cost_in_usd_ticks":480424500,"server_side_tool_usage_details":{"web_search_calls":2,"x_search_calls":1,"x_posts_fetched":5,"x_users_fetched":2}}`)
		u := &core.Usage{InputTokens: 1000, OutputTokens: 200}
		onXAIUsageExt(rawUsage, u)
		if u.ToolCalls["web_search"] != 2 || u.ToolCalls["x_search"] != 1 || u.ToolCalls["x_posts_fetched"] != 5 || u.ToolCalls["x_users_fetched"] != 2 {
			t.Fatalf("unexpected xai tool calls: %+v", u.ToolCalls)
		}
		stNoTicks := newAskStreamState(nil)
		stNoTicks.reducer.RawUsage = []byte(`{"input_tokens":100,"output_tokens":20}`)
		if stNoTicks.extractCost() != nil {
			t.Fatalf("expected nil cost when ticks missing")
		}
		if classifyCitationSource("https://x.com/golang/status/1") != spec.XAISourceX ||
			classifyCitationSource("https://mobile.twitter.com/golang") != spec.XAISourceX ||
			classifyCitationSource("https://go.dev/doc") != spec.XAISourceWeb {
			t.Fatal("unexpected xai citation source classification")
		}
	})

	// 5. refusal、content_filter、premature EOF 与空正文
	streamCases := []struct {
		name     string
		sse      string
		wantCode core.Code
	}{
		{
			name:     "refusal",
			sse:      "event: response.refusal.done\ndata: {\"type\":\"response.refusal.done\",\"text\":\"Cannot help with that.\"}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r-ref\",\"usage\":{\"input_tokens\":10,\"output_tokens\":5}}}\n\n",
			wantCode: core.CodeBlockedByPolicy,
		},
		{
			name:     "incomplete_content_filter",
			sse:      "event: response.incomplete\ndata: {\"type\":\"response.incomplete\",\"response\":{\"id\":\"r-cf\",\"incomplete_details\":{\"reason\":\"content_filter\"},\"usage\":{\"input_tokens\":10,\"output_tokens\":2}}}\n\n",
			wantCode: core.CodeBlockedByPolicy,
		},
		{
			name:     "premature_eof",
			sse:      "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"r-eof\",\"model\":\"grok-4\"}}\n\n",
			wantCode: core.CodeUpstreamUnavailable,
		},
		{
			name:     "empty_answer_text",
			sse:      "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r-empty\",\"usage\":{\"input_tokens\":10,\"output_tokens\":0}}}\n\n",
			wantCode: core.CodeUpstreamBadResponse,
		},
	}
	for _, tc := range streamCases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.sse)
			}))
			defer srv.Close()
			p, _, _ := New(Options{Keys: []string{"sk-x"}, BaseURL: srv.URL}, client)
			out, err := p.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil)
			if err == nil || core.AsError(err).Code != tc.wantCode {
				t.Fatalf("%s: got err=%v, want %s", tc.name, err, tc.wantCode)
			}
			if out == nil || out.RequestID == "" {
				t.Fatalf("%s: expected RequestID preserved on error outcome, got %+v", tc.name, out)
			}
		})
	}
}

func TestAskRejectsCitedPostOutsideStrictDateRange(t *testing.T) {
	fixture := loadFixture(t, "ask_x_search.sse")
	fixture = strings.ReplaceAll(fixture, "2120259262182219988", "1755326201613160708")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, fixture)
	}))
	defer srv.Close()
	client, _ := httpx.NewAPIClient(httpx.Options{})
	provider, _, err := New(Options{Keys: []string{"synthetic-key"}, BaseURL: srv.URL}, client)
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2024, 2, 6, 0, 0, 0, 0, time.UTC)
	out, err := provider.Ask(t.Context(), &core.AskRequest{
		Question: "Find announcements", StrictFilters: true,
		Filters: core.Filters{Freshness: &core.Freshness{After: day, Before: day}},
		Options: map[string]string{spec.OptXAISources: "x"},
	}, nil)
	se := core.AsError(err)
	if se == nil || !se.NoFallback || se.HintKey != "hint.xai_post_outside_date_range" || out == nil || out.Cost == nil {
		t.Fatalf("expected a terminal scope error with strict hint and cost, outcome=%+v err=%+v", out, se)
	}
}

func TestParseXHandlesRejectsMalformedNames(t *testing.T) {
	for _, value := range []string{"go-lang", "has space", "abcdefghijklmnop", "go/1"} {
		_, err := parseXHandles(value)
		if err == nil || core.AsError(err).Code != core.CodeInvalidArgument {
			t.Errorf("accepted malformed handle %q", value)
		}
	}
}

func TestVerifyPostDatesMarksOnlyKnownOutOfRangePosts(t *testing.T) {
	day := time.Date(2024, 2, 6, 0, 0, 0, 0, time.UTC)
	fresh := &core.Freshness{After: day, Before: day}
	citations := []core.Citation{
		{URL: "https://x.com/golang/status/1755005673975218662", Source: "x", Cited: true},
		{URL: "https://x.com/i/web/status/1755326201613160708", Source: "x", Cited: true},
		{URL: "https://x.com/golang", Source: "x"},
		{URL: "https://x.com/jack/status/29700000000", Source: "x", Cited: true},
		{URL: "https://go.dev/blog/go1.22", Source: "web", Published: new(day.AddDate(0, 0, 1))},
	}
	if !verifyPostDates(citations, fresh) {
		t.Fatal("expected a cited date violation")
	}
	if citations[0].Published == nil || citations[0].OutOfScope ||
		citations[1].Published == nil || !citations[1].OutOfScope ||
		citations[2].Published != nil || citations[2].OutOfScope ||
		citations[3].Published != nil || citations[3].OutOfScope ||
		citations[4].OutOfScope {
		t.Fatalf("unexpected citations: %+v", citations)
	}
}

func TestXPostIDAndAliasMatch(t *testing.T) {
	const want uint64 = 1755005673975218662
	for _, raw := range []string{
		"https://x.com/golang/status/1755005673975218662",
		"HTTPS://mobile.x.com/golang/status/1755005673975218662/photo/1",
		"https://x.com/i/status/1755005673975218662/",
		"https://x.com/i/web/status/1755005673975218662?s=20",
		"https://mobile.twitter.com/golang/status/1755005673975218662",
	} {
		got, ok := xPostID(raw)
		if !ok || got != want {
			t.Errorf("xPostID(%q) = (%d, %v), want (%d, true)", raw, got, ok, want)
		}
		if xPostAliasKey(raw) != "xpost:1755005673975218662" {
			t.Errorf("xPostAliasKey(%q) = %q", raw, xPostAliasKey(raw))
		}
	}
	for _, bad := range []string{
		"https://example.com/golang/status/1755005673975218662",
		"https://x.com/golang",
		"https://x.com:8443/golang/status/1755005673975218662",
		"https://user@x.com/golang/status/1755005673975218662",
		"https://x.com/a/b/status/1755005673975218662",
		"https://x.com/golang/status/notanumber",
	} {
		if got, ok := xPostID(bad); ok || xPostAliasKey(bad) != "" {
			t.Errorf("xPostID(%q) unexpectedly matched %d", bad, got)
		}
	}
}

func TestAskDedupsXPostAliasesAcrossCitedAndConsulted(t *testing.T) {
	text := "Developers praise generic methods.[[1]](https://x.com/johncodes/status/2125665125063692373)"
	start := len([]rune("Developers praise generic methods."))
	end := len([]rune(text))
	payload, err := json.Marshal(map[string]any{
		"type": "response.completed",
		"response": map[string]any{
			"id":     "resp-alias",
			"model":  "grok-4.5",
			"status": "completed",
			"output": []any{
				map[string]any{
					"id":     "ws_1",
					"type":   "web_search_call",
					"status": "completed",
					"action": map[string]any{
						"type": "search",
						"sources": []map[string]string{
							{"type": "url", "url": "https://x.com/i/status/2125665125063692373"},
							{"type": "url", "url": "https://x.com/i/status/2126377779226956054"},
							{"type": "url", "url": "https://x.com/hazyhaarlab/status/2126377779226956054"},
							{"type": "url", "url": "https://go.dev/blog/go1.27"},
						},
					},
				},
				map[string]any{
					"id":     "msg_1",
					"type":   "message",
					"status": "completed",
					"content": []any{
						map[string]any{
							"type": "output_text",
							"text": text,
							"annotations": []map[string]any{
								{
									"type":        "url_citation",
									"url":         "https://x.com/johncodes/status/2125665125063692373",
									"start_index": start,
									"end_index":   end,
									"title":       "1",
								},
							},
						},
					},
				},
			},
			"usage": map[string]int{"input_tokens": 100, "output_tokens": 20},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sse := "event: response.completed\ndata: " + string(payload) + "\n\n"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse)
	}))
	defer srv.Close()

	client, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := New(Options{Keys: []string{"sk-x"}, BaseURL: srv.URL}, client)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Ask(t.Context(), &core.AskRequest{Question: "Go 1.27 on X"}, nil)
	if err != nil {
		t.Fatalf("Ask failed: %v", err)
	}
	if out.Text != "Developers praise generic methods.[1]" {
		t.Fatalf("Text = %q", out.Text)
	}
	if len(out.Citations) != 3 {
		t.Fatalf("expected 3 deduplicated citations (1 cited X + 1 consulted X + 1 web), got %d: %+v", len(out.Citations), out.Citations)
	}
	if !out.Citations[0].Cited || out.Citations[0].Index != 1 || out.Citations[0].URL != "https://x.com/johncodes/status/2125665125063692373" || out.Citations[0].Source != "x" || out.Citations[0].Published == nil {
		t.Fatalf("unexpected cited X entry: %+v", out.Citations[0])
	}
	if out.Citations[1].Cited || out.Citations[1].URL != "https://x.com/i/status/2126377779226956054" || out.Citations[1].Source != "x" || out.Citations[1].Published == nil {
		t.Fatalf("unexpected consulted X entry: %+v", out.Citations[1])
	}
	if out.Citations[2].Cited || out.Citations[2].URL != "https://go.dev/blog/go1.27" || out.Citations[2].Source != "web" {
		t.Fatalf("unexpected consulted web entry: %+v", out.Citations[2])
	}
}
