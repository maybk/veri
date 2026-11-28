package xai

// 本文件维护 xAI Responses API 的请求体与 xAI 专属扩展用量传输结构（通用流式帧复用 internal/llmwire/responses）。

type responsesReq struct {
	Model        string           `json:"model"`
	Input        string           `json:"input"`
	Instructions string           `json:"instructions,omitempty"`
	Tools        []responsesTool  `json:"tools,omitempty"`
	Reasoning    *reasoningConfig `json:"reasoning,omitempty"`
	MaxTurns     int              `json:"max_turns,omitempty"`
	Store        bool             `json:"store"`
	Stream       bool             `json:"stream"`
}

type reasoningConfig struct {
	Effort  string `json:"effort,omitempty"`
	Summary string `json:"summary,omitempty"`
}

type responsesTool struct {
	Type             string            `json:"type"`
	Filters          *webSearchFilters `json:"filters,omitempty"`
	AllowedXHandles  []string          `json:"allowed_x_handles,omitempty"`
	ExcludedXHandles []string          `json:"excluded_x_handles,omitempty"`
	FromDate         string            `json:"from_date,omitempty"`
	ToDate           string            `json:"to_date,omitempty"`
}

type webSearchFilters struct {
	AllowedDomains  []string `json:"allowed_domains,omitempty"`
	ExcludedDomains []string `json:"excluded_domains,omitempty"`
}

type xaiUsageExtra struct {
	CostInUSDTicks             *int64           `json:"cost_in_usd_ticks,omitempty"`
	ServerSideToolUsageDetails *serverToolUsage `json:"server_side_tool_usage_details,omitempty"`
}

type serverToolUsage struct {
	WebSearchCalls int `json:"web_search_calls"`
	XSearchCalls   int `json:"x_search_calls"`
	XPostsFetched  int `json:"x_posts_fetched"`
	XUsersFetched  int `json:"x_users_fetched"`
}

type customToolInput struct {
	Query string `json:"query"`
}
