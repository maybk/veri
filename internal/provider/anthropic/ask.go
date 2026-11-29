package anthropic

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/llmwire"
	"veri/internal/llmwire/messages"
	"veri/internal/spec"
	"veri/internal/textnorm"
)

// Ask 调用 Anthropic Messages API（POST /messages, stream: true）执行联网综合回答。
func (p *Provider) Ask(ctx context.Context, req *core.AskRequest, sink core.AskSink) (*core.AskOutcome, error) {
	if req == nil || strings.TrimSpace(req.Question) == "" {
		return nil, core.NewError(core.CodeInvalidArgument, "question must not be empty").WithProvider(ProviderName)
	}
	maxUsesOverride, hasMaxUsesOverride, err := parseAskMaxUses(req.Options)
	if err != nil {
		return nil, err
	}

	depth := req.Depth
	if depth == "" {
		depth = core.AskDepthQuick
	}

	model := p.quickModel
	totalTimeout := p.answerTimeout
	maxTokens := defaultQuickMaxTokens
	effectiveMaxUses := defaultQuickMaxUses

	if depth == core.AskDepthDeep {
		model = p.deepModel
		totalTimeout = p.answerDeepTimeout
		maxTokens = defaultDeepMaxTokens
		effectiveMaxUses = defaultDeepMaxUses
	}
	if p.maxUses > 0 {
		effectiveMaxUses = p.maxUses
	}
	if hasMaxUsesOverride {
		effectiveMaxUses = maxUsesOverride
	}
	if req.Timeout > 0 {
		totalTimeout = req.Timeout
	}

	thinking := &thinkingConfig{Type: "disabled"}
	var output *outputConfig
	if depth == core.AskDepthDeep {
		if supportsAdaptiveThinking(model) {
			thinking.Type = "adaptive"
			output = &outputConfig{Effort: defaultDeepEffort}
		} else {
			thinking.Type = "enabled"
			thinking.BudgetTokens = p.deepThinkingBudget
			maxTokens = max(maxTokens, p.deepThinkingBudget+defaultQuickMaxTokens)
		}
	}

	tool, err := p.buildTool(effectiveMaxUses, req.Filters)
	if err != nil {
		return nil, err
	}

	wireReq := messagesReq{
		Model:        model,
		MaxTokens:    maxTokens,
		System:       llmwire.BuildDatedSystemPrompt(p.nowFn(), ""),
		Stream:       true,
		Thinking:     thinking,
		OutputConfig: output,
		Tools:        []webSearchTool{tool},
		Messages: []requestMessage{
			{Role: "user", Content: req.Question},
		},
	}

	authHeader, authPrefix := spec.HeaderAPIKey, ""
	if p.authHeaderMode == spec.AnthropicAuthHeaderAuthorization {
		authHeader, authPrefix = spec.HeaderAuthorization, spec.AuthBearerPrefix
	}

	reducer := messages.NewReducer(ProviderName, sink, messages.Hooks{
		ClassifyStreamError: classifyStreamError,
	})
	streamResp, err := p.client.DoStream(ctx, p.pool, p.gate, httpx.StreamSpec{
		ProviderName: ProviderName,
		Method:       http.MethodPost,
		URL:          p.baseURL + "/messages",
		Timeout:      totalTimeout,
		IdleTimeout:  httpx.DefaultStreamIdleTimeout,
		AuthHeader:   authHeader,
		AuthPrefix:   authPrefix,
		Headers:      p.headers,
		Body:         wireReq,
		ClassifyErr:  classifyError,
		InspectBody:  llmwire.NonSSEBodyInspector(ProviderName),
	}, reducer.HandleEvent)

	usage := reducer.CoreUsage()
	reqID := ""
	if streamResp != nil {
		reqID = streamResp.RequestID
	}
	if reqID == "" {
		reqID = reducer.MessageID
	}
	usedModel := reducer.Model
	if usedModel == "" {
		usedModel = model
	}

	if err != nil {
		if usage != nil || reqID != "" {
			return &core.AskOutcome{
				Usage:     usage,
				Model:     usedModel,
				RequestID: reqID,
			}, err
		}
		return nil, err
	}

	if reducer.StopReason == "refusal" {
		return &core.AskOutcome{
			Usage:     usage,
			Model:     usedModel,
			RequestID: reqID,
		}, core.NewError(core.CodeBlockedByPolicy, "upstream refused to answer due to content safety policy").
			WithProvider(ProviderName).
			WithRetryable(false)
	}

	if !reducer.Completed {
		return &core.AskOutcome{
			Usage:     usage,
			Model:     usedModel,
			RequestID: reqID,
		}, core.NewError(core.CodeUpstreamUnavailable, "Messages SSE stream ended prematurely before message_stop").
			WithProvider(ProviderName)
	}

	text, citations, warnings := messages.NormalizeCitations(ProviderName, reducer.TextBlocks(), reducer.SearchResults)
	warnings = append(slices.Clone(reducer.Warnings), warnings...)
	text = textnorm.CleanPlainText(text)
	if text == "" {
		return &core.AskOutcome{
			Usage:     usage,
			Model:     usedModel,
			RequestID: reqID,
		}, core.NewError(core.CodeUpstreamBadResponse, "upstream Messages endpoint returned empty answer text").
			WithProvider(ProviderName)
	}

	truncated := false
	switch reducer.StopReason {
	case "max_tokens":
		truncated = true
		warnings = append(warnings, "anthropic: answer truncated by max_tokens limit")
	case "pause_turn":
		truncated = true
		warnings = append(warnings, "anthropic: server tool loop paused (pause_turn); returning partial single-turn answer")
	}

	return &core.AskOutcome{
		Text:      text,
		Citations: citations,
		Usage:     usage,
		Truncated: truncated,
		Model:     usedModel,
		RequestID: reqID,
		Warnings:  warnings,
	}, nil
}

