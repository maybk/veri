package router

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"veri/internal/core"
	"veri/internal/spec"
)

type fakeAnswerer struct {
	name    string
	caps    core.AnswerCaps
	capErr  error
	fn      func(ctx context.Context, req *core.AskRequest, sink core.AskSink) (*core.AskOutcome, error)
	lastReq *core.AskRequest
	calls   int
}

func (f *fakeAnswerer) Name() string                    { return f.name }
func (f *fakeAnswerer) Capabilities() core.Capabilities { return core.Capabilities{} }
func (f *fakeAnswerer) AnswerCapabilities(_ *core.AskRequest) (core.AnswerCaps, error) {
	return f.caps, f.capErr
}
func (f *fakeAnswerer) Ask(ctx context.Context, req *core.AskRequest, sink core.AskSink) (*core.AskOutcome, error) {
	f.calls++
	cp := *req
	f.lastReq = &cp
	return f.fn(ctx, req, sink)
}

func TestRouterAskFallbackPolicyNoFallbackAndTruncation(t *testing.T) {
	// 1. 明确未受理的请求自动回退至下一源。
	p1 := &fakeAnswerer{
		name: "p1",
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return nil, core.NewError(core.CodeUpstreamUnavailable, "service unavailable").WithProvider("p1").WithStatus(503)
		},
	}
	p2 := &fakeAnswerer{
		name: "p2",
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{
				Text:      "Answer from backup provider with enough text to test truncation.",
				Citations: []core.Citation{{Index: 1, URL: "https://go.dev/doc", Title: "Go Docs", Cited: true}},
				Usage:     &core.Usage{InputTokens: 300, OutputTokens: 80},
				Cost:      &core.Cost{Currency: core.CurrencyUSD, Micros: 12000},
				Model:     "m2",
			}, nil
		},
	}
	r := New(Options{AnswerProviders: []string{"p1", "p2"}, AskMaxChars: 24}, []core.Provider{p1, p2})
	env, err := r.Ask(t.Context(), &core.AskRequest{Question: "test question"}, nil)
	if err != nil || !env.OK || !env.Meta.FallbackUsed || !env.Meta.Truncated {
		t.Fatalf("expected fallback + truncation success, env=%+v err=%v", env, err)
	}
	if len(env.Meta.Providers) != 2 || env.Meta.Providers[0].Usage != nil {
		t.Fatalf("expected first failed provider without usage, got %+v", env.Meta.Providers)
	}
	if len(env.Answer.Citations) != 1 || env.Meta.Cost[0].Micros != 12000 {
		t.Fatalf("expected full citations and cost preserved, got answer=%+v cost=%+v", env.Answer, env.Meta.Cost)
	}

	// 2. 内容安全拒答（CodeBlockedByPolicy）绝不回退
	pRefuse := &fakeAnswerer{
		name: "refuse",
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{Usage: &core.Usage{InputTokens: 100}}, core.NewError(core.CodeBlockedByPolicy, "refused").WithProvider("refuse")
		},
	}
	pBackup := &fakeAnswerer{
		name: "backup",
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{Text: "should not run"}, nil
		},
	}
	r2 := New(Options{AnswerProviders: []string{"refuse", "backup"}}, []core.Provider{pRefuse, pBackup})
	env2, err2 := r2.Ask(t.Context(), &core.AskRequest{Question: "blocked"}, nil)
	if core.AsError(err2).Code != core.CodeBlockedByPolicy || pBackup.calls != 0 || env2.OK {
		t.Fatalf("blocked_by_policy must not fallback, calls=%d err=%v", pBackup.calls, err2)
	}

	// 3. AnswerCapabilities 返回 NoFallback 参数错误时，在 --strict 下立即失败（绝不静默跳过或回退至下一源）
	pBadCap := &fakeAnswerer{
		name:   "badcap",
		capErr: core.NewError(core.CodeInvalidArgument, "invalid xai.sources").WithProvider("badcap").WithNoFallback(),
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			t.Fatal("Ask must not run when AnswerCapabilities fails")
			return nil, nil
		},
	}
	r3 := New(Options{AnswerProviders: []string{"badcap", "backup"}}, []core.Provider{pBadCap, pBackup})
	env3, err3 := r3.Ask(t.Context(), &core.AskRequest{
		Question:      "test cap err",
		StrictFilters: true,
		Filters:       core.Filters{Sites: []string{"go.dev"}},
	}, nil)
	se3 := core.AsError(err3)
	if env3.OK || se3.Code != core.CodeInvalidArgument || !strings.Contains(se3.Message, "invalid xai.sources") || pBackup.calls != 0 {
		t.Fatalf("NoFallback AnswerCapabilities error must fail fast without fallback: env=%+v err=%+v backupCalls=%d", env3, se3, pBackup.calls)
	}
}

