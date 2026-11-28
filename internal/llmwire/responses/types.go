// Package responses 提供 OpenAI / xAI Responses API 流式 SSE 协议骨架与状态机。
// 统一处理多段 output_text 拼接与注解码点平移、refusal、incomplete、failed 与进度事件。
package responses

import "encoding/json/jsontext"

// SSEEnvelope 表示 Responses API 单条 SSE 事件的通用信封。
type SSEEnvelope struct {
	Type     string         `json:"type"`
	ItemID   string         `json:"item_id,omitempty"`
	Delta    string         `json:"delta,omitempty"`
	Text     string         `json:"text,omitempty"`
	Input    string         `json:"input,omitempty"`
	Item     *OutputItem    `json:"item,omitempty"`
	Part     *ContentPart   `json:"part,omitempty"`
	Response *Response      `json:"response,omitempty"`
	Error    *ErrorDetail   `json:"error,omitempty"`
	Raw      jsontext.Value `json:"-"`
}

// Response 表示 response.created / completed / incomplete / failed 携带的完整响应对象。
// RawUsage 直接捕获原始 JSON 字节切片，避免对整条终包执行二次反序列化。
type Response struct {
	ID                string             `json:"id"`
	Model             string             `json:"model"`
	Status            string             `json:"status"`
	Output            []OutputItem       `json:"output"`
	RawUsage          jsontext.Value     `json:"usage,omitempty"`
	Usage             *Usage             `json:"-"`
	IncompleteDetails *IncompleteDetails `json:"incomplete_details,omitempty"`
	Error             *ErrorDetail       `json:"error,omitempty"`
}

// OutputItem 表示响应输出数组中的单个条目（web_search_call / message / 自定义工具调用等）。
type OutputItem struct {
	ID      string           `json:"id,omitempty"`
	Type    string           `json:"type"`
	Status  string           `json:"status,omitempty"`
	Name    string           `json:"name,omitempty"`
	Input   string           `json:"input,omitempty"`
	Action  *WebSearchAction `json:"action,omitempty"`
	Content []ContentPart    `json:"content,omitempty"`
}

// WebSearchAction 表示服务端 web_search_call 的执行动作与查阅源列表。
type WebSearchAction struct {
	Type    string         `json:"type,omitempty"`
	Query   string         `json:"query,omitempty"`
	URL     string         `json:"url,omitempty"`
	Sources []ActionSource `json:"sources,omitempty"`
}

// ActionSource 表示 web_search_call.action.sources[] 中的单条查阅来源。
type ActionSource struct {
	Type string `json:"type,omitempty"`
	URL  string `json:"url"`
}

// ContentPart 表示 message.content[] 中的文本或拒答内容分片。
type ContentPart struct {
	Type        string          `json:"type"`
	Text        string          `json:"text,omitempty"`
	Refusal     string          `json:"refusal,omitempty"`
	Annotations []URLAnnotation `json:"annotations,omitempty"`
}

// URLAnnotation 表示 output_text 上的 url_citation 注解（StartIndex/EndIndex 为 Unicode 码点偏移）。
type URLAnnotation struct {
	Type       string `json:"type"`
	URL        string `json:"url"`
	Title      string `json:"title,omitempty"`
	StartIndex int    `json:"start_index"`
	EndIndex   int    `json:"end_index"`
}

// Usage 表示 Responses API 标准 Token 用量。
type Usage struct {
	InputTokens         int64                `json:"input_tokens"`
	OutputTokens        int64                `json:"output_tokens"`
	InputTokensDetails  *InputTokensDetails  `json:"input_tokens_details,omitempty"`
	OutputTokensDetails *OutputTokensDetails `json:"output_tokens_details,omitempty"`
}

// InputTokensDetails 表示输入 Token 缓存命中明细。
type InputTokensDetails struct {
	CachedTokens int64 `json:"cached_tokens"`
}

// OutputTokensDetails 表示输出 Token 推理明细。
type OutputTokensDetails struct {
	ReasoningTokens int64 `json:"reasoning_tokens"`
}

// IncompleteDetails 描述响应提前终止的原因（如 max_output_tokens / content_filter）。
type IncompleteDetails struct {
	Reason string `json:"reason"`
}

// ErrorDetail 描述 response.failed 或 error 事件携带的错误详情。
type ErrorDetail struct {
	Code    string `json:"code,omitempty"`
	Type    string `json:"type,omitempty"`
	Message string `json:"message,omitempty"`
}

// TextSegment 表示一个独立 output_text 分段及其相对于本段起点的 URL 注解。
type TextSegment struct {
	Text        string
	Annotations []URLAnnotation
}
