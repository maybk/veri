package deepseek

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/spec"
)

type recordingSink struct {
	mu     sync.Mutex
	stages []core.AskStage
	detail []string
}

func (s *recordingSink) Progress(stage core.AskStage, detail string) {
	s.mu.Lock()
	s.stages = append(s.stages, stage)
	s.detail = append(s.detail, detail)
	s.mu.Unlock()
}

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return raw
}

func newAskTestProvider(t *testing.T, baseURL string) *Provider {
	t.Helper()
	cli, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p, ok, err := New(Options{
		Keys:    []string{"ds-test-key"},
		BaseURL: baseURL,
	}, cli)
	if err != nil || !ok {
		t.Fatalf("New deepseek failed: ok=%t err=%v", ok, err)
	}
	p.nowFn = func() time.Time {
		return time.Date(2026, 11, 28, 14, 0, 0, 0, time.UTC)
	}
	return p
}

func TestAskQuickFixtureAndRequestContract(t *testing.T) {
	fixture := loadFixture(t, "ask_quick.sse")
	var gotReq askWireReq

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer ds-test-key" {
			t.Errorf("unexpected auth header %q", r.Header.Get("Authorization"))
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotReq); err != nil {
			t.Errorf("unmarshal request: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "ds-ask-quick-req")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(fixture)
	}))
	defer srv.Close()

	p := newAskTestProvider(t, srv.URL)
	sink := &recordingSink{}
	out, err := p.Ask(t.Context(), &core.AskRequest{
		Question: "Go 1.27 正式版发布了哪些主要变化？",
		Depth:    core.AskDepthQuick,
	}, sink)
	if err != nil {
		t.Fatalf("Ask quick failed: %v", err)
	}

	// 验证请求体：quick 必须显式关闭思考、声明 deepseek_web_search、带 latest_reminder
	if !gotReq.Stream || gotReq.Model != DefaultAnswerModel {
		t.Fatalf("unexpected wire req model/stream: %+v", gotReq)
	}
	if gotReq.Thinking == nil || gotReq.Thinking.Type != "disabled" || gotReq.ReasoningEffort != "" {
		t.Fatalf("quick mode must explicitly disable thinking: %+v", gotReq)
	}
	if len(gotReq.Tools) != 1 || gotReq.Tools[0].Type != "deepseek_web_search" {
		t.Fatalf("unexpected tools: %+v", gotReq.Tools)
	}
	if len(gotReq.Messages) != 3 || gotReq.Messages[1].Role != "latest_reminder" || !strings.HasPrefix(gotReq.Messages[1].Content, "2026-11-28,") {
		t.Fatalf("unexpected messages: %+v", gotReq.Messages)
	}

	// 验证阶段进度：快速模式也收到 searching 与 answering
	if !slices.Contains(sink.stages, core.AskStageSearching) || !slices.Contains(sink.stages, core.AskStageAnswering) {
		t.Fatalf("expected searching and answering stages, got %v", sink.stages)
	}
	if slices.Contains(sink.stages, core.AskStageThinking) {
		t.Fatalf("quick mode must not emit thinking stage, got %v", sink.stages)
	}

	// 验证正文角标注入、追踪参数剥离与用量
	if !strings.Contains(out.Text, "[1]") || out.Model != "deepseek-flash" || out.RequestID != "ds-ask-quick-req" || out.Truncated {
		t.Fatalf("unexpected quick outcome header: model=%q reqID=%q trunc=%t text=%q", out.Model, out.RequestID, out.Truncated, out.Text[:min(len(out.Text), 200)])
	}
	if out.Usage == nil || out.Usage.InputTokens != 7103 || out.Usage.OutputTokens != 791 || out.Usage.ToolCalls["search"] != 2 {
		t.Fatalf("unexpected usage: %+v", out.Usage)
	}
	if len(out.Citations) == 0 || !out.Citations[0].Cited || out.Citations[0].Index != 1 {
		t.Fatalf("expected cited sources starting at [1], got %+v", out.Citations)
	}
	for _, c := range out.Citations {
		if strings.Contains(c.URL, "trk=") || strings.Contains(c.URL, "utm_") {
			t.Fatalf("tracking parameter leaked in citation URL: %s", c.URL)
		}
	}
}

