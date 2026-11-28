package responses

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"unicode/utf8"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/llmwire"
)

// Hooks 允许具体厂商挂载 Responses API 私有事件（如 custom_tool_call）与扩展用量/账单字段。
type Hooks struct {
	// OnEvent 在标准事件分发后调用，透传事件名与原始 JSON 载荷。
	OnEvent func(evType string, env *SSEEnvelope)
	// OnOutputItem 在消费每个 outputItem 时调用（emitProgress=true 表示流中完成事件，false 表示终包快照）。
	OnOutputItem func(item *OutputItem, emitProgress bool)
	// OnUsage 在提取完标准 Token 用量后调用，透传原始 response.usage JSON 供厂商解析工具明细或实收账单。
	OnUsage func(rawUsage jsontext.Value, u *core.Usage)
	// ClassifyStreamError 可覆盖默认的流内错误分类。
	ClassifyStreamError func(code, msg string) *core.Error
}

type segmentSource uint8

const (
	segmentFromPart segmentSource = iota
	segmentFromItem
	segmentFromFinal
)

// Reducer 维护一次 Responses API 流式 SSE 响应的完整状态，支持多段 output_text 有序合并与注解码点平移。
type Reducer struct {
	ProviderName string
	Sink         core.AskSink
	Hooks        Hooks

	ResponseID       string
	Model            string
	TextBuf          strings.Builder
	partSegments     []TextSegment
	itemSegments     []TextSegment
	finalSegments    []TextSegment
	ConsultedWebURLs []string
	seenConsulted    map[string]struct{}
	Usage            *Usage
	RawUsage         jsontext.Value
	Refusal          string
	IncompleteReason string
	Completed        bool
	Incomplete       bool
	StreamErr        *core.Error

	notifiedThinking  bool
	notifiedSearching bool
	notifiedAnswering bool
}

// NewReducer 构造面向指定厂商的 Responses API 流式状态机。
func NewReducer(providerName string, sink core.AskSink, hooks Hooks) *Reducer {
	return &Reducer{
		ProviderName:  providerName,
		Sink:          sink,
		Hooks:         hooks,
		seenConsulted: make(map[string]struct{}),
	}
}

