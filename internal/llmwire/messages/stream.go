package messages

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"

	"veri/internal/core"
	"veri/internal/httpx"
)

// Hooks 允许具体适配器挂载自定义事件观察与流内错误分类。
type Hooks struct {
	OnEvent             func(evType string, env *EventEnvelope)
	ClassifyStreamError func(code, msg string) *core.Error
}

type activeBlock struct {
	blockType        string
	toolName         string
	textBuf          strings.Builder
	inputJSONBuf     strings.Builder
	citations        []CitationLoc
	progressReported bool
}

// Reducer 维护一次 Anthropic Messages API 流式 SSE 响应的完整状态机。
type Reducer struct {
	ProviderName string
	Sink         core.AskSink
	Hooks        Hooks

	MessageID     string
	Model         string
	StopReason    string
	Completed     bool
	Usage         Usage
	hasUsage      bool
	SearchResults []WebSearchResult
	Warnings      []string
	StreamErr     *core.Error

	blocks            map[int]*activeBlock
	blockOrder        []int
	emittedThinking   bool
	emittedAnswering  bool
	lastThinkingBlock int
}

// NewReducer 构造面向指定厂商标识的 Messages API 流式状态机。
func NewReducer(providerName string, sink core.AskSink, hooks Hooks) *Reducer {
	return &Reducer{
		ProviderName:      providerName,
		Sink:              sink,
		Hooks:             hooks,
		blocks:            make(map[int]*activeBlock),
		lastThinkingBlock: -1,
	}
}

// HandleEvent 实现 httpx.DoStream 事件回调，逐事件驱动 Messages API 内容块、进度、用量与错误状态机。
func (r *Reducer) HandleEvent(ev httpx.SSEEvent) error {
	payload := bytes.TrimSpace(ev.Data)
	if len(payload) == 0 {
		return nil
	}

	var env EventEnvelope
	if err := json.Unmarshal(payload, &env); err != nil {
		evName := strings.TrimSpace(ev.Event)
		if evName == "error" || evName == "message_delta" || evName == "message_stop" {
			return core.WrapError(core.CodeUpstreamBadResponse, "failed to decode Messages terminal SSE event", err).
				WithProvider(r.ProviderName)
		}
		return nil
	}
	env.Raw = jsontext.Value(payload)

	evType := strings.TrimSpace(env.Type)
	if evType == "" {
		evType = strings.TrimSpace(ev.Event)
	}

	switch evType {
	case "ping":
		// 服务端保活心跳：底层空闲计时器已重置，业务层静默忽略。

	case "message_start":
		if env.Message != nil {
			if env.Message.ID != "" {
				r.MessageID = env.Message.ID
			}
			if env.Message.Model != "" {
				r.Model = env.Message.Model
			}
			if env.Message.StopReason != "" {
				r.StopReason = env.Message.StopReason
			}
			if env.Message.Usage != nil {
				r.mergeUsage(env.Message.Usage)
			}
		}

	case "content_block_start":
		if env.ContentBlock != nil {
			r.handleBlockStart(env.Index, env.ContentBlock)
		}

	case "content_block_delta":
		if env.Delta != nil {
			r.handleBlockDelta(env.Index, env.Delta)
		}

	case "content_block_stop":
		r.handleBlockStop(env.Index)

	case "message_delta":
		if env.Delta != nil && env.Delta.StopReason != "" {
			r.StopReason = env.Delta.StopReason
		}
		if env.Usage != nil {
			r.mergeUsage(env.Usage)
		}

	case "message_stop":
		r.Completed = true
		if r.Hooks.OnEvent != nil {
			r.Hooks.OnEvent(evType, &env)
		}
		return httpx.ErrStopStream

	case "error":
		var errType, errMsg string
		if env.Error != nil {
			errType = env.Error.Type
			errMsg = env.Error.Message
		}
		r.StreamErr = r.classifyStreamErr(errType, errMsg)
		if r.Hooks.OnEvent != nil {
			r.Hooks.OnEvent(evType, &env)
		}
		return httpx.StopStreamWithError(r.StreamErr)
	}

	if r.Hooks.OnEvent != nil {
		r.Hooks.OnEvent(evType, &env)
	}
	return nil
}

