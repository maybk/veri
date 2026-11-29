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

type stubSearcher struct {
	name  string
	calls int
}

func (s *stubSearcher) Name() string { return s.name }
func (s *stubSearcher) Capabilities() core.Capabilities {
	return core.Capabilities{Sites: core.SiteMulti, Freshness: core.TimeBoth}
}
func (s *stubSearcher) Search(_ context.Context, req *core.SearchRequest) (*core.SearchOutcome, error) {
	s.calls++
	return &core.SearchOutcome{
		Results: []core.Result{
			{
				Title:   s.name + " result for " + req.Query,
				URL:     "https://" + s.name + ".example/doc",
				Snippet: "snippet",
			},
		},
	}, nil
}

func TestNegativeTimeoutRejectedAcrossSearchFetchAsk(t *testing.T) {
	s := &stubSearcher{name: spec.ProviderExa}
	a := &fakeAnswerer{
		name: spec.ProviderDeepSeek,
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{Text: "ok"}, nil
		},
	}
	r := New(Options{
		SearchProviders: []string{spec.ProviderExa},
		AnswerProviders: []string{spec.ProviderDeepSeek},
	}, []core.Provider{s, a})

	if _, err := r.Search(t.Context(), &core.SearchRequest{Query: "go", Timeout: -time.Second}); core.AsError(err).Code != core.CodeInvalidArgument || core.AsError(err).MsgKey != "err.invalid_timeout" {
		t.Fatalf("search negative timeout: got %+v", err)
	}
	if _, err := r.Fetch(t.Context(), &core.FetchRequest{URL: "https://go.dev", Timeout: -time.Second}); core.AsError(err).Code != core.CodeInvalidArgument || core.AsError(err).MsgKey != "err.invalid_timeout" {
		t.Fatalf("fetch negative timeout: got %+v", err)
	}
	if _, err := r.Ask(t.Context(), &core.AskRequest{Question: "what is go?", Timeout: -5 * time.Second}, nil); core.AsError(err).Code != core.CodeInvalidArgument || core.AsError(err).MsgKey != "err.invalid_timeout" {
		t.Fatalf("ask negative timeout: got %+v", err)
	}
}

