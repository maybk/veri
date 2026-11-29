package openai

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/llmwire"
	"veri/internal/llmwire/completions"
	"veri/internal/llmwire/responses"
	"veri/internal/spec"
	"veri/internal/textnorm"
)

type askCallOptions struct {
	effort            string
	effortSet         bool
	searchContextSize string
}

// Ask 按配置的 wire_api 分发至 Responses API（/responses）或 Chat Completions API（/chat/completions）执行流式联网回答。
func (p *Provider) Ask(ctx context.Context, req *core.AskRequest, sink core.AskSink) (*core.AskOutcome, error) {
	if req == nil || strings.TrimSpace(req.Question) == "" {
		return nil, core.NewError(core.CodeInvalidArgument, "question must not be empty").WithProvider(ProviderName)
	}
	callOpts, err := p.parseAskOptions(req.Options)
	if err != nil {
		return nil, err
	}

	depth := req.Depth
	if depth == "" {
		depth = core.AskDepthQuick
	}

	model := p.quickModel
	totalTimeout := p.answerTimeout
	searchCtxSize := spec.OpenAISearchContextLow
	if depth == core.AskDepthDeep {
		model = p.deepModel
		totalTimeout = p.answerDeepTimeout
		searchCtxSize = spec.OpenAISearchContextHigh
	}
	if callOpts.searchContextSize != "" {
		searchCtxSize = callOpts.searchContextSize
	}
	if req.Timeout > 0 {
		totalTimeout = req.Timeout
	}

	if p.wireAPI == spec.OpenAIWireAPIChatCompletions {
		return p.askChatCompletions(ctx, req, sink, model, totalTimeout, searchCtxSize)
	}
	return p.askResponses(ctx, req, sink, depth, model, totalTimeout, searchCtxSize, callOpts)
}