func TestRouterAskThreeTierFiltersAndCitationAudit(t *testing.T) {
	now := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	fresh, err := core.ParseFreshness("7d", now)
	if err != nil {
		t.Fatal(err)
	}
	inRange := time.Date(2026, 11, 24, 16, 0, 0, 0, time.UTC)
	tooOld := time.Date(2026, 11, 10, 16, 0, 0, 0, time.UTC)

	// 1. 提示约束档：不支持原生过滤的源收到约束块，回答后越界引用标 out_of_scope（不删除）
	pPrompt := &fakeAnswerer{
		name: "prompt_src",
		caps: core.AnswerCaps{Freshness: core.TimeNone, PublishedDates: true},
		fn: func(_ context.Context, req *core.AskRequest, _ core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{
				Text: "Summary [1][2]",
				Citations: []core.Citation{
					{Index: 1, URL: "https://www.ithome.com/news/1", Published: &inRange, Cited: true},
					{Index: 2, URL: "https://other.org/old", Published: &tooOld, Cited: true},
					{Index: 0, URL: "https://www.ithome.com/old", Published: &tooOld, Cited: false},
				},
				Usage: &core.Usage{InputTokens: 100, OutputTokens: 20},
			}, nil
		},
	}
	r := New(Options{AnswerProviders: []string{"prompt_src"}}, []core.Provider{pPrompt})
	env, err := r.Ask(t.Context(), &core.AskRequest{
		Question: "AI coding news",
		Filters: core.Filters{
			Sites:     []string{"ithome.com"},
			Freshness: fresh,
		},
	}, nil)
	if err != nil || !env.OK {
		t.Fatalf("expected prompt-constraint ask to succeed, err=%v", err)
	}
	if !strings.Contains(pPrompt.lastReq.Question, "[Search constraints from the user]") ||
		!strings.Contains(pPrompt.lastReq.Question, "2026-11-21") ||
		!strings.Contains(pPrompt.lastReq.Question, "ithome.com") ||
		!strings.Contains(pPrompt.lastReq.Question, "state that directly instead of citing out-of-scope sources") {
		t.Fatalf("expected constraint block appended to question, got %q", pPrompt.lastReq.Question)
	}
	if len(pPrompt.lastReq.Filters.Sites) != 0 || pPrompt.lastReq.Filters.Freshness != nil {
		t.Fatalf("prompt-emulated filters should be stripped from adapted Filters: %+v", pPrompt.lastReq.Filters)
	}
	if env.Query != "AI coding news" {
		t.Fatalf("envelope query must keep original question without constraint block, got %q", env.Query)
	}
	if len(env.Answer.Citations) != 3 {
		t.Fatalf("audit must never delete citations, got %+v", env.Answer.Citations)
	}
	if env.Answer.Citations[0].OutOfScope || !env.Answer.Citations[1].OutOfScope || !env.Answer.Citations[2].OutOfScope {
		t.Fatalf("unexpected out_of_scope flags: %+v", env.Answer.Citations)
	}
	if len(env.Meta.Providers[0].Degraded) != 2 {
		t.Fatalf("expected sites:prompt and freshness:prompt degraded, got %v", env.Meta.Providers[0].Degraded)
	}

	// 2. 严格模式：不支持原生过滤的源跳过，回退到原生支持的源
	pNative := &fakeAnswerer{
		name: "native_src",
		caps: core.AnswerCaps{Sites: 5, Freshness: core.TimeAbsolute, PublishedDates: false},
		fn: func(_ context.Context, req *core.AskRequest, _ core.AskSink) (*core.AskOutcome, error) {
			if len(req.Filters.Sites) != 1 || req.Filters.Freshness == nil {
				t.Errorf("expected native filters forwarded, got %+v", req.Filters)
			}
			return &core.AskOutcome{Text: "Native ok", Usage: &core.Usage{InputTokens: 50, OutputTokens: 10}}, nil
		},
	}
	rStrict := New(Options{AnswerProviders: []string{"prompt_src", "native_src"}}, []core.Provider{pPrompt, pNative})
	envStrict, err := rStrict.Ask(t.Context(), &core.AskRequest{
		Question:      "AI coding news",
		StrictFilters: true,
		Filters:       core.Filters{Sites: []string{"ithome.com"}, Freshness: fresh},
	}, nil)
	if err != nil || !envStrict.OK || len(envStrict.Meta.Providers) != 2 || envStrict.Meta.Providers[0].Status != core.ProviderStatusSkipped {
		t.Fatalf("expected strict mode to skip prompt_src and succeed on native_src, env=%+v err=%v", envStrict, err)
	}

	// 3. 严格模式全部跳过 -> CodeInvalidArgument
	rAllSkip := New(Options{AnswerProviders: []string{"prompt_src"}}, []core.Provider{pPrompt})
	_, err = rAllSkip.Ask(t.Context(), &core.AskRequest{
		Question:      "AI coding news",
		StrictFilters: true,
		Filters:       core.Filters{Freshness: fresh},
	}, nil)
	if core.AsError(err).Code != core.CodeInvalidArgument {
		t.Fatalf("expected all-skipped strict ask -> invalid_argument, got %v", err)
	}
}

