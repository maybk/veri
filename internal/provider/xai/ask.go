package xai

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
	"veri/internal/llmwire/responses"
	"veri/internal/spec"
	"veri/internal/textnorm"
	"veri/internal/urlnorm"
)

type askCallOptions struct {
	sources        []string
	handles        []string
	excludeHandles []string
	maxTurns       int
	maxTurnsSet    bool
}

// Ask 调用 xAI Responses API（POST /responses, stream: true, store: false）执行联网综合回答。
func (p *Provider) Ask(ctx context.Context, req *core.AskRequest, sink core.AskSink) (*core.AskOutcome, error) {
	if req == nil || strings.TrimSpace(req.Question) == "" {
		return nil, core.NewError(core.CodeInvalidArgument, "question must not be empty").WithProvider(ProviderName)
	}
	callOpts, err := p.parseAskOptions(req)
	if err != nil {
		return nil, err
	}

	depth := req.Depth
	if depth == "" {
		depth = core.AskDepthQuick
	}

	model := p.quickModel
	totalTimeout := p.answerTimeout
	var reasoning *reasoningConfig
	maxTurns := 0

	if depth == core.AskDepthDeep {
		model = p.deepModel
		totalTimeout = p.answerDeepTimeout
	} else {
		reasoning = &reasoningConfig{Effort: defaultQuickEffort}
		maxTurns = DefaultQuickMaxTurns
	}
	if callOpts.maxTurnsSet {
		maxTurns = callOpts.maxTurns
	}
	if req.Timeout > 0 {
		totalTimeout = req.Timeout
	}

	tools := buildResponsesTools(callOpts, req.Filters)

	wireReq := responsesReq{
		Model:        model,
		Input:        req.Question,
		Instructions: llmwire.BuildDatedSystemPrompt(p.nowFn(), "fetched web pages, search snippets, and X posts"),
		Tools:        tools,
		Reasoning:    reasoning,
		MaxTurns:     maxTurns,
		Store:        false,
		Stream:       true,
	}

	state := newAskStreamState(sink)
	streamResp, err := p.client.DoStream(ctx, p.pool, p.gate, httpx.StreamSpec{
		ProviderName: ProviderName,
		Method:       http.MethodPost,
		URL:          p.baseURL + "/responses",
		Timeout:      totalTimeout,
		IdleTimeout:  httpx.DefaultStreamIdleTimeout,
		AuthHeader:   spec.HeaderAuthorization,
		AuthPrefix:   spec.AuthBearerPrefix,
		Headers:      p.headers,
		Body:         wireReq,
		ClassifyErr:  classifyError,
		InspectBody:  llmwire.NonSSEBodyInspector(ProviderName),
	}, state.handleEvent)

	usage := state.reducer.CoreUsage()
	cost := state.extractCost()
	reqID := state.reducer.ResponseID
	if reqID == "" && streamResp != nil {
		reqID = streamResp.RequestID
	}
	usedModel := state.reducer.Model
	if usedModel == "" {
		usedModel = model
	}

	if err != nil {
		if usage != nil || cost != nil || reqID != "" {
			return &core.AskOutcome{
				Usage:     usage,
				Cost:      cost,
				Model:     usedModel,
				RequestID: reqID,
			}, err
		}
		return nil, err
	}

	resolvedText, resolvedAnns := state.reducer.ResolvedTextAndAnnotations()
	if state.reducer.Refusal != "" && strings.TrimSpace(resolvedText) == "" {
		return &core.AskOutcome{
			Usage:     usage,
			Cost:      cost,
			Model:     usedModel,
			RequestID: reqID,
		}, core.NewError(core.CodeBlockedByPolicy, state.reducer.Refusal).WithProvider(ProviderName).WithRetryable(false)
	}

	if state.reducer.Incomplete && state.reducer.IncompleteReason == "content_filter" {
		return &core.AskOutcome{
			Usage:     usage,
			Cost:      cost,
			Model:     usedModel,
			RequestID: reqID,
		}, core.NewError(core.CodeBlockedByPolicy, "xAI blocked the response due to content policy").WithProvider(ProviderName).WithRetryable(false)
	}

	if !state.reducer.Completed && !state.reducer.Incomplete {
		return &core.AskOutcome{
			Usage:     usage,
			Cost:      cost,
			Model:     usedModel,
			RequestID: reqID,
		}, core.NewError(core.CodeUpstreamUnavailable, "xAI SSE stream ended before response completion").WithProvider(ProviderName)
	}

	if strings.TrimSpace(resolvedText) == "" {
		return &core.AskOutcome{
			Usage:     usage,
			Cost:      cost,
			Model:     usedModel,
			RequestID: reqID,
		}, core.NewError(core.CodeUpstreamBadResponse, "xAI returned empty answer text").WithProvider(ProviderName)
	}

	normText, citations, warnings := responses.NormalizeCitations(
		ProviderName,
		resolvedText,
		resolvedAnns,
		state.reducer.ConsultedWebURLs,
		responses.CitationOptions{
			ClassifySource: classifyCitationSource,
			MatchKey:       xPostAliasKey,
		},
	)
	normText = textnorm.CleanPlainText(normText)

	if verifyPostDates(citations, req.Filters.Freshness) && req.StrictFilters {
		return &core.AskOutcome{Usage: usage, Cost: cost, Model: usedModel, RequestID: reqID},
			core.NewError(core.CodeUpstreamBadResponse, "xAI cited an X post outside the requested date range").
				WithProvider(ProviderName).
				WithPossibleCharge().
				WithHint("Remove `--strict` to keep the answer with out-of-range citations marked `out_of_scope`, or widen the date range.").
				WithI18n("err.xai_post_outside_date_range", "hint.xai_post_outside_date_range")
	}

	truncated := false
	if state.reducer.Incomplete {
		truncated = true
		reason := state.reducer.IncompleteReason
		if reason == "" {
			reason = "incomplete"
		}
		warnings = append(warnings, fmt.Sprintf("xAI response ended incomplete (%s)", reason))
	}

	return &core.AskOutcome{
		Text:      normText,
		Citations: citations,
		Usage:     usage,
		Cost:      cost,
		Truncated: truncated,
		Model:     usedModel,
		RequestID: reqID,
		Warnings:  warnings,
	}, nil
}

