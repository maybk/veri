package router

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"veri/internal/core"
	"veri/internal/spec"
	"veri/internal/textnorm"
	"veri/internal/urlnorm"
)

// Ask 执行综合回答路由（single / auto 链式回退，不做融合），支持三档过滤、引用核查与正文预算截断。
func (r *Router) Ask(ctx context.Context, rawReq *core.AskRequest, sink core.AskSink) (*core.Envelope, error) {
	start := time.Now()
	req, err := r.normalizeAskRequest(rawReq)
	if err != nil {
		se := core.AsError(err)
		return buildAskErrorEnvelope(rawAskQuestion(rawReq), string(core.StrategyAuto), nil, false, nil, nil, start, se), se
	}

	chain, strategy, routeNotes, chainErr := r.selectAskChain(&req)
	if chainErr != nil {
		se := core.AsError(chainErr)
		return buildAskErrorEnvelope(req.Question, string(strategy), nil, false, nil, routeNotes, start, se), se
	}
	if r.logger != nil {
		r.logger.Debug("router.ask",
			"strategy", string(strategy),
			"depth", string(req.Depth),
			"providers", providerNames(chain),
		)
	}

	timeout := r.defaultAskTimeout(req.Depth)
	if req.Timeout > 0 {
		timeout = req.Timeout
	}
	overallCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var (
		reports []core.ProviderReport
		costs   []*core.Cost
		notes   = slices.Clone(routeNotes)
		lastErr *core.Error
		ranAny  bool
		skipped int
	)

	for idx, a := range chain {
		caps, capErr := a.AnswerCapabilities(&req)
		if capErr != nil {
			se := core.AsError(capErr)
			if se.Provider == "" {
				se = se.WithProvider(a.Name())
			}
			lastErr = se
			reports = append(reports, core.ProviderReport{
				Name:   a.Name(),
				Status: core.ProviderStatusError,
				Error:  se.ToErrorInfo(),
			})
			if strategy == core.StrategySingle || !core.ShouldFallback(se) {
				return buildAskErrorEnvelope(req.Question, string(strategy), reports, idx > 0, costs, notes, start, se), se
			}
			continue
		}
		plan := planAskFilters(caps, &req, time.Now())
		if len(plan.unsupported) > 0 {
			skipped++
			dims := formatUnsupportedDims(plan.unsupported)
			if strategy == core.StrategySingle {
				se := r.applyStrictFilterHint(
					core.NewError(
						core.CodeInvalidArgument,
						fmt.Sprintf("answer provider %s does not natively support %s", a.Name(), strings.Join(dims, ", ")),
					).WithProvider(a.Name()).
						WithMsgKey("err.ask_strict_filter_skipped"),
					&req,
					plan.unsupported,
				)
				reports = append(reports, core.ProviderReport{
					Name:     a.Name(),
					Status:   core.ProviderStatusSkipped,
					Degraded: plan.unsupported,
					Error:    se.ToErrorInfo(),
				})
				return buildAskErrorEnvelope(req.Question, string(strategy), reports, idx > 0, costs, notes, start, se), se
			}
			notes = append(notes, fmt.Sprintf("skipped %s under strict filters (%s)", a.Name(), strings.Join(dims, ", ")))
			reports = append(reports, core.ProviderReport{
				Name:     a.Name(),
				Status:   core.ProviderStatusSkipped,
				Degraded: plan.unsupported,
			})
			continue
		}

		ranAny = true
		callStart := time.Now()
		out, callErr := a.Ask(overallCtx, &plan.adapted, sink)
		latency := time.Since(callStart).Milliseconds()

		var repUsage *core.Usage
		var repCost *core.Cost
		var repReqID string
		var repWarnings []string
		if out != nil {
			repUsage = out.Usage.Clone()
			repCost = core.CloneCost(out.Cost)
			repReqID = out.RequestID
			repWarnings = slices.Clone(out.Warnings)
			if repCost != nil {
				costs = append(costs, repCost)
			}
		}
		if callErr == nil && out == nil {
			callErr = core.NewError(core.CodeUpstreamBadResponse, "answer provider returned nil outcome").WithProvider(a.Name())
		}

		if callErr != nil {
			se := core.AsError(callErr)
			if se.Provider == "" {
				se = se.WithProvider(a.Name())
			}
			// 调用方主动取消（如 Ctrl+C / MCP 取消）绝不计入健康熔断故障次数。
			if !isContextCanceled(ctx, callErr) {
				r.health.recordError(spec.RoleAsk, a.Name(), se)
			}
			lastErr = se
			status := core.ProviderStatusError
			if se.Code == core.CodeUpstreamTimeout {
				status = core.ProviderStatusTimeout
			}
			reports = append(reports, core.ProviderReport{
				Name:      a.Name(),
				Status:    status,
				LatencyMS: latency,
				Cost:      repCost,
				Usage:     repUsage,
				Degraded:  plan.degraded,
				Warnings:  repWarnings,
				Error:     se.ToErrorInfo(),
				RequestID: repReqID,
			})
			// 仅在网络中断/超时或已建连响应后缺失用量时标记 usage_unknown，避免 HTTP 502/503/529 未计费回退误报。
			maybeBilled := se.Status == 0 || se.Status < 400 || repReqID != ""
			if repUsage == nil && maybeBilled && (se.Code == core.CodeUpstreamTimeout || se.Code == core.CodeUpstreamUnavailable) {
				notes = append(notes, "usage_unknown")
			}
			if strategy == core.StrategySingle || !core.ShouldFallback(se) || isContextCanceled(ctx, callErr) {
				return buildAskErrorEnvelope(req.Question, string(strategy), reports, idx > 0, costs, notes, start, se), se
			}
			if overallCtx.Err() != nil {
				break
			}
			continue
		}

		r.health.recordSuccess(spec.RoleAsk, a.Name())

		citations := out.Citations
		if citations == nil {
			citations = []core.Citation{}
		}
		auditNotes := auditAskCitations(plan, citations)
		notes = append(notes, auditNotes...)
		notes = append(notes, repWarnings...)
		if repUsage == nil {
			notes = append(notes, "usage_unknown")
		}

		text := textnorm.CleanPlainText(out.Text)
		truncated := out.Truncated
		if req.MaxChars > 0 && textnorm.RuneCount(text) > req.MaxChars {
			text = textnorm.TruncateRunes(text, req.MaxChars)
			truncated = true
			notes = append(notes, fmt.Sprintf("answer text truncated to %d characters budget; full citations preserved", req.MaxChars))
		}

		citedCount := 0
		for _, c := range citations {
			if c.Cited {
				citedCount++
			}
		}
		reports = append(reports, core.ProviderReport{
			Name:      a.Name(),
			Status:    core.ProviderStatusOK,
			Results:   citedCount,
			LatencyMS: latency,
			Cost:      repCost,
			Usage:     repUsage,
			Degraded:  plan.degraded,
			Warnings:  repWarnings,
			RequestID: repReqID,
		})

		env := &core.Envelope{
			Schema: spec.SchemaVersion,
			OK:     true,
			Kind:   spec.KindAsk,
			Query:  req.Question,
			Answer: &core.Answer{
				Text:      text,
				Citations: citations,
				Model:     out.Model,
			},
			Meta: core.Meta{
				Strategy:     string(strategy),
				Providers:    reports,
				FallbackUsed: idx > 0,
				Truncated:    truncated,
				Notes:        dedupStrings(notes),
				Cost:         core.SumCosts(costs),
				DurationMS:   time.Since(start).Milliseconds(),
			},
		}
		return env, nil
	}

	if !ranAny && skipped > 0 {
		var allUnsupported []string
		for _, rep := range reports {
			allUnsupported = append(allUnsupported, rep.Degraded...)
		}
		se := r.applyStrictFilterHint(
			core.NewError(core.CodeInvalidArgument, "all enabled answer providers were skipped under strict filter constraints").
				WithMsgKey("err.ask_strict_filter_skipped"),
			&req,
			dedupStrings(allUnsupported),
		)
		return buildAskErrorEnvelope(req.Question, string(strategy), reports, len(reports) > 1, costs, notes, start, se), se
	}
	if lastErr == nil {
		lastErr = noAnswerProviderError()
	}
	finalErr := summarizeChainFailure("all answer providers failed", reports, lastErr)
	return buildAskErrorEnvelope(req.Question, string(strategy), reports, len(reports) > 1, costs, notes, start, finalErr), finalErr
}

