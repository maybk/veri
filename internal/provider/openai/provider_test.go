package openai

import (
	"testing"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/spec"
)

func TestNewAndCapabilitiesMatrix(t *testing.T) {
	client, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}

	// 无 Key 时未启用返回 (nil, false, nil)
	p, ok, err := New(Options{}, client)
	if err != nil || ok || p != nil {
		t.Fatalf("empty keys: got (%v, %t, %v), want (nil, false, nil)", p, ok, err)
	}

	// 默认 Responses + web_search：原生支持 allowed/blocked domains（不互斥），默认模型 gpt-6-luna / gpt-6.2-sol
	p, ok, err = New(Options{Keys: []string{"sk-test-1"}}, client)
	if err != nil || !ok || p.Name() != ProviderName || p.BaseURL() != DefaultBaseURL {
		t.Fatalf("default New failed: p=%v ok=%t err=%v", p, ok, err)
	}
	if p.quickModel != DefaultQuickModel || p.deepModel != DefaultDeepModel || p.wireAPI != DefaultWireAPI {
		t.Fatalf("unexpected defaults: quick=%q deep=%q wire=%q", p.quickModel, p.deepModel, p.wireAPI)
	}
	caps, err := p.AnswerCapabilities(nil)
	if err != nil || caps.Sites != maxDomainFilters || caps.ExcludeSites != maxDomainFilters || caps.SiteExcludeMutuallyExclusive {
		t.Fatalf("unexpected responses web_search caps: %+v err=%v", caps, err)
	}

	// Responses + web_search_preview 或 none：保守声明零原生过滤
	for _, tool := range []string{spec.OpenAIWebSearchToolPreview, spec.OpenAIWebSearchToolNone, "custom_tool"} {
		pt, ok, err := New(Options{Keys: []string{"sk-test-1"}, WebSearchTool: tool}, client)
		if err != nil || !ok {
			t.Fatalf("New(tool=%s): err=%v", tool, err)
		}
		if c, err := pt.AnswerCapabilities(nil); err != nil || c.Sites != 0 || c.ExcludeSites != 0 {
			t.Fatalf("tool=%s must declare zero native domain filters, got %+v err=%v", tool, c, err)
		}
	}

	// Chat Completions 模式：零原生过滤，未配置模型时回退 gpt-5-search-api
	pc, ok, err := New(Options{
		Keys:       []string{"sk-test-1"},
		WireAPI:    spec.OpenAIWireAPIChatCompletions,
		AuthHeader: spec.OpenAIAuthHeaderAPIKey,
	}, client)
	if err != nil || !ok {
		t.Fatalf("New chat_completions failed: %v", err)
	}
	if pc.quickModel != DefaultChatModel || pc.deepModel != DefaultChatModel {
		t.Fatalf("unexpected chat_completions default models: quick=%q deep=%q", pc.quickModel, pc.deepModel)
	}
	if c, err := pc.AnswerCapabilities(nil); err != nil || c.Sites != 0 || c.ExcludeSites != 0 {
		t.Fatalf("chat_completions must declare zero native domain filters, got %+v err=%v", c, err)
	}
	if h, pref := pc.authHeaderSpec(); h != spec.HeaderAzureAPIKey || pref != "" {
		t.Fatalf("unexpected api-key auth header spec: (%q, %q)", h, pref)
	}

	// 非法参数拦截
	for _, bad := range []Options{
		{Keys: []string{"sk-1"}, WireAPI: "unknown"},
		{Keys: []string{"sk-1"}, AuthHeader: "basic"},
		{Keys: []string{"sk-1"}, DeepEffort: "ultra"},
	} {
		if _, _, err := New(bad, client); core.AsError(err).Code != core.CodeInvalidArgument {
			t.Fatalf("expected CodeInvalidArgument for %+v, got %v", bad, err)
		}
	}
}
