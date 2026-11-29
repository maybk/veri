package openai

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/spec"
)

type spySink struct {
	stages []core.AskStage
}

func (s *spySink) Progress(stage core.AskStage, _ string) {
	s.stages = append(s.stages, stage)
}

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return raw
}

func TestAskResponsesStandardDomainFiltersAndCustomHeaders(t *testing.T) {
	fixture := loadFixture(t, "ask_responses_standard.sse")

	var gotPath, gotAuth, gotCustom string
	var gotBody responsesReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotCustom = r.Header.Get("X-Gateway-Token")
		if err := json.UnmarshalRead(r.Body, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-ID", "req-openai-resp")
		_, _ = w.Write(fixture)
	}))
	defer srv.Close()

	client, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p, ok, err := New(Options{
		Keys:       []string{"sk-openai-test"},
		BaseURL:    srv.URL,
		DeepEffort: spec.OpenAIEffortHigh,
		Headers:    map[string]string{"X-Gateway-Token": "gw-123"},
	}, client)
	if err != nil || !ok {
		t.Fatalf("New: %v", err)
	}
	p.nowFn = func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }

	sink := &spySink{}
	out, err := p.Ask(context.Background(), &core.AskRequest{
		Question: "What changed in Go 1.27?",
		Depth:    core.AskDepthDeep,
		Filters: core.Filters{
			Sites:        []string{"https://go.dev:443/doc", "pkg.go.dev:8080/net"},
			ExcludeSites: []string{"example.com"},
		},
		Options: map[string]string{
			spec.OptOpenAIEffort:        "medium",
			spec.OptOpenAISearchContext: "high",
		},
	}, sink)
	if err != nil {
		t.Fatalf("Ask failed: %v", err)
	}
	if gotPath != "/responses" || gotAuth != "Bearer sk-openai-test" || gotCustom != "gw-123" {
		t.Fatalf("unexpected HTTP request: path=%q auth=%q custom=%q", gotPath, gotAuth, gotCustom)
	}
	if gotBody.Model != DefaultDeepModel || !gotBody.Stream || gotBody.Store || gotBody.Reasoning == nil || gotBody.Reasoning.Effort != "medium" {
		t.Fatalf("unexpected responses request body: %+v", gotBody)
	}
	if len(gotBody.Tools) != 1 || gotBody.Tools[0].Type != "web_search" || gotBody.Tools[0].SearchContextSize != "high" {
		t.Fatalf("unexpected tools payload: %+v", gotBody.Tools)
	}
	if gotBody.Tools[0].Filters == nil ||
		!slices.Equal(gotBody.Tools[0].Filters.AllowedDomains, []string{"go.dev", "pkg.go.dev"}) ||
		!slices.Equal(gotBody.Tools[0].Filters.BlockedDomains, []string{"example.com"}) {
		t.Fatalf("unexpected domain filters: %+v", gotBody.Tools[0].Filters)
	}
	if !slices.Equal(gotBody.Include, []string{"web_search_call.action.sources"}) {
		t.Fatalf("expected web_search_call.action.sources in include, got %v", gotBody.Include)
	}

	if out.Text != "Go 1.27 improves JSON v2 performance [1]." || out.Truncated || out.Model != "gpt-6-luna" || out.RequestID != "resp_openai_std" {
		t.Fatalf("unexpected outcome: %+v", out)
	}
	if len(out.Citations) != 2 || !out.Citations[0].Cited || out.Citations[0].URL != "https://go.dev/doc/go1.27" || out.Citations[1].Cited || out.Citations[1].URL != "https://go.dev/blog/go1.27" {
		t.Fatalf("unexpected citations: %+v", out.Citations)
	}
	if out.Usage == nil || out.Usage.InputTokens != 420 || out.Usage.OutputTokens != 64 || out.Usage.CachedTokens != 128 || out.Usage.ReasoningTokens != 16 {
		t.Fatalf("unexpected usage: %+v", out.Usage)
	}
	if !slices.Contains(sink.stages, core.AskStageSearching) || !slices.Contains(sink.stages, core.AskStageAnswering) {
		t.Fatalf("expected searching and answering progress stages, got %v", sink.stages)
	}
}

