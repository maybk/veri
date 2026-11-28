package completions

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/llmwire"
)

// Hooks 允许具体厂商在标准 Chat Completions 归约流程中挂载私有扩展字段与自定义进度/错误逻辑。
type Hooks struct {
	// OnChunk 在每帧标准解析完成后调用，透传原始 JSON 载荷供厂商提取私有字段（如 server_tool_event）。
	OnChunk func(raw jsontext.Value, chunk *Chunk)
	// OnUsage 在标准 Usage 构造完成后调用，供厂商补充服务端工具调用次数等扩展字段。
	OnUsage func(rawUsage jsontext.Value, u *core.Usage)
	// ShouldNotifyThinking 可覆盖默认的“仅首次推送 thinking”节流逻辑（如多步推理按步刷新）。
	ShouldNotifyThinking func() bool
	// ClassifyStreamError 可覆盖默认的流内错误分类。
	ClassifyStreamError func(se *StreamError) *core.Error
}

type annotationKey struct {
	url   string
	start int
	end   int
}

// Reducer 维护一次 Chat Completions 流式 SSE 响应的累计状态。
type Reducer struct {
	ProviderName string
	Sink         core.AskSink
	Hooks        Hooks

	ID           string
	Model        string
	FinishReason string
	SawDone      bool
	ContentBuf   strings.Builder
	Annotations  []Annotation
	TopCitations []string
	Usage        *Usage
	RawUsage     jsontext.Value
	StreamErr    *core.Error

	seenAnnotations  map[annotationKey]struct{}
	seenTopCitations map[string]struct{}
	emittedThinking  bool
	emittedAnswering bool
}

// NewReducer 构造面向指定厂商的 Chat Completions 流式归约器。
func NewReducer(providerName string, sink core.AskSink, hooks Hooks) *Reducer {
	return &Reducer{
		ProviderName: providerName,
		Sink:         sink,
		Hooks:        hooks,
	}
}

// HandleEvent 实现 httpx.DoStream 事件回调，解析标准 Chat Completions 帧并驱动进度与流内错误停流。
func (r *Reducer) HandleEvent(ev httpx.SSEEvent) error {
	payload := bytes.TrimSpace(ev.Data)
	if len(payload) == 0 {
		return nil
	}
	if bytes.Equal(payload, []byte("[DONE]")) {
		r.SawDone = true
		return httpx.ErrStopStream
	}
	// 宽容忽略兼容中转偶发的非 JSON 对象控制行（如 keep-alive / ping）；损坏的 JSON 对象仍严格报错。
	if payload[0] != '{' {
		return nil
	}

	var chunk Chunk
	if err := json.Unmarshal(payload, &chunk); err != nil {
		return core.WrapError(core.CodeUpstreamBadResponse, "failed to decode chat completions SSE chunk", err).
			WithProvider(r.ProviderName)
	}
	if chunk.ID != "" {
		r.ID = chunk.ID
	}
	if chunk.Model != "" {
		r.Model = chunk.Model
	}
	if len(chunk.Citations) > 0 {
		r.appendTopCitations(chunk.Citations)
	}
	if rawUsage := bytes.TrimSpace(chunk.RawUsage); len(rawUsage) > 0 && !bytes.Equal(rawUsage, []byte("null")) {
		var u Usage
		if json.Unmarshal(rawUsage, &u) == nil {
			chunk.Usage = &u
			r.Usage = &u
			r.RawUsage = bytes.Clone(rawUsage)
			chunk.RawUsage = r.RawUsage
		}
	}
	if chunk.Error != nil {
		var se *core.Error
		if r.Hooks.ClassifyStreamError != nil {
			se = r.Hooks.ClassifyStreamError(chunk.Error)
		}
		if se == nil {
			code := chunk.Error.Code
			if code == "" {
				code = chunk.Error.Type
			}
			se = llmwire.ClassifyStandardStreamError(r.ProviderName, code, chunk.Error.Message)
		}
		r.StreamErr = se.WithProvider(r.ProviderName)
		return httpx.StopStreamWithError(r.StreamErr)
	}

	if r.Hooks.OnChunk != nil {
		r.Hooks.OnChunk(jsontext.Value(payload), &chunk)
	}
	if len(chunk.Choices) == 0 {
		return nil
	}

	ch := chunk.Choices[0]
	if ch.Delta.ReasoningContent != "" {
		shouldEmit := !r.emittedThinking
		if r.Hooks.ShouldNotifyThinking != nil {
			shouldEmit = r.Hooks.ShouldNotifyThinking()
		}
		if shouldEmit {
			r.emittedThinking = true
			r.Notify(core.AskStageThinking, "")
		}
	}
	if ch.Delta.Content != "" {
		if !r.emittedAnswering {
			r.emittedAnswering = true
			r.Notify(core.AskStageAnswering, "")
		}
		r.ContentBuf.WriteString(ch.Delta.Content)
	}
	if ch.FinishReason != "" {
		r.FinishReason = ch.FinishReason
	}
	if len(ch.Delta.Annotations) > 0 {
		r.appendAnnotations(ch.Delta.Annotations)
	}
	return nil
}

