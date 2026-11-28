package messages

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/llmwire"
)

type progressRec struct {
	stage  core.AskStage
	detail string
}

type sinkRecorder struct {
	events []progressRec
}

func (s *sinkRecorder) Progress(stage core.AskStage, detail string) {
	s.events = append(s.events, progressRec{stage: stage, detail: detail})
}

func feedSSEFixture(t *testing.T, name string, r *Reducer) error {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	sr := httpx.NewSSEReader(strings.NewReader(string(raw)), httpx.DefaultStreamMaxEventBytes)
	for {
		ev, nextErr := sr.Next()
		if errors.Is(nextErr, io.EOF) {
			return nil
		}
		if nextErr != nil {
			t.Fatalf("SSEReader(%s): %v", name, nextErr)
		}
		if cbErr := r.HandleEvent(ev); cbErr != nil {
			if errors.Is(cbErr, httpx.ErrStopStream) {
				return nil
			}
			return cbErr
		}
	}
}

func TestMessagesClaudeStandardStreamInputJSONDeltaAndCitations(t *testing.T) {
	sink := &sinkRecorder{}
	r := NewReducer("anthropic", sink, Hooks{})
	if err := feedSSEFixture(t, "claude_standard.sse", r); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Completed || r.MessageID != "msg_claude_1" || r.Model != "claude-haiku-5-5" || r.StopReason != "end_turn" {
		t.Fatalf("unexpected state: completed=%v id=%q model=%q stop=%q", r.Completed, r.MessageID, r.Model, r.StopReason)
	}
	// 验证 message_delta 累计覆盖语义而非重复叠加。
	u := r.CoreUsage()
	if u == nil || u.InputTokens != 1200 || u.OutputTokens != 85 || u.CachedTokens != 400 || u.ToolCalls["web_search"] != 1 {
		t.Fatalf("unexpected usage: %+v", u)
	}

	text, cits, warns := NormalizeCitations("anthropic", r.TextBlocks(), r.SearchResults)
	if len(warns) != 0 {
		t.Fatalf("unexpected warnings: %v", warns)
	}
	if text != "Go 1.27 stabilized encoding/json/v2[1]. It also improved performance[1][2]." {
		t.Fatalf("unexpected normalized text: %q", text)
	}
	if len(cits) != 3 {
		t.Fatalf("expected 2 cited + 1 consulted = 3 citations, got %d: %+v", len(cits), cits)
	}
	if !cits[0].Cited || cits[0].Index != 1 || cits[0].Published == nil || cits[0].Title != "Go 1.27 Release Notes" {
		t.Fatalf("unexpected citation[0]: %+v", cits[0])
	}
	if cits[2].Cited || cits[2].Index != 0 || cits[2].URL != "https://pkg.go.dev/encoding/json/v2" {
		t.Fatalf("unexpected consulted citation[2]: %+v", cits[2])
	}

	// 验证 input_json_delta 拼出 query 后推送了 searching 进度，且推送了 answering 进度。
	var sawSearch, sawAnswer bool
	for _, ev := range sink.events {
		if ev.stage == core.AskStageSearching && ev.detail == "Go 1.27 json v2" {
			sawSearch = true
		}
		if ev.stage == core.AskStageAnswering {
			sawAnswer = true
		}
	}
	if !sawSearch || !sawAnswer {
		t.Fatalf("missing expected progress events: %+v", sink.events)
	}
}

