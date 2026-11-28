package completions

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"testing"

	"veri/internal/core"
	"veri/internal/httpx"
)

type captureSink struct {
	stages []core.AskStage
}

func (s *captureSink) Progress(stage core.AskStage, _ string) {
	s.stages = append(s.stages, stage)
}

func TestReducerStandardReasoningAndHooks(t *testing.T) {
	sink := &captureSink{}
	var sawHook bool
	r := NewReducer("demo", sink, Hooks{
		OnChunk: func(raw jsontext.Value, _ *Chunk) {
			if len(raw) > 0 {
				sawHook = true
			}
		},
		OnUsage: func(rawUsage jsontext.Value, u *core.Usage) {
			var extra struct {
				Tools struct {
					Search int `json:"search"`
				} `json:"server_tool_use"`
			}
			if json.Unmarshal(rawUsage, &extra) == nil && extra.Tools.Search > 0 {
				u.ToolCalls = map[string]int{"search": extra.Tools.Search}
			}
		},
	})

	events := []string{
		`{"id":"c1","model":"m1","choices":[{"index":0,"delta":{"reasoning_content":"step 1"}}]}`,
		`{"id":"c1","model":"m1","citations":["https://go.dev","https://pkg.go.dev"],"choices":[{"index":0,"delta":{"content":"Hello ","annotations":[{"type":"url_citation","url_citation":{"url":"https://go.dev","title":"Go","start_index":0,"end_index":5}}]}}]}`,
		`{"id":"c1","model":"m1","citations":["https://go.dev"],"choices":[{"index":0,"delta":{"content":"world.","annotations":[{"type":"url_citation","url_citation":{"url":"https://go.dev","title":"Go","start_index":0,"end_index":5}},{"type":"url_citation","url_citation":{"url":"https://pkg.go.dev","title":"Pkg","start_index":6,"end_index":12}}]},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"prompt_cache_hit_tokens":30,"completion_tokens_details":{"reasoning_tokens":5},"server_tool_use":{"search":2}}}`,
		`[DONE]`,
	}
	for i, raw := range events {
		err := r.HandleEvent(httpx.SSEEvent{Data: []byte(raw)})
		if i == len(events)-1 {
			if !errors.Is(err, httpx.ErrStopStream) {
				t.Fatalf("expected ErrStopStream on [DONE], got %v", err)
			}
		} else if err != nil {
			t.Fatalf("event %d error: %v", i, err)
		}
	}

	if !sawHook || !r.SawDone || r.Model != "m1" || r.FinishReason != "stop" || r.ContentBuf.String() != "Hello world." {
		t.Fatalf("unexpected reducer state: model=%q finish=%q content=%q", r.Model, r.FinishReason, r.ContentBuf.String())
	}
	// 流式增量注解按 (url,start,end) 去重累加，顶层 citations 去重保序。
	if len(r.Annotations) != 2 || r.Annotations[0].URLCitation.URL != "https://go.dev" || r.Annotations[1].URLCitation.URL != "https://pkg.go.dev" {
		t.Fatalf("unexpected accumulated annotations: %+v", r.Annotations)
	}
	if len(r.TopCitations) != 2 || r.TopCitations[0] != "https://go.dev" || r.TopCitations[1] != "https://pkg.go.dev" {
		t.Fatalf("unexpected top citations: %v", r.TopCitations)
	}
	u := r.CoreUsage()
	if u == nil || u.InputTokens != 100 || u.OutputTokens != 20 || u.CachedTokens != 30 || u.ReasoningTokens != 5 || u.ToolCalls["search"] != 2 {
		t.Fatalf("unexpected usage: %+v", u)
	}
	if len(sink.stages) != 2 || sink.stages[0] != core.AskStageThinking || sink.stages[1] != core.AskStageAnswering {
		t.Fatalf("unexpected progress stages: %+v", sink.stages)
	}
}

func TestReducerMidstreamErrorAndMalformedJSON(t *testing.T) {
	r := NewReducer("demo", nil, Hooks{})
	err := r.HandleEvent(httpx.SSEEvent{Data: []byte(`{"error":{"code":"rate_limit_exceeded","message":"too fast"},"usage":{"prompt_tokens":12,"completion_tokens":3}}`)})
	if err == nil {
		t.Fatal("expected stream error")
	}
	if se := core.AsError(err); se.Code != core.CodeRateLimited {
		t.Fatalf("expected rate_limited via StopStreamWithError, got %+v", se)
	}
	if u := r.CoreUsage(); u == nil || u.InputTokens != 12 {
		t.Fatalf("expected partial usage preserved on midstream error, got %+v", u)
	}

	bad := NewReducer("demo", nil, Hooks{})
	if err := bad.HandleEvent(httpx.SSEEvent{Data: []byte(`{bad json`)}); core.AsError(err).Code != core.CodeUpstreamBadResponse {
		t.Fatalf("expected bad response on invalid JSON object, got %v", err)
	}

	// 兼容中转非 JSON 对象控制行（keep-alive / ping）宽容跳过，不影响正常回答累积。
	tol := NewReducer("demo", nil, Hooks{})
	if err := tol.HandleEvent(httpx.SSEEvent{Data: []byte(`keep-alive`)}); err != nil {
		t.Fatalf("non-JSON control frame should be ignored, got %v", err)
	}
	if err := tol.HandleEvent(httpx.SSEEvent{Data: []byte(`{"id":"c2","model":"m2","choices":[{"index":0,"delta":{"content":"OK"},"finish_reason":"stop"}]}`)}); err != nil {
		t.Fatalf("valid chunk after control frame failed: %v", err)
	}
	if tol.ContentBuf.String() != "OK" {
		t.Fatalf("unexpected content: %q", tol.ContentBuf.String())
	}
}
