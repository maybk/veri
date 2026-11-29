package openai

// --- OpenAI Responses API 请求结构（通用 SSE 响应帧复用 internal/llmwire/responses） ---

type responsesReq struct {
	Model        string           `json:"model"`
	Input        string           `json:"input"`
	Instructions string           `json:"instructions,omitempty"`
	Tools        []responsesTool  `json:"tools,omitempty"`
	Include      []string         `json:"include,omitempty"`
	Reasoning    *reasoningConfig `json:"reasoning,omitempty"`
	Store        bool             `json:"store"`
	Stream       bool             `json:"stream"`
}

type responsesTool struct {
	Type              string            `json:"type"`
	SearchContextSize string            `json:"search_context_size,omitempty"`
	Filters           *webSearchFilters `json:"filters,omitempty"`
}

type webSearchFilters struct {
	AllowedDomains []string `json:"allowed_domains,omitempty"`
	BlockedDomains []string `json:"blocked_domains,omitempty"`
}

type reasoningConfig struct {
	Effort string `json:"effort"`
}

// --- OpenAI Chat Completions API 请求结构（通用 SSE 响应帧复用 internal/llmwire/completions） ---

type chatCompletionsReq struct {
	Model            string            `json:"model"`
	Messages         []chatMessage     `json:"messages"`
	Stream           bool              `json:"stream"`
	StreamOptions    *streamOptions    `json:"stream_options,omitempty"`
	WebSearchOptions *webSearchOptions `json:"web_search_options,omitempty"`
	Tools            []chatServerTool  `json:"tools,omitempty"`
}

type chatServerTool struct {
	Type string `json:"type"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type webSearchOptions struct {
	SearchContextSize string `json:"search_context_size,omitempty"`
}