// HandleEvent 实现 httpx.DoStream 事件回调，按 Responses API 事件类型更新状态机。
func (r *Reducer) HandleEvent(ev httpx.SSEEvent) error {
	payload := bytes.TrimSpace(ev.Data)
	if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
		return nil
	}

	var env SSEEnvelope
	if err := json.Unmarshal(payload, &env); err != nil {
		evName := strings.TrimSpace(ev.Event)
		if evName == "response.completed" || evName == "response.failed" || evName == "response.incomplete" || evName == "error" {
			return core.WrapError(core.CodeUpstreamBadResponse, "failed to decode Responses terminal SSE event", err).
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
	case "response.created", "response.in_progress":
		r.captureResponseMeta(env.Response)

	case "response.reasoning_summary_text.delta":
		if !r.notifiedThinking {
			r.notifiedThinking = true
			r.Notify(core.AskStageThinking, "")
		}

	case "response.reasoning_summary_text.done":
		r.notifiedThinking = true
		if txt := firstLine(env.Text); txt != "" {
			r.Notify(core.AskStageThinking, txt)
		}

	case "response.web_search_call.in_progress", "response.web_search_call.searching":
		if !r.notifiedSearching {
			r.notifiedSearching = true
			r.Notify(core.AskStageSearching, "")
		}

	case "response.output_item.done":
		if env.Item != nil {
			r.consumeOutputItem(env.Item, true, false)
		}

	case "response.output_text.delta":
		if env.Delta != "" {
			if !r.notifiedAnswering {
				r.notifiedAnswering = true
				r.Notify(core.AskStageAnswering, "")
			}
			r.TextBuf.WriteString(env.Delta)
		}

	case "response.output_text.done":
		// 兼容省略 content_part.done / output_item.done 与终包 output[] 的中转：按末段去重写入 partSegments。
		if env.Text != "" {
			if len(r.partSegments) == 0 || r.partSegments[len(r.partSegments)-1].Text != env.Text {
				r.partSegments = append(r.partSegments, TextSegment{Text: env.Text})
			}
		}

	case "response.content_part.done":
		if env.Part != nil {
			r.consumeContentPart(env.Part, segmentFromPart)
		}

	case "response.refusal.delta":
		if env.Delta != "" {
			r.Refusal += env.Delta
		}

	case "response.refusal.done":
		if strings.TrimSpace(env.Text) != "" {
			r.Refusal = strings.TrimSpace(env.Text)
		}

	case "response.completed":
		r.Completed = true
		r.consumeFinalResponse(env.Response)
		if r.Hooks.OnEvent != nil {
			r.Hooks.OnEvent(evType, &env)
		}
		return httpx.ErrStopStream

	case "response.incomplete":
		r.Incomplete = true
		r.consumeFinalResponse(env.Response)
		if env.Response != nil && env.Response.IncompleteDetails != nil {
			r.IncompleteReason = strings.ToLower(strings.TrimSpace(env.Response.IncompleteDetails.Reason))
		}
		if r.Hooks.OnEvent != nil {
			r.Hooks.OnEvent(evType, &env)
		}
		return httpx.ErrStopStream

	case "response.failed":
		r.consumeFinalResponse(env.Response)
		var code, msg string
		if env.Response != nil && env.Response.Error != nil {
			code = env.Response.Error.Code
			if code == "" {
				code = env.Response.Error.Type
			}
			msg = env.Response.Error.Message
		} else if env.Error != nil {
			code = env.Error.Code
			if code == "" {
				code = env.Error.Type
			}
			msg = env.Error.Message
		}
		r.StreamErr = r.classifyStreamErr(code, msg)
		if r.Hooks.OnEvent != nil {
			r.Hooks.OnEvent(evType, &env)
		}
		return httpx.StopStreamWithError(r.StreamErr)

	case "error":
		var code, msg string
		if env.Error != nil {
			code = env.Error.Code
			if code == "" {
				code = env.Error.Type
			}
			msg = env.Error.Message
		}
		r.StreamErr = r.classifyStreamErr(code, msg)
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

func (r *Reducer) classifyStreamErr(code, msg string) *core.Error {
	if r.Hooks.ClassifyStreamError != nil {
		if se := r.Hooks.ClassifyStreamError(code, msg); se != nil {
			return se.WithProvider(r.ProviderName)
		}
	}
	return llmwire.ClassifyStandardStreamError(r.ProviderName, code, msg)
}

func (r *Reducer) captureResponseMeta(resp *Response) {
	if resp == nil {
		return
	}
	if resp.ID != "" {
		r.ResponseID = resp.ID
	}
	if resp.Model != "" {
		r.Model = resp.Model
	}
}

func (r *Reducer) consumeFinalResponse(resp *Response) {
	if resp == nil {
		return
	}
	r.captureResponseMeta(resp)
	if rawUsage := bytes.TrimSpace(resp.RawUsage); len(rawUsage) > 0 && !bytes.Equal(rawUsage, []byte("null")) {
		var u Usage
		if json.Unmarshal(rawUsage, &u) == nil {
			resp.Usage = &u
			r.Usage = &u
			r.RawUsage = bytes.Clone(rawUsage)
			resp.RawUsage = r.RawUsage
		}
	}
	if len(resp.Output) > 0 {
		// 终包 response.output[] 为权威快照：重置 finalSegments 后有序重建全部内容分片，防止与流中事件重复拼接。
		r.finalSegments = nil
		for i := range resp.Output {
			r.consumeOutputItem(&resp.Output[i], false, true)
		}
	}
}

func (r *Reducer) consumeOutputItem(item *OutputItem, emitProgress, fromFinal bool) {
	switch item.Type {
	case "web_search_call":
		if item.Action != nil {
			if emitProgress {
				if q := strings.TrimSpace(item.Action.Query); q != "" {
					r.notifiedSearching = true
					r.Notify(core.AskStageSearching, q)
				} else if u := strings.TrimSpace(item.Action.URL); u != "" {
					r.Notify(core.AskStageReading, u)
				}
			}
			for _, src := range item.Action.Sources {
				r.AddConsultedURL(src.URL)
			}
		}
	case "message":
		target := segmentFromItem
		if fromFinal {
			target = segmentFromFinal
		}
		for i := range item.Content {
			r.consumeContentPart(&item.Content[i], target)
		}
	}
	if r.Hooks.OnOutputItem != nil {
		r.Hooks.OnOutputItem(item, emitProgress)
	}
}

func (r *Reducer) consumeContentPart(part *ContentPart, target segmentSource) {
	if part.Type == "refusal" && strings.TrimSpace(part.Refusal) != "" {
		r.Refusal = strings.TrimSpace(part.Refusal)
		return
	}
	if part.Text == "" && len(part.Annotations) == 0 {
		return
	}
	seg := TextSegment{
		Text:        part.Text,
		Annotations: slices.Clone(part.Annotations),
	}
	switch target {
	case segmentFromFinal:
		r.finalSegments = append(r.finalSegments, seg)
	case segmentFromItem:
		r.itemSegments = append(r.itemSegments, seg)
	default:
		// 流式阶段若已收到 output_text.done 写入的同文保底段，优先用带 annotations 的 content_part.done 替换之。
		if len(r.partSegments) > 0 {
			last := &r.partSegments[len(r.partSegments)-1]
			if last.Text == seg.Text {
				if len(seg.Annotations) > 0 {
					last.Annotations = seg.Annotations
				}
				return
			}
		}
		r.partSegments = append(r.partSegments, seg)
	}
}

// AddConsultedURL 记录去重后的仅查阅来源 URL。
func (r *Reducer) AddConsultedURL(raw string) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return
	}
	if _, dup := r.seenConsulted[u]; !dup {
		r.seenConsulted[u] = struct{}{}
		r.ConsultedWebURLs = append(r.ConsultedWebURLs, u)
	}
}