func TestMessagesDeepSeekCompatStreamThinkingQueriesAndCitations(t *testing.T) {
	sink := &sinkRecorder{}
	r := NewReducer("anthropic", sink, Hooks{})
	if err := feedSSEFixture(t, "deepseek_compat_deep.sse", r); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Completed || r.Model != "deepseek-flash" || r.StopReason != "end_turn" {
		t.Fatalf("unexpected state: %+v", r)
	}
	u := r.CoreUsage()
	if u == nil || u.InputTokens != 4997 || u.OutputTokens != 391 || u.CachedTokens != 3200 || u.ReasoningTokens != 110 || u.ToolCalls["web_search"] != 1 {
		t.Fatalf("unexpected usage: %+v", u)
	}
	text, cits, _ := NormalizeCitations("anthropic", r.TextBlocks(), r.SearchResults)
	if !strings.Contains(text, "**Go 1.27.4**, released on November 10, 2026[1][2]. This is a minor revision") {
		t.Fatalf("unexpected compat normalized text: %q", text)
	}
	if len(cits) != 3 || !cits[0].Cited || !cits[1].Cited || cits[2].Cited {
		t.Fatalf("unexpected compat citations: %+v", cits)
	}
	var sawThink, sawMultiQuery bool
	for _, ev := range sink.events {
		if ev.stage == core.AskStageThinking {
			sawThink = true
		}
		if ev.stage == core.AskStageSearching && strings.Contains(ev.detail, "Go 1.27 release / site:go.dev") {
			sawMultiQuery = true
		}
	}
	if !sawThink || !sawMultiQuery {
		t.Fatalf("expected thinking and multi-query search progress, got %+v", sink.events)
	}
}

func TestMessagesToolErrorRefusalPauseTurnAndMidstreamOverloaded(t *testing.T) {
	// 1. web_search_tool_result_error 不崩溃且记录 warning，stop_reason=pause_turn 保留已有文本。
	rToolErr := NewReducer("anthropic", nil, Hooks{})
	if err := feedSSEFixture(t, "tool_error_pause_turn.sse", rToolErr); err != nil {
		t.Fatalf("unexpected error on tool error fixture: %v", err)
	}
	if rToolErr.StopReason != "pause_turn" || len(rToolErr.Warnings) == 0 || !strings.Contains(rToolErr.Warnings[0], "max_uses_exceeded") {
		t.Fatalf("expected pause_turn + max_uses_exceeded warning, got stop=%q warns=%v", rToolErr.StopReason, rToolErr.Warnings)
	}

	// 2. refusal 终止态
	rRefusal := NewReducer("anthropic", nil, Hooks{})
	if err := feedSSEFixture(t, "refusal.sse", rRefusal); err != nil {
		t.Fatalf("unexpected error on refusal fixture: %v", err)
	}
	if !rRefusal.Completed || rRefusal.StopReason != "refusal" {
		t.Fatalf("expected refusal stop_reason, got completed=%v stop=%q", rRefusal.Completed, rRefusal.StopReason)
	}

	// 3. 流内 overloaded_error 通过 StopStreamWithError 暴露
	rOver := NewReducer("anthropic", nil, Hooks{})
	err := feedSSEFixture(t, "overloaded_stream.sse", rOver)
	if se := core.AsError(err); se.Code != core.CodeUpstreamUnavailable || !se.Retryable {
		t.Fatalf("expected retryable upstream_unavailable on overloaded_error, got %+v", se)
	}
	if u := rOver.CoreUsage(); u == nil || u.InputTokens != 30 {
		t.Fatalf("expected partial usage retained on stream error, got %+v", u)
	}

	// 4. 畸形终态事件报错，非终态忽略
	rBad := NewReducer("anthropic", nil, Hooks{})
	if err := rBad.HandleEvent(httpx.SSEEvent{Event: "content_block_delta", Data: []byte(`{bad`)}); err != nil {
		t.Fatalf("non-terminal bad JSON should be ignored, got %v", err)
	}
	if err := rBad.HandleEvent(httpx.SSEEvent{Event: "error", Data: []byte(`{bad`)}); core.AsError(err).Code != core.CodeUpstreamBadResponse {
		t.Fatalf("terminal bad JSON must error, got %v", err)
	}
}

