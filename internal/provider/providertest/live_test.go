//go:build live

package providertest_test

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"veri/internal/config"
	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/provider/anthropic"
	"veri/internal/provider/brave"
	"veri/internal/provider/deepseek"
	"veri/internal/provider/exa"
	"veri/internal/provider/firecrawl"
	"veri/internal/provider/keenable"
	"veri/internal/provider/linkup"
	"veri/internal/provider/parallel"
	"veri/internal/provider/tavily"
	"veri/internal/provider/tencentwsa"
	"veri/internal/provider/tinyfish"
	"veri/internal/provider/xai"
	"veri/internal/provider/zhihu"
	"veri/internal/spec"
)

var (
	liveConfigOnce sync.Once
	liveLoadedCfg  *config.Loaded
)

func loadLiveConfig() *config.Loaded {
	liveConfigOnce.Do(func() {
		loaded, err := config.Load("")
		if err == nil {
			liveLoadedCfg = loaded
		}
	})
	return liveLoadedCfg
}

// firstCredentialEnv 优先从环境变量读取凭据，未设置时回退至本机 ~/.config/veri/ 加密凭据库。
func firstCredentialEnv(provider string) string {
	for _, name := range spec.ProviderCredentialEnvVars(provider) {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			return v
		}
	}
	if loaded := loadLiveConfig(); loaded != nil {
		if cred := loaded.CredentialFor(provider); len(cred.Keys) > 0 {
			return cred.Keys[0]
		}
	}
	return ""
}

// TestLiveProviders 仅在显式传入 -tags live（如 `task test:live`）时运行，对已配置环境变量密钥的厂商发起 1 次最小真实请求。
func TestLiveProviders(t *testing.T) {
	cli, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req := &core.SearchRequest{Query: "Model Context Protocol Go SDK", Count: 2, Detail: core.DetailSummary}

	t.Run("DeepSeek", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderDeepSeek)
		if k == "" {
			t.Skip("DEEPSEEK_API_KEY not set")
		}
		p, _, err := deepseek.New(deepseek.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Search(ctx, req)
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("live search failed: out=%+v err=%v", out, err)
		}
	})

	t.Run("Exa", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderExa)
		if k == "" {
			t.Skip("EXA_API_KEY not set")
		}
		p, _, err := exa.New(exa.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Search(ctx, req)
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("live search failed: out=%+v err=%v", out, err)
		}
	})

	t.Run("TinyFish", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderTinyFish)
		if k == "" {
			t.Skip("TINYFISH_API_KEY not set")
		}
		p, _, err := tinyfish.New(tinyfish.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Search(ctx, req)
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("live search failed: out=%+v err=%v", out, err)
		}
	})

	t.Run("TencentWSA", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderTencentWSA)
		if k == "" {
			t.Skip("TENCENT_WSA_API_KEY not set")
		}
		p, _, err := tencentwsa.New(tencentwsa.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Search(ctx, req)
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("live search failed: out=%+v err=%v", out, err)
		}
	})

	t.Run("Tavily", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderTavily)
		if k == "" {
			t.Skip("TAVILY_API_KEY not set")
		}
		p, _, err := tavily.New(tavily.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Search(ctx, req)
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("live search failed: out=%+v err=%v", out, err)
		}
	})

	t.Run("Brave", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderBrave)
		if k == "" {
			t.Skip("BRAVE_API_KEY not set")
		}
		p, _, err := brave.New(brave.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Search(ctx, req)
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("live search failed: out=%+v err=%v", out, err)
		}
	})

	t.Run("Keenable", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderKeenable)
		if k == "" {
			t.Skip("KEENABLE_API_KEY not set")
		}
		p, _, err := keenable.New(keenable.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Search(ctx, req)
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("live search failed: out=%+v err=%v", out, err)
		}
	})

	t.Run("Zhihu", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderZhihu)
		if k == "" {
			t.Skip("ZHIHU_API_KEY not set")
		}
		pWeb, _, err := zhihu.NewWeb(zhihu.WebOptions{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pWeb.Search(ctx, &core.SearchRequest{Query: "Go 语言 MCP SDK", Count: 2, Detail: core.DetailSummary})
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("live zhihu_web search failed: out=%+v err=%v", out, err)
		}
		pCommunity, _, err := zhihu.New(zhihu.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		outCommunity, err := pCommunity.Search(ctx, &core.SearchRequest{
			Query:  "Go 并发编程",
			Count:  2,
			Detail: core.DetailSummary,
		})
		if err != nil || len(outCommunity.Results) == 0 {
			t.Fatalf("live zhihu community search failed: out=%+v err=%v", outCommunity, err)
		}
	})

	t.Run("Linkup", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderLinkup)
		if k == "" {
			t.Skip("LINKUP_API_KEY not set")
		}
		p, _, err := linkup.New(linkup.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Search(ctx, req)
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("live search failed: out=%+v err=%v", out, err)
		}
	})

	t.Run("Parallel", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderParallel)
		if k == "" {
			t.Skip("PARALLEL_API_KEY not set")
		}
		p, _, err := parallel.New(parallel.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Search(ctx, req)
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("live search failed: out=%+v err=%v", out, err)
		}
	})

	t.Run("Firecrawl", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderFirecrawl)
		if k == "" {
			t.Skip("FIRECRAWL_API_KEY not set")
		}
		p, _, err := firecrawl.New(firecrawl.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Search(ctx, req)
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("live search failed: out=%+v err=%v", out, err)
		}
	})
}

