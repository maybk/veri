package anthropic

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/spec"
)

func loadFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return string(b)
}

func TestAskStandardAndCustomRelayContracts(t *testing.T) {
	standardClaudeSSE := loadFixture(t, "ask_standard.sse")
	cli, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("standard_quick_with_path_domain_and_x_api_key", func(t *testing.T) {
		var gotReq messagesReq
		var gotAPIKey, gotVersion, gotCustom string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/messages" {
				http.NotFound(w, r)
				return
			}
			gotAPIKey = r.Header.Get("x-api-key")
			gotVersion = r.Header.Get("anthropic-version")
			gotCustom = r.Header.Get("X-Gateway")
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &gotReq)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("request-id", "req-anth-1")
			_, _ = io.WriteString(w, standardClaudeSSE)
		}))
		defer srv.Close()

		p, _, err := New(Options{
			Keys:    []string{"sk-ant-test"},
			BaseURL: srv.URL,
			Headers: map[string]string{"X-Gateway": "gw-1"},
		}, cli)
		if err != nil {
			t.Fatal(err)
		}
		p.nowFn = func() time.Time { return time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC) }

		out, err := p.Ask(context.Background(), &core.AskRequest{
			Question: "Go 1.27 highlights?",
			Depth:    core.AskDepthQuick,
			Filters:  core.Filters{Sites: []string{"go.dev/doc"}},
			Options:  map[string]string{spec.OptAnthropicMaxUses: "5"},
		}, nil)
		if err != nil {
			t.Fatalf("Ask failed: %v", err)
		}
		if gotAPIKey != "sk-ant-test" || gotVersion != defaultAPIVersion || gotCustom != "gw-1" {
			t.Fatalf("unexpected headers: key=%q ver=%q custom=%q", gotAPIKey, gotVersion, gotCustom)
		}
		if gotReq.Thinking == nil || gotReq.Thinking.Type != "disabled" || gotReq.Thinking.BudgetTokens != 0 ||
			gotReq.OutputConfig != nil || gotReq.MaxTokens != defaultQuickMaxTokens {
			t.Fatalf("default quick must keep thinking disabled without output_config: %+v", gotReq)
		}
		if len(gotReq.Tools) != 1 || gotReq.Tools[0].Type != DefaultWebSearchTool || gotReq.Tools[0].Name != "web_search" || gotReq.Tools[0].MaxUses != 5 || len(gotReq.Tools[0].AllowedDomains) != 1 || gotReq.Tools[0].AllowedDomains[0] != "go.dev/doc" {
			t.Fatalf("unexpected tool payload: %+v", gotReq.Tools)
		}
		if strings.Contains(out.Text, "\u200b") || out.Text != "Go 1.27 ships json/v2[1]" {
			t.Fatalf("expected cleaned text with citation, got %q", out.Text)
		}
		if out.RequestID != "req-anth-1" || len(out.Citations) != 2 || out.Usage == nil || out.Usage.ToolCalls["web_search"] != 1 {
			t.Fatalf("unexpected outcome: %+v", out)
		}
	})

	t.Run("default_deep_uses_adaptive_thinking", func(t *testing.T) {
		var got map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &got)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, standardClaudeSSE)
		}))
		defer srv.Close()

		p, _, err := New(Options{Keys: []string{"fixture-key"}, BaseURL: srv.URL}, cli)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Ask(t.Context(), &core.AskRequest{Question: "Fixture question", Depth: core.AskDepthDeep}, nil); err != nil {
			t.Fatal(err)
		}
		thinking, _ := got["thinking"].(map[string]any)
		output, _ := got["output_config"].(map[string]any)
		if got["model"] != DefaultDeepModel || thinking["type"] != "adaptive" || thinking["budget_tokens"] != nil || output["effort"] != "high" {
			t.Fatalf("invalid default deep request for Sonnet 5.5: model=%v thinking=%v output_config=%v", got["model"], thinking, output)
		}
	})

	t.Run("custom_relay_deep_omits_extension_fields_and_uses_bearer", func(t *testing.T) {
		var gotAuth string
		var rawBody string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			b, _ := io.ReadAll(r.Body)
			rawBody = string(b)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, standardClaudeSSE)
		}))
		defer srv.Close()

		p, _, err := New(Options{
			Keys:               []string{"sk-relay-key"},
			BaseURL:            srv.URL,
			AuthHeader:         spec.AnthropicAuthHeaderAuthorization,
			WebSearchTool:      "deepseek_web_search",
			DeepModel:          "deepseek-flash",
			DeepThinkingBudget: 2048,
		}, cli)
		if err != nil {
			t.Fatal(err)
		}

		out, err := p.Ask(context.Background(), &core.AskRequest{
			Question: "Deep question",
			Depth:    core.AskDepthDeep,
			Filters:  core.Filters{Sites: []string{"go.dev"}}, // 自定义工具不得发送 allowed_domains
		}, nil)
		if err != nil {
			t.Fatalf("Ask custom relay failed: %v", err)
		}
		if gotAuth != "Bearer sk-relay-key" {
			t.Fatalf("expected Bearer auth header, got %q", gotAuth)
		}
		if !strings.Contains(rawBody, `"type":"deepseek_web_search"`) || !strings.Contains(rawBody, `"name":"deepseek_web_search"`) {
			t.Fatalf("expected custom tool type/name in body: %s", rawBody)
		}
		if strings.Contains(rawBody, "allowed_domains") || strings.Contains(rawBody, "max_uses") {
			t.Fatalf("custom web_search_tool must not send allowed_domains or max_uses: %s", rawBody)
		}
		if !strings.Contains(rawBody, `"budget_tokens":2048`) || out.Text == "" {
			t.Fatalf("expected deep thinking enabled, body=%s", rawBody)
		}
	})
}