func TestRouterAskFilterHintsAndStrictHintLocalizationParams(t *testing.T) {
	fresh := &core.Freshness{
		After:  time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		Before: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
	}

	// 1. FilterHints=true 在非 --strict 下保留原始 Filters 供多渠道适配器原生择优应用，同时照常注入提示约束与审计。
	pHints := &fakeAnswerer{
		name: spec.ProviderXAI,
		caps: core.AnswerCaps{FilterHints: true, Freshness: core.TimeNone, PublishedDates: false},
		fn: func(_ context.Context, req *core.AskRequest, _ core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{
				Text: "Combined [1]",
				Citations: []core.Citation{
					{Index: 1, URL: "https://other.example/x", Cited: true},
				},
				Usage: &core.Usage{InputTokens: 20, OutputTokens: 10},
			}, nil
		},
	}
	r := New(Options{AnswerProviders: []string{spec.ProviderXAI}}, []core.Provider{pHints})
	env, err := r.Ask(t.Context(), &core.AskRequest{
		Question: "go news",
		Filters:  core.Filters{Sites: []string{"go.dev"}, Freshness: fresh},
	}, nil)
	if err != nil || !env.OK {
		t.Fatalf("FilterHints non-strict ask failed: env=%+v err=%v", env, err)
	}
	if len(pHints.lastReq.Filters.Sites) != 1 || pHints.lastReq.Filters.Sites[0] != "go.dev" || pHints.lastReq.Filters.Freshness == nil {
		t.Fatalf("FilterHints must forward full Filters in non-strict mode, got %+v", pHints.lastReq.Filters)
	}
	if !strings.Contains(pHints.lastReq.Question, "[Search constraints from the user]") {
		t.Fatalf("FilterHints must still attach prompt constraint block, got %q", pHints.lastReq.Question)
	}
	if !env.Answer.Citations[0].OutOfScope {
		t.Fatalf("FilterHints must still audit out_of_scope citations: %+v", env.Answer.Citations)
	}

	// 2. --strict 模式下 FilterHints 不生效且准确跳过，同时返回带 dims 参数的本地化提示键。
	_, err = r.Ask(t.Context(), &core.AskRequest{
		Question:      "go news",
		StrictFilters: true,
		Filters:       core.Filters{Sites: []string{"go.dev"}, Freshness: fresh},
	}, nil)
	se := core.AsError(err)
	if se.Code != core.CodeInvalidArgument || se.HintKey != "hint.ask_strict_filter_dims" || se.Params["dims"] != "sites, freshness" {
		t.Fatalf("expected parameterized strict dims hint, got %+v", se)
	}

	// 3. 存在其他原生支持源时返回带 providers 参数的本地化提示键。
	pNative := &fakeAnswerer{
		name: spec.ProviderOpenAI,
		caps: core.AnswerCaps{Sites: 100},
		fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
			return &core.AskOutcome{Text: "ok"}, nil
		},
	}
	rCap := New(Options{AnswerProviders: []string{spec.ProviderXAI, spec.ProviderOpenAI}}, []core.Provider{pHints, pNative})
	_, err = rCap.Ask(t.Context(), &core.AskRequest{
		Question:      "go news",
		Providers:     []string{spec.ProviderXAI},
		StrictFilters: true,
		Filters:       core.Filters{Sites: []string{"go.dev"}},
	}, nil)
	seCap := core.AsError(err)
	if seCap.Code != core.CodeInvalidArgument || seCap.HintKey != "hint.ask_strict_filter_capable" || seCap.Params["providers"] != spec.ProviderOpenAI {
		t.Fatalf("expected parameterized strict capable hint, got %+v", seCap)
	}
}