func (r *Reducer) handleBlockStart(index int, cb *ContentBlock) {
	blk := &activeBlock{
		blockType: cb.Type,
		toolName:  cb.Name,
	}
	if cb.Text != "" {
		blk.textBuf.WriteString(cb.Text)
		if !r.emittedAnswering {
			r.emittedAnswering = true
			r.Notify(core.AskStageAnswering, "")
		}
	}
	if len(cb.Citations) > 0 {
		blk.citations = append(blk.citations, cb.Citations...)
	}

	switch cb.Type {
	case "thinking", "redacted_thinking":
		if !r.emittedThinking || r.lastThinkingBlock != index {
			r.emittedThinking = true
			r.lastThinkingBlock = index
			r.Notify(core.AskStageThinking, "")
		}
	case "server_tool_use":
		if stage, detail, ok := extractToolProgress(cb.Name, cb.Input); ok {
			blk.progressReported = true
			r.Notify(stage, detail)
		}
	case "web_search_tool_result":
		r.consumeWebSearchToolResult(cb.Content)
	}

	if _, exists := r.blocks[index]; !exists {
		r.blockOrder = append(r.blockOrder, index)
	}
	r.blocks[index] = blk
}

func (r *Reducer) handleBlockDelta(index int, delta *BlockOrMsgDelta) {
	blk, exists := r.blocks[index]
	if !exists {
		blk = &activeBlock{}
		r.blocks[index] = blk
		r.blockOrder = append(r.blockOrder, index)
	}

	switch delta.Type {
	case "text_delta":
		if delta.Text != "" {
			if blk.blockType == "" {
				blk.blockType = "text"
			}
			if !r.emittedAnswering {
				r.emittedAnswering = true
				r.Notify(core.AskStageAnswering, "")
			}
			blk.textBuf.WriteString(delta.Text)
		}
	case "thinking_delta":
		if delta.Thinking != "" && (!r.emittedThinking || r.lastThinkingBlock != index) {
			r.emittedThinking = true
			r.lastThinkingBlock = index
			r.Notify(core.AskStageThinking, "")
		}
	case "input_json_delta":
		if delta.PartialJSON != "" {
			blk.inputJSONBuf.WriteString(delta.PartialJSON)
		}
	case "citations_delta":
		// 宽松忽略字段尚不完整的中间引用分片，仅收集含有效 URL 的引用对象。
		if delta.Citation != nil && strings.TrimSpace(delta.Citation.URL) != "" {
			blk.citations = append(blk.citations, *delta.Citation)
		}
	}
}

func (r *Reducer) handleBlockStop(index int) {
	blk, exists := r.blocks[index]
	if !exists {
		return
	}
	if blk.blockType == "server_tool_use" && !blk.progressReported {
		raw := strings.TrimSpace(blk.inputJSONBuf.String())
		if stage, detail, ok := extractToolProgress(blk.toolName, jsontext.Value(raw)); ok {
			blk.progressReported = true
			r.Notify(stage, detail)
		} else {
			blk.progressReported = true
			r.Notify(core.AskStageSearching, blk.toolName)
		}
	}
}

func (r *Reducer) consumeWebSearchToolResult(raw jsontext.Value) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return
	}
	switch trimmed[0] {
	case '[':
		var items []WebSearchResult
		if err := json.Unmarshal(trimmed, &items); err == nil {
			for _, item := range items {
				if strings.TrimSpace(item.URL) != "" {
					r.SearchResults = append(r.SearchResults, item)
				}
			}
		}
	case '{':
		var toolErr WebSearchToolResultError
		if err := json.Unmarshal(trimmed, &toolErr); err == nil && (toolErr.Type == "web_search_tool_result_error" || toolErr.ErrorCode != "") {
			code := strings.TrimSpace(toolErr.ErrorCode)
			if code == "" {
				code = "unknown_error"
			}
			r.Warnings = append(r.Warnings, fmt.Sprintf("%s: server web_search tool error (%s)", r.ProviderName, code))
		}
	}
}

// mergeUsage 按 Anthropic 官方累计语义覆盖各非零字段，绝不对多次 message_delta 重复累加。
func (r *Reducer) mergeUsage(incoming *Usage) {
	if incoming == nil {
		return
	}
	r.hasUsage = true
	if incoming.InputTokens > 0 {
		r.Usage.InputTokens = incoming.InputTokens
	}
	if incoming.OutputTokens > 0 {
		r.Usage.OutputTokens = incoming.OutputTokens
	}
	if incoming.CacheCreationInputTokens > 0 {
		r.Usage.CacheCreationInputTokens = incoming.CacheCreationInputTokens
	}
	if incoming.CacheReadInputTokens > 0 {
		r.Usage.CacheReadInputTokens = incoming.CacheReadInputTokens
	}
	if incoming.ServerToolUse != nil {
		cp := *incoming.ServerToolUse
		r.Usage.ServerToolUse = &cp
	}
	if incoming.OutputTokensDetails != nil {
		cp := *incoming.OutputTokensDetails
		r.Usage.OutputTokensDetails = &cp
	}
}