func TestRouterAskNoFallbackCancelHealthAndSitePaths(t *testing.T) {
	// 1. NoFallback 错误（例如非法 -o 选项）在 auto 链中绝不回退至第二个 Provider。
	pBadOpt := &fakeAnswerer{
		name: "p_opt",
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return nil, core.NewError(core.CodeInvalidArgument, "invalid option").WithProvider("p_opt").WithNoFallback()
		},
	}
	pSecond := &fakeAnswerer{
		name: "p_second",
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{Text: "should not run"}, nil
		},
	}
	rNoFb := New(Options{AnswerProviders: []string{"p_opt", "p_second"}}, []core.Provider{pBadOpt, pSecond})
	_, err := rNoFb.Ask(t.Context(), &core.AskRequest{Question: "q"}, nil)
	if core.AsError(err).Code != core.CodeInvalidArgument || pSecond.calls != 0 {
		t.Fatalf("NoFallback error must not fallback: secondCalls=%d err=%v", pSecond.calls, err)
	}

	// 2. context.Canceled 绝不计入健康熔断器：连续取消 5 次后正常请求仍直接命中首选源。
	var cancelCount int
	pPrimary := &fakeAnswerer{
		name: "primary",
		fn: func(ctx context.Context, _ *core.AskRequest, _ core.AskSink) (*core.AskOutcome, error) {
			if ctx.Err() != nil {
				cancelCount++
				return nil, ctx.Err()
			}
			return &core.AskOutcome{Text: "Healthy primary", Usage: &core.Usage{InputTokens: 10, OutputTokens: 5}}, nil
		},
	}
	pBackup := &fakeAnswerer{
		name: "backup",
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{Text: "Backup"}, nil
		},
	}
	rHealth := New(Options{AnswerProviders: []string{"primary", "backup"}}, []core.Provider{pPrimary, pBackup})
	for range 5 {
		cctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, _ = rHealth.Ask(cctx, &core.AskRequest{Question: "canceled"}, nil)
	}
	envOK, err := rHealth.Ask(t.Context(), &core.AskRequest{Question: "normal"}, nil)
	if err != nil || !envOK.OK || envOK.Answer.Text != "Healthy primary" || pBackup.calls != 0 || cancelCount != 5 {
		t.Fatalf("cancellations must not trip circuit breaker: env=%+v err=%v backupCalls=%d cancelCount=%d", envOK, err, pBackup.calls, cancelCount)
	}

	// 3. AnswerCaps.SitePaths=true 允许带路径的站点过滤走原生，不降级；false 时必须降级或 --strict 跳过并给出动态提示。
	pPathNative := &fakeAnswerer{
		name: "path_native",
		caps: core.AnswerCaps{Sites: 10, SitePaths: true},
		fn: func(_ context.Context, req *core.AskRequest, _ core.AskSink) (*core.AskOutcome, error) {
			if len(req.Filters.Sites) != 1 || req.Filters.Sites[0] != "go.dev/doc" {
				t.Errorf("expected path site forwarded natively, got %v", req.Filters.Sites)
			}
			return &core.AskOutcome{Text: "Path native ok", Usage: &core.Usage{InputTokens: 10, OutputTokens: 5}}, nil
		},
	}
	pHostOnly := &fakeAnswerer{
		name: "host_only",
		caps: core.AnswerCaps{Sites: 5, SitePaths: false},
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{Text: "Host only"}, nil
		},
	}
	rPath := New(Options{AnswerProviders: []string{"path_native"}}, []core.Provider{pPathNative})
	envPath, err := rPath.Ask(t.Context(), &core.AskRequest{
		Question:      "go docs",
		StrictFilters: true,
		Filters:       core.Filters{Sites: []string{"go.dev/doc"}},
	}, nil)
	if err != nil || !envPath.OK || len(envPath.Meta.Providers[0].Degraded) != 0 {
		t.Fatalf("SitePaths=true should support path filter natively, env=%+v err=%v", envPath, err)
	}

	// 仅指定 host_only 且 --strict，但池里还有 path_native -> 动态提示应包含 path_native
	rHint := New(Options{AnswerProviders: []string{"host_only", "path_native"}}, []core.Provider{pHostOnly, pPathNative})
	_, err = rHint.Ask(t.Context(), &core.AskRequest{
		Question:      "go docs",
		Providers:     []string{"host_only"},
		StrictFilters: true,
		Filters:       core.Filters{Sites: []string{"go.dev/doc"}},
	}, nil)
	se := core.AsError(err)
	if se.Code != core.CodeInvalidArgument || !strings.Contains(se.Hint, "path_native") {
		t.Fatalf("expected dynamic strict hint naming path_native, got %+v", se)
	}
}

