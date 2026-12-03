package router

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"

	"veri/internal/core"
	"veri/internal/spec"
)

type spySpecialistFetcher struct {
	spyFetcher
	matchFn func(*url.URL) bool
}

func (s *spySpecialistFetcher) Match(u *url.URL) bool { return s.matchFn != nil && s.matchFn(u) }

func TestFetchNotFoundQuorumAndMostDecisive(t *testing.T) {
	// 1. api_first 下云端首源返回 not_found -> 自动提权免费 local 确认 -> 立即终止，不烧后续付费源
	var order []string
	tf := &spyFetcher{
		name: spec.ProviderTinyFish,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			order = append(order, spec.ProviderTinyFish)
			return nil, core.NewError(core.CodeNotFound, "404").WithProvider(spec.ProviderTinyFish).WithStatus(404)
		},
	}
	tv := &spyFetcher{
		name: spec.ProviderTavily,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			order = append(order, spec.ProviderTavily)
			return nil, core.NewError(core.CodeNotFound, "404").WithProvider(spec.ProviderTavily).WithStatus(404)
		},
	}
	ds := &spyFetcher{
		name: spec.ProviderDeepSeek,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			order = append(order, spec.ProviderDeepSeek)
			return nil, core.NewError(core.CodeUpstreamTimeout, "timeout").WithProvider(spec.ProviderDeepSeek)
		},
	}
	loc := &spyFetcher{
		name: spec.ProviderLocal,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			order = append(order, spec.ProviderLocal)
			return nil, core.NewError(core.CodeNotFound, "404").WithProvider(spec.ProviderLocal).WithStatus(404)
		},
	}

	r := New(Options{
		FetchStrategy:  core.FetchAPIFirst,
		FetchProviders: []string{spec.ProviderTinyFish, spec.ProviderTavily, spec.ProviderDeepSeek},
	}, []core.Provider{tf, tv, ds, loc})

	env, err := r.Fetch(context.Background(), &core.FetchRequest{URL: "https://example.org/dead"})
	if err == nil || core.AsError(err).Code != core.CodeNotFound || env.OK {
		t.Fatalf("expected api_first 404 quorum -> not_found, got env=%+v err=%v", env, err)
	}
	if strings.Join(order, ",") != "tinyfish,local" {
		t.Fatalf("expected [tinyfish, local] without burning tavily/deepseek, got %v", order)
	}

	// 2. api_only（无 local）下连续 2 家云端 not_found 达法定数立即停止，不触发第 3 家超时
	order = nil
	env2, err2 := r.Fetch(context.Background(), &core.FetchRequest{URL: "https://example.org/dead", Strategy: core.FetchAPIOnly})
	if err2 == nil || core.AsError(err2).Code != core.CodeNotFound || env2.OK {
		t.Fatalf("expected api_only 2-cloud quorum -> not_found, got env=%+v err=%v", env2, err2)
	}
	if strings.Join(order, ",") != "tinyfish,tavily" {
		t.Fatalf("expected [tinyfish, tavily] stopping before deepseek, got %v", order)
	}

	// 3. 专用源（如 github）返回 404/not_found 不计入法定数，允许云端接管成功
	order = nil
	gh := &spySpecialistFetcher{
		name: spec.ProviderGitHub,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			order = append(order, spec.ProviderGitHub)
			return nil, core.NewError(core.CodeNotFound, "release not found").WithProvider(spec.ProviderGitHub).WithStatus(404)
		},
		matchFn: func(u *url.URL) bool { return u.Host == "github.com" },
	}
	tfOK := &spyFetcher{
		name: spec.ProviderTinyFish,
		fn: func(_ context.Context, req *core.FetchRequest) (*core.FetchOutcome, error) {
			order = append(order, spec.ProviderTinyFish)
			return &core.FetchOutcome{Page: &core.Page{URL: req.URL, Content: strings.Repeat("release notes ", 30), Provider: spec.ProviderTinyFish}}, nil
		},
	}
	rGH := New(Options{FetchStrategy: core.FetchAPIFirst, FetchProviders: []string{spec.ProviderTinyFish}}, []core.Provider{gh, tfOK})
	ghEnv, ghErr := rGH.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/org/repo/releases/tag/v0.1.0"})
	if ghErr != nil || !ghEnv.OK || ghEnv.Page.Provider != spec.ProviderTinyFish {
		t.Fatalf("expected github 404 to fall through to tinyfish, got env=%+v err=%v", ghEnv, ghErr)
	}

	// 4. MostDecisive：前序 blocked_by_policy 不被链尾 upstream_timeout 掩盖
	pBlocked := &spyFetcher{
		name: spec.ProviderTinyFish,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			return nil, core.NewError(core.CodeBlockedByPolicy, "403").WithProvider(spec.ProviderTinyFish)
		},
	}
	rDec := New(Options{FetchStrategy: core.FetchAPIOnly, FetchProviders: []string{spec.ProviderTinyFish, spec.ProviderDeepSeek}}, []core.Provider{pBlocked, ds})
	if _, decErr := rDec.Fetch(context.Background(), &core.FetchRequest{URL: "https://example.org/waf"}); core.AsError(decErr).Code != core.CodeBlockedByPolicy {
		t.Fatalf("expected MostDecisive to prefer blocked_by_policy over trailing timeout, got %v", decErr)
	}

	// 5. 同时指定 providers 与 strategy 应返回本地化冲突错误
	_, confErr := r.Fetch(context.Background(), &core.FetchRequest{
		URL:       "https://example.org/doc",
		Providers: []string{spec.ProviderTinyFish},
		Strategy:  core.FetchLocalOnly,
	})
	se := core.AsError(confErr)
	if se == nil || se.Code != core.CodeInvalidArgument || se.MsgKey != "err.fetch_providers_strategy_conflict" {
		t.Fatalf("expected fetch_providers_strategy_conflict, got %+v", se)
	}
}

