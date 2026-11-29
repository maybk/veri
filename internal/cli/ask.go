package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"veri/clikit/i18n"
	"veri/clikit/redact"
	"veri/clikit/term"
	"veri/internal/core"
	"veri/internal/render"
	"veri/internal/spec"
	"veri/internal/textnorm"
)

const maxAskProgressWidth = 76

type askFlags struct {
	depth        string
	providers    []string
	sites        []string
	excludeSites []string
	freshness    string
	strict       bool
	format       string
	jsonOut      bool
	maxChars     int
	timeout      time.Duration
	opts         []string
}

func bindAskFlags(fs *pflag.FlagSet, af *askFlags, cat i18n.Catalog) {
	fs.StringVar(&af.depth, "depth", "", cat.T("ask.flag.depth"))
	fs.StringSliceVarP(&af.providers, "provider", "p", nil, cat.T("ask.flag.provider"))
	fs.StringArrayVarP(&af.sites, "site", "s", nil, cat.T("ask.flag.site"))
	fs.StringArrayVarP(&af.excludeSites, "exclude-site", "x", nil, cat.T("ask.flag.exclude_site"))
	fs.StringVarP(&af.freshness, "freshness", "t", "", cat.T("ask.flag.freshness"))
	fs.BoolVar(&af.strict, "strict", false, cat.T("ask.flag.strict"))
	fs.StringVar(&af.format, "format", spec.FormatMarkdown, cat.T("ask.flag.format"))
	fs.BoolVar(&af.jsonOut, "json", false, cat.T("ask.flag.json"))
	fs.IntVar(&af.maxChars, "max-chars", 0, cat.T("ask.flag.max_chars"))
	fs.DurationVar(&af.timeout, "timeout", 0, cat.T("ask.flag.timeout"))
	fs.StringArrayVarP(&af.opts, "opt", "o", nil, cat.T("ask.flag.opt"))

	setFlagDisplayDefault(fs, "depth", string(core.AskDepthQuick))
	setFlagDisplayDefault(fs, "timeout", spec.DefaultAnswerTimeout.String())
}

func newAskCmd(rt *runtimeEnv) *cobra.Command {
	var af askFlags
	cmd := &cobra.Command{
		Use:     "ask <question...>",
		GroupID: groupQuery,
		Short:   rt.cat.T("ask.short"),
		Example: rt.cat.T("ask.example"),
		Args:    requireMinArgs(1, "err.missing_ask_question", "hint.missing_ask_question"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAskCommand(cmd.Context(), cmd.Flags(), rt, af, args)
		},
	}
	bindAskFlags(cmd.Flags(), &af, rt.cat)
	return cmd
}

func runAskCommand(ctx context.Context, fs *pflag.FlagSet, rt *runtimeEnv, af askFlags, args []string) error {
	rt.cmdKind = spec.KindAsk
	question := strings.Join(args, " ")

	outFormat, fmtConflictErr := resolveCLIFormat(fs, af.format, af.jsonOut)
	if fmtConflictErr != nil {
		return handleCommandError(rt, false, spec.KindAsk, question, nil, fmtConflictErr)
	}
	if err := render.ValidateAskFormat(outFormat); err != nil {
		return handleCommandError(rt, false, spec.KindAsk, question, nil, err)
	}
	asJSON := outFormat == spec.FormatJSON

	if containsApparentSecret(args) {
		se := core.NewError(core.CodeInvalidArgument, "refusing to send an apparent API key or token as a question").
			WithHint("To save an API key, run `veri key set <provider>`.").
			WithI18n("err.secret_as_question", "hint.secret_as_query")
		return handleCommandError(rt, asJSON, spec.KindAsk, "", nil, se)
	}

	var depth core.AskDepth
	if strings.TrimSpace(af.depth) != "" {
		var dErr error
		depth, dErr = core.ParseAskDepth(af.depth)
		if dErr != nil {
			return handleCommandError(rt, asJSON, spec.KindAsk, question, nil, dErr)
		}
	}
	optMap, err := parseKeyValueOptions(af.opts)
	if err != nil {
		return handleCommandError(rt, asJSON, spec.KindAsk, question, nil, err)
	}
	fresh, err := core.ParseFreshness(af.freshness, time.Now())
	if err != nil {
		return handleCommandError(rt, asJSON, spec.KindAsk, question, nil, err)
	}
	providers, err := validateProviderFlags(af.providers, fs != nil && fs.Changed("provider"), spec.RoleAsk)
	if err != nil {
		return handleCommandError(rt, asJSON, spec.KindAsk, question, nil, err)
	}

	application, err := rt.loadApp()
	if err != nil {
		return handleCommandError(rt, asJSON, spec.KindAsk, question, nil, err)
	}

	req := &core.AskRequest{
		Question:      question,
		Depth:         depth,
		StrictFilters: af.strict,
		Providers:     providers,
		MaxChars:      af.maxChars,
		Timeout:       af.timeout,
		Options:       optMap,
		Filters: core.Filters{
			Sites:        cleanList(af.sites),
			ExcludeSites: cleanList(af.excludeSites),
			Freshness:    fresh,
		},
	}

	sink, finishProgress := buildAskProgressSink(rt, asJSON)
	env, askErr := application.Ask(ctx, req, sink)
	finishProgress()
	if askErr != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return ctx.Err()
		}
		return handleCommandError(rt, asJSON, spec.KindAsk, req.Question, env, askErr)
	}

	if !rt.flags.quiet && !asJSON {
		emitAskStderrSummary(rt, env)
		emitAskStderrNotes(rt, env)
	}

	pal := render.DetectPaletteWithEnv(rt.stdout, rt.flags.noColor, rt.getenv)
	rendered, fmtErr := render.FormatAsk(env, outFormat, pal)
	if fmtErr != nil {
		return fmtErr
	}
	_, _ = fmt.Fprint(rt.stdout, rendered)
	return nil
}