// appendAnnotations 兼容末包一次性下发与流式逐条推送两种上游形态，按 (url, start, end) 去重保序累加。
func (r *Reducer) appendAnnotations(anns []Annotation) {
	if r.seenAnnotations == nil {
		r.seenAnnotations = make(map[annotationKey]struct{}, len(anns))
	}
	for _, ann := range anns {
		if ann.URLCitation == nil {
			r.Annotations = append(r.Annotations, ann)
			continue
		}
		k := annotationKey{
			url:   strings.TrimSpace(ann.URLCitation.URL),
			start: ann.URLCitation.StartIndex,
			end:   ann.URLCitation.EndIndex,
		}
		if _, dup := r.seenAnnotations[k]; dup {
			continue
		}
		r.seenAnnotations[k] = struct{}{}
		r.Annotations = append(r.Annotations, ann)
	}
}

func (r *Reducer) appendTopCitations(urls []string) {
	if r.seenTopCitations == nil {
		r.seenTopCitations = make(map[string]struct{}, len(urls))
	}
	for _, raw := range urls {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if _, dup := r.seenTopCitations[trimmed]; dup {
			continue
		}
		r.seenTopCitations[trimmed] = struct{}{}
		r.TopCitations = append(r.TopCitations, trimmed)
	}
}

// Notify 向注册的 AskSink 推送一条阶段进度事件。
func (r *Reducer) Notify(stage core.AskStage, detail string) {
	if r.Sink != nil {
		r.Sink.Progress(stage, detail)
	}
}

// CoreUsage 将累计的协议用量映射为统一 core.Usage；无有效数据时返回 nil。
func (r *Reducer) CoreUsage() *core.Usage {
	if r.Usage == nil {
		return nil
	}
	u := &core.Usage{
		InputTokens:  r.Usage.PromptTokens,
		OutputTokens: r.Usage.CompletionTokens,
	}
	if r.Usage.PromptTokensDetails != nil && r.Usage.PromptTokensDetails.CachedTokens > 0 {
		u.CachedTokens = r.Usage.PromptTokensDetails.CachedTokens
	} else if r.Usage.PromptCacheHitTokens > 0 {
		u.CachedTokens = r.Usage.PromptCacheHitTokens
	}
	if r.Usage.CompletionTokensDetails != nil && r.Usage.CompletionTokensDetails.ReasoningTokens > 0 {
		u.ReasoningTokens = r.Usage.CompletionTokensDetails.ReasoningTokens
	}
	if r.Hooks.OnUsage != nil && len(r.RawUsage) > 0 {
		r.Hooks.OnUsage(r.RawUsage, u)
	}
	if !u.HasData() {
		return nil
	}
	return u
}