// ValidateAskRequest 校验并归一化综合回答请求参数（不发起上游调用）。
func (r *Router) ValidateAskRequest(rawReq *core.AskRequest) (core.AskRequest, error) {
	return r.normalizeAskRequest(rawReq)
}

func (r *Router) normalizeAskRequest(rawReq *core.AskRequest) (core.AskRequest, error) {
	if rawReq == nil {
		return core.AskRequest{}, core.NewError(core.CodeInvalidArgument, "ask request must not be nil")
	}
	req := *rawReq
	req.Question = strings.TrimSpace(req.Question)
	if req.Question == "" {
		return core.AskRequest{}, core.NewError(core.CodeInvalidArgument, "question must not be empty").
			WithMsgKey("err.empty_question")
	}
	if n := textnorm.RuneCount(req.Question); n > spec.MaxAskQuestionRunes {
		return core.AskRequest{}, core.NewError(
			core.CodeInvalidArgument,
			fmt.Sprintf("question length %d exceeds maximum %d characters", n, spec.MaxAskQuestionRunes),
		).WithMsgKey("err.question_too_long").
			WithParam("len", fmt.Sprintf("%d", n)).
			WithParam("max", fmt.Sprintf("%d", spec.MaxAskQuestionRunes))
	}

	depth, err := core.ParseAskDepth(string(req.Depth))
	if err != nil {
		return core.AskRequest{}, err
	}
	if strings.TrimSpace(string(req.Depth)) == "" && r.opts.DefaultAskDepth != "" {
		depth = r.opts.DefaultAskDepth
	}
	req.Depth = depth

	if r.opts.AskStrictFilters {
		req.StrictFilters = true
	}
	if req.MaxChars < 0 {
		return core.AskRequest{}, core.NewError(core.CodeInvalidArgument, "max_chars must be >= 0").
			WithMsgKey("err.invalid_max_chars")
	}
	if req.Timeout < 0 {
		return core.AskRequest{}, core.NewError(core.CodeInvalidArgument, "timeout must be >= 0").
			WithMsgKey("err.invalid_timeout")
	}
	if req.MaxChars == 0 {
		req.MaxChars = r.opts.AskMaxChars
	}
	req.Providers = cleanProviderKeys(req.Providers)
	req.Options = spec.NormalizeOptions(req.Options)
	req.Filters = core.Filters{
		Sites:        urlnorm.CleanDomainFilters(req.Filters.Sites),
		ExcludeSites: urlnorm.CleanDomainFilters(req.Filters.ExcludeSites),
		Freshness:    req.Filters.Freshness,
	}
	return req, nil
}

