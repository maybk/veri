package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"veri/internal/config"
	"veri/internal/core"
	"veri/internal/spec"
)

type askProgressRecorder struct {
	events []string
}

func (r *askProgressRecorder) Progress(stage core.AskStage, detail string) {
	r.events = append(r.events, string(stage)+":"+detail)
}

func TestAppAskAndMCPAndScrubAndDoctor(t *testing.T) {
	const testKey = "sk-deepseek-super-secret-token-12345"
	var chatCalls atomic.Int32
	var searchCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/chat/completions":
			chatCalls.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("X-Request-ID", "req-"+testKey)
			_, _ = io.WriteString(w, ""+
				"data: {\"id\":\"chatcmpl-1\",\"model\":\"deepseek-flash-"+testKey+"\",\"choices\":[{\"index\":0,\"delta\":{\"server_tool_event\":{\"tool\":\"deepseek_web_search\",\"queries\":[\"go release "+testKey+"\"]}}}]}\n\n"+
				"data: {\"id\":\"chatcmpl-1\",\"model\":\"deepseek-flash-"+testKey+"\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Go latest release info echoing "+testKey+" and enough text to test truncation budget cleanly.\"}}]}\n\n"+
				"data: {\"id\":\"chatcmpl-1\",\"model\":\"deepseek-flash-"+testKey+"\",\"choices\":[{\"index\":0,\"delta\":{\"annotations\":[{\"type\":\"url_citation\",\"url_citation\":{\"url\":\"https://go.dev/doc/devel/release?token="+testKey+"\",\"title\":\"Release "+testKey+"\",\"site_name\":\"Site "+testKey+"\",\"start_index\":0,\"end_index\":10}}]},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":120,\"completion_tokens\":40,\"total_tokens\":160}}\n\n"+
				"data: [DONE]\n\n")
		case "/v1/tools/search":
			searchCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"results":[{"title":"Go","url":"https://go.dev","snippet":"Go language"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	cfgBody := "[ask]\nenabled = true\n[mcp]\nask_max_chars = 60\n[providers.deepseek]\nbase_url = \"" + srv.URL + "\"\nask_enabled = true\nask_concurrency = 2\ndeep_effort = \"high\"\n"
	if err := os.WriteFile(cfgPath, []byte(cfgBody), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := config.LoadWithEnv(cfgPath, func(k string) string {
		if k == spec.EnvDeepSeekAPIKey {
			return testKey
		}
		return ""
	})
	if err != nil {
		t.Fatalf("LoadWithEnv: %v", err)
	}

	a, err := NewWithStderr(loaded, "test", io.Discard)
	if err != nil {
		t.Fatalf("NewWithStderr: %v", err)
	}
	a.liveGitHubProbeURL = liveProbeDisabledSentinel
	a.liveLocalProbeURL = liveProbeDisabledSentinel

	if got := a.EnabledAnswerers(); len(got) != 1 || got[0] != spec.ProviderDeepSeek {
		t.Fatalf("EnabledAnswerers = %v, want [deepseek]", got)
	}

	// CLI Ask: 脱敏进度、正文、引用；且连续调用不命中缓存。
	rec1 := &askProgressRecorder{}
	env1, err := a.Ask(context.Background(), &core.AskRequest{Question: "latest go release"}, rec1)
	if err != nil {
		t.Fatalf("App.Ask: %v", err)
	}
	if !env1.OK || env1.Answer == nil {
		t.Fatalf("unexpected ask envelope: %+v", env1)
	}
	if strings.Contains(env1.Answer.Text, testKey) || strings.Contains(env1.Answer.Model, testKey) {
		t.Fatalf("secret leaked in Answer: model=%q text=%q", env1.Answer.Model, env1.Answer.Text)
	}
	if id := env1.Meta.Providers[0].RequestID; id == "" || strings.Contains(id, testKey) {
		t.Fatal("upstream request ID was not preserved and scrubbed")
	}
	for _, c := range env1.Answer.Citations {
		if strings.Contains(c.URL, testKey) || strings.Contains(c.Title, testKey) || strings.Contains(c.Site, testKey) || strings.Contains(c.Source, testKey) {
			t.Fatalf("secret leaked in Citation: %+v", c)
		}
	}
	for _, ev := range rec1.events {
		if strings.Contains(ev, testKey) {
			t.Fatalf("secret leaked in progress event: %q", ev)
		}
	}
	if len(rec1.events) == 0 {
		t.Fatal("expected progress events")
	}

	// 回归：HTML 实体或零宽字符拆分的密钥必须先归一再脱敏，防止进度事件还原明文凭据。
	obfRec := &askProgressRecorder{}
	wrapped := a.wrapAskSink(obfRec)
	wrapped.Progress(core.AskStageSearching, "query sk&#45;deepseek&#45;super&#45;secret&#45;token&#45;12345 and sk-\u200bdeepseek-super-secret-token-12345")
	if len(obfRec.events) != 1 || strings.Contains(obfRec.events[0], testKey) {
		t.Fatalf("obfuscated secret reconstructed after scrub: %+v", obfRec.events)
	}

	// MCP Ask: 遵守 mcp.ask_max_chars 且不做缓存（chatCalls 递增至 2）。
	rec2 := &askProgressRecorder{}
	env2, err := a.AskMCP(context.Background(), &core.AskRequest{Question: "latest go release"}, rec2)
	if err != nil {
		t.Fatalf("App.AskMCP: %v", err)
	}
	if !env2.Meta.Truncated {
		t.Fatalf("expected MCP ask truncation with ask_max_chars=60, text=%q", env2.Answer.Text)
	}
	if chatCalls.Load() != 2 {
		t.Fatalf("chatCalls = %d, want 2 (ask must never cache)", chatCalls.Load())
	}

	// Doctor: 展示 AskChain 与双端开关状态且 --live 绝不触发 chat/completions。
	chatBefore := chatCalls.Load()
	rep := a.RunDoctor(context.Background(), "en-US", "test", true)
	if rep.EnabledAnswerer != 1 || len(rep.AskChain) != 1 || rep.AskChain[0] != spec.ProviderDeepSeek || !rep.AskCLIEnabled || !rep.AskMCPEnabled {
		t.Fatalf("doctor ask state = chain:%v count:%d cli:%v mcp:%v", rep.AskChain, rep.EnabledAnswerer, rep.AskCLIEnabled, rep.AskMCPEnabled)
	}
	if chatCalls.Load() != chatBefore {
		t.Fatalf("doctor --live must not call answerers, got %d extra chat calls", chatCalls.Load()-chatBefore)
	}
	if searchCalls.Load() != 1 {
		t.Fatalf("expected doctor --live to probe search once, got %d", searchCalls.Load())
	}
}

func TestAppAskFeatureSwitchGating(t *testing.T) {
	var upstreamCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upstreamCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-1\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	envFn := func(k string) string {
		if k == spec.EnvDeepSeekAPIKey {
			return "sk-switch-gate-key"
		}
		return ""
	}
	newApp := func(tomlCfg string) *App {
		t.Helper()
		p := filepath.Join(t.TempDir(), "config.toml")
		body := tomlCfg + "\n[providers.deepseek]\nbase_url = \"" + srv.URL + "\"\nask_enabled = true\nask_concurrency = 0\n"
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		loaded, err := config.LoadWithEnv(p, envFn)
		if err != nil {
			t.Fatalf("LoadWithEnv: %v", err)
		}
		a, err := NewWithStderr(loaded, "test", io.Discard)
		if err != nil {
			t.Fatalf("NewWithStderr: %v", err)
		}
		return a
	}

	// 1. 默认关闭：CLI 与 MCP 均直接返回 CodeNotEnabled，不发起上游请求，且脱敏/去空白并容忍 nil req。
	aOff := newApp("")
	if env, err := aOff.Ask(context.Background(), &core.AskRequest{Question: "  q sk-switch-gate-key  "}, nil); err == nil || core.AsError(err).Code != core.CodeNotEnabled || env == nil || env.OK || strings.Contains(env.Query, "sk-switch-gate-key") || strings.HasPrefix(env.Query, " ") {
		t.Fatalf("default CLI Ask should fail with scrubbed trimmed query and CodeNotEnabled: env=%+v err=%v", env, err)
	}
	if env, err := aOff.AskMCP(context.Background(), nil, nil); err == nil || core.AsError(err).Code != core.CodeNotEnabled || env == nil || env.OK {
		t.Fatalf("default MCP Ask with nil req should fail cleanly with CodeNotEnabled: env=%+v err=%v", env, err)
	}
	for _, st := range aOff.ProviderStatuses() {
		if st.Name == spec.ProviderDeepSeek && !strings.Contains(st.Details, "ask_conc=2") {
			t.Fatalf("expected zero ask_concurrency normalized to ask_conc=2 in status details, got %q", st.Details)
		}
	}
	if upstreamCalls.Load() != 0 {
		t.Fatalf("disabled ask must not hit upstream, got %d calls", upstreamCalls.Load())
	}

	// 2. 总开关开启但分端关闭：CLI/MCP 各自按独立覆写生效。
	aGlobalNoMCP := newApp("[ask]\nenabled = true\n[ask.mcp]\nenabled = false\n")
	if env, err := aGlobalNoMCP.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil); err != nil || !env.OK {
		t.Fatalf("global-on/mcp-off CLI Ask should succeed: env=%+v err=%v", env, err)
	}
	if _, err := aGlobalNoMCP.AskMCP(context.Background(), &core.AskRequest{Question: "q"}, nil); err == nil || core.AsError(err).Code != core.CodeNotEnabled {
		t.Fatalf("global-on/mcp-off AskMCP should fail with CodeNotEnabled: err=%v", err)
	}
	aGlobalNoCLI := newApp("[ask]\nenabled = true\n[ask.cli]\nenabled = false\n")
	if _, err := aGlobalNoCLI.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil); err == nil || core.AsError(err).Code != core.CodeNotEnabled {
		t.Fatalf("global-on/cli-off Ask should fail with CodeNotEnabled: err=%v", err)
	}
	if env, err := aGlobalNoCLI.AskMCP(context.Background(), &core.AskRequest{Question: "q"}, nil); err != nil || !env.OK {
		t.Fatalf("global-on/cli-off AskMCP should succeed: env=%+v err=%v", env, err)
	}

	// 3. 总开关关闭但仅开启 CLI 或仅开启 MCP。
	aCLIOnly := newApp("[ask.cli]\nenabled = true\n")
	if env, err := aCLIOnly.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil); err != nil || !env.OK {
		t.Fatalf("CLI-only Ask should succeed: env=%+v err=%v", env, err)
	}
	if _, err := aCLIOnly.AskMCP(context.Background(), &core.AskRequest{Question: "q"}, nil); err == nil || core.AsError(err).Code != core.CodeNotEnabled {
		t.Fatalf("CLI-only AskMCP should fail with CodeNotEnabled: err=%v", err)
	}

	// 3. 仅开启 MCP（ask.mcp.enabled = true）：MCP 成功、CLI 被拒。
	aMCPOnly := newApp("[ask.mcp]\nenabled = true\n")
	if _, err := aMCPOnly.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil); err == nil || core.AsError(err).Code != core.CodeNotEnabled {
		t.Fatalf("MCP-only Ask should fail with CodeNotEnabled: err=%v", err)
	}
	if env, err := aMCPOnly.AskMCP(context.Background(), &core.AskRequest{Question: "q"}, nil); err != nil || !env.OK {
		t.Fatalf("MCP-only AskMCP should succeed: env=%+v err=%v", env, err)
	}
}