func TestAskResponsesIncompleteAndAuthError(t *testing.T) {
	incFixture := loadFixture(t, "ask_responses_incomplete.sse")
	errFixture := loadFixture(t, "error_auth.json")

	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "incomplete":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write(incFixture)
		case "non_sse_200":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"error":{"type":"rate_limit_error","message":"too many requests"}}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write(errFixture)
		}
	}))
	defer srv.Close()

	client, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := New(Options{Keys: []string{"sk-openai-test"}, BaseURL: srv.URL}, client)
	if err != nil {
		t.Fatal(err)
	}

	mode = "incomplete"
	out, err := p.Ask(context.Background(), &core.AskRequest{Question: "deep test", Depth: core.AskDepthDeep}, nil)
	if err != nil || !out.Truncated || !strings.Contains(out.Text, "Partial deep analysis [1]") || len(out.Warnings) == 0 {
		t.Fatalf("unexpected incomplete result: out=%+v err=%v", out, err)
	}

	mode = "non_sse_200"
	_, err = p.Ask(context.Background(), &core.AskRequest{Question: "rate limit"}, nil)
	if se := core.AsError(err); se.Code != core.CodeRateLimited {
		t.Fatalf("expected rate_limited on 200 JSON error, got %+v", se)
	}

	// 上一步 429 已按计费安全规则冷却旧 KeyPool，使用独立实例验证 401 分类与修复提示。
	pAuth, _, err := New(Options{Keys: []string{"sk-openai-bad"}, BaseURL: srv.URL}, client)
	if err != nil {
		t.Fatal(err)
	}
	mode = "auth"
	_, err = pAuth.Ask(context.Background(), &core.AskRequest{Question: "auth fail"}, nil)
	if se := core.AsError(err); se.Code != core.CodeAuthFailed || !strings.Contains(se.Hint, "OPENAI_API_KEY") {
		t.Fatalf("expected auth_failed with hint, got %+v", se)
	}
}