func (r *Router) selectAskChain(req *core.AskRequest) ([]core.Answerer, core.Strategy, []string, error) {
	strategy := core.StrategyAuto
	if len(req.Providers) == 1 {
		strategy = core.StrategySingle
	}
	explicit := len(req.Providers) > 0
	var (
		chain []core.Answerer
		notes []string
		err   error
	)
	if explicit {
		chain, err = r.resolveAnswerers(req.Providers, len(req.Providers) == 1)
		if err != nil {
			return nil, strategy, nil, err
		}
	} else if target, keys, ok := inferProviderFromOptions(req.Options, spec.RoleAsk); ok {
		a, enabled := r.answerers[canonicalProviderKey(target)]
		if !enabled {
			return nil, strategy, nil, inferredProviderDisabledError("answer", target, keys)
		}
		strategy = core.StrategySingle
		chain = []core.Answerer{a}
		notes = []string{fmt.Sprintf("auto-routed to %s based on option(s): %s", target, strings.Join(keys, ", "))}
		return chain, strategy, notes, nil
	} else if len(r.opts.AnswerProvidersGlobal) > 0 && isNonChineseQuery(req.Question, nil) {
		chain, _ = r.resolveAnswerers(r.opts.AnswerProvidersGlobal, false)
		if len(chain) == 0 {
			chain, _ = r.resolveAnswerers(r.opts.AnswerProviders, false)
		}
	} else {
		chain, _ = r.resolveAnswerers(r.opts.AnswerProviders, false)
	}

	if len(chain) == 0 {
		if explicit {
			return nil, strategy, nil, requestedProvidersUnavailableError("answer", req.Providers)
		}
		return nil, strategy, nil, noAnswerProviderError()
	}
	if !explicit {
		chain = orderByHealth(r.health, spec.RoleAsk, chain)
	}
	return chain, strategy, notes, nil
}