func TestOptionAutoRoutingAskAndSearch(t *testing.T) {
	t.Run("ask single-provider option auto-routes and notes", func(t *testing.T) {
		pDS := &fakeAnswerer{
			name: spec.ProviderDeepSeek,
			fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
				return &core.AskOutcome{Text: "deepseek"}, nil
			},
		}
		pXAI := &fakeAnswerer{
			name: spec.ProviderXAI,
			fn: func(context.Context, *core.AskRequest, core.AskSink) (*core.AskOutcome, error) {
				return &core.AskOutcome{Text: "xai", Usage: &core.Usage{InputTokens: 10, OutputTokens: 5}}, nil
			},
		}
		r := New(Options{AnswerProviders: []string{spec.ProviderDeepSeek, spec.ProviderXAI}}, []core.Provider{pDS, pXAI})

		// 未传 -p 但只传 xai 专属参数（含别名）-> 自动定向到 xai，deepseek 不被调用
		env, err := r.Ask(t.Context(), &core.AskRequest{
			Question: "latest posts",
			Options:  map[string]string{spec.OptXAIHandlesAlias: "golang", spec.OptXAISources: "x"},
		}, nil)
		if err != nil || !env.OK || env.Answer.Text != "xai" || pDS.calls != 0 || pXAI.calls != 1 {
			t.Fatalf("expected auto-routed xai, env=%+v err=%v ds=%d xai=%d", env, err, pDS.calls, pXAI.calls)
		}
		if env.Meta.Strategy != string(core.StrategySingle) || !slices.ContainsFunc(env.Meta.Notes, func(n string) bool { return strings.Contains(n, "auto-routed to xai") }) {
			t.Fatalf("expected single strategy + auto-routed note, got meta=%+v", env.Meta)
		}

		// 显式指定 -p deepseek 时不自动定向
		envExp, err := r.Ask(t.Context(), &core.AskRequest{
			Question:  "explicit",
			Providers: []string{spec.ProviderDeepSeek},
			Options:   map[string]string{spec.OptXAISources: "x"},
		}, nil)
		if err != nil || !envExp.OK || envExp.Answer.Text != "deepseek" {
			t.Fatalf("explicit -p must override auto-routing: env=%+v err=%v", envExp, err)
		}

		// 混用多个问答源专属参数时不自动定向，仍走默认顺序 deepseek
		envMulti, err := r.Ask(t.Context(), &core.AskRequest{
			Question: "multi opts",
			Options: map[string]string{
				spec.OptXAISources:   "x",
				spec.OptOpenAIEffort: "medium",
			},
		}, nil)
		if err != nil || !envMulti.OK || envMulti.Answer.Text != "deepseek" {
			t.Fatalf("multi-provider options must keep default chain: env=%+v err=%v", envMulti, err)
		}

		// 目标源未启用时明确报 CodeNoProvider 且保持原策略 auto
		envDisabled, err := r.Ask(t.Context(), &core.AskRequest{
			Question: "disabled target",
			Options:  map[string]string{spec.OptOpenAIEffort: "medium"},
		}, nil)
		se := core.AsError(err)
		if se.Code != core.CodeNoProvider || !strings.Contains(se.Hint, "veri key set openai") || envDisabled.Meta.Strategy != string(core.StrategyAuto) {
			t.Fatalf("expected disabled target error with auto strategy and key set hint, env=%+v err=%+v", envDisabled, se)
		}

		// 空值或纯空白参数不触发自动定向
		envBlank, err := r.Ask(t.Context(), &core.AskRequest{
			Question: "blank opt",
			Options:  map[string]string{spec.OptXAISources: "   "},
		}, nil)
		if err != nil || !envBlank.OK || envBlank.Answer.Text != "deepseek" {
			t.Fatalf("blank option value must not trigger auto-routing: env=%+v err=%v", envBlank, err)
		}

		// 跨角色参数（search 专属）不触发 ask 定向
		envCross, err := r.Ask(t.Context(), &core.AskRequest{
			Question: "cross role",
			Options:  map[string]string{spec.OptExaCategory: "news"},
		}, nil)
		if err != nil || !envCross.OK || envCross.Answer.Text != "deepseek" {
			t.Fatalf("cross-role option must not route ask: env=%+v err=%v", envCross, err)
		}
	})

	t.Run("search auto and fusion option routing", func(t *testing.T) {
		sDS := &stubSearcher{name: spec.ProviderDeepSeek}
		sKeen := &stubSearcher{name: spec.ProviderKeenable}
		sTav := &stubSearcher{name: spec.ProviderTavily}
		sExa := &stubSearcher{name: spec.ProviderExa}
		r := New(Options{
			SearchProviders:       []string{spec.ProviderDeepSeek, spec.ProviderKeenable, spec.ProviderTavily, spec.ProviderExa},
			SearchProvidersGlobal: []string{spec.ProviderDeepSeek, spec.ProviderKeenable, spec.ProviderTavily, spec.ProviderExa},
			FusionProviders:       []string{spec.ProviderDeepSeek, spec.ProviderKeenable},
			FusionProvidersGlobal: []string{spec.ProviderDeepSeek, spec.ProviderKeenable},
		}, []core.Provider{sDS, sKeen, sTav, sExa})

		// 1. search 默认模式 + 单厂商参数 -> 自动定向为 single
		envAuto, err := r.Search(t.Context(), &core.SearchRequest{
			Query:   "golang",
			Options: map[string]string{spec.OptExaCategory: "news"},
		})
		if err != nil || !envAuto.OK || envAuto.Meta.Strategy != string(core.StrategySingle) || len(envAuto.Meta.Providers) != 1 || envAuto.Meta.Providers[0].Name != spec.ProviderExa {
			t.Fatalf("expected search auto-routed to exa, env=%+v err=%v", envAuto, err)
		}
		if !slices.ContainsFunc(envAuto.Meta.Notes, func(n string) bool { return strings.Contains(n, "auto-routed to exa") }) {
			t.Fatalf("expected auto-routed note, got %v", envAuto.Meta.Notes)
		}

		// 2. search -F 融合模式 + 不在融合池中的单厂商参数 -> 保持 fusion 并把 exa 加入池首
		envFus, err := r.Search(t.Context(), &core.SearchRequest{
			Query:    "golang",
			Strategy: core.StrategyFusion,
			Options:  map[string]string{spec.OptExaCategory: "news"},
		})
		if err != nil || !envFus.OK || envFus.Meta.Strategy != string(core.StrategyFusion) || len(envFus.Meta.Providers) != 3 || envFus.Meta.Providers[0].Name != spec.ProviderExa {
			t.Fatalf("expected exa prepended into fusion pool, env=%+v err=%v", envFus, err)
		}
		if !slices.ContainsFunc(envFus.Meta.Notes, func(n string) bool { return strings.Contains(n, "auto-included exa in fusion") }) {
			t.Fatalf("expected auto-included fusion note, got %v", envFus.Meta.Notes)
		}

		// 2.5 search -F 且推断源已在融合池内：不重复加入且不输出 auto-included note
		envFusDup, err := r.Search(t.Context(), &core.SearchRequest{
			Query:    "golang",
			Strategy: core.StrategyFusion,
			Options:  map[string]string{spec.OptKeenableMode: "realtime"},
		})
		if err != nil || !envFusDup.OK || len(envFusDup.Meta.Providers) != 2 || slices.ContainsFunc(envFusDup.Meta.Notes, func(n string) bool { return strings.Contains(n, "auto-included") }) {
			t.Fatalf("already-in-pool fusion option must not duplicate or emit auto-included note: env=%+v err=%v", envFusDup, err)
		}

		// 3. 多厂商选项混用保持正常 auto 链（命中排首的 deepseek）
		sDS.calls = 0
		envMulti, err := r.Search(t.Context(), &core.SearchRequest{
			Query: "golang",
			Options: map[string]string{
				spec.OptExaCategory: "news",
				spec.OptTavilyTopic: "news",
			},
		})
		if err != nil || !envMulti.OK || envMulti.Meta.Strategy != string(core.StrategyAuto) || sDS.calls != 1 {
			t.Fatalf("multi-provider options should keep auto strategy, env=%+v err=%v dsCalls=%d", envMulti, err, sDS.calls)
		}

		// 4. 未启用厂商参数报 CodeNoProvider，zhihu_web 提示其凭据属主 zhihu 且绑定专用 i18n 键
		_, err = r.Search(t.Context(), &core.SearchRequest{
			Query:   "golang",
			Options: map[string]string{spec.OptZhihuWebSearchDB: "realtime"},
		})
		se := core.AsError(err)
		if se.Code != core.CodeNoProvider || !strings.Contains(se.Hint, "veri key set zhihu") || se.MsgKey != "err.inferred_provider_unavailable" || se.Params["cred"] != spec.ProviderZhihu {
			t.Fatalf("expected disabled zhihu_web to hint `veri key set zhihu` with i18n keys, got %+v", se)
		}
	})
}