func TestAskDeepFixtureAndEffortOption(t *testing.T) {
	fixture := loadFixture(t, "ask_deep.sse")
	var gotReq askWireReq

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotReq)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(fixture)
	}))
	defer srv.Close()

	p := newAskTestProvider(t, srv.URL)
	sink := &recordingSink{}
	out, err := p.Ask(t.Context(), &core.AskRequest{
		Question: "Which is taller, Eiffel Tower or Tokyo Tower?",
		Depth:    core.AskDepthDeep,
		Options:  map[string]string{spec.OptDeepSeekEffort: spec.DeepSeekEffortMax},
	}, sink)
	if err != nil {
		t.Fatalf("Ask deep failed: %v", err)
	}
	if gotReq.Thinking == nil || gotReq.Thinking.Type != "enabled" || gotReq.ReasoningEffort != "max" {
		t.Fatalf("deep mode must enable thinking with effort=max: %+v", gotReq)
	}
	if gotReq.Messages[1].Content != "2026-11-28,Saturday,,Web,English" {
		t.Fatalf("unexpected English latest_reminder: %q", gotReq.Messages[1].Content)
	}
	for _, want := range []core.AskStage{core.AskStageThinking, core.AskStageSearching, core.AskStageReading, core.AskStageAnswering} {
		if !slices.Contains(sink.stages, want) {
			t.Fatalf("deep fixture missing stage %s in %v", want, sink.stages)
		}
	}
	if out.Usage == nil || out.Usage.ReasoningTokens != 1000 || out.Usage.CachedTokens != 54656 || out.Usage.ToolCalls["fetch"] != 2 {
		t.Fatalf("unexpected deep usage: %+v", out.Usage)
	}
	// 既有已引用来源，也有仅查阅来源
	hasCited, hasConsulted := false, false
	for _, c := range out.Citations {
		if c.Cited {
			hasCited = true
		} else {
			hasConsulted = true
		}
	}
	if !hasCited || !hasConsulted {
		t.Fatalf("expected both cited and consulted sources in deep fixture, got %+v", out.Citations)
	}
}

func TestAskEdgeCasesRefusalLengthMidstreamErrorAndHTTPErrors(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		ct        string
		fixture   string
		body      string
		wantErr   core.Code
		wantTrunc bool
		wantUsage bool
	}{
		{
			name:      "refusal_content_filter",
			status:    http.StatusOK,
			ct:        "text/event-stream",
			fixture:   "ask_refusal.sse",
			wantErr:   core.CodeBlockedByPolicy,
			wantUsage: true,
		},
		{
			name:      "length_truncated",
			status:    http.StatusOK,
			ct:        "text/event-stream",
			fixture:   "ask_length.sse",
			wantTrunc: true,
			wantUsage: true,
		},
		{
			name:      "midstream_error_with_usage",
			status:    http.StatusOK,
			ct:        "text/event-stream",
			fixture:   "ask_midstream_error.sse",
			wantErr:   core.CodeUpstreamUnavailable,
			wantUsage: true,
		},
		{
			name:    "midstream_rate_limit_preserves_classification",
			status:  http.StatusOK,
			ct:      "text/event-stream",
			body:    "data: {\"id\":\"c-rl\",\"choices\":[],\"error\":{\"code\":\"rate_limit_exceeded\",\"message\":\"too fast\"},\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2}}\n\n",
			wantErr: core.CodeRateLimited,
		},
		{
			name:    "midstream_content_filter_blocks_without_fallback",
			status:  http.StatusOK,
			ct:      "text/event-stream",
			body:    "data: {\"id\":\"c-cf\",\"choices\":[],\"error\":{\"code\":\"content_filter\",\"message\":\"Content Exists Risk\"}}\n\n",
			wantErr: core.CodeBlockedByPolicy,
		},
		{
			name:    "premature_eof",
			status:  http.StatusOK,
			ct:      "text/event-stream",
			fixture: "ask_truncated_stream.sse",
			wantErr: core.CodeUpstreamUnavailable,
		},
		{
			name:    "bad_param_400",
			status:  http.StatusBadRequest,
			ct:      "application/json",
			fixture: "ask_bad_param.json",
			wantErr: core.CodeInvalidArgument,
		},
		{
			name:    "input_content_risk_400",
			status:  http.StatusBadRequest,
			ct:      "application/json",
			body:    `{"error":{"message":"Content Exists Risk","type":"invalid_request_error"}}`,
			wantErr: core.CodeBlockedByPolicy,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := []byte(tc.body)
			if tc.fixture != "" {
				payload = loadFixture(t, tc.fixture)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.ct)
				w.WriteHeader(tc.status)
				_, _ = w.Write(payload)
			}))
			defer srv.Close()

			p := newAskTestProvider(t, srv.URL)
			out, err := p.Ask(t.Context(), &core.AskRequest{Question: "test"}, nil)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error %s, got nil (out=%+v)", tc.wantErr, out)
				}
				if got := core.AsError(err).Code; got != tc.wantErr {
					t.Fatalf("error code = %s, want %s (err=%v)", got, tc.wantErr, err)
				}
				if tc.wantUsage && (out == nil || out.Usage == nil || !out.Usage.HasData()) {
					t.Fatalf("expected partial usage reported on error, got out=%+v", out)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if out.Truncated != tc.wantTrunc {
				t.Fatalf("truncated = %t, want %t", out.Truncated, tc.wantTrunc)
			}
			if tc.wantUsage && (out.Usage == nil || !out.Usage.HasData()) {
				t.Fatalf("expected usage data, got %+v", out.Usage)
			}
		})
	}
}

