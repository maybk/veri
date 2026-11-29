package deepseek

type searchWireReq struct {
	Query       string `json:"query"`
	Count       int    `json:"count,omitzero"`
	OriQuestion string `json:"ori_question,omitempty"`
	NeedContent bool   `json:"need_content,omitzero"`
}

type searchWireResp struct {
	Results []searchWireItem `json:"results"`
}

type searchWireItem struct {
	RerankScore *float64 `json:"rerank_score"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Snippet     string   `json:"snippet"`
	Summary     string   `json:"summary"`
	Content     string   `json:"content"`
	SiteName    *string  `json:"site_name"`
	SiteIcon    *string  `json:"site_icon"`
	Date        *string  `json:"date"`
	Authority   *int     `json:"authority"`
}

type fetchWireReq struct {
	URL string `json:"url"`
}

type fetchWireResp struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

// --- Chat Completions 联网问答（Ask）DeepSeek 专属传输结构（通用流式帧复用 internal/llmwire/completions） ---

type askWireReq struct {
	Model           string           `json:"model"`
	Stream          bool             `json:"stream"`
	Thinking        *askWireThinking `json:"thinking,omitempty"`
	ReasoningEffort string           `json:"reasoning_effort,omitempty"`
	Tools           []askWireTool    `json:"tools"`
	Messages        []askWireMessage `json:"messages"`
}

type askWireThinking struct {
	Type string `json:"type"`
}

type askWireTool struct {
	Type string `json:"type"`
}

type askWireMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type askWireExtChunk struct {
	Choices []struct {
		ServerToolEvent *askWireToolEvent `json:"server_tool_event"`
		Delta           struct {
			ServerToolCalls []askWireToolStep `json:"server_tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
}

type askWireToolEvent struct {
	Type string           `json:"type"`
	Step int              `json:"step"`
	Call *askWireToolCall `json:"call"`
}

type askWireToolStep struct {
	Index            int               `json:"index"`
	ReasoningContent string            `json:"reasoning_content"`
	Calls            []askWireToolCall `json:"calls"`
}

type askWireToolCall struct {
	Index   int                `json:"index"`
	ID      string             `json:"id"`
	Type    string             `json:"type"`
	Kind    string             `json:"kind"`
	Action  *askWireToolAction `json:"action"`
	Status  string             `json:"status"`
	Sources []askWireSource    `json:"sources"`
	Page    *askWirePage       `json:"page"`
	Error   *askWireCallError  `json:"error"`
}

type askWireToolAction struct {
	Type    string   `json:"type"`
	Queries []string `json:"queries"`
	URL     string   `json:"url"`
	Pattern string   `json:"pattern"`
}

type askWireSource struct {
	Type        string  `json:"type"`
	URL         string  `json:"url"`
	Title       string  `json:"title"`
	Snippet     string  `json:"snippet"`
	SiteName    *string `json:"site_name"`
	SiteIcon    *string `json:"site_icon"`
	PublishedAt *string `json:"published_at"`
}

type askWirePage struct {
	URL         string  `json:"url"`
	Title       string  `json:"title"`
	PublishedAt *string `json:"published_at"`
}

type askWireCallError struct {
	Code string `json:"code"`
}

type askWireUsageExt struct {
	ServerToolUse *askWireServerToolUse `json:"server_tool_use"`
}

type askWireServerToolUse struct {
	ToolSearch      int `json:"tool_search"`
	ToolFetch       int `json:"tool_fetch"`
	ToolImageSearch int `json:"tool_image_search"`
}