func TestAskEdgeCasesOptionsErrorsAndStopReasons(t *testing.T) {
	cli, _ := httpx.NewAPIClient(httpx.Options{})

	// 非法 anthropic.max_uses 必须标 NoFallback
	p0, _, _ := New(Options{Keys: []string{"k"}, BaseURL: "https://api.anthropic.com/v1"}, cli)
	_, err := p0.Ask(context.Background(), &core.AskRequest{
		Question: "q",
		Options:  map[string]string{spec.OptAnthropicMaxUses: "999"},
	}, nil)
	if se := core.AsError(err); se.Code != core.CodeInvalidArgument || !se.NoFallback || core.ShouldFallback(err) {
		t.Fatalf("expected non-fallback invalid_argument on bad max_uses, got %+v", se)
	}

	// 同时传白名单与黑名单报错
	_, err = p0.Ask(context.Background(), &core.AskRequest{
		Question: "q",
		Filters:  core.Filters{Sites: []string{"a.com"}, ExcludeSites: []string{"b.com"}},
	}, nil)
	if core.AsError(err).Code != core.CodeInvalidArgument {
		t.Fatalf("expected mutex domains error, got %v", err)
	}

	cases := []struct {
		name      string
		status    int
		ct        string
		body      string
		wantErr   core.Code
		wantTrunc bool
		wantWarn  string
	}{
		{
			name:   "refusal",
			status: 200,
			ct:     "text/event-stream",
			body: "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\",\"model\":\"c1\",\"usage\":{\"input_tokens\":10}}}\n\n" +
				"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"refusal\"},\"usage\":{\"output_tokens\":5}}\n\n" +
				"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
			wantErr: core.CodeBlockedByPolicy,
		},
		{
			name:      "pause_turn_partial_warning",
			status:    200,
			ct:        "text/event-stream",
			body:      loadFixture(t, "ask_pause_turn.sse"),
			wantTrunc: true,
			wantWarn:  "pause_turn",
		},
		{
			name:   "max_tokens_truncated",
			status: 200,
			ct:     "text/event-stream",
			body: "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m3\",\"model\":\"c1\",\"usage\":{\"input_tokens\":10}}}\n\n" +
				"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"Cut off\"}}\n\n" +
				"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"max_tokens\"},\"usage\":{\"output_tokens\":8}}\n\n" +
				"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
			wantTrunc: true,
			wantWarn:  "max_tokens",
		},
		{
			name:    "premature_eof",
			status:  200,
			ct:      "text/event-stream",
			body:    "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m4\",\"model\":\"c1\"}}\n\n",
			wantErr: core.CodeUpstreamUnavailable,
		},
		{
			name:    "stream_overloaded_error",
			status:  200,
			ct:      "text/event-stream",
			body:    "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m5\",\"model\":\"c1\",\"usage\":{\"input_tokens\":15}}}\n\nevent: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"Overloaded\"}}\n\n",
			wantErr: core.CodeUpstreamUnavailable,
		},
		{
			name:    "http_404_model_hint",
			status:  404,
			ct:      "application/json",
			body:    loadFixture(t, "error_not_found.json"),
			wantErr: core.CodeInvalidArgument,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.ct)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()

			p, _, _ := New(Options{Keys: []string{"k"}, BaseURL: srv.URL}, cli)
			out, err := p.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil)
			if tc.wantErr != "" {
				if err == nil || core.AsError(err).Code != tc.wantErr {
					t.Fatalf("got err=%v, want %s", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if out.Truncated != tc.wantTrunc {
				t.Fatalf("truncated=%v, want %v", out.Truncated, tc.wantTrunc)
			}
			if tc.wantWarn != "" && !strings.Contains(strings.Join(out.Warnings, "; "), tc.wantWarn) {
				t.Fatalf("expected warning %q in %v", tc.wantWarn, out.Warnings)
			}
		})
	}
}

func TestSupportsAdaptiveThinking(t *testing.T) {
	cases := []struct {
		model string
		want  bool
	}{
		{model: "claude-sonnet-4-6", want: true},
		{model: "claude-sonnet-4-6-20260217", want: true},
		{model: "claude-opus-4-7", want: true},
		{model: "claude-opus-4-7-20260416", want: true},
		{model: "claude-haiku-5-5", want: true},
		{model: "claude-sonnet-5", want: true},
		{model: "claude-sonnet-4.6", want: true},
		{model: "claude-opus-4.7-20260416", want: true},
		{model: "anthropic/claude-sonnet-4.6", want: true},
		{model: "us.anthropic.claude-sonnet-4-6-v1:0", want: true},
		{model: "claude-sonnet-4-6@20260217", want: true},
		{model: "claude-4-6-sonnet", want: true},
		{model: "claude-4.7-opus", want: true},
		{model: "claude-sonnet-4-20250514", want: false},
		{model: "claude-opus-4-20250514", want: false},
		{model: "claude-4-sonnet-20250514", want: false},
		{model: "claude-sonnet-4@20250514", want: false},
		{model: "claude-sonnet-4-5-20250929", want: false},
		{model: "claude-opus-4-1-20250805", want: false},
		{model: "claude-3-7-sonnet-20250219", want: false},
		{model: "deepseek-flash", want: false},
		{model: "claude-custom-9-9", want: false},
	}
	for _, tc := range cases {
		if got := supportsAdaptiveThinking(tc.model); got != tc.want {
			t.Errorf("supportsAdaptiveThinking(%q) = %v, want %v", tc.model, got, tc.want)
		}
	}
}