func TestRouterAskLanguageAwareGlobalChain(t *testing.T) {
	pDS := &fakeAnswerer{
		name: spec.ProviderDeepSeek,
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{Text: "from deepseek"}, nil
		},
	}
	pXAI := &fakeAnswerer{
		name: spec.ProviderXAI,
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{Text: "from xai"}, nil
		},
	}

	// 1. 默认配置下：中文走 deepseek，英文/日文走 xai，且 ActiveAskChainGlobal 返回 ["xai", "deepseek"]。
	rDef := New(Options{}, []core.Provider{pDS, pXAI})
	if got := rDef.ActiveAskChainGlobal(); !slices.Equal(got, []string{spec.ProviderXAI, spec.ProviderDeepSeek}) {
		t.Fatalf("ActiveAskChainGlobal() = %v, want [xai deepseek]", got)
	}
	envZH, err := rDef.Ask(t.Context(), &core.AskRequest{Question: "Go 1.27 有哪些新特性？"}, nil)
	if err != nil || !envZH.OK || envZH.Answer.Text != "from deepseek" {
		t.Fatalf("Chinese question should route to deepseek first: env=%+v err=%v", envZH, err)
	}
	envEN, err := rDef.Ask(t.Context(), &core.AskRequest{Question: "What is new in Go 1.27?"}, nil)
	if err != nil || !envEN.OK || envEN.Answer.Text != "from xai" {
		t.Fatalf("English question should route to xai first: env=%+v err=%v", envEN, err)
	}
	envJA, err := rDef.Ask(t.Context(), &core.AskRequest{Question: "Go 1.27 の新機能は何ですか"}, nil)
	if err != nil || !envJA.OK || envJA.Answer.Text != "from xai" {
		t.Fatalf("Japanese question should route to xai first: env=%+v err=%v", envJA, err)
	}

	// 2. 显式 -p 与单厂商 -o 均优先于非中文分链。
	envExplicit, err := rDef.Ask(t.Context(), &core.AskRequest{
		Question:  "What is new in Go 1.27?",
		Providers: []string{spec.ProviderDeepSeek},
	}, nil)
	if err != nil || !envExplicit.OK || envExplicit.Answer.Text != "from deepseek" {
		t.Fatalf("explicit -p deepseek must override global chain: env=%+v err=%v", envExplicit, err)
	}
	envOpt, err := rDef.Ask(t.Context(), &core.AskRequest{
		Question: "What is new in Go 1.27?",
		Options:  map[string]string{spec.OptDeepSeekEffort: spec.DeepSeekEffortHigh},
	}, nil)
	if err != nil || !envOpt.OK || envOpt.Answer.Text != "from deepseek" {
		t.Fatalf("single-provider -o deepseek.effort must override global chain: env=%+v err=%v", envOpt, err)
	}

	// 3. 单源或主链与非中文链顺序一致（如仅启用 xai + openai）时，ActiveAskChainGlobal 返回 nil。
	rSingle := New(Options{}, []core.Provider{pDS})
	if got := rSingle.ActiveAskChainGlobal(); got != nil {
		t.Fatalf("single enabled answerer should not report split chain: %v", got)
	}
	pOpenAI := &fakeAnswerer{
		name: spec.ProviderOpenAI,
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{Text: "from openai"}, nil
		},
	}
	rSameOrder := New(Options{}, []core.Provider{pXAI, pOpenAI})
	if got := rSameOrder.ActiveAskChainGlobal(); got != nil {
		t.Fatalf("identical effective primary/global order should report nil, got %v", got)
	}

	// 4. 非中文链首源失败时按非中文链顺序回退至第二源（openai），不错误切回中文首源（deepseek）。
	pXAIFail := &fakeAnswerer{
		name: spec.ProviderXAI,
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return nil, core.NewError(core.CodeRateLimited, "429").WithRetryable(true)
		},
	}
	rFailover := New(Options{}, []core.Provider{pDS, pXAIFail, pOpenAI})
	envFO, err := rFailover.Ask(t.Context(), &core.AskRequest{Question: "Compare Go 1.27 features"}, nil)
	if err != nil || !envFO.OK || envFO.Answer.Text != "from openai" || !envFO.Meta.FallbackUsed ||
		len(envFO.Meta.Providers) != 2 || envFO.Meta.Providers[0].Name != spec.ProviderXAI || envFO.Meta.Providers[1].Name != spec.ProviderOpenAI {
		t.Fatalf("global chain should fail over xai -> openai: env=%+v err=%v", envFO, err)
	}

	// 5. 自定义子集：ActiveAskChain 仅返回主链声明的源（不含额外源），与 ActiveAskChainGlobal 严格匹配运行时。
	rSubset := New(Options{
		AnswerProviders:       []string{spec.ProviderDeepSeek},
		AnswerProvidersGlobal: []string{spec.ProviderXAI},
	}, []core.Provider{pDS, pXAI})
	if !slices.Equal(rSubset.ActiveAskChain(), []string{spec.ProviderDeepSeek}) ||
		!slices.Equal(rSubset.ActiveAskChainGlobal(), []string{spec.ProviderXAI}) {
		t.Fatalf("unexpected subset active ask chains: cn=%v global=%v", rSubset.ActiveAskChain(), rSubset.ActiveAskChainGlobal())
	}

	// 6. 显式关闭分链或全局链仅含未启用源时，非中文问题平滑回退主链。
	rUnified := New(Options{AnswerProvidersExplicit: true}, []core.Provider{pDS, pXAI})
	if got := rUnified.ActiveAskChainGlobal(); got != nil {
		t.Fatalf("AnswerProvidersExplicit must disable default global chain, got %v", got)
	}
	envUnified, err := rUnified.Ask(t.Context(), &core.AskRequest{Question: "What is new in Go 1.27?"}, nil)
	if err != nil || !envUnified.OK || envUnified.Answer.Text != "from deepseek" {
		t.Fatalf("disabled global chain should use primary order: env=%+v err=%v", envUnified, err)
	}

	rUnconfiguredGlobal := New(Options{
		AnswerProviders:       []string{spec.ProviderDeepSeek},
		AnswerProvidersGlobal: []string{spec.ProviderOpenAI},
	}, []core.Provider{pDS})
	if got := rUnconfiguredGlobal.ActiveAskChainGlobal(); got != nil {
		t.Fatalf("unconfigured global chain should report nil, got %v", got)
	}
	envFallback, err := rUnconfiguredGlobal.Ask(t.Context(), &core.AskRequest{Question: "What is new in Go 1.27?"}, nil)
	if err != nil || !envFallback.OK || envFallback.Answer.Text != "from deepseek" {
		t.Fatalf("unconfigured global chain should fall back to primary: env=%+v err=%v", envFallback, err)
	}
}

