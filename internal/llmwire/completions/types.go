// Package completions 提供 OpenAI Chat Completions 流式 SSE 协议骨架、归约状态机与通用引用标准化。
// 厂商适配器通过 Hooks 挂载私有工具事件与扩展用量，无需重复实现通用帧解析、注解归并与错误停流。
package completions

import "encoding/json/jsontext"

// Chunk 表示单条 Chat Completions 流式响应帧。
// RawUsage 直接捕获原始 JSON 字节切片，避免对整条大帧执行二次反序列化。
type Chunk struct {
	ID        string         `json:"id"`
	Model     string         `json:"model"`
	Choices   []Choice       `json:"choices"`
	Citations []string       `json:"citations,omitempty"` // 兼容 Perplexity / 部分三方网关的顶层引用 URL 列表
	RawUsage  jsontext.Value `json:"usage,omitempty"`
	Usage     *Usage         `json:"-"`
	Error     *StreamError   `json:"error"`
}

// Choice 表示单条流式候选增量。
type Choice struct {
	Index        int    `json:"index"`
	Delta        Delta  `json:"delta"`
	FinishReason string `json:"finish_reason"`
}

// Delta 表示单次增量文本、思考内容与 URL 注解。
type Delta struct {
	Role             string       `json:"role"`
	Content          string       `json:"content"`
	ReasoningContent string       `json:"reasoning_content"`
	Annotations      []Annotation `json:"annotations"`
}

// Annotation 表示标准 url_citation 注解。
type Annotation struct {
	Type        string       `json:"type"`
	URLCitation *URLCitation `json:"url_citation"`
}

// URLCitation 表示注解绑定的链接及按 Unicode 码点计数的区间 [StartIndex, EndIndex)。
type URLCitation struct {
	URL        string `json:"url"`
	Title      string `json:"title"`
	StartIndex int    `json:"start_index"`
	EndIndex   int    `json:"end_index"`
}

// Usage 表示 Chat Completions 标准 Token 用量及常见缓存/推理细分字段。
type Usage struct {
	PromptTokens            int64                    `json:"prompt_tokens"`
	CompletionTokens        int64                    `json:"completion_tokens"`
	TotalTokens             int64                    `json:"total_tokens"`
	PromptCacheHitTokens    int64                    `json:"prompt_cache_hit_tokens"`
	PromptTokensDetails     *PromptTokensDetails     `json:"prompt_tokens_details"`
	CompletionTokensDetails *CompletionTokensDetails `json:"completion_tokens_details"`
}

// PromptTokensDetails 表示输入 Token 的缓存命中细分。
type PromptTokensDetails struct {
	CachedTokens int64 `json:"cached_tokens"`
}

// CompletionTokensDetails 表示输出 Token 的推理与审核细分。
type CompletionTokensDetails struct {
	ReasoningTokens int64 `json:"reasoning_tokens"`
	SafetyTokens    int64 `json:"safety_tokens"`
}

// StreamError 表示 HTTP 200 SSE 流内下发的应用层错误对象。
type StreamError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Code    string `json:"code"`
}