func TestAskAndSearchKeyPoolsAreIsolated(t *testing.T) {
	searchFixture := loadFixture(t, "search_ok.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/completions" {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"model concurrency limit"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(searchFixture)
	}))
	defer srv.Close()

	p := newAskTestProvider(t, srv.URL)

	// Ask 遇到 429 进入 askPool 冷却，绝不能影响同密钥的 Search 调用。
	if _, err := p.Ask(t.Context(), &core.AskRequest{Question: "hello"}, nil); core.AsError(err).Code != core.CodeRateLimited {
		t.Fatalf("expected ask 429 -> rate_limited, got %v", err)
	}
	out, err := p.Search(t.Context(), &core.SearchRequest{Query: "golang", Count: 2, Detail: core.DetailSummary})
	if err != nil || len(out.Results) == 0 {
		t.Fatalf("search must stay healthy when ask key pool is rate-limited, out=%+v err=%v", out, err)
	}
}

func TestSearchRateLimitDoesNotAffectAskPoolAndUnsafeCitationNoDanglingMarker(t *testing.T) {
	askFixture := loadFixture(t, "ask_quick.sse")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/tools/search" {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"search rate limit"}}`))
			return
		}
		if r.URL.Path == "/chat/completions" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write(askFixture)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	p := newAskTestProvider(t, srv.URL)
	// 反向隔离验证：Search 触发 429 冷却 pool，Ask 经 askPool 仍正常执行。
	if _, err := p.Search(t.Context(), &core.SearchRequest{Query: "golang", Count: 2, Detail: core.DetailSummary}); core.AsError(err).Code != core.CodeRateLimited {
		t.Fatalf("expected search 429 -> rate_limited, got %v", err)
	}
	out, err := p.Ask(t.Context(), &core.AskRequest{Question: "Go 1.27"}, nil)
	if err != nil || out == nil || out.Text == "" {
		t.Fatalf("ask must stay healthy when search pool is rate-limited, out=%+v err=%v", out, err)
	}

	// 非法 deepseek.effort 在 deep 与 quick 深度下均须立即报错且标记 NoFallback
	for _, depth := range []core.AskDepth{core.AskDepthDeep, core.AskDepthQuick} {
		_, err = p.Ask(t.Context(), &core.AskRequest{
			Question: "test",
			Depth:    depth,
			Options:  map[string]string{spec.OptDeepSeekEffort: "ultra"},
		}, nil)
		if se := core.AsError(err); se.Code != core.CodeInvalidArgument || !se.NoFallback || core.ShouldFallback(err) {
			t.Fatalf("depth=%s: expected non-fallback invalid_argument on bad deepseek.effort, got %+v", depth, se)
		}
	}

	// 含 javascript: 危险注解时，校验先于编号，不产生悬空角标且安全引用从 [1] 开始。
	srvUnsafe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, ""+
			"data: {\"id\":\"chatcmpl-unsafe\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Alpha and Beta.\"}}]}\n\n"+
			"data: {\"id\":\"chatcmpl-unsafe\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"annotations\":["+
			"{\"type\":\"url_citation\",\"url_citation\":{\"url\":\"javascript:alert(1)\",\"title\":\"Evil\",\"start_index\":0,\"end_index\":5}},"+
			"{\"type\":\"url_citation\",\"url_citation\":{\"url\":\"https://go.dev/doc\",\"title\":\"Go Docs\",\"start_index\":10,\"end_index\":14}}"+
			"]},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\n"+
			"data: [DONE]\n\n")
	}))
	defer srvUnsafe.Close()

	pUnsafe := newAskTestProvider(t, srvUnsafe.URL)
	outUnsafe, err := pUnsafe.Ask(t.Context(), &core.AskRequest{Question: "test unsafe"}, nil)
	if err != nil {
		t.Fatalf("Ask unsafe citation failed: %v", err)
	}
	if outUnsafe.Text != "Alpha and Beta[1]." {
		t.Fatalf("expected no dangling marker for unsafe URL, got %q", outUnsafe.Text)
	}
	if len(outUnsafe.Citations) != 1 || outUnsafe.Citations[0].Index != 1 || outUnsafe.Citations[0].URL != "https://go.dev/doc" {
		t.Fatalf("unexpected citations after unsafe filter: %+v", outUnsafe.Citations)
	}
	if len(outUnsafe.Warnings) == 0 {
		t.Fatal("expected warning for dropped unsafe URL")
	}
}