func (p *Provider) parseAskOptions(req *core.AskRequest) (askCallOptions, error) {
	sources, err := p.resolveSources(req)
	if err != nil {
		return askCallOptions{}, err
	}
	out := askCallOptions{sources: sources}
	opts := req.Options

	if raw := spec.LookupOption(opts, spec.OptXAIHandles, spec.OptXAIHandlesAlias); raw != "" {
		handles, err := parseXHandles(raw)
		if err != nil {
			return askCallOptions{}, err
		}
		out.handles = handles
	}
	if raw := spec.LookupOption(opts, spec.OptXAIExcludeHandles, spec.OptXAIExcludeHandlesAlias); raw != "" {
		handles, err := parseXHandles(raw)
		if err != nil {
			return askCallOptions{}, err
		}
		out.excludeHandles = handles
	}
	if len(out.handles) > 0 && len(out.excludeHandles) > 0 {
		return askCallOptions{}, core.NewError(
			core.CodeInvalidArgument,
			"xai.handles and xai.exclude_handles are mutually exclusive",
		).WithProvider(ProviderName).WithNoFallback()
	}

	if raw := spec.LookupOption(opts, spec.OptXAIMaxTurns, spec.OptXAIMaxTurnsAlias); raw != "" {
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || n < 1 || n > maxMaxTurns {
			return askCallOptions{}, core.NewError(
				core.CodeInvalidArgument,
				fmt.Sprintf("invalid xai.max_turns %q: expected integer between 1 and %d", raw, maxMaxTurns),
			).WithProvider(ProviderName).WithNoFallback()
		}
		out.maxTurns = n
		out.maxTurnsSet = true
	}
	return out, nil
}

func buildResponsesTools(opts askCallOptions, filters core.Filters) []responsesTool {
	var tools []responsesTool

	if slices.Contains(opts.sources, spec.XAISourceWeb) {
		wt := responsesTool{Type: toolTypeWebSearch}
		// web_search 不支持同时传白名单与黑名单、路径前缀或超 5 个域名；
		// 满足条件时优先应用白名单，否则回退黑名单，其余由路由提示约束与引用核查兜底。
		if len(filters.Sites) > 0 && len(filters.Sites) <= maxDomainFilters && !urlnorm.HasPathDomainFilter(filters.Sites) {
			wt.Filters = &webSearchFilters{AllowedDomains: slices.Clone(filters.Sites)}
		} else if len(filters.ExcludeSites) > 0 && len(filters.ExcludeSites) <= maxDomainFilters && !urlnorm.HasPathDomainFilter(filters.ExcludeSites) {
			wt.Filters = &webSearchFilters{ExcludedDomains: slices.Clone(filters.ExcludeSites)}
		}
		tools = append(tools, wt)
	}

	if slices.Contains(opts.sources, spec.XAISourceX) {
		xt := responsesTool{
			Type:             toolTypeXSearch,
			AllowedXHandles:  opts.handles,
			ExcludedXHandles: opts.excludeHandles,
		}
		if filters.Freshness != nil {
			const dateLayout = "2006-01-02"
			if !filters.Freshness.After.IsZero() {
				xt.FromDate = filters.Freshness.After.UTC().Format(dateLayout)
			}
			if !filters.Freshness.Before.IsZero() {
				// xAI x_search to_date 为半开区间上界 [from_date, to_date)，故向后推进一天以包含 Before 当日。
				xt.ToDate = filters.Freshness.Before.UTC().AddDate(0, 0, 1).Format(dateLayout)
			}
		}
		tools = append(tools, xt)
	}
	return tools
}

func parseXHandles(raw string) ([]string, error) {
	seen := make(map[string]struct{})
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		h := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(part), "@"))
		if h == "" {
			continue
		}
		if !xHandlePattern.MatchString(h) {
			return nil, core.NewError(core.CodeInvalidArgument, "invalid X handle: expected 1 to 15 letters, digits, or underscores").
				WithProvider(ProviderName).WithNoFallback().WithMsgKey("err.xai_invalid_handle")
		}
		lower := strings.ToLower(h)
		if _, dup := seen[lower]; !dup {
			seen[lower] = struct{}{}
			out = append(out, h)
		}
	}
	if len(out) == 0 {
		return nil, core.NewError(core.CodeInvalidArgument, "xai handle filter must not be empty").
			WithProvider(ProviderName).
			WithNoFallback()
	}
	if len(out) > maxHandleFilters {
		return nil, core.NewError(
			core.CodeInvalidArgument,
			fmt.Sprintf("xAI supports at most %d X handles per filter, got %d", maxHandleFilters, len(out)),
		).WithProvider(ProviderName).WithNoFallback()
	}
	return out, nil
}

func classifyCitationSource(rawURL string) string {
	host := llmwire.ExtractSiteHost(rawURL)
	if host == "x.com" || strings.HasSuffix(host, ".x.com") || host == "twitter.com" || strings.HasSuffix(host, ".twitter.com") {
		return spec.XAISourceX
	}
	return spec.XAISourceWeb
}