func TestMessagesClassifyHTTPError(t *testing.T) {
	hints := llmwire.ErrorHints{AuthHint: "set key", ModelHint: "set model"}
	cases := []struct {
		name     string
		status   int
		body     string
		wantCode core.Code
		wantHint string
	}{
		{"overloaded_529", 529, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`, core.CodeUpstreamUnavailable, ""},
		{"rate_429", 429, `{"type":"error","error":{"type":"rate_limit_error","message":"Rate limit"}}`, core.CodeRateLimited, ""},
		{"auth_401", 401, `{"type":"error","error":{"type":"authentication_error","message":"Bad key"}}`, core.CodeAuthFailed, "set key"},
		{"perm_403", 403, `{"type":"error","error":{"type":"permission_error","message":""}}`, core.CodeAuthFailed, "set key"},
		{"overloaded_empty_msg", 529, `{"type":"error","error":{"type":"overloaded_error","message":""}}`, core.CodeUpstreamUnavailable, ""},
		{"rate_empty_msg", 429, `{"type":"error","error":{"type":"rate_limit_error","message":""}}`, core.CodeRateLimited, ""},
		{"not_found_empty_msg", 404, `{"type":"error","error":{"type":"not_found_error","message":""}}`, core.CodeInvalidArgument, "set model"},
		{"not_found_404", 404, `{"type":"error","error":{"type":"not_found_error","message":"model not found"}}`, core.CodeInvalidArgument, "set model"},
		{"bad_req_400", 400, `{"type":"error","error":{"type":"invalid_request_error","message":"bad tool"}}`, core.CodeInvalidArgument, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			se := ClassifyHTTPError("anthropic", tc.status, nil, []byte(tc.body), hints)
			if se.Code != tc.wantCode {
				t.Fatalf("got %s, want %s", se.Code, tc.wantCode)
			}
			if tc.wantHint != "" && se.Hint != tc.wantHint {
				t.Fatalf("got hint %q, want %q", se.Hint, tc.wantHint)
			}
		})
	}
}

func TestMessagesEdgeCasesReadingProgressMetaMergeAndUnsafeURLs(t *testing.T) {
	sink := &sinkRecorder{}
	var hookedEvents []string
	r := NewReducer("anthropic", sink, Hooks{
		OnEvent: func(evType string, _ *EventEnvelope) {
			hookedEvents = append(hookedEvents, evType)
		},
		ClassifyStreamError: func(code, msg string) *core.Error {
			if code == "custom_rate" {
				return core.NewError(core.CodeRateLimited, msg)
			}
			return nil
		},
	})

	// 空载荷、未有 usage 时 CoreUsage 返回 nil
	if err := r.HandleEvent(httpx.SSEEvent{Data: []byte("   ")}); err != nil {
		t.Fatalf("blank event err: %v", err)
	}
	if r.CoreUsage() != nil {
		t.Fatalf("expected nil usage initially, got %+v", r.CoreUsage())
	}

	events := []httpx.SSEEvent{
		{Event: "ping", Data: []byte(`{}`)},
		{Event: "message_start", Data: []byte(`{"type":"message_start","message":{"id":"m_edge","model":"c-edge","stop_reason":"","usage":{"input_tokens":10,"cache_creation_input_tokens":5}}}`)},
		// 1. server_tool_use 直接携带 url -> reading 进度
		{Event: "content_block_start", Data: []byte(`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","name":"web_fetch","input":{"url":"https://go.dev/doc"}}}`)},
		{Event: "content_block_stop", Data: []byte(`{"type":"content_block_stop","index":0}`)},
		// 2. server_tool_use 空 input {} 且无 delta -> stop 时回退 toolName
		{Event: "content_block_start", Data: []byte(`{"type":"content_block_start","index":1,"content_block":{"type":"server_tool_use","name":"custom_search","input":{}}}`)},
		{Event: "content_block_stop", Data: []byte(`{"type":"content_block_stop","index":1}`)},
		// 3. server_tool_use 含非 query/url JSON -> 回退 toolName
		{Event: "content_block_start", Data: []byte(`{"type":"content_block_start","index":2,"content_block":{"type":"server_tool_use","name":"custom_tool","input":{"action":"noop"}}}`)},
		{Event: "content_block_stop", Data: []byte(`{"type":"content_block_stop","index":2}`)},
		// 4. 重复 URL 的 web_search_tool_result 合并缺失元数据 + 无 error_code 的工具错误
		{Event: "content_block_start", Data: []byte(`{"type":"content_block_start","index":3,"content_block":{"type":"web_search_tool_result","content":[{"type":"web_search_result","url":"https://go.dev/doc?utm_source=x","title":""},{"type":"web_search_result","url":"https://go.dev/doc","title":"Go Docs","site_name":"go.dev","snippet":"Official docs","page_age":"2026-08-18"},{"type":"web_search_result","url":""}]}}`)},
		{Event: "content_block_start", Data: []byte(`{"type":"content_block_start","index":4,"content_block":{"type":"web_search_tool_result","content":{"type":"web_search_tool_result_error"}}}`)},
		// 5. content_block_start 直接带 text + citations（含不安全 URL）
		{Event: "content_block_start", Data: []byte(`{"type":"content_block_start","index":5,"content_block":{"type":"text","text":"Unsafe block.","citations":[{"type":"web_search_result_location","url":"javascript:alert(1)","title":"Bad"}]}}`)},
		// 6. 乱序 delta（index 6 未经 start 直接收到 text_delta 和 citations_delta）
		{Event: "content_block_delta", Data: []byte(`{"type":"content_block_delta","index":6,"delta":{"type":"text_delta","text":" Safe block"}}`)},
		{Event: "content_block_delta", Data: []byte(`{"type":"content_block_delta","index":6,"delta":{"type":"citations_delta","citation":{"type":"web_search_result_location","url":"https://go.dev/doc","title":""}}}`)},
		// 7. 不存在的 block index stop 静默忽略
		{Event: "content_block_stop", Data: []byte(`{"type":"content_block_stop","index":99}`)},
		// 8. message_delta 带 reasoning_tokens、web_fetch_requests、tool_image_search
		{Event: "message_delta", Data: []byte(`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":50,"output_tokens":20,"output_tokens_details":{"reasoning_tokens":7},"server_tool_use":{"tool_search":2,"web_fetch_requests":1,"tool_image_search":3}}}`)},
		{Event: "message_stop", Data: []byte(`{"type":"message_stop"}`)},
	}

	for i, ev := range events {
		err := r.HandleEvent(ev)
		if i == len(events)-1 {
			if !errors.Is(err, httpx.ErrStopStream) {
				t.Fatalf("expected ErrStopStream, got %v", err)
			}
		} else if err != nil {
			t.Fatalf("event %d error: %v", i, err)
		}
	}

	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "unknown_error") {
		t.Fatalf("expected unknown_error tool warning, got %v", r.Warnings)
	}
	u := r.CoreUsage()
	if u == nil || u.ReasoningTokens != 7 || u.ToolCalls["web_search"] != 2 || u.ToolCalls["web_fetch"] != 1 || u.ToolCalls["image_search"] != 3 {
		t.Fatalf("unexpected extended usage: %+v", u)
	}

	text, cits, warns := NormalizeCitations("anthropic", r.TextBlocks(), r.SearchResults)
	if text != "Unsafe block. Safe block[1]" {
		t.Fatalf("unsafe URL must not produce dangling marker, got %q", text)
	}
	if len(cits) != 1 || cits[0].Title != "Go Docs" || cits[0].Site != "go.dev" || cits[0].Snippet != "Official docs" || cits[0].Published == nil {
		t.Fatalf("expected merged search metadata on citation, got %+v", cits)
	}
	if len(warns) == 0 || !strings.Contains(warns[0], "unsafe") {
		t.Fatalf("expected unsafe URL warning, got %v", warns)
	}

	// 回归：块尾空格遇标点去空、遇 ASCII 开引号保空、遇闭引号去空、末块尾随空格不留多余空白。
	quoteBlocks := []TextBlock{
		{Text: "In 2026 ", Citations: []CitationLoc{{URL: "https://go.dev/a", Title: "A"}}},
		{Text: ". He announced ", Citations: []CitationLoc{{URL: "https://go.dev/b", Title: "B"}}},
		{Text: "\"Go 1.27\" ", Citations: []CitationLoc{{URL: "https://go.dev/a", Title: "A"}}},
		{Text: "\", done "},
	}
	qText, _, _ := NormalizeCitations("anthropic", quoteBlocks, nil)
	if qText != "In 2026[1]. He announced[2] \"Go 1.27\"[1]\", done " {
		t.Fatalf("unexpected quote/punctuation spacing: %q", qText)
	}
	endSpaceText, _, _ := NormalizeCitations("anthropic", []TextBlock{
		{Text: "Final claim ", Citations: []CitationLoc{{URL: "https://go.dev/a", Title: "A"}}},
	}, nil)
	if endSpaceText != "Final claim[1]" {
		t.Fatalf("unexpected trailing-space final block: %q", endSpaceText)
	}

	var sawRead, sawFallbackTool bool
	for _, ev := range sink.events {
		if ev.stage == core.AskStageReading && ev.detail == "https://go.dev/doc" {
			sawRead = true
		}
		if ev.stage == core.AskStageSearching && ev.detail == "custom_search" {
			sawFallbackTool = true
		}
	}
	if !sawRead || !sawFallbackTool || len(hookedEvents) < 10 {
		t.Fatalf("missing expected progress/hooks: sink=%+v hooks=%d", sink.events, len(hookedEvents))
	}

	// 自定义流错误分类钩子
	errHook := r.HandleEvent(httpx.SSEEvent{
		Event: "error",
		Data:  []byte(`{"type":"error","error":{"type":"custom_rate","message":"slow down"}}`),
	})
	if se := core.AsError(errHook); se.Code != core.CodeRateLimited || se.Provider != "anthropic" {
		t.Fatalf("expected custom stream error hook, got %+v", se)
	}

	// tool_fetch 回退映射 & 全零 Usage 返回 nil
	rZero := NewReducer("anthropic", nil, Hooks{})
	_ = rZero.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"message_delta","usage":{"input_tokens":0,"output_tokens":0}}`)})
	if rZero.CoreUsage() != nil {
		t.Fatalf("expected nil CoreUsage for zero usage, got %+v", rZero.CoreUsage())
	}
	_ = rZero.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"message_delta","usage":{"input_tokens":1,"server_tool_use":{"tool_fetch":4}}}`)})
	if uFetch := rZero.CoreUsage(); uFetch == nil || uFetch.ToolCalls["web_fetch"] != 4 {
		t.Fatalf("expected tool_fetch mapped to web_fetch=4, got %+v", uFetch)
	}
}

func TestNormalizeCitationsPreservesNewlineAfterMarkers(t *testing.T) {
	blocks := []TextBlock{
		{
			Text: "- First item  \n",
			Citations: []CitationLoc{
				{URL: "https://go.dev/doc/a", Title: "Doc A"},
			},
		},
		{
			Text: "- Second item\r\n\r\n",
			Citations: []CitationLoc{
				{URL: "https://go.dev/doc/b", Title: "Doc B"},
			},
		},
		{
			Text: "Inline word ",
			Citations: []CitationLoc{
				{URL: "https://go.dev/doc/a", Title: "Doc A"},
			},
		},
		{Text: "continues."},
	}
	got, cits, warns := NormalizeCitations("anthropic", blocks, nil)
	if len(warns) != 0 || len(cits) != 2 {
		t.Fatalf("unexpected cits=%+v warns=%v", cits, warns)
	}
	want := "- First item[1]\n- Second item[2]\r\n\r\nInline word[1] continues."
	if got != want {
		t.Fatalf("newline-safe marker placement:\ngot  %q\nwant %q", got, want)
	}
}