func (p *Provider) buildTool(maxUses int, filters core.Filters) (webSearchTool, error) {
	tool := webSearchTool{
		Type: p.webSearchTool,
		Name: deriveToolName(p.webSearchTool),
	}
	if !isStandardWebSearchTool(p.webSearchTool) {
		return tool, nil
	}
	if len(filters.Sites) > 0 && len(filters.ExcludeSites) > 0 {
		return webSearchTool{}, core.NewError(
			core.CodeInvalidArgument,
			"Anthropic web_search does not support combining allowed_domains and blocked_domains",
		).WithProvider(ProviderName)
	}
	tool.MaxUses = maxUses
	if len(filters.Sites) > 0 {
		tool.AllowedDomains = slices.Clone(filters.Sites)
	} else if len(filters.ExcludeSites) > 0 {
		tool.BlockedDomains = slices.Clone(filters.ExcludeSites)
	}
	return tool, nil
}

func parseAskMaxUses(opts map[string]string) (int, bool, error) {
	raw := spec.LookupOption(opts, spec.OptAnthropicMaxUses, spec.OptAnthropicMaxUsesAlias)
	if raw == "" {
		return 0, false, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 || n > maxMaxUses {
		return 0, false, core.NewError(
			core.CodeInvalidArgument,
			fmt.Sprintf("invalid anthropic.max_uses %q: expected integer between 1 and %d", raw, maxMaxUses),
		).WithProvider(ProviderName).WithNoFallback()
	}
	return n, true, nil
}

// supportsAdaptiveThinking 识别原生 Claude 4.6+ 模型（兼容常见网关前缀、点号版本与顺序别名）；
// 旧版 Claude 及未识别的兼容中转模型名沿用旧版思考预算协议。
func supportsAdaptiveThinking(model string) bool {
	s := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		s = s[i+1:]
	}
	if _, after, ok := strings.Cut(s, "anthropic."); ok {
		s = after
	}
	s, _, _ = strings.Cut(s, ":")
	s, _, _ = strings.Cut(s, "@")
	rest, ok := strings.CutPrefix(s, "claude-")
	if !ok || rest == "" {
		return false
	}

	parts := strings.Split(rest, "-")
	var major, minor int
	if isClaudeFamily(parts[0]) {
		major, minor, _, ok = parseClaudeVersionPrefix(parts[1:])
	} else {
		var consumed int
		major, minor, consumed, ok = parseClaudeVersionPrefix(parts)
		ok = ok && consumed < len(parts) && isClaudeFamily(parts[consumed])
	}
	if !ok {
		return false
	}
	return major >= 5 || (major == 4 && minor >= 6)
}

func isClaudeFamily(tok string) bool {
	switch tok {
	case "opus", "sonnet", "haiku":
		return true
	default:
		return false
	}
}

func parseClaudeVersionPrefix(tokens []string) (major, minor, consumed int, ok bool) {
	if len(tokens) == 0 {
		return 0, 0, 0, false
	}
	if a, b, dotted := strings.Cut(tokens[0], "."); dotted {
		maj, okA := parseSmallVersionInt(a)
		minVal, okB := parseSmallVersionInt(b)
		if !okA || !okB {
			return 0, 0, 0, false
		}
		return maj, minVal, 1, true
	}
	maj, ok := parseSmallVersionInt(tokens[0])
	if !ok {
		return 0, 0, 0, false
	}
	if len(tokens) >= 2 {
		if minVal, okMin := parseSmallVersionInt(tokens[1]); okMin {
			return maj, minVal, 2, true
		}
	}
	return maj, 0, 1, true
}

func parseSmallVersionInt(s string) (int, bool) {
	if len(s) == 0 || len(s) > 2 {
		return 0, false
	}
	n := 0
	for i := range len(s) {
		ch := s[i]
		if ch < '0' || ch > '9' {
			return 0, false
		}
		n = n*10 + int(ch-'0')
	}
	return n, true
}