func (p *Provider) askResponses(
	ctx context.Context,
	req *core.AskRequest,
	sink core.AskSink,
	depth core.AskDepth,
	model string,
	totalTimeout time.Duration,
	searchCtxSize string,
	callOpts askCallOptions,
) (*core.AskOutcome, error) {
	var tools []responsesTool
	var include []string
	if !isWebSearchDisabled(p.webSearchTool) {
		wt := responsesTool{
			Type:              p.webSearchTool,
			SearchContextSize: searchCtxSize,
		}
		if supportsResponsesDomainFilters(p.webSearchTool) {
			allowed := normalizeDomainHosts(req.Filters.Sites)
			blocked := normalizeDomainHosts(req.Filters.ExcludeSites)
			if len(allowed) > 0 || len(blocked) > 0 {
				wt.Filters = &webSearchFilters{
					AllowedDomains: allowed,
					BlockedDomains: blocked,
				}
			}
			include = []string{"web_search_call.action.sources"}
		}
		tools = []responsesTool{wt}
	}

	var reasoning *reasoningConfig
	effort := ""
	if depth == core.AskDepthDeep {
		effort = p.deepEffort
	}
	if callOpts.effortSet {
		effort = callOpts.effort
	}
	if effort != "" {
		reasoning = &reasoningConfig{Effort: effort}
	}

	wireReq := responsesReq{
		Model:        model,
		Input:        req.Question,
		Instructions: llmwire.BuildDatedSystemPrompt(p.nowFn(), ""),
		Tools:        tools,
		Include:      include,
		Reasoning:    reasoning,
		Store:        false,
		Stream:       true,
	}

	authHeader, authPrefix := p.authHeaderSpec()
	reducer := responses.NewReducer(ProviderName, sink, responses.Hooks{
		ClassifyStreamError: classifyStreamError,
	})
	streamResp, err := p.client.DoStream(ctx, p.pool, p.gate, httpx.StreamSpec{
		ProviderName: ProviderName,
		Method:       http.MethodPost,
		URL:          p.baseURL + "/responses",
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
	reqID := reducer.ResponseID
	if reqID == "" && streamResp != nil {
		reqID = streamResp.RequestID
	}
	usedModel := reducer.Model
	if usedModel == "" {
		usedModel = model
	}

	if err != nil {
		return partialOutcomeIfTracked(usage, usedModel, reqID), err
	}

	resolvedText, resolvedAnns := reducer.ResolvedTextAndAnnotations()
	if reducer.Refusal != "" && strings.TrimSpace(resolvedText) == "" {
		return partialOutcome(usage, usedModel, reqID), core.NewError(core.CodeBlockedByPolicy, reducer.Refusal).WithProvider(ProviderName).WithRetryable(false)
	}
	if reducer.Incomplete && reducer.IncompleteReason == "content_filter" {
		return partialOutcome(usage, usedModel, reqID), core.NewError(core.CodeBlockedByPolicy, "OpenAI blocked the response due to content policy").WithProvider(ProviderName).WithRetryable(false)
	}
	if !reducer.Completed && !reducer.Incomplete {
		return partialOutcome(usage, usedModel, reqID), core.NewError(core.CodeUpstreamUnavailable, "OpenAI Responses SSE stream ended before response completion").WithProvider(ProviderName)
	}
	if strings.TrimSpace(resolvedText) == "" {
		return partialOutcome(usage, usedModel, reqID), core.NewError(core.CodeUpstreamBadResponse, "OpenAI returned empty answer text").WithProvider(ProviderName)
	}

	normText, citations, warnings := responses.NormalizeCitations(
		ProviderName,
		resolvedText,
		resolvedAnns,
		reducer.ConsultedWebURLs,
		responses.CitationOptions{},
	)
	normText = textnorm.CleanPlainText(normText)

	truncated := false
	if reducer.Incomplete {
		truncated = true
		reason := reducer.IncompleteReason
		if reason == "" {
			reason = "incomplete"
		}
		warnings = append(warnings, fmt.Sprintf("openai: response ended incomplete (%s)", reason))
	}

	return &core.AskOutcome{
		Text:      normText,
		Citations: citations,
		Usage:     usage,
		Truncated: truncated,
		Model:     usedModel,
		RequestID: reqID,
		Warnings:  warnings,
	}, nil
}

func (p *Provider) askChatCompletions(
	ctx context.Context,
	req *core.AskRequest,
	sink core.AskSink,
	model string,
	totalTimeout time.Duration,
	searchCtxSize string,
) (*core.AskOutcome, error) {
	wireReq := chatCompletionsReq{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: llmwire.BuildDatedSystemPrompt(p.nowFn(), "")},
			{Role: "user", Content: req.Question},
		},
		Stream:        true,
		StreamOptions: &streamOptions{IncludeUsage: true},
	}
	switch strings.ToLower(p.webSearchTool) {
	case spec.OpenAIWebSearchToolNone:
	case spec.OpenAIWebSearchToolDefault, spec.OpenAIWebSearchToolPreview, webSearchToolVersioned:
		wireReq.WebSearchOptions = &webSearchOptions{SearchContextSize: searchCtxSize}
	default:
		wireReq.Tools = []chatServerTool{{Type: p.webSearchTool}}
	}

	authHeader, authPrefix := p.authHeaderSpec()
	reducer := completions.NewReducer(ProviderName, sink, completions.Hooks{})
	streamResp, err := p.client.DoStream(ctx, p.pool, p.gate, httpx.StreamSpec{
		ProviderName: ProviderName,
		Method:       http.MethodPost,
		URL:          p.baseURL + "/chat/completions",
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
		reqID = reducer.ID
	}
	usedModel := reducer.Model
	if usedModel == "" {
		usedModel = model
	}

	if err != nil {
		return partialOutcomeIfTracked(usage, usedModel, reqID), err
	}

	if reducer.FinishReason == "content_filter" {
		return partialOutcome(usage, usedModel, reqID), core.NewError(core.CodeBlockedByPolicy, "OpenAI blocked the response due to content policy").WithProvider(ProviderName).WithRetryable(false)
	}
	if !reducer.SawDone && reducer.FinishReason == "" {
		return partialOutcome(usage, usedModel, reqID), core.NewError(core.CodeUpstreamUnavailable, "OpenAI Chat Completions SSE stream ended prematurely").WithProvider(ProviderName)
	}

	rawText := reducer.ContentBuf.String()
	if strings.TrimSpace(rawText) == "" {
		return partialOutcome(usage, usedModel, reqID), core.NewError(core.CodeUpstreamBadResponse, "OpenAI returned empty answer text").WithProvider(ProviderName)
	}

	normText, citations, warnings := completions.NormalizeCitations(
		ProviderName,
		rawText,
		reducer.Annotations,
		reducer.TopCitations,
	)
	normText = textnorm.CleanPlainText(normText)

	truncated := false
	if reducer.FinishReason == "length" {
		truncated = true
		warnings = append(warnings, "openai: answer truncated by max_tokens limit (length)")
	}

	return &core.AskOutcome{
		Text:      normText,
		Citations: citations,
		Usage:     usage,
		Truncated: truncated,
		Model:     usedModel,
		RequestID: reqID,
		Warnings:  warnings,
	}, nil
}

func (p *Provider) parseAskOptions(opts map[string]string) (askCallOptions, error) {
	var out askCallOptions
	if raw := spec.LookupOption(opts, spec.OptOpenAIEffort, spec.OptOpenAIEffortAlias); raw != "" {
		v := strings.ToLower(strings.TrimSpace(raw))
		switch v {
		case spec.OpenAIEffortLow, spec.OpenAIEffortMedium, spec.OpenAIEffortHigh:
			out.effort = v
			out.effortSet = true
		case spec.OpenAIWebSearchToolNone:
			out.effort = ""
			out.effortSet = true
		default:
			return askCallOptions{}, core.NewError(
				core.CodeInvalidArgument,
				fmt.Sprintf("invalid openai.effort %q: expected none, low, medium, or high", raw),
			).WithProvider(ProviderName).WithNoFallback()
		}
	}
	if raw := spec.LookupOption(opts, spec.OptOpenAISearchContext, spec.OptOpenAISearchContextAlias); raw != "" {
		v := strings.ToLower(strings.TrimSpace(raw))
		switch v {
		case spec.OpenAISearchContextLow, spec.OpenAISearchContextMedium, spec.OpenAISearchContextHigh:
			out.searchContextSize = v
		default:
			return askCallOptions{}, core.NewError(
				core.CodeInvalidArgument,
				fmt.Sprintf("invalid openai.search_context_size %q: expected low, medium, or high", raw),
			).WithProvider(ProviderName).WithNoFallback()
		}
	}
	return out, nil
}

func partialOutcome(usage *core.Usage, model, reqID string) *core.AskOutcome {
	return &core.AskOutcome{
		Usage:     usage,
		Model:     model,
		RequestID: reqID,
	}
}

func partialOutcomeIfTracked(usage *core.Usage, model, reqID string) *core.AskOutcome {
	if usage == nil && reqID == "" {
		return nil
	}
	return partialOutcome(usage, model, reqID)
}

func normalizeDomainHosts(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if strings.Contains(s, "://") {
			if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
				s = u.Hostname()
			}
		} else {
			if host, _, ok := strings.Cut(s, "/"); ok {
				s = host
			}
			if host, _, err := net.SplitHostPort(s); err == nil && host != "" {
				s = host
			}
		}
		s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
		if s == "" {
			continue
		}
		if _, dup := seen[s]; !dup {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}