// TestLiveFetchNotFoundContracts 验证各云端提取源在真实 404 目标页面上的响应均稳定映射为 core.CodeNotFound。
func TestLiveFetchNotFoundContracts(t *testing.T) {
	cli, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	req := &core.FetchRequest{URL: "https://example.com/nonexistent-veri-live-404-contract"}

	assertNotFound := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("expected not_found error, got nil")
		}
		if se := core.AsError(err); se.Code != core.CodeNotFound {
			t.Fatalf("expected CodeNotFound, got %+v", se)
		}
	}

	t.Run("TinyFish", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderTinyFish)
		if k == "" {
			t.Skip("TINYFISH_API_KEY not set")
		}
		p, _, err := tinyfish.New(tinyfish.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Fetch(ctx, req)
		assertNotFound(t, err)
	})

	t.Run("Tavily", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderTavily)
		if k == "" {
			t.Skip("TAVILY_API_KEY not set")
		}
		p, _, err := tavily.New(tavily.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Fetch(ctx, req)
		assertNotFound(t, err)
	})

	t.Run("Exa", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderExa)
		if k == "" {
			t.Skip("EXA_API_KEY not set")
		}
		p, _, err := exa.New(exa.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Fetch(ctx, req)
		assertNotFound(t, err)
	})

	t.Run("DeepSeek", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderDeepSeek)
		if k == "" {
			t.Skip("DEEPSEEK_API_KEY not set")
		}
		p, _, err := deepseek.New(deepseek.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Fetch(ctx, req)
		assertNotFound(t, err)
	})

	t.Run("Keenable", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderKeenable)
		if k == "" {
			t.Skip("KEENABLE_API_KEY not set")
		}
		p, _, err := keenable.New(keenable.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Fetch(ctx, req)
		assertNotFound(t, err)
	})

	t.Run("Linkup", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderLinkup)
		if k == "" {
			t.Skip("LINKUP_API_KEY not set")
		}
		p, _, err := linkup.New(linkup.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Fetch(ctx, req)
		assertNotFound(t, err)
	})

	t.Run("Parallel", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderParallel)
		if k == "" {
			t.Skip("PARALLEL_API_KEY not set")
		}
		p, _, err := parallel.New(parallel.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Fetch(ctx, req)
		assertNotFound(t, err)
	})

	t.Run("Firecrawl", func(t *testing.T) {
		k := firstCredentialEnv(spec.ProviderFirecrawl)
		if k == "" {
			t.Skip("FIRECRAWL_API_KEY not set")
		}
		p, _, err := firecrawl.New(firecrawl.Options{Keys: []string{k}}, cli)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Fetch(ctx, req)
		assertNotFound(t, err)
	})
}

type liveAskProgress struct {
	stages []core.AskStage
}

func (l *liveAskProgress) Progress(stage core.AskStage, _ string) {
	l.stages = append(l.stages, stage)
}

// TestLiveDeepSeekAsk 验证 DeepSeek Chat Completions SSE 联网综合回答的真实契约（正文、引用、进度、Token 用量）。
func TestLiveDeepSeekAsk(t *testing.T) {
	k := firstCredentialEnv(spec.ProviderDeepSeek)
	if k == "" {
		t.Skip("DEEPSEEK_API_KEY not configured in env or local vault")
	}
	cli, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := deepseek.New(deepseek.Options{Keys: []string{k}}, cli)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	prog := &liveAskProgress{}
	out, err := p.Ask(ctx, &core.AskRequest{
		Question: "用 2 句话概括 Go 1.27 正式版最重要的变化。",
		Depth:    core.AskDepthQuick,
	}, prog)
	if err != nil {
		t.Fatalf("DeepSeek live ask failed: %v", err)
	}
	if strings.TrimSpace(out.Text) == "" {
		t.Fatal("DeepSeek live ask returned empty text")
	}
	if len(out.Citations) == 0 {
		t.Fatalf("DeepSeek live ask returned 0 citations; text=%q", out.Text)
	}
	if out.Usage == nil || out.Usage.InputTokens <= 0 || out.Usage.OutputTokens <= 0 {
		t.Fatalf("DeepSeek live ask missing token usage: %+v", out.Usage)
	}
	if len(prog.stages) == 0 {
		t.Fatal("DeepSeek live ask emitted no progress events")
	}
}