func TestAskChatCompletionsStandardAzureAuthAndToolNone(t *testing.T) {
	fixture := loadFixture(t, "ask_chat_completions.sse")

	var gotPath, gotAPIKey, gotAuth string
	var gotBody chatCompletionsReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAPIKey = r.Header.Get("api-key")
		gotAuth = r.Header.Get("Authorization")
		gotBody = chatCompletionsReq{}
		if err := json.UnmarshalRead(r.Body, &gotBody); err != nil {
			t.Errorf("decode chat body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-ID", "req-chat-1")
		_, _ = w.Write(fixture)
	}))
	defer srv.Close()

	client, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 标准 Chat Completions + Azure api-key 鉴权 + web_search_options
	p, _, err := New(Options{
		Keys:       []string{"az-secret-key"},
		BaseURL:    srv.URL,
		WireAPI:    spec.OpenAIWireAPIChatCompletions,
		AuthHeader: spec.OpenAIAuthHeaderAPIKey,
	}, client)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Ask(context.Background(), &core.AskRequest{Question: "Go 1.27"}, nil)
	if err != nil {
		t.Fatalf("chat_completions Ask failed: %v", err)
	}
	if gotPath != "/chat/completions" || gotAPIKey != "az-secret-key" || gotAuth != "" {
		t.Fatalf("unexpected Azure auth request: path=%q api-key=%q auth=%q", gotPath, gotAPIKey, gotAuth)
	}
	if gotBody.Model != DefaultChatModel || gotBody.WebSearchOptions == nil || gotBody.WebSearchOptions.SearchContextSize != "low" || gotBody.StreamOptions == nil || !gotBody.StreamOptions.IncludeUsage {
		t.Fatalf("unexpected chat_completions body: %+v", gotBody)
	}
	if out.Text != "Go 1.27 ships standard encoding/json/v2 [1]." || len(out.Citations) != 1 || out.Citations[0].URL != "https://go.dev/doc/go1.27" {
		t.Fatalf("unexpected chat_completions outcome: %+v", out)
	}
	if out.Usage == nil || out.Usage.InputTokens != 310 || out.Usage.OutputTokens != 48 || out.Usage.CachedTokens != 64 {
		t.Fatalf("unexpected chat_completions usage: %+v", out.Usage)
	}

	// 2. web_search_tool = "none"：省略 web_search_options（适配 OpenRouter :online / Perplexity sonar）
	//    且当响应头不含 X-Request-ID 时自动回退捕获 chunk.ID。
	srvNoReqID := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody = chatCompletionsReq{}
		if err := json.UnmarshalRead(r.Body, &gotBody); err != nil {
			t.Errorf("decode chat body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(fixture)
	}))
	defer srvNoReqID.Close()

	pNone, _, err := New(Options{
		Keys:          []string{"or-key"},
		BaseURL:       srvNoReqID.URL,
		WireAPI:       spec.OpenAIWireAPIChatCompletions,
		AuthHeader:    spec.OpenAIAuthHeaderXAPIKey,
		WebSearchTool: spec.OpenAIWebSearchToolNone,
		QuickModel:    "perplexity/sonar",
	}, client)
	if err != nil {
		t.Fatal(err)
	}
	outNone, err := pNone.Ask(context.Background(), &core.AskRequest{Question: "Go 1.27"}, nil)
	if err != nil {
		t.Fatalf("tool=none Ask failed: %v", err)
	}
	if gotBody.WebSearchOptions != nil || gotBody.Model != "perplexity/sonar" || outNone.RequestID != "chatcmpl_openai_1" {
		t.Fatalf("unexpected tool=none result: body=%+v reqID=%q", gotBody, outNone.RequestID)
	}

	// 3. Responses web_search_preview + deep_effort="none"：不发 filters、不发 include、不发 reasoning
	respFixture := loadFixture(t, "ask_responses_standard.sse")
	var previewBody responsesReq
	srvPreview := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		previewBody = responsesReq{}
		if err := json.UnmarshalRead(r.Body, &previewBody); err != nil {
			t.Errorf("decode preview body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(respFixture)
	}))
	defer srvPreview.Close()
	pPrev, _, err := New(Options{
		Keys:          []string{"sk-prev"},
		BaseURL:       srvPreview.URL,
		WebSearchTool: spec.OpenAIWebSearchToolPreview,
		DeepEffort:    spec.OpenAIEffortNone,
	}, client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pPrev.Ask(context.Background(), &core.AskRequest{
		Question: "Go 1.27",
		Depth:    core.AskDepthDeep,
		Filters:  core.Filters{Sites: []string{"go.dev"}},
	}, nil); err != nil {
		t.Fatalf("preview Ask failed: %v", err)
	}
	if len(previewBody.Include) != 0 || previewBody.Reasoning != nil || len(previewBody.Tools) != 1 || previewBody.Tools[0].Filters != nil {
		t.Fatalf("web_search_preview + effort=none must omit filters/include/reasoning, got %+v", previewBody)
	}

	// 4. 非法扩展选项返回 NoFallback InvalidArgument
	if _, err := p.Ask(context.Background(), &core.AskRequest{
		Question: "q",
		Options:  map[string]string{spec.OptOpenAIEffort: "max"},
	}, nil); core.AsError(err).Code != core.CodeInvalidArgument || !core.AsError(err).NoFallback {
		t.Fatalf("expected NoFallback invalid_argument for invalid openai.effort, got %v", err)
	}
}

func TestChatCompletionsSendsConfiguredServerTool(t *testing.T) {
	fixture := loadFixture(t, "ask_chat_completions.sse")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools []struct {
				Type string `json:"type"`
			} `json:"tools"`
			WebSearchOptions *webSearchOptions `json:"web_search_options"`
		}
		if err := json.UnmarshalRead(r.Body, &body); err != nil {
			t.Errorf("decode chat body: %v", err)
		}
		if len(body.Tools) != 1 || body.Tools[0].Type != "deepseek_web_search" || body.WebSearchOptions != nil {
			t.Errorf("unexpected configured server tool: %+v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(fixture)
	}))
	defer srv.Close()

	client, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	provider, _, err := New(Options{
		Keys: []string{"synthetic-key"}, BaseURL: srv.URL,
		WireAPI: spec.OpenAIWireAPIChatCompletions, WebSearchTool: "deepseek_web_search",
	}, client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Ask(t.Context(), &core.AskRequest{Question: "Go release"}, nil); err != nil {
		t.Fatal(err)
	}
}
