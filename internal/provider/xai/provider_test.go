package xai

import (
	"testing"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/spec"
)

func TestNewAndCapabilities(t *testing.T) {
	client, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}

	if p, enabled, err := New(Options{}, client); err != nil || enabled || p != nil {
		t.Fatalf("empty keys: got (%v, %v, %v), want (nil, false, nil)", p, enabled, err)
	}

	if _, _, err := New(Options{Keys: []string{"sk-xai"}, Sources: []string{"invalid"}}, client); err == nil {
		t.Fatal("expected error for invalid source")
	}

	p, enabled, err := New(Options{Keys: []string{"sk-xai"}}, client)
	if err != nil || !enabled || p == nil {
		t.Fatalf("New: p=%v enabled=%v err=%v", p, enabled, err)
	}
	if p.Name() != ProviderName || p.BaseURL() != DefaultBaseURL {
		t.Fatalf("Name=%q BaseURL=%q", p.Name(), p.BaseURL())
	}

	mustCaps := func(t *testing.T, inst *Provider, req *core.AskRequest) core.AnswerCaps {
		t.Helper()
		caps, err := inst.AnswerCapabilities(req)
		if err != nil {
			t.Fatalf("AnswerCapabilities(%+v) unexpected err: %v", req, err)
		}
		return caps
	}

	// 默认配置为 ["web", "x"]：遵循交集原则不宣告全渠道原生过滤，但开启 FilterHints 供非 --strict 择优透传。
	bothDefault := mustCaps(t, p, &core.AskRequest{})
	if bothDefault.Sites != 0 || bothDefault.ExcludeSites != 0 || bothDefault.Freshness != core.TimeNone || !bothDefault.FilterHints || bothDefault.PublishedDates {
		t.Fatalf("default web,x caps = %+v", bothDefault)
	}
	if nilCaps := mustCaps(t, p, nil); nilCaps != bothDefault {
		t.Fatalf("nil req caps = %+v, want %+v", nilCaps, bothDefault)
	}

	// 默认 web,x 下传入站点白名单 (-s) 且未显式指定 sources/handles：自动收窄为仅 web，启用原生域名过滤。
	narrowWeb := mustCaps(t, p, &core.AskRequest{Filters: core.Filters{Sites: []string{"go.dev"}}})
	if narrowWeb.Sites != maxDomainFilters || narrowWeb.ExcludeSites != maxDomainFilters || !narrowWeb.SiteExcludeMutuallyExclusive || narrowWeb.Freshness != core.TimeNone || !narrowWeb.FilterHints {
		t.Fatalf("narrowed web caps = %+v", narrowWeb)
	}

	// 显式指定 xai.sources=web,x 即使带 -s 或 xai.handles 也不自动收窄。
	explicitBoth := mustCaps(t, p, &core.AskRequest{
		Filters: core.Filters{Sites: []string{"go.dev"}},
		Options: map[string]string{spec.OptXAISources: "web,x"},
	})
	if explicitBoth.Sites != 0 || !explicitBoth.FilterHints {
		t.Fatalf("explicit web,x caps = %+v", explicitBoth)
	}
	explicitBothHandles := mustCaps(t, p, &core.AskRequest{
		Options: map[string]string{spec.OptXAISources: "web,x", spec.OptXAIHandles: "golang"},
	})
	if explicitBothHandles.Freshness != core.TimeNone || !explicitBothHandles.FilterHints {
		t.Fatalf("explicit web,x + handles must not narrow: %+v", explicitBothHandles)
	}

	// 默认 web,x 下仅传白名单 xai.handles（含别名/大小写及搭配 -x 黑名单，未传 -s 且未显式指定 xai.sources）：对称收窄为仅 x，启用原生日期过滤。
	narrowX := mustCaps(t, p, &core.AskRequest{
		Options: map[string]string{spec.OptXAIHandles: "golang"},
	})
	if narrowX.Sites != 0 || narrowX.Freshness != core.TimeAbsolute || narrowX.FilterHints {
		t.Fatalf("default web,x + handles should narrow to x, got %+v", narrowX)
	}
	narrowXWithExclude := mustCaps(t, p, &core.AskRequest{
		Filters: core.Filters{ExcludeSites: []string{"spam.example"}},
		Options: map[string]string{"XAI_HANDLES": "@ golang, @@Go"},
	})
	if narrowXWithExclude.Sites != 0 || narrowXWithExclude.Freshness != core.TimeAbsolute || narrowXWithExclude.FilterHints {
		t.Fatalf("handles + exclude_sites should still narrow to x, got %+v", narrowXWithExclude)
	}

	// 默认 web,x 下同时传 -s 与 xai.handles：保持双渠道 web,x 并启用 FilterHints。
	bothWhitelists := mustCaps(t, p, &core.AskRequest{
		Filters: core.Filters{Sites: []string{"go.dev"}},
		Options: map[string]string{spec.OptXAIHandles: "golang"},
	})
	if bothWhitelists.Sites != 0 || bothWhitelists.Freshness != core.TimeNone || !bothWhitelists.FilterHints {
		t.Fatalf("web,x + sites + handles should keep web,x, got %+v", bothWhitelists)
	}

	// 仅传黑名单 xai.exclude_handles（与 -x 对称）：不收窄，保留 web,x。
	excludeHandlesCaps := mustCaps(t, p, &core.AskRequest{
		Options: map[string]string{spec.OptXAIExcludeHandles: "spambot"},
	})
	if excludeHandlesCaps.Sites != 0 || excludeHandlesCaps.Freshness != core.TimeNone || !excludeHandlesCaps.FilterHints {
		t.Fatalf("exclude_handles should keep web,x, got %+v", excludeHandlesCaps)
	}

	// 仅配 web 的实例：仅传 xai.handles 时收窄为 x；传 xai.exclude_handles 或同时传 -s+handles 时补入 x -> web,x。
	pWebOnly, _, err := New(Options{Keys: []string{"sk-xai"}, Sources: []string{spec.XAISourceWeb}}, client)
	if err != nil {
		t.Fatal(err)
	}
	handlesCaps := mustCaps(t, pWebOnly, &core.AskRequest{Options: map[string]string{spec.OptXAIHandles: "golang"}})
	if handlesCaps.Sites != 0 || handlesCaps.Freshness != core.TimeAbsolute || handlesCaps.FilterHints {
		t.Fatalf("web-only + handles should narrow to x, got %+v", handlesCaps)
	}
	webOnlyExcludeHandles := mustCaps(t, pWebOnly, &core.AskRequest{Options: map[string]string{spec.OptXAIExcludeHandles: "spambot"}})
	if webOnlyExcludeHandles.Sites != 0 || webOnlyExcludeHandles.Freshness != core.TimeNone || !webOnlyExcludeHandles.FilterHints {
		t.Fatalf("web-only + exclude_handles should enable x (web,x), got %+v", webOnlyExcludeHandles)
	}
	webOnlyBoth := mustCaps(t, pWebOnly, &core.AskRequest{
		Filters: core.Filters{Sites: []string{"go.dev"}},
		Options: map[string]string{spec.OptXAIHandles: "golang"},
	})
	if webOnlyBoth.Sites != 0 || webOnlyBoth.Freshness != core.TimeNone || !webOnlyBoth.FilterHints {
		t.Fatalf("web-only + sites + handles should enable x (web,x), got %+v", webOnlyBoth)
	}

	// 仅配 x 的实例即使传 -s 或同时传 -s+handles 也不强行开启 web。
	pXOnly, _, err := New(Options{Keys: []string{"sk-xai"}, Sources: []string{spec.XAISourceX}}, client)
	if err != nil {
		t.Fatal(err)
	}
	xOnlyCaps := mustCaps(t, pXOnly, &core.AskRequest{Filters: core.Filters{Sites: []string{"go.dev"}}})
	if xOnlyCaps.Sites != 0 || xOnlyCaps.Freshness != core.TimeAbsolute || xOnlyCaps.FilterHints {
		t.Fatalf("x-only caps = %+v", xOnlyCaps)
	}
	xOnlyBoth := mustCaps(t, pXOnly, &core.AskRequest{
		Filters: core.Filters{Sites: []string{"go.dev"}},
		Options: map[string]string{spec.OptXAIHandles: "golang"},
	})
	if xOnlyBoth.Sites != 0 || xOnlyBoth.Freshness != core.TimeAbsolute || xOnlyBoth.FilterHints {
		t.Fatalf("x-only + sites + handles must stay x-only, got %+v", xOnlyBoth)
	}

	// 单次覆写为 x：原生支持绝对日期，不开启 FilterHints。
	xCaps := mustCaps(t, p, &core.AskRequest{Options: map[string]string{spec.OptXAISources: "x"}})
	if xCaps.Sites != 0 || xCaps.ExcludeSites != 0 || xCaps.Freshness != core.TimeAbsolute || xCaps.PublishedDates || xCaps.FilterHints {
		t.Fatalf("x caps = %+v", xCaps)
	}

	// 单次覆写为 web：原生支持 5 个互斥域名。
	webCaps := mustCaps(t, p, &core.AskRequest{Options: map[string]string{spec.OptXAISources: "web"}})
	if webCaps.Sites != maxDomainFilters || webCaps.ExcludeSites != maxDomainFilters || !webCaps.SiteExcludeMutuallyExclusive || webCaps.Freshness != core.TimeNone || !webCaps.FilterHints {
		t.Fatalf("web caps = %+v", webCaps)
	}

	// 非法扩展参数在 AnswerCapabilities 阶段即以 NoFallback 暴露，避免被 --strict 吞成过滤能力报错。
	for _, badOpts := range []map[string]string{
		{spec.OptXAISources: "twitter"},
		{spec.OptXAISources: " , "},
		{spec.OptXAISources: "web", spec.OptXAIHandles: "golang"},
		{spec.OptXAIHandles: "a", spec.OptXAIExcludeHandles: "b"},
		{spec.OptXAIHandles: "@, ,"},
		{spec.OptXAIMaxTurns: "0"},
	} {
		_, capErr := p.AnswerCapabilities(&core.AskRequest{Options: badOpts})
		se := core.AsError(capErr)
		if capErr == nil || se.Code != core.CodeInvalidArgument || !se.NoFallback {
			t.Fatalf("AnswerCapabilities(%v): want NoFallback invalid_argument, got %+v", badOpts, se)
		}
	}
}
