package deepseek

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/llmwire/completions"
)

type askAccumulator struct {
	reducer            *completions.Reducer
	finalToolSteps     []askWireToolStep
	eventSources       []askWireSource
	eventPages         []askWirePage
	currentThinkStep   int
	lastThinkStepShown int
}

func newAskAccumulator(sink core.AskSink) *askAccumulator {
	acc := &askAccumulator{
		lastThinkStepShown: -1,
	}
	acc.reducer = completions.NewReducer(ProviderName, sink, completions.Hooks{
		OnChunk:              acc.onChunkExt,
		OnUsage:              acc.onUsageExt,
		ShouldNotifyThinking: acc.shouldNotifyThinking,
	})
	return acc
}

func (a *askAccumulator) onEvent(ev httpx.SSEEvent) error {
	return a.reducer.HandleEvent(ev)
}

func (a *askAccumulator) shouldNotifyThinking() bool {
	if a.lastThinkStepShown != a.currentThinkStep {
		a.lastThinkStepShown = a.currentThinkStep
		return true
	}
	return false
}

var deepseekServerToolTag = []byte("server_tool_")

func (a *askAccumulator) onChunkExt(raw jsontext.Value, _ *completions.Chunk) {
	// 快速短路：绝大多数普通正文/思考分片不含 server_tool_event / server_tool_calls，避免逐帧整包二次反序列化。
	if !bytes.Contains(raw, deepseekServerToolTag) {
		return
	}
	var ext askWireExtChunk
	if err := json.Unmarshal(raw, &ext); err != nil || len(ext.Choices) == 0 {
		return
	}
	ch := ext.Choices[0]
	if ch.ServerToolEvent != nil {
		a.handleToolEvent(ch.ServerToolEvent)
	}
	if len(ch.Delta.ServerToolCalls) > 0 {
		a.finalToolSteps = ch.Delta.ServerToolCalls
	}
}

func (a *askAccumulator) onUsageExt(rawUsage jsontext.Value, u *core.Usage) {
	var ext askWireUsageExt
	if err := json.Unmarshal(rawUsage, &ext); err != nil || ext.ServerToolUse == nil {
		return
	}
	stu := ext.ServerToolUse
	tools := make(map[string]int, 3)
	if stu.ToolSearch > 0 {
		tools["search"] = stu.ToolSearch
	}
	if stu.ToolFetch > 0 {
		tools["fetch"] = stu.ToolFetch
	}
	if stu.ToolImageSearch > 0 {
		tools["image_search"] = stu.ToolImageSearch
	}
	if len(tools) > 0 {
		u.ToolCalls = tools
	}
}

func (a *askAccumulator) handleToolEvent(ev *askWireToolEvent) {
	switch ev.Type {
	case "step_reasoning_done":
		a.currentThinkStep = ev.Step + 1
	case "call_started":
		if ev.Call == nil || ev.Call.Action == nil {
			return
		}
		act := ev.Call.Action
		switch act.Type {
		case "search":
			detail := strings.Join(act.Queries, " / ")
			a.reducer.Notify(core.AskStageSearching, detail)
		case "open_page", "find_in_page":
			a.reducer.Notify(core.AskStageReading, act.URL)
		}
	case "call_completed":
		if ev.Call == nil {
			return
		}
		if len(ev.Call.Sources) > 0 {
			a.eventSources = append(a.eventSources, ev.Call.Sources...)
		}
		if ev.Call.Page != nil && strings.TrimSpace(ev.Call.Page.URL) != "" {
			a.eventPages = append(a.eventPages, *ev.Call.Page)
		}
	}
}