func TestSearchEmptyFallbackQuorum(t *testing.T) {
	mkEmpty := func(name string, siteCap core.SiteSupport) *fakeSearcher {
		return &fakeSearcher{
			name:    name,
			caps:    core.Capabilities{MaxCount: 20, Sites: siteCap},
			outcome: &core.SearchOutcome{Results: []core.Result{}},
		}
	}
	// s1 需后过滤模拟（Sites=SiteNone），不计入原生否定法定数；s2 与 s3 原生支持 Sites，连续 2 次 empty 触发法定数停止，不调用 s4
	s1 := mkEmpty("emulated_src", core.SiteNone)
	s2 := mkEmpty("native_a", core.SiteMulti)
	s3 := mkEmpty("native_b", core.SiteMulti)
	s4 := &fakeSearcher{
		name: "native_c",
		caps: core.Capabilities{MaxCount: 20, Sites: core.SiteMulti},
		outcome: &core.SearchOutcome{
			Results: []core.Result{{Rank: 1, Title: "ShouldNotBeCalled", URL: "https://rare.example/1"}},
		},
	}

	r := New(Options{
		SearchProviders: []string{"emulated_src", "native_a", "native_b", "native_c"},
		FallbackOnEmpty: true,
	}, []core.Provider{s1, s2, s3, s4})

	// auto 模式优先原生 Sites 源：native_a 与 native_b 连续 2 次 empty 即达法定数停止，跳过 emulated_src 与 native_c
	envAuto, err := r.Search(context.Background(), &core.SearchRequest{
		Query:   "nonexistent_token",
		Count:   3,
		Filters: core.Filters{Sites: []string{"rare.example"}},
	})
	if err != nil || !envAuto.OK {
		t.Fatalf("unexpected auto error: %v", err)
	}
	if len(envAuto.Meta.Providers) != 2 || envAuto.Meta.Providers[0].Name != "native_a" || envAuto.Meta.Providers[1].Name != "native_b" {
		t.Fatalf("expected auto to hit 2 native empties directly before emulated/native_c, got %+v", envAuto.Meta.Providers)
	}
	if len(envAuto.Results) != 0 {
		t.Fatalf("expected 0 results after native quorum, got %+v", envAuto.Results)
	}

	// 显式指定顺序（-p）时 emulated_src 排首位但不计入原生否定法定数，需再经 2 家原生源空结果才在 native_c 前停止
	env, err := r.Search(context.Background(), &core.SearchRequest{
		Query:     "nonexistent_token",
		Count:     3,
		Providers: []string{"emulated_src", "native_a", "native_b", "native_c"},
		Filters:   core.Filters{Sites: []string{"rare.example"}},
	})
	if err != nil || !env.OK {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(env.Meta.Providers) != 3 {
		t.Fatalf("expected 3 calls (emulated + 2 native empties) stopping before native_c, got %+v", env.Meta.Providers)
	}
	if len(env.Results) != 0 {
		t.Fatalf("expected 0 results after native quorum, got %+v", env.Results)
	}
}

func TestLocalOnlyNotesAndWallHintAccuracy(t *testing.T) {
	shortLocal := &spyFetcher{
		name: spec.ProviderLocal,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			return &core.FetchOutcome{
				Page:       &core.Page{URL: "https://example.com", Title: "Example", Content: "Short legitimate page.", Provider: spec.ProviderLocal},
				LowQuality: true,
				QualityMsg: "too_short",
			}, nil
		},
	}
	rShort := New(Options{FetchStrategy: core.FetchAPIFirst}, []core.Provider{shortLocal})
	env, err := rShort.Fetch(context.Background(), &core.FetchRequest{URL: "https://example.com", Strategy: core.FetchLocalOnly})
	if err != nil || !env.OK {
		t.Fatalf("local_only too_short should gracefully succeed: env=%+v err=%v", env, err)
	}
	if len(env.Meta.Notes) == 0 || !strings.Contains(env.Meta.Notes[0], "local_only") || strings.Contains(env.Meta.Notes[0], "configure an API") {
		t.Fatalf("unexpected local_only fallback note: %+v", env.Meta.Notes)
	}

	wallLocal := &spyFetcher{
		name: spec.ProviderLocal,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			return &core.FetchOutcome{
				Page:       &core.Page{URL: "https://spa.example", Title: "Just a moment...", Content: "Enable JavaScript", Provider: spec.ProviderLocal},
				LowQuality: true,
				QualityMsg: "bot_or_js_wall",
			}, nil
		},
	}
	rWall := New(Options{FetchStrategy: core.FetchAPIFirst}, []core.Provider{wallLocal})
	_, wallErr := rWall.Fetch(context.Background(), &core.FetchRequest{URL: "https://spa.example", Strategy: core.FetchLocalOnly})
	se := core.AsError(wallErr)
	if se.Code != core.CodeContentUnavailable || se.HintKey != "hint.local_only_js_wall" {
		t.Fatalf("expected hint.local_only_js_wall under local_only, got %+v", se)
	}

	// 非 local 云端源返回非盾 LowQuality 且后续提取源失败时，保底 note 必须准确归因该云端源而非误报 local content
	cloudLow := &spyFetcher{
		name: spec.ProviderExa,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			return &core.FetchOutcome{
				Page:       &core.Page{URL: "https://news.example/story", Title: "Story", Content: "Excerpt text.", Provider: spec.ProviderExa},
				LowQuality: true,
				QualityMsg: "too_short",
			}, nil
		},
	}
	cloudFail := &spyFetcher{
		name: spec.ProviderTavily,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			return nil, core.NewError(core.CodeUpstreamTimeout, "timeout").WithProvider(spec.ProviderTavily)
		},
	}
	rCloudFallback := New(Options{
		FetchStrategy:        core.FetchAPIOnly,
		FetchProviders:       []string{spec.ProviderExa, spec.ProviderTavily},
		FetchProvidersGlobal: []string{spec.ProviderExa, spec.ProviderTavily},
	}, []core.Provider{cloudLow, cloudFail})
	fbEnv, fbErr := rCloudFallback.Fetch(context.Background(), &core.FetchRequest{URL: "https://news.example/story"})
	if fbErr != nil || !fbEnv.OK || fbEnv.Page.Provider != spec.ProviderExa {
		t.Fatalf("expected cloud low-quality fallback success, got env=%+v err=%v", fbEnv, fbErr)
	}
	joinedNotes := strings.Join(fbEnv.Meta.Notes, "\n")
	if strings.Contains(joinedNotes, "local content") || strings.Contains(joinedNotes, "challenge/shell") {
		t.Fatalf("cloud non-wall fallback note misattributed to local/wall: %v", fbEnv.Meta.Notes)
	}
	if !strings.Contains(joinedNotes, "exa extraction marked low_quality (too_short)") || !strings.Contains(joinedNotes, "best-effort exa content (too_short)") {
		t.Fatalf("expected accurate cloud fallback notes, got %v", fbEnv.Meta.Notes)
	}

	// parallel 返回 excerpt_only 低质降级时，多源链不开启 DynamicRenderHint 并直接切下一提取源拿全文；单源锁定则直接返回保底摘录
	var nextSawDynamicHint bool
	parallelExcerpt := &spyFetcher{
		name: spec.ProviderParallel,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			return &core.FetchOutcome{
				Page:       &core.Page{URL: "https://edition.cnn.com/story", Title: "Story", Content: "Nav links excerpt.", Provider: spec.ProviderParallel},
				LowQuality: true,
				QualityMsg: "excerpt_only",
			}, nil
		},
	}
	tavilyFull := &spyFetcher{
		name: spec.ProviderTavily,
		fn: func(_ context.Context, req *core.FetchRequest) (*core.FetchOutcome, error) {
			nextSawDynamicHint = req.DynamicRenderHint
			return &core.FetchOutcome{
				Page: &core.Page{URL: req.URL, Title: "Story", Content: strings.Repeat("Full article paragraph. ", 30), Provider: spec.ProviderTavily},
			}, nil
		},
	}
	rExcerptEsc := New(Options{
		FetchStrategy:        core.FetchAPIOnly,
		FetchProviders:       []string{spec.ProviderParallel, spec.ProviderTavily},
		FetchProvidersGlobal: []string{spec.ProviderParallel, spec.ProviderTavily},
	}, []core.Provider{parallelExcerpt, tavilyFull})
	escEnv, escErr := rExcerptEsc.Fetch(context.Background(), &core.FetchRequest{URL: "https://edition.cnn.com/story"})
	if escErr != nil || !escEnv.OK || escEnv.Page.Provider != spec.ProviderTavily || nextSawDynamicHint {
		t.Fatalf("expected excerpt_only fallback to tavily without DynamicRenderHint, got env=%+v hint=%v err=%v", escEnv, nextSawDynamicHint, escErr)
	}
	singleEnv, singleErr := rExcerptEsc.Fetch(context.Background(), &core.FetchRequest{
		URL:       "https://edition.cnn.com/story",
		Providers: []string{spec.ProviderParallel},
	})
	if singleErr != nil || !singleEnv.OK || singleEnv.Page.Provider != spec.ProviderParallel {
		t.Fatalf("expected single-locked parallel excerpt returned directly, got env=%+v err=%v", singleEnv, singleErr)
	}

	// 若 excerpt_only 摘录本身仍是反爬盾页，路由器必须升级为 bot_or_js_wall、开启 DynamicRenderHint，且后继失败时严禁将盾页当作保底正文返回
	var wallNextSawDynamicHint bool
	parallelWallExcerpt := &spyFetcher{
		name: spec.ProviderParallel,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			return &core.FetchOutcome{
				Page:       &core.Page{URL: "https://blocked.example/story", Title: "Attention Required! | Cloudflare", Content: "Please verify you are human to proceed.", Provider: spec.ProviderParallel},
				LowQuality: true,
				QualityMsg: "excerpt_only",
				Warnings:   []string{"parallel: truncated"},
			}, nil
		},
	}
	failingNext := &spyFetcher{
		name: spec.ProviderTavily,
		fn: func(_ context.Context, req *core.FetchRequest) (*core.FetchOutcome, error) {
			wallNextSawDynamicHint = req.DynamicRenderHint
			return nil, core.NewError(core.CodeUpstreamUnavailable, "temporary failure").WithProvider(spec.ProviderTavily)
		},
	}
	rWallExcerpt := New(Options{
		FetchStrategy:        core.FetchAPIOnly,
		FetchProviders:       []string{spec.ProviderParallel, spec.ProviderTavily},
		FetchProvidersGlobal: []string{spec.ProviderParallel, spec.ProviderTavily},
	}, []core.Provider{parallelWallExcerpt, failingNext})
	wallEnv, wallErr := rWallExcerpt.Fetch(context.Background(), &core.FetchRequest{URL: "https://blocked.example/story"})
	if wallErr == nil || wallEnv.OK || !wallNextSawDynamicHint {
		t.Fatalf("expected challenge wall inside excerpt_only to escalate DynamicRenderHint and fail instead of returning captcha fallback, got env=%+v hint=%v err=%v", wallEnv, wallNextSawDynamicHint, wallErr)
	}
	if len(wallEnv.Meta.Providers) < 1 || !slices.Equal(wallEnv.Meta.Providers[0].Warnings, []string{"quality_gate:bot_or_js_wall", "parallel: truncated"}) {
		t.Fatalf("expected upgraded wall warning and preserved provider warning, got %+v", wallEnv.Meta.Providers)
	}
}