func containsApparentSecret(args []string) bool {
	for _, arg := range args {
		if redact.LooksLikeSecret(arg) {
			return true
		}
		for tok := range strings.FieldsSeq(arg) {
			if redact.LooksLikeSecret(strings.Trim(tok, `"'()[]{}<>,;:.!?`)) {
				return true
			}
		}
	}
	return false
}

type cliAskProgressSink struct {
	rt        *runtimeEnv
	mu        sync.Mutex
	lastWidth int
}

func buildAskProgressSink(rt *runtimeEnv, asJSON bool) (core.AskSink, func()) {
	if asJSON || rt.flags.quiet || !term.IsTerminal(rt.stderr) {
		return nil, func() {}
	}
	if rt.getenv != nil && strings.EqualFold(strings.TrimSpace(rt.getenv("TERM")), "dumb") {
		return nil, func() {}
	}
	s := &cliAskProgressSink{rt: rt}
	return s, s.finish
}

func (s *cliAskProgressSink) Progress(stage core.AskStage, detail string) {
	msg := formatAskProgressText(s.rt.cat, stage, detail)
	if msg == "" {
		return
	}
	msg = truncateDisplayWidth(msg, maxAskProgressWidth)
	w := term.DisplayWidth(msg)
	s.mu.Lock()
	defer s.mu.Unlock()
	pad := ""
	if s.lastWidth > w {
		pad = strings.Repeat(" ", s.lastWidth-w)
	}
	_, _ = fmt.Fprintf(s.rt.stderr, "\r%s%s", msg, pad)
	s.lastWidth = w
}

func (s *cliAskProgressSink) finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastWidth == 0 {
		return
	}
	_, _ = fmt.Fprintf(s.rt.stderr, "\r%s\r", strings.Repeat(" ", s.lastWidth))
	s.lastWidth = 0
}

func truncateDisplayWidth(s string, maxCols int) string {
	if maxCols <= 0 || term.DisplayWidth(s) <= maxCols {
		return s
	}
	const ellipsis = "…"
	budget := maxCols - term.DisplayWidth(ellipsis)
	if budget <= 0 {
		return ellipsis
	}
	var b strings.Builder
	cols := 0
	for _, r := range s {
		rw := term.DisplayWidth(string(r))
		if cols+rw > budget {
			break
		}
		b.WriteRune(r)
		cols += rw
	}
	b.WriteString(ellipsis)
	return b.String()
}

func formatAskProgressText(cat i18n.Catalog, stage core.AskStage, detail string) string {
	clean := textnorm.CleanInline(detail)
	switch stage {
	case core.AskStageSearching:
		if clean != "" {
			return cat.T("ask.progress.searching_detail", "detail", clean)
		}
		return cat.T("ask.progress.searching")
	case core.AskStageReading:
		if clean != "" {
			return cat.T("ask.progress.reading_detail", "detail", clean)
		}
		return cat.T("ask.progress.reading")
	case core.AskStageThinking:
		if clean != "" {
			return cat.T("ask.progress.thinking_detail", "detail", clean)
		}
		return cat.T("ask.progress.thinking")
	case core.AskStageAnswering:
		return cat.T("ask.progress.answering")
	default:
		return ""
	}
}