func TestRouterAskDoesNotFallbackAfterAcceptance(t *testing.T) {
	first := &fakeAnswerer{
		name: "first",
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{Usage: &core.Usage{InputTokens: 500}},
				core.NewError(core.CodeUpstreamUnavailable, "midstream disconnect")
		},
	}
	second := &fakeAnswerer{name: "second", fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
		return &core.AskOutcome{Text: "backup"}, nil
	}}
	r := New(Options{AnswerProviders: []string{"first", "second"}}, []core.Provider{first, second})
	env, err := r.Ask(t.Context(), &core.AskRequest{Question: "Fixture question"}, nil)
	if second.calls != 0 || err == nil || env.OK || env.Error.Retryable {
		t.Fatalf("accepted request must not be replayed, backup calls=%d env=%+v err=%v", second.calls, env, err)
	}
	if len(env.Meta.Providers) != 1 || env.Meta.Providers[0].Usage == nil || env.Meta.Providers[0].Usage.InputTokens != 500 {
		t.Fatalf("partial usage must be preserved: %+v", env.Meta.Providers)
	}
	if se := core.AsError(err); se.HintKey != "hint.ask_possible_charge" {
		t.Fatalf("expected ask_possible_charge hint key, got %+v", se)
	}

	// 请求已发出但未收到响应（MayBeBilled 且无用量）：同样禁止回退并附带 usage_unknown 与扣费提示。
	second.calls = 0
	dropped := &fakeAnswerer{
		name: "dropped",
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return nil, core.NewError(core.CodeUpstreamUnavailable, "EOF after headers").WithPossibleCharge()
		},
	}
	r2 := New(Options{AnswerProviders: []string{"dropped", "second"}}, []core.Provider{dropped, second})
	env2, err2 := r2.Ask(t.Context(), &core.AskRequest{Question: "Fixture question"}, nil)
	if second.calls != 0 || err2 == nil || env2.OK || !slices.Contains(env2.Meta.Notes, "usage_unknown") || core.AsError(err2).HintKey != "hint.ask_possible_charge" {
		t.Fatalf("possible-charge disconnect must not fallback and must mark usage_unknown: backup=%d env=%+v err=%+v", second.calls, env2, err2)
	}
}