func TestAppDeepSeekAskOptInDefaultOff(t *testing.T) {
	var searchCalls, chatCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tools/search":
			searchCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"results":[{"title":"Go","url":"https://go.dev","snippet":"Go language"}]}`)
		case "/chat/completions":
			chatCalls.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-1\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	body := "[ask]\nenabled = true\n[providers.deepseek]\nbase_url = \"" + srv.URL + "\"\n"
	if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadWithEnv(cfgPath, func(k string) string {
		if k == spec.EnvDeepSeekAPIKey {
			return "sk-ds-optin-test"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("LoadWithEnv: %v", err)
	}
	a, err := NewWithStderr(loaded, "test", io.Discard)
	if err != nil {
		t.Fatalf("NewWithStderr: %v", err)
	}

	if got := a.EnabledSearchers(); len(got) != 1 || got[0] != spec.ProviderDeepSeek {
		t.Fatalf("EnabledSearchers = %v, want [deepseek]", got)
	}
	if got := a.EnabledAnswerers(); len(got) != 0 {
		t.Fatalf("EnabledAnswerers = %v, want empty when ask_enabled=false", got)
	}
	for _, st := range a.ProviderStatuses() {
		if st.Name == spec.ProviderDeepSeek {
			if st.Role != "search,fetch" || st.Details != "concurrency=4, ask=off" {
				t.Fatalf("deepseek status = %+v, want role=search,fetch details=concurrency=4, ask=off", st)
			}
		}
	}

	// Search 正常工作，不依赖 ask_enabled。
	sEnv, sErr := a.Search(context.Background(), &core.SearchRequest{Query: "golang"})
	if sErr != nil || !sEnv.OK || searchCalls.Load() != 1 {
		t.Fatalf("deepseek search failed: env=%+v err=%v calls=%d", sEnv, sErr, searchCalls.Load())
	}

	// 默认 ask、显式 -p deepseek 与 -o deepseek.effort 均不触发上游聊天接口，且均返回精准 opt-in 提示。
	if _, err := a.Ask(context.Background(), &core.AskRequest{Question: "q"}, nil); err == nil || core.AsError(err).Code != core.CodeNoProvider || core.AsError(err).HintKey != "hint.no_answer_provider_opt_in" {
		t.Fatalf("expected CodeNoProvider with hint.no_answer_provider_opt_in when deepseek is configured, got %+v", core.AsError(err))
	}
	for _, req := range []*core.AskRequest{
		{Question: "q", Providers: []string{spec.ProviderDeepSeek}},
		{Question: "q", Options: map[string]string{spec.OptDeepSeekEffort: spec.DeepSeekEffortMax}},
	} {
		_, askErr := a.Ask(context.Background(), req, nil)
		se := core.AsError(askErr)
		if se == nil || se.Code != core.CodeNotEnabled || se.MsgKey != "err.answer_provider_opt_in_disabled" || se.HintKey != "hint.answer_provider_opt_in_disabled" {
			t.Fatalf("req=%+v: expected opt-in disabled error, got %+v", req, se)
		}
	}
	if chatCalls.Load() != 0 {
		t.Fatalf("ask_enabled=false must never call /chat/completions, got %d", chatCalls.Load())
	}
}
