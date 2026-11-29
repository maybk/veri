package xai

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/llmwire/responses"
)

type askStreamState struct {
	reducer         *responses.Reducer
	notifiedToolIDs map[string]struct{}
	lastToolQuery   string
}

func newAskStreamState(sink core.AskSink) *askStreamState {
	st := &askStreamState{
		notifiedToolIDs: make(map[string]struct{}),
	}
	st.reducer = responses.NewReducer(ProviderName, sink, responses.Hooks{
		OnEvent:             st.onEventExt,
		OnOutputItem:        st.onOutputItemExt,
		OnUsage:             onXAIUsageExt,
		ClassifyStreamError: classifyStreamError,
	})
	return st
}

func (s *askStreamState) handleEvent(ev httpx.SSEEvent) error {
	return s.reducer.HandleEvent(ev)
}

func (s *askStreamState) onEventExt(evType string, env *responses.SSEEnvelope) {
	if evType == "response.custom_tool_call_input.done" && env != nil {
		if q := extractCustomToolQuery(env.Input); q != "" {
			if id := strings.TrimSpace(env.ItemID); id != "" {
				s.notifiedToolIDs[id] = struct{}{}
			}
			s.lastToolQuery = q
			s.reducer.Notify(core.AskStageSearching, q)
		}
	}
}

func (s *askStreamState) onOutputItemExt(item *responses.OutputItem, emitProgress bool) {
	if !emitProgress || item == nil || item.Type != "custom_tool_call" {
		return
	}
	if id := strings.TrimSpace(item.ID); id != "" {
		if _, seen := s.notifiedToolIDs[id]; seen {
			return
		}
		s.notifiedToolIDs[id] = struct{}{}
	}
	if q := extractCustomToolQuery(item.Input); q != "" {
		if q == s.lastToolQuery {
			s.lastToolQuery = ""
			return
		}
		s.lastToolQuery = ""
		s.reducer.Notify(core.AskStageSearching, q)
	} else if item.Name != "" {
		s.reducer.Notify(core.AskStageSearching, item.Name)
	}
}

// extractCost 从终包原始 usage JSON 纯解析精确美元 ticks 账单，不依赖 CoreUsage() 调用顺序。
func (s *askStreamState) extractCost() *core.Cost {
	if len(s.reducer.RawUsage) == 0 {
		return nil
	}
	var extra xaiUsageExtra
	if err := json.Unmarshal(s.reducer.RawUsage, &extra); err != nil {
		return nil
	}
	if extra.CostInUSDTicks == nil || *extra.CostInUSDTicks < 0 {
		return nil
	}
	return &core.Cost{
		Currency:  core.CurrencyUSD,
		Micros:    core.TicksToMicrosCeil(*extra.CostInUSDTicks),
		Estimated: false,
	}
}

func onXAIUsageExt(rawUsage jsontext.Value, u *core.Usage) {
	if u == nil || len(rawUsage) == 0 {
		return
	}
	var extra xaiUsageExtra
	if err := json.Unmarshal(rawUsage, &extra); err != nil || extra.ServerSideToolUsageDetails == nil {
		return
	}
	d := extra.ServerSideToolUsageDetails
	calls := make(map[string]int, 4)
	if d.WebSearchCalls > 0 {
		calls[toolTypeWebSearch] = d.WebSearchCalls
	}
	if d.XSearchCalls > 0 {
		calls[toolTypeXSearch] = d.XSearchCalls
	}
	if d.XPostsFetched > 0 {
		calls["x_posts_fetched"] = d.XPostsFetched
	}
	if d.XUsersFetched > 0 {
		calls["x_users_fetched"] = d.XUsersFetched
	}
	if len(calls) > 0 {
		u.ToolCalls = calls
	}
}

func extractCustomToolQuery(rawInput string) string {
	trimmed := strings.TrimSpace(rawInput)
	if trimmed == "" {
		return ""
	}
	var parsed customToolInput
	if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
		return strings.TrimSpace(parsed.Query)
	}
	return ""
}