func TestRouterAskNoSourcesNote(t *testing.T) {
	cited := core.Citation{Index: 1, URL: "https://example.org/cited", Cited: true}
	consulted := core.Citation{URL: "https://example.org/consulted"}
	for _, tc := range []struct {
		name      string
		citations []core.Citation
		wantNote  bool
	}{
		{name: "none", wantNote: true},
		{name: "consulted", citations: []core.Citation{consulted}, wantNote: false},
		{name: "cited", citations: []core.Citation{cited, consulted}, wantNote: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &fakeAnswerer{
				name: "fixture",
				caps: core.AnswerCaps{Sites: 1},
				fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
					return &core.AskOutcome{Text: "Fixture answer", Citations: tc.citations}, nil
				},
			}
			r := New(Options{AnswerProviders: []string{p.name}}, []core.Provider{p})
			req := &core.AskRequest{Question: "Fixture question", StrictFilters: true, Filters: core.Filters{Sites: []string{"example.org"}}}
			env, err := r.Ask(t.Context(), req, nil)
			if err != nil || !env.OK || env.Answer == nil {
				t.Fatalf("unexpected answer result: env=%+v err=%v", env, err)
			}
			if slices.Contains(env.Meta.Notes, spec.AskNoteNoSources) != tc.wantNote {
				t.Fatalf("unexpected notes: %v (wantNoSources=%v)", env.Meta.Notes, tc.wantNote)
			}
		})
	}
}

func TestRouterAskOptInDisabledProviderError(t *testing.T) {
	dsSearchOnly := &fakeSearcher{name: spec.ProviderDeepSeek}
	r := New(Options{AnswerProviders: spec.DefaultAnswerProviders()}, []core.Provider{dsSearchOnly})

	for _, req := range []*core.AskRequest{
		{Question: "q", Providers: []string{spec.ProviderDeepSeek}},
		{Question: "q", Options: map[string]string{spec.OptDeepSeekEffort: spec.DeepSeekEffortMax}},
	} {
		_, err := r.Ask(t.Context(), req, nil)
		se := core.AsError(err)
		if se == nil || se.Code != core.CodeNotEnabled || se.MsgKey != "err.answer_provider_opt_in_disabled" || se.HintKey != "hint.answer_provider_opt_in_disabled" {
			t.Fatalf("req=%+v: expected opt-in disabled error, got %+v", req, se)
		}
	}
	// 非问答源（如 brave）走普通 unavailable 报错，不误判为 ask_enabled 关闭。
	braveOnly := &fakeSearcher{name: spec.ProviderBrave}
	rBrave := New(Options{AnswerProviders: spec.DefaultAnswerProviders()}, []core.Provider{braveOnly})
	_, err := rBrave.Ask(t.Context(), &core.AskRequest{Question: "q", Providers: []string{spec.ProviderBrave}}, nil)
	if se := core.AsError(err); se == nil || se.Code != core.CodeNoProvider || se.MsgKey != "err.requested_provider_unavailable" {
		t.Fatalf("non-ask provider should return requested_provider_unavailable, got %+v", se)
	}
}
