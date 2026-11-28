package responses

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"testing"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/llmwire"
)

func TestReducerMultiSegmentMergeAndAnnotationShift(t *testing.T) {
	var rawTicks int64
	r := NewReducer("xai", nil, Hooks{
		OnUsage: func(rawUsage jsontext.Value, u *core.Usage) {
			var extra struct {
				Ticks int64 `json:"cost_in_usd_ticks"`
			}
			if json.Unmarshal(rawUsage, &extra) == nil {
				rawTicks = extra.Ticks
			}
			u.ToolCalls = map[string]int{"web_search": 1}
		},
	})

	events := []httpx.SSEEvent{
		{Event: "response.created", Data: []byte(`{"type":"response.created","response":{"id":"resp-multi","model":"grok-4.3"}}`)},
		{Event: "response.reasoning_summary_text.delta", Data: []byte(`{"type":"response.reasoning_summary_text.delta","delta":"thinking"}`)},
		{Event: "response.reasoning_summary_text.done", Data: []byte(`{"type":"response.reasoning_summary_text.done","text":"Plan step 1\nstep 2"}`)},
		{Event: "response.web_search_call.in_progress", Data: []byte(`{"type":"response.web_search_call.in_progress"}`)},
		{Event: "response.output_item.done", Data: []byte(`{"type":"response.output_item.done","item":{"type":"web_search_call","action":{"query":"go 1.27","sources":[{"url":"https://go.dev/doc"},{"url":"https://pkg.go.dev"}]}}}`)},
		{Event: "response.output_item.done", Data: []byte(`{"type":"response.output_item.done","item":{"type":"web_search_call","action":{"url":"https://go.dev/doc/devel/release"}}}`)},
		{Event: "response.output_text.delta", Data: []byte(`{"type":"response.output_text.delta","delta":"第一段"}`)},
		{Event: "response.completed", Data: []byte(`{"type":"response.completed","response":{"id":"resp-multi","model":"grok-4.3","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"第一段 [[1]](https://go.dev/doc)","annotations":[{"type":"url_citation","url":"https://go.dev/doc","start_index":4,"end_index":29}]},{"type":"output_text","text":"第二段 [[2]](https://pkg.go.dev)","annotations":[{"type":"url_citation","url":"https://pkg.go.dev","start_index":4,"end_index":29}]}]}],"usage":{"input_tokens":50,"output_tokens":30,"input_tokens_details":{"cached_tokens":10},"output_tokens_details":{"reasoning_tokens":7},"cost_in_usd_ticks":123456}}}`)},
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

	text, anns := r.ResolvedTextAndAnnotations()
	if len(anns) != 2 {
		t.Fatalf("expected 2 shifted annotations, got %+v (text=%q)", anns, text)
	}
	spans := []llmwire.CitationSpan{
		{Start: anns[0].StartIndex, End: anns[0].EndIndex, Index: 1},
		{Start: anns[1].StartIndex, End: anns[1].EndIndex, Index: 2},
	}
	rewritten := llmwire.PlaceCitationMarkers(text, spans)
	if rewritten != "第一段 [1]\n\n第二段 [2]" {
		t.Fatalf("unexpected rewritten multi-segment text: %q", rewritten)
	}
	u := r.CoreUsage()
	if u == nil || u.InputTokens != 50 || u.OutputTokens != 30 || u.CachedTokens != 10 || u.ReasoningTokens != 7 || rawTicks != 123456 {
		t.Fatalf("unexpected usage=%+v rawTicks=%d", u, rawTicks)
	}
}

func TestReducerFailedIncompleteAndRefusal(t *testing.T) {
	// response.failed 返回 StopStreamWithError 且保留 usage
	rFail := NewReducer("xai", nil, Hooks{})
	err := rFail.HandleEvent(httpx.SSEEvent{
		Event: "response.failed",
		Data:  []byte(`{"type":"response.failed","response":{"id":"r-fail","usage":{"input_tokens":11,"output_tokens":2},"error":{"code":"rate_limit_exceeded","message":"rate limit hit"}}}`),
	})
	if se := core.AsError(err); se.Code != core.CodeRateLimited {
		t.Fatalf("expected rate_limited on response.failed, got %+v", se)
	}
	if u := rFail.CoreUsage(); u == nil || u.InputTokens != 11 {
		t.Fatalf("expected partial usage preserved, got %+v", u)
	}

	// refusal.delta + response.incomplete(content_filter)
	rRef := NewReducer("xai", nil, Hooks{})
	_ = rRef.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.refusal.delta","delta":"Cannot "}`)})
	_ = rRef.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.refusal.delta","delta":"comply."}`)})
	err = rRef.HandleEvent(httpx.SSEEvent{
		Event: "response.incomplete",
		Data:  []byte(`{"type":"response.incomplete","response":{"id":"r-inc","incomplete_details":{"reason":"content_filter"}}}`),
	})
	if !errors.Is(err, httpx.ErrStopStream) || !rRef.Incomplete || rRef.IncompleteReason != "content_filter" || rRef.Refusal != "Cannot comply." {
		t.Fatalf("unexpected refusal/incomplete state: inc=%v reason=%q refusal=%q err=%v", rRef.Incomplete, rRef.IncompleteReason, rRef.Refusal, err)
	}

	// 终态事件畸形 JSON 必须暴露错误；非终态畸形 JSON 忽略。
	rBad := NewReducer("xai", nil, Hooks{})
	if err := rBad.HandleEvent(httpx.SSEEvent{Event: "response.output_text.delta", Data: []byte(`{bad`)}); err != nil {
		t.Fatalf("expected non-terminal malformed event ignored, got %v", err)
	}
	if err := rBad.HandleEvent(httpx.SSEEvent{Event: "response.completed", Data: []byte(`{bad`)}); core.AsError(err).Code != core.CodeUpstreamBadResponse {
		t.Fatalf("expected bad response on malformed terminal event, got %v", err)
	}

	// 顶层 error 事件与流式 content_part.done 保底路径
	rErr := NewReducer("xai", nil, Hooks{})
	err = rErr.HandleEvent(httpx.SSEEvent{Event: "error", Data: []byte(`{"type":"error","error":{"type":"insufficient_quota","message":"no credits"}}`)})
	if core.AsError(err).Code != core.CodeInsufficientBalance {
		t.Fatalf("expected insufficient_balance on error event, got %v", err)
	}

	rPart := NewReducer("xai", nil, Hooks{})
	_ = rPart.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.output_text.done","text":"Hello [[1]](https://go.dev)"}`)})
	_ = rPart.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.content_part.done","part":{"type":"output_text","text":"Hello [[1]](https://go.dev)","annotations":[{"type":"url_citation","url":"https://go.dev","start_index":6,"end_index":27}]}}`)})
	gotText, gotAnns := rPart.ResolvedTextAndAnnotations()
	if gotText != "Hello [[1]](https://go.dev)" || len(gotAnns) != 1 {
		t.Fatalf("unexpected stream segment fallback: text=%q anns=%+v", gotText, gotAnns)
	}
}

type sinkSpy struct {
	events []string
}

func (s *sinkSpy) Progress(stage core.AskStage, detail string) {
	s.events = append(s.events, string(stage)+":"+detail)
}

func TestReducerHooksSinkEdgeBranches(t *testing.T) {
	sink := &sinkSpy{}
	var seenEvents []string
	var seenItems []string
	r := NewReducer("xai", sink, Hooks{
		OnEvent: func(evType string, _ *SSEEnvelope) {
			seenEvents = append(seenEvents, evType)
		},
		OnOutputItem: func(item *OutputItem, _ bool) {
			seenItems = append(seenItems, item.Type)
		},
		ClassifyStreamError: func(code, msg string) *core.Error {
			if code == "custom_err" {
				return core.NewError(core.CodeRateLimited, msg)
			}
			return nil
		},
	})

	// 空载荷和 [DONE] 静默跳过
	if err := r.HandleEvent(httpx.SSEEvent{Data: []byte("  ")}); err != nil {
		t.Fatalf("empty data should return nil, got %v", err)
	}
	if err := r.HandleEvent(httpx.SSEEvent{Data: []byte("[DONE]")}); err != nil {
		t.Fatalf("[DONE] should return nil, got %v", err)
	}
	// 缺 type 字段时回退使用 SSE event 名称
	if err := r.HandleEvent(httpx.SSEEvent{Event: "response.web_search_call.searching", Data: []byte(`{}`)}); err != nil {
		t.Fatalf("event fallback failed: %v", err)
	}
	_ = r.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.output_item.done","item":{"type":"web_search_call","action":{"query":"q1","sources":[{"url":""},{"url":"https://a.dev"},{"url":"https://a.dev"}]}}}`)})
	_ = r.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.output_item.done","item":{"type":"web_search_call","action":{"url":"https://a.dev/page"}}}`)})
	_ = r.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.output_text.delta","delta":"stream-only"}`)})
	_ = r.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.content_part.done","part":{"type":"output_text","text":""}}`)})
	_ = r.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.content_part.done","part":{"type":"refusal","refusal":"policy refused"}}`)})
	_ = r.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.refusal.done","text":"final refusal"}`)})

	if r.Refusal != "final refusal" || len(r.ConsultedWebURLs) != 1 || r.ConsultedWebURLs[0] != "https://a.dev" {
		t.Fatalf("unexpected refusal/consulted: refusal=%q urls=%v", r.Refusal, r.ConsultedWebURLs)
	}
	// 无 final/stream segments 时回退 TextBuf
	if txt, anns := r.ResolvedTextAndAnnotations(); txt != "stream-only" || len(anns) != 0 {
		t.Fatalf("expected TextBuf fallback, got text=%q anns=%+v", txt, anns)
	}
	// Usage 为 nil 返回 nil
	if r.CoreUsage() != nil {
		t.Fatalf("expected nil CoreUsage before usage arrives, got %+v", r.CoreUsage())
	}
	// 全零 Usage 也返回 nil
	r.Usage = &Usage{}
	if r.CoreUsage() != nil {
		t.Fatalf("expected nil CoreUsage for zero usage, got %+v", r.CoreUsage())
	}
	if len(sink.events) < 3 || len(seenEvents) < 5 || len(seenItems) != 2 {
		t.Fatalf("unexpected callbacks: sink=%v events=%v items=%v", sink.events, seenEvents, seenItems)
	}

	// response.failed 带顶层 env.Error + 自定义 ClassifyStreamError 钩子
	err := r.HandleEvent(httpx.SSEEvent{
		Event: "response.failed",
		Data:  []byte(`{"type":"response.failed","error":{"type":"custom_err","message":"throttled"}}`),
	})
	if se := core.AsError(err); se.Code != core.CodeRateLimited || se.Provider != "xai" {
		t.Fatalf("expected custom hook rate_limited, got %+v", se)
	}

	// 多段越界注解过滤 + response.error.type 回退
	r2 := NewReducer("xai", nil, Hooks{})
	_ = r2.HandleEvent(httpx.SSEEvent{
		Event: "response.completed",
		Data:  []byte(`{"type":"response.completed","response":{"id":"r2","output":[{"type":"message","content":[{"type":"output_text","text":"seg1","annotations":[{"type":"url_citation","url":"https://a.dev","start_index":0,"end_index":99}]},{"type":"output_text","text":"seg2"}]}]}}`),
	})
	txt2, anns2 := r2.ResolvedTextAndAnnotations()
	if txt2 != "seg1\n\nseg2" || len(anns2) != 0 {
		t.Fatalf("expected out-of-bounds annotation skipped, got text=%q anns=%+v", txt2, anns2)
	}
	r3 := NewReducer("xai", nil, Hooks{})
	err3 := r3.HandleEvent(httpx.SSEEvent{
		Event: "response.failed",
		Data:  []byte(`{"type":"response.failed","response":{"error":{"type":"server_error","message":"boom"}}}`),
	})
	if core.AsError(err3).Code != core.CodeUpstreamUnavailable {
		t.Fatalf("expected upstream_unavailable on response.error.type, got %v", err3)
	}

	// 仅收多个 response.output_text.done（无 content_part.done 与终包 output[]）时保留全部段落不丢弃。
	rMultiDone := NewReducer("xai", nil, Hooks{})
	_ = rMultiDone.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.output_text.done","text":"First paragraph."}`)})
	_ = rMultiDone.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.output_text.done","text":"First paragraph."}`)}) // 重复段去重
	_ = rMultiDone.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.output_text.done","text":"Second paragraph."}`)})
	_ = rMultiDone.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.completed","response":{"id":"r-md"}}`)})
	txtMulti, _ := rMultiDone.ResolvedTextAndAnnotations()
	if txtMulti != "First paragraph.\n\nSecond paragraph." {
		t.Fatalf("multi output_text.done lost segment: got %q", txtMulti)
	}

	// 多段 message 同时到达 content_part.done 与 output_item.done 且终包省略 output[] 时，不重复拼接段落。
	rNoDup := NewReducer("xai", nil, Hooks{})
	_ = rNoDup.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.content_part.done","part":{"type":"output_text","text":"Part A [[1]](https://a.dev)","annotations":[{"type":"url_citation","url":"https://a.dev","start_index":7,"end_index":27}]}}`)})
	_ = rNoDup.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.content_part.done","part":{"type":"output_text","text":"Part B [[2]](https://b.dev)","annotations":[{"type":"url_citation","url":"https://b.dev","start_index":7,"end_index":27}]}}`)})
	_ = rNoDup.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.output_item.done","item":{"type":"message","content":[{"type":"output_text","text":"Part A [[1]](https://a.dev)","annotations":[{"type":"url_citation","url":"https://a.dev","start_index":7,"end_index":27}]},{"type":"output_text","text":"Part B [[2]](https://b.dev)","annotations":[{"type":"url_citation","url":"https://b.dev","start_index":7,"end_index":27}]}]}}`)})
	_ = rNoDup.HandleEvent(httpx.SSEEvent{Data: []byte(`{"type":"response.completed","response":{"id":"r-nodup"}}`)})
	txtNoDup, annsNoDup := rNoDup.ResolvedTextAndAnnotations()
	if txtNoDup != "Part A [[1]](https://a.dev)\n\nPart B [[2]](https://b.dev)" || len(annsNoDup) != 2 {
		t.Fatalf("multi-part item+part duplicated segments: text=%q anns=%+v", txtNoDup, annsNoDup)
	}
}