func emitAskStderrSummary(rt *runtimeEnv, env *core.Envelope) {
	if env == nil || env.Answer == nil {
		return
	}
	var parts []string
	var activeRep *core.ProviderReport
	for i := range env.Meta.Providers {
		if env.Meta.Providers[i].Status == core.ProviderStatusOK {
			activeRep = &env.Meta.Providers[i]
			break
		}
	}
	if activeRep != nil {
		label := activeRep.Name
		if env.Answer.Model != "" {
			label += "/" + env.Answer.Model
		}
		parts = append(parts, label)
	} else if env.Answer.Model != "" {
		parts = append(parts, env.Answer.Model)
	}

	secs := float64(env.Meta.DurationMS) / 1000.0
	parts = append(parts, fmt.Sprintf("%.1fs", secs))

	if activeRep != nil && activeRep.Usage != nil && activeRep.Usage.HasData() {
		parts = append(parts, formatAskUsageSummary(rt.cat, activeRep.Usage))
	}
	if costStr := core.FormatCosts(env.Meta.Cost); costStr != "" {
		parts = append(parts, costStr)
	}
	if len(parts) > 0 {
		_, _ = fmt.Fprintln(rt.stderr, rt.cat.T("ask.summary.line", "meta", strings.Join(parts, " · ")))
	}
}

func formatAskUsageSummary(cat i18n.Catalog, u *core.Usage) string {
	inStr := strconv.FormatInt(u.InputTokens, 10)
	outStr := strconv.FormatInt(u.OutputTokens, 10)
	switch {
	case u.ReasoningTokens > 0 && u.CachedTokens > 0:
		return cat.T("ask.summary.tokens_full",
			"in", inStr,
			"out", outStr,
			"reasoning", strconv.FormatInt(u.ReasoningTokens, 10),
			"cached", strconv.FormatInt(u.CachedTokens, 10),
		)
	case u.ReasoningTokens > 0:
		return cat.T("ask.summary.tokens_reasoning",
			"in", inStr,
			"out", outStr,
			"reasoning", strconv.FormatInt(u.ReasoningTokens, 10),
		)
	case u.CachedTokens > 0:
		return cat.T("ask.summary.tokens_cached",
			"in", inStr,
			"out", outStr,
			"cached", strconv.FormatInt(u.CachedTokens, 10),
		)
	default:
		return cat.T("ask.summary.tokens", "in", inStr, "out", outStr)
	}
}

func emitAskStderrNotes(rt *runtimeEnv, env *core.Envelope) {
	if env == nil {
		return
	}
	if env.Meta.FallbackUsed {
		if chain := formatFallbackChain(env.Meta.Providers); chain != "" {
			_, _ = fmt.Fprintln(rt.stderr, rt.cat.T("note.fallback", "chain", chain))
		}
	}
	for _, n := range env.Meta.Notes {
		if localized := localizeAskNote(rt.cat, n); localized != "" {
			_, _ = fmt.Fprintln(rt.stderr, localized)
			continue
		}
		_, _ = fmt.Fprintln(rt.stderr, rt.cat.T("note.item", "text", n))
	}
}

func localizeAskNote(cat i18n.Catalog, raw string) string {
	if localized := localizeRouteNote(cat, raw); localized != "" {
		return localized
	}
	switch {
	case raw == spec.AskNoteNoSources:
		return cat.T("ask.note.no_sources")
	case raw == "usage_unknown":
		return cat.T("ask.note.usage_unknown")
	case raw == "freshness constraint applied via prompt; upstream does not return source publication dates to verify":
		return cat.T("ask.note.freshness_unverifiable")
	case strings.HasPrefix(raw, "prompt constraints applied (not strict filtering): "):
		dims := strings.TrimPrefix(raw, "prompt constraints applied (not strict filtering): ")
		return cat.T("ask.note.prompt_constraints", "filters", dims)
	case strings.HasPrefix(raw, "answer text truncated to ") && strings.HasSuffix(raw, " characters budget; full citations preserved"):
		mid := strings.TrimPrefix(raw, "answer text truncated to ")
		mid = strings.TrimSuffix(mid, " characters budget; full citations preserved")
		return cat.T("ask.note.truncated", "max", mid)
	case strings.HasSuffix(raw, " cited source(s) fell outside prompt constraints (marked out_of_scope)"):
		cnt := strings.TrimSuffix(raw, " cited source(s) fell outside prompt constraints (marked out_of_scope)")
		return cat.T("ask.note.cited_out_of_scope", "count", cnt)
	case strings.HasSuffix(raw, " consulted source(s) fell outside prompt constraints (marked out_of_scope)"):
		cnt := strings.TrimSuffix(raw, " consulted source(s) fell outside prompt constraints (marked out_of_scope)")
		return cat.T("ask.note.consulted_out_of_scope", "count", cnt)
	case strings.HasPrefix(raw, "skipped ") && strings.Contains(raw, " under strict filters (") && strings.HasSuffix(raw, ")"):
		body := strings.TrimPrefix(raw, "skipped ")
		prov, rest, ok := strings.Cut(body, " under strict filters (")
		if ok {
			return cat.T("ask.note.strict_skipped", "provider", prov, "filters", strings.TrimSuffix(rest, ")"))
		}
	}
	return ""
}