type stubFetcher struct {
	name string
	fn   func(ctx context.Context, req *core.FetchRequest) (*core.FetchOutcome, error)
}

func (f *stubFetcher) Name() string                    { return f.name }
func (f *stubFetcher) Capabilities() core.Capabilities { return core.Capabilities{} }
func (f *stubFetcher) Fetch(ctx context.Context, req *core.FetchRequest) (*core.FetchOutcome, error) {
	return f.fn(ctx, req)
}

func TestRouterRoleErrorKeysAndFetchCancelNoFallback(t *testing.T) {
	// 1. 无任何 Provider 时按角色绑定精准 i18n 键，-p local 禁用不误提示 veri key set local。
	empty := New(Options{}, nil)
	if _, err := empty.Ask(t.Context(), &core.AskRequest{Question: "q"}, nil); core.AsError(err).MsgKey != "err.no_answer_provider" || core.AsError(err).HintKey != "hint.no_answer_provider" {
		t.Fatalf("expected err.no_answer_provider, got %+v", err)
	}
	if _, err := empty.Search(t.Context(), &core.SearchRequest{Query: "q"}); core.AsError(err).MsgKey != "err.no_search_provider" || core.AsError(err).HintKey != "hint.no_search_provider" {
		t.Fatalf("expected err.no_search_provider, got %+v", err)
	}
	if _, err := empty.Fetch(t.Context(), &core.FetchRequest{URL: "https://go.dev"}); core.AsError(err).MsgKey != "err.no_fetch_provider" || core.AsError(err).HintKey != "hint.no_fetch_provider" {
		t.Fatalf("expected err.no_fetch_provider, got %+v", err)
	}
	if _, err := empty.Fetch(t.Context(), &core.FetchRequest{URL: "https://go.dev", Providers: []string{spec.ProviderLocal}}); core.AsError(err).MsgKey != "err.requested_local_disabled" || core.AsError(err).HintKey != "hint.requested_local_disabled" {
		t.Fatalf("expected err.requested_local_disabled for disabled -p local, got %+v", err)
	}
	if _, err := empty.Search(t.Context(), &core.SearchRequest{Query: "q", Providers: []string{spec.ProviderLocal}}); core.AsError(err).MsgKey == "err.requested_local_disabled" {
		t.Fatalf("search with local must not report fetch-only requested_local_disabled: %+v", err)
	}

	// 2. fetch 序列中遇 NoFallback 错误或主动取消，绝不回退且绝不落入先前保存的 lowQualityFallback。
	fLow := &stubFetcher{
		name: spec.ProviderLocal,
		fn: func(context.Context, *core.FetchRequest) (*core.FetchOutcome, error) {
			return &core.FetchOutcome{
				Page:       &core.Page{URL: "https://example.com", Content: "short snippet"},
				LowQuality: true,
				QualityMsg: "too_short",
			}, nil
		},
	}
	var thirdCalls int
	fThird := &stubFetcher{
		name: spec.ProviderTavily,
		fn: func(context.Context, *core.FetchRequest) (*core.FetchOutcome, error) {
			thirdCalls++
			return &core.FetchOutcome{Page: &core.Page{URL: "https://example.com", Content: "should not run"}}, nil
		},
	}
	fNoFb := &stubFetcher{
		name: spec.ProviderExa,
		fn: func(context.Context, *core.FetchRequest) (*core.FetchOutcome, error) {
			return nil, core.NewError(core.CodeInvalidArgument, "bad exa option").WithProvider(spec.ProviderExa).WithNoFallback()
		},
	}
	rNoFb := New(Options{
		FetchStrategy:  core.FetchSmartLocal,
		FetchProviders: []string{spec.ProviderExa, spec.ProviderTavily},
	}, []core.Provider{fLow, fNoFb, fThird})
	envNoFb, err := rNoFb.Fetch(t.Context(), &core.FetchRequest{URL: "https://example.com"})
	if err == nil || envNoFb.OK || core.AsError(err).Code != core.CodeInvalidArgument || thirdCalls != 0 {
		t.Fatalf("fetch NoFallback must stop immediately without returning lowQualityFallback: env=%+v err=%v thirdCalls=%d", envNoFb, err, thirdCalls)
	}

	cctx, cancel := context.WithCancel(t.Context())
	fCancel := &stubFetcher{
		name: spec.ProviderExa,
		fn: func(context.Context, *core.FetchRequest) (*core.FetchOutcome, error) {
			cancel()
			return nil, context.Canceled
		},
	}
	rCancel := New(Options{
		FetchStrategy:  core.FetchSmartLocal,
		FetchProviders: []string{spec.ProviderExa, spec.ProviderTavily},
	}, []core.Provider{fLow, fCancel, fThird})
	envCancel, err := rCancel.Fetch(cctx, &core.FetchRequest{URL: "https://example.com"})
	if err == nil || envCancel.OK || thirdCalls != 0 {
		t.Fatalf("canceled fetch must not succeed with lowQualityFallback: env=%+v err=%v thirdCalls=%d", envCancel, err, thirdCalls)
	}
}