// TestLiveXAIAsk 验证 xAI Responses API SSE（web_search）联网综合回答的真实契约（正文、[N] 归一引用、仅查阅来源、进度、账单）。
func TestLiveXAIAsk(t *testing.T) {
	k := firstCredentialEnv(spec.ProviderXAI)
	if k == "" {
		t.Skip("XAI_API_KEY not configured in env or local vault")
	}
	cli, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := xai.New(xai.Options{Keys: []string{k}}, cli)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	prog := &liveAskProgress{}
	out, err := p.Ask(ctx, &core.AskRequest{
		Question: "In 2 sentences, summarize the main highlights of Go 1.27.",
		Depth:    core.AskDepthQuick,
		Filters:  core.Filters{Sites: []string{"go.dev"}},
	}, prog)
	if err != nil {
		t.Fatalf("xAI live ask failed: %v", err)
	}
	if strings.TrimSpace(out.Text) == "" {
		t.Fatal("xAI live ask returned empty text")
	}
	if strings.Contains(out.Text, "[[1]](") {
		t.Fatalf("xAI live ask failed to normalize inline [[N]](url) citations: %q", out.Text)
	}
	if len(out.Citations) == 0 {
		t.Fatalf("xAI live ask returned 0 citations; text=%q", out.Text)
	}
	if out.Usage == nil || out.Usage.InputTokens <= 0 || out.Usage.OutputTokens <= 0 {
		t.Fatalf("xAI live ask missing token usage: %+v", out.Usage)
	}
	if out.Cost == nil || out.Cost.Currency != "USD" || out.Cost.Micros <= 0 || out.Cost.Estimated {
		t.Fatalf("xAI live ask missing exact USD cost from ticks: %+v", out.Cost)
	}
	if len(prog.stages) == 0 {
		t.Fatal("xAI live ask emitted no progress events")
	}
}

// TestLiveAnthropicCompatAsk 使用 DeepSeek 官方 Anthropic 兼容端点验证 anthropic 通用协议源与 llmwire/messages 真实流式全链路（无需 Anthropic 官方 Key）。
func TestLiveAnthropicCompatAsk(t *testing.T) {
	k := firstCredentialEnv(spec.ProviderDeepSeek)
	if k == "" {
		t.Skip("DEEPSEEK_API_KEY not configured in env or local vault")
	}
	cli, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := anthropic.New(anthropic.Options{
		Keys:          []string{k},
		BaseURL:       "https://api.deepseek.com/anthropic/v1",
		WebSearchTool: "deepseek_web_search",
		QuickModel:    "deepseek-flash",
		DeepModel:     "deepseek-flash",
	}, cli)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	prog := &liveAskProgress{}
	out, err := p.Ask(ctx, &core.AskRequest{
		Question: "In 2 sentences, what is the latest stable Go version?",
		Depth:    core.AskDepthQuick,
	}, prog)
	if err != nil {
		t.Fatalf("Anthropic compat live ask failed: %v", err)
	}
	if strings.TrimSpace(out.Text) == "" {
		t.Fatal("Anthropic compat live ask returned empty text")
	}
	if len(out.Citations) == 0 {
		t.Fatalf("Anthropic compat live ask returned 0 citations; text=%q", out.Text)
	}
	if out.Usage == nil || out.Usage.InputTokens <= 0 || out.Usage.OutputTokens <= 0 {
		t.Fatalf("Anthropic compat live ask missing token usage: %+v", out.Usage)
	}
	if len(prog.stages) == 0 {
		t.Fatal("Anthropic compat live ask emitted no progress events")
	}
}

// TestLiveAnthropicAsk 仅在显式提供 ANTHROPIC_API_KEY（或凭据库配置 anthropic）时验证官方端点。
func TestLiveAnthropicAsk(t *testing.T) {
	k := firstCredentialEnv(spec.ProviderAnthropic)
	if k == "" {
		t.Skip("ANTHROPIC_API_KEY not configured in env or local vault")
	}
	cli, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := anthropic.New(anthropic.Options{Keys: []string{k}}, cli)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	out, err := p.Ask(ctx, &core.AskRequest{
		Question: "In 2 sentences, summarize Go 1.27 highlights.",
		Depth:    core.AskDepthQuick,
	}, nil)
	if err != nil {
		t.Fatalf("Anthropic live ask failed: %v", err)
	}
	if strings.TrimSpace(out.Text) == "" || out.Usage == nil {
		t.Fatalf("unexpected Anthropic live outcome: %+v", out)
	}
}
