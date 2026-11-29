package anthropic

type messagesReq struct {
	Model        string           `json:"model"`
	MaxTokens    int              `json:"max_tokens"`
	System       string           `json:"system,omitempty"`
	Stream       bool             `json:"stream"`
	Thinking     *thinkingConfig  `json:"thinking,omitempty"`
	OutputConfig *outputConfig    `json:"output_config,omitempty"`
	Tools        []webSearchTool  `json:"tools"`
	Messages     []requestMessage `json:"messages"`
}

type thinkingConfig struct {
	Type         string `json:"type"`
	BudgetTokens int    `json:"budget_tokens,omitzero"`
}

type outputConfig struct {
	Effort string `json:"effort"`
}

type webSearchTool struct {
	Type           string   `json:"type"`
	Name           string   `json:"name"`
	MaxUses        int      `json:"max_uses,omitzero"`
	AllowedDomains []string `json:"allowed_domains,omitempty"`
	BlockedDomains []string `json:"blocked_domains,omitempty"`
}

type requestMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
