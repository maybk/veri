// Package messages 提供 Anthropic Messages API 流式 SSE 协议骨架、块级引用归一与错误分类。
// 兼容官方 Claude Messages API（web_search_20250305 等）以及国内/三方 Anthropic 兼容端点。
package messages

import "encoding/json/jsontext"

// EventEnvelope 表示 Anthropic Messages API 单条 SSE 事件的通用解码外壳。
type EventEnvelope struct {
	Type         string            `json:"type"`
	Index        int               `json:"index"`
	Message      *MessageStartBody `json:"message,omitempty"`
	ContentBlock *ContentBlock     `json:"content_block,omitempty"`
	Delta        *BlockOrMsgDelta  `json:"delta,omitempty"`
	Usage        *Usage            `json:"usage,omitempty"`
	Error        *ErrorDetail      `json:"error,omitempty"`
	Raw          jsontext.Value    `json:"-"`
}

// MessageStartBody 表示 message_start 事件中的消息元信息与初始用量。
type MessageStartBody struct {
	ID         string `json:"id"`
	Model      string `json:"model"`
	StopReason string `json:"stop_reason,omitempty"`
	Usage      *Usage `json:"usage,omitempty"`
}

// ContentBlock 表示 content_block_start 声明的单个内容块（text / thinking / server_tool_use / web_search_tool_result 等）。
type ContentBlock struct {
	Type      string         `json:"type"`
	ID        string         `json:"id,omitempty"`
	Name      string         `json:"name,omitempty"`
	ToolUseID string         `json:"tool_use_id,omitempty"`
	Text      string         `json:"text,omitempty"`
	Thinking  string         `json:"thinking,omitempty"`
	Kind      string         `json:"kind,omitempty"`
	Input     jsontext.Value `json:"input,omitempty"`
	Content   jsontext.Value `json:"content,omitempty"`
	Citations []CitationLoc  `json:"citations,omitempty"`
}

// BlockOrMsgDelta 表示 content_block_delta 或 message_delta 的增量载荷。
type BlockOrMsgDelta struct {
	Type         string       `json:"type,omitempty"`
	Text         string       `json:"text,omitempty"`
	Thinking     string       `json:"thinking,omitempty"`
	PartialJSON  string       `json:"partial_json,omitempty"`
	Signature    string       `json:"signature,omitempty"`
	Citation     *CitationLoc `json:"citation,omitempty"`
	StopReason   string       `json:"stop_reason,omitempty"`
	StopSequence string       `json:"stop_sequence,omitempty"`
}

// CitationLoc 表示文本块关联的单条引用定位（兼容 web_search_result_location 与 search_result_location）。
type CitationLoc struct {
	Type      string `json:"type,omitempty"`
	URL       string `json:"url,omitempty"`
	Title     string `json:"title,omitempty"`
	CitedText string `json:"cited_text,omitempty"`
}

// WebSearchResult 表示 web_search_tool_result.content 数组中的单条检索来源。
type WebSearchResult struct {
	Type     string  `json:"type,omitempty"`
	URL      string  `json:"url,omitempty"`
	Title    string  `json:"title,omitempty"`
	PageAge  *string `json:"page_age,omitempty"`
	Snippet  string  `json:"snippet,omitempty"`
	SiteName *string `json:"site_name,omitempty"`
}

// WebSearchToolResultError 表示服务端联网工具执行受限或失败时返回的对象形式 content。
type WebSearchToolResultError struct {
	Type      string `json:"type,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
}

// Usage 表示 Messages API 用量对象（message_delta 中的字段按官方语义为累计值覆盖，非增量叠加）。
type Usage struct {
	InputTokens              int64               `json:"input_tokens"`
	OutputTokens             int64               `json:"output_tokens"`
	CacheCreationInputTokens int64               `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64               `json:"cache_read_input_tokens"`
	ServerToolUse            *ServerToolUseUsage `json:"server_tool_use,omitempty"`
	OutputTokensDetails      *OutputTokenDetails `json:"output_tokens_details,omitempty"`
}

// ServerToolUseUsage 记录服务端工具请求计数（兼容官方 web_search_requests 及兼容端点细分计数）。
type ServerToolUseUsage struct {
	WebSearchRequests int `json:"web_search_requests"`
	WebFetchRequests  int `json:"web_fetch_requests"`
	ToolSearch        int `json:"tool_search"`
	ToolFetch         int `json:"tool_fetch"`
	ToolImageSearch   int `json:"tool_image_search"`
}

// OutputTokenDetails 记录部分兼容端点返回的思考 Token 明细。
type OutputTokenDetails struct {
	ThinkingTokens  int64 `json:"thinking_tokens"`
	ReasoningTokens int64 `json:"reasoning_tokens"`
}

// ErrorDetail 表示 event: error 载荷中的 Anthropic 错误详情。
type ErrorDetail struct {
	Type    string `json:"type,omitempty"`
	Message string `json:"message,omitempty"`
}

// TextBlock 表示归约完成后的单个有序正文文本块及其附带的块级引用列表。
type TextBlock struct {
	Text      string
	Citations []CitationLoc
}
