package anthropic

import (
	"testing"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/spec"
)

func TestNewAndCapabilitiesConservativeMatrix(t *testing.T) {
	cli, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}

	// 无密钥返回 disabled
	p, enabled, err := New(Options{}, cli)
	if err != nil || enabled || p != nil {
		t.Fatalf("expected disabled when no keys, got p=%v enabled=%v err=%v", p, enabled, err)
	}

	// 非法 auth_header 与 max_uses 拒绝
	if _, _, err := New(Options{Keys: []string{"k"}, AuthHeader: "basic"}, cli); core.AsError(err).Code != core.CodeInvalidArgument {
		t.Fatalf("expected invalid auth_header error, got %v", err)
	}
	if _, _, err := New(Options{Keys: []string{"k"}, MaxUses: 99}, cli); core.AsError(err).Code != core.CodeInvalidArgument {
		t.Fatalf("expected invalid max_uses error, got %v", err)
	}

	// 标准 web_search_20250305 工具：声明原生互斥域名过滤 + 支持路径前缀
	pStd, enabled, err := New(Options{Keys: []string{"k"}}, cli)
	if err != nil || !enabled {
		t.Fatalf("New standard failed: enabled=%v err=%v", enabled, err)
	}
	if pStd.Name() != ProviderName || pStd.BaseURL() != DefaultBaseURL {
		t.Fatalf("unexpected identity: name=%q base=%q", pStd.Name(), pStd.BaseURL())
	}
	if caps0 := pStd.Capabilities(); caps0.MaxCount != 0 || caps0.QueryMaxRunes != 0 || caps0.Sites != "" {
		t.Fatalf("expected zero search capabilities, got %+v", caps0)
	}
	caps, err := pStd.AnswerCapabilities(&core.AskRequest{})
	if err != nil || caps.Sites != maxDomainFilters || caps.ExcludeSites != maxDomainFilters || !caps.SiteExcludeMutuallyExclusive || !caps.SitePaths || caps.Freshness != core.TimeNone {
		t.Fatalf("unexpected standard caps: %+v err=%v", caps, err)
	}

	// 自定义兼容工具（如 deepseek_web_search）：保守声明零原生过滤能力
	pCustom, enabled, err := New(Options{
		Keys:          []string{"k"},
		WebSearchTool: "deepseek_web_search",
		AuthHeader:    spec.AnthropicAuthHeaderAuthorization,
	}, cli)
	if err != nil || !enabled {
		t.Fatalf("New custom failed: enabled=%v err=%v", enabled, err)
	}
	customCaps, err := pCustom.AnswerCapabilities(&core.AskRequest{})
	if err != nil || customCaps.Sites != 0 || customCaps.ExcludeSites != 0 || customCaps.SitePaths || customCaps.Freshness != core.TimeNone {
		t.Fatalf("custom web_search_tool must declare zero native filters, got %+v err=%v", customCaps, err)
	}
}