func TestFetchSpecialistSkipsGenericChallengeWallDetection(t *testing.T) {
	// 专用提取器（core.SpecialistFetcher）返回的结构化内容可能包含 "Access Denied" / "Enable JavaScript" 等正文关键词，
	// 路由器不得将其误判为普通网页反爬盾页而回退低质 HTML 抓取。
	fallbackCalled := false
	specialist := &spySpecialistFetcher{
		name:    spec.ProviderGitHub,
		matchFn: func(u *url.URL) bool { return u.Hostname() == "github.com" },
		fn: func(_ context.Context, req *core.FetchRequest) (*core.FetchOutcome, error) {
			return &core.FetchOutcome{
				Page: &core.Page{
					URL:        req.URL,
					Title:      "maybk/veri Issues",
					Content:    "# maybk/veri Issues\n\n- **#1** [Fix Access Denied and Enable JavaScript handling](https://github.com/maybk/veri/issues/1)",
					Provider:   spec.ProviderGitHub,
					SourceType: "github_issue_list",
				},
			}, nil
		},
	}
	cloudFallback := &spyFetcher{
		name: spec.ProviderTavily,
		fn: func(_ context.Context, _ *core.FetchRequest) (*core.FetchOutcome, error) {
			fallbackCalled = true
			return nil, core.NewError(core.CodeUpstreamUnavailable, "should not be called")
		},
	}

	r := New(Options{
		FetchStrategy:        core.FetchAPIFirst,
		FetchProviders:       []string{spec.ProviderTavily},
		FetchProvidersGlobal: []string{spec.ProviderTavily},
	}, []core.Provider{specialist, cloudFallback})

	env, err := r.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/issues"})
	if err != nil || !env.OK || env.Page == nil || env.Page.Provider != spec.ProviderGitHub {
		t.Fatalf("expected specialist structured result to succeed directly without wall false positive, got env=%+v err=%v", env, err)
	}
	if fallbackCalled {
		t.Fatal("expected router not to fall back to cloud HTML extractor for specialist API result")
	}
}