func (r *Router) resolveAnswerers(names []string, strictSingle bool) ([]core.Answerer, error) {
	var chain []core.Answerer
	seen := make(map[string]struct{}, len(names))
	for _, rawName := range names {
		name := canonicalProviderKey(rawName)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		if a, ok := r.answerers[name]; ok {
			chain = append(chain, a)
			continue
		}
		if strictSingle {
			return nil, requestedProviderUnavailableError("answer", name)
		}
	}
	return chain, nil
}

func (r *Router) defaultAskTimeout(depth core.AskDepth) time.Duration {
	if depth == core.AskDepthDeep {
		if r.opts.AskDeepTimeout > 0 {
			return r.opts.AskDeepTimeout
		}
		return spec.DefaultAnswerDeepTimeout
	}
	if r.opts.AskTimeout > 0 {
		return r.opts.AskTimeout
	}
	return spec.DefaultAnswerTimeout
}

func rawAskQuestion(req *core.AskRequest) string {
	if req == nil {
		return ""
	}
	return strings.TrimSpace(req.Question)
}

func buildAskErrorEnvelope(
	question string,
	strategy string,
	reports []core.ProviderReport,
	fallbackUsed bool,
	costs []*core.Cost,
	notes []string,
	start time.Time,
	se *core.Error,
) *core.Envelope {
	if reports == nil {
		reports = []core.ProviderReport{}
	}
	return &core.Envelope{
		Schema: spec.SchemaVersion,
		OK:     false,
		Kind:   spec.KindAsk,
		Query:  question,
		Meta: core.Meta{
			Strategy:     strategy,
			Providers:    reports,
			FallbackUsed: fallbackUsed,
			Notes:        dedupStrings(notes),
			Cost:         core.SumCosts(costs),
			DurationMS:   time.Since(start).Milliseconds(),
		},
		Error: se.ToErrorInfo(),
	}
}

func dedupStrings(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, s := range items {
		if s == "" {
			continue
		}
		if _, dup := seen[s]; !dup {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isContextCanceled(ctx context.Context, err error) bool {
	return (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) || errors.Is(err, context.Canceled)
}

func formatUnsupportedDims(unsupported []string) []string {
	dims := make([]string, 0, len(unsupported))
	for _, tag := range unsupported {
		dims = append(dims, strings.TrimPrefix(tag, "unsupported:"))
	}
	return dedupStrings(dims)
}

func (r *Router) applyStrictFilterHint(se *core.Error, req *core.AskRequest, unsupported []string) *core.Error {
	var capable []string
	for _, name := range r.EnabledAnswerers() {
		a, ok := r.answerers[canonicalProviderKey(name)]
		if !ok {
			continue
		}
		caps, capErr := a.AnswerCapabilities(req)
		if capErr != nil {
			continue
		}
		plan := planAskFilters(caps, req, time.Now())
		if len(plan.unsupported) == 0 && !slices.Contains(capable, a.Name()) {
			capable = append(capable, a.Name())
		}
	}
	dims := formatUnsupportedDims(unsupported)
	if len(capable) > 0 {
		providers := strings.Join(capable, ", ")
		return se.WithHint(fmt.Sprintf("Disable --strict to allow prompt constraints, or switch to a natively capable enabled provider (%s).", providers)).
			WithHintKey("hint.ask_strict_filter_capable").
			WithParam("providers", providers)
	}
	if len(dims) > 0 {
		dimList := strings.Join(dims, ", ")
		return se.WithHint(fmt.Sprintf("Disable --strict to allow prompt constraints for %s, or select a provider/option that natively supports these filters.", dimList)).
			WithHintKey("hint.ask_strict_filter_dims").
			WithParam("dims", dimList)
	}
	return se.WithHint("Disable --strict to allow prompt constraints, or select a provider/option that natively supports these filters.").
		WithHintKey("hint.ask_strict_filter_skipped")
}