// Notify 向注册的 AskSink 推送一条阶段进度事件。
func (r *Reducer) Notify(stage core.AskStage, detail string) {
	if r.Sink != nil {
		r.Sink.Progress(stage, detail)
	}
}

// ResolvedTextAndAnnotations 合并所有 output_text 分段并同步平移各段注解的 Unicode 码点偏移。
func (r *Reducer) ResolvedTextAndAnnotations() (string, []URLAnnotation) {
	segs := r.finalSegments
	if len(segs) == 0 {
		segs = r.itemSegments
	}
	if len(segs) == 0 {
		segs = r.partSegments
	}
	if len(segs) == 0 {
		return r.TextBuf.String(), nil
	}
	if len(segs) == 1 {
		return segs[0].Text, slices.Clone(segs[0].Annotations)
	}

	var b strings.Builder
	var mergedAnns []URLAnnotation
	runeOffset := 0
	for i, seg := range segs {
		if i > 0 && b.Len() > 0 && seg.Text != "" {
			// 多段拼接时若段间未自带换行或空白，自动补双换行避免语义粘连，并同步计入偏移。
			prev := b.String()
			if !strings.HasSuffix(prev, "\n") && !strings.HasPrefix(seg.Text, "\n") {
				b.WriteString("\n\n")
				runeOffset += 2
			}
		}
		segRunes := utf8.RuneCountInString(seg.Text)
		b.WriteString(seg.Text)
		for _, a := range seg.Annotations {
			if a.StartIndex < 0 || a.EndIndex <= a.StartIndex || a.EndIndex > segRunes {
				continue
			}
			shifted := a
			shifted.StartIndex += runeOffset
			shifted.EndIndex += runeOffset
			mergedAnns = append(mergedAnns, shifted)
		}
		runeOffset += segRunes
	}
	return b.String(), mergedAnns
}

// CoreUsage 将累计的标准 Token 用量转换为统一 core.Usage，并交由 Hooks.OnUsage 补充厂商扩展字段。
func (r *Reducer) CoreUsage() *core.Usage {
	if r.Usage == nil {
		return nil
	}
	u := &core.Usage{
		InputTokens:  r.Usage.InputTokens,
		OutputTokens: r.Usage.OutputTokens,
	}
	if r.Usage.InputTokensDetails != nil {
		u.CachedTokens = r.Usage.InputTokensDetails.CachedTokens
	}
	if r.Usage.OutputTokensDetails != nil {
		u.ReasoningTokens = r.Usage.OutputTokensDetails.ReasoningTokens
	}
	if r.Hooks.OnUsage != nil && len(r.RawUsage) > 0 {
		r.Hooks.OnUsage(r.RawUsage, u)
	}
	if !u.HasData() {
		return nil
	}
	return u
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}