// TextBlocks 按原始流式块序返回所有正文文本块及块级引用。
func (r *Reducer) TextBlocks() []TextBlock {
	out := make([]TextBlock, 0, len(r.blockOrder))
	for _, idx := range r.blockOrder {
		blk := r.blocks[idx]
		if blk == nil || blk.blockType != "text" {
			continue
		}
		text := blk.textBuf.String()
		if text == "" && len(blk.citations) == 0 {
			continue
		}
		out = append(out, TextBlock{
			Text:      text,
			Citations: blk.citations,
		})
	}
	return out
}

// CoreUsage 将累计的 Messages API 用量映射为统一 core.Usage；无有效数据时返回 nil。
func (r *Reducer) CoreUsage() *core.Usage {
	if !r.hasUsage {
		return nil
	}
	u := &core.Usage{
		InputTokens:  r.Usage.InputTokens,
		OutputTokens: r.Usage.OutputTokens,
		CachedTokens: r.Usage.CacheReadInputTokens,
	}
	if r.Usage.OutputTokensDetails != nil {
		if r.Usage.OutputTokensDetails.ThinkingTokens > 0 {
			u.ReasoningTokens = r.Usage.OutputTokensDetails.ThinkingTokens
		} else if r.Usage.OutputTokensDetails.ReasoningTokens > 0 {
			u.ReasoningTokens = r.Usage.OutputTokensDetails.ReasoningTokens
		}
	}
	if stu := r.Usage.ServerToolUse; stu != nil {
		calls := make(map[string]int, 4)
		if stu.WebSearchRequests > 0 {
			calls["web_search"] = stu.WebSearchRequests
		} else if stu.ToolSearch > 0 {
			calls["web_search"] = stu.ToolSearch
		}
		if stu.WebFetchRequests > 0 {
			calls["web_fetch"] = stu.WebFetchRequests
		} else if stu.ToolFetch > 0 {
			calls["web_fetch"] = stu.ToolFetch
		}
		if stu.ToolImageSearch > 0 {
			calls["image_search"] = stu.ToolImageSearch
		}
		if len(calls) > 0 {
			u.ToolCalls = calls
		}
	}
	if !u.HasData() {
		return nil
	}
	return u
}

// Notify 向注册的 AskSink 推送一条阶段进度事件。
func (r *Reducer) Notify(stage core.AskStage, detail string) {
	if r.Sink != nil {
		r.Sink.Progress(stage, detail)
	}
}

func (r *Reducer) classifyStreamErr(code, msg string) *core.Error {
	if r.Hooks.ClassifyStreamError != nil {
		if se := r.Hooks.ClassifyStreamError(code, msg); se != nil {
			return se.WithProvider(r.ProviderName)
		}
	}
	return ClassifyStreamError(r.ProviderName, code, msg)
}

type serverToolInputProbe struct {
	Action  string   `json:"action"`
	Query   string   `json:"query"`
	Queries []string `json:"queries"`
	URL     string   `json:"url"`
}

// extractToolProgress 同时兼容官方 Claude（{"query": "..."}）与 DeepSeek 兼容端点（{"action":"search","queries":[...]}）。
func extractToolProgress(toolName string, rawInput jsontext.Value) (core.AskStage, string, bool) {
	trimmed := bytes.TrimSpace(rawInput)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) {
		return "", "", false
	}
	var parsed serverToolInputProbe
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return "", "", false
	}
	if u := strings.TrimSpace(parsed.URL); u != "" {
		return core.AskStageReading, u, true
	}
	if q := strings.TrimSpace(parsed.Query); q != "" {
		return core.AskStageSearching, q, true
	}
	var nonEmpty []string
	for _, q := range parsed.Queries {
		if s := strings.TrimSpace(q); s != "" {
			nonEmpty = append(nonEmpty, s)
		}
	}
	if len(nonEmpty) > 0 {
		return core.AskStageSearching, strings.Join(nonEmpty, " / "), true
	}
	if name := strings.TrimSpace(toolName); name != "" {
		return core.AskStageSearching, name, true
	}
	return "", "", false
}
