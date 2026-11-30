package cli

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"veri/clikit"
	"veri/clikit/i18n"
	"veri/internal/app"
	"veri/internal/core"
	"veri/internal/spec"
)

func TestAskCommandEndToEnd(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, ""+
			"data: {\"id\":\"chatcmpl-cli\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{},\"server_tool_event\":{\"type\":\"call_started\",\"call\":{\"action\":{\"type\":\"search\",\"queries\":[\"go release\"]}}}}]}\n\n"+
			"data: {\"id\":\"chatcmpl-cli\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Go 1.27 adds json/v2.\"}}]}\n\n"+
			"data: {\"id\":\"chatcmpl-cli\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"annotations\":[{\"type\":\"url_citation\",\"url_citation\":{\"url\":\"https://go.dev/doc/devel/release\",\"title\":\"Go Releases\",\"start_index\":0,\"end_index\":7}}]},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":80,\"completion_tokens\":15,\"total_tokens\":95,\"prompt_tokens_details\":{\"cached_tokens\":32}}}\n\n"+
			"data: [DONE]\n\n")
	}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[ask]\nenabled = true\n[providers.deepseek]\nbase_url = \""+srv.URL+"\"\nask_enabled = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	envFn := func(k string) string {
		if k == spec.EnvDeepSeekAPIKey {
			return "sk-cli-ask-test-key"
		}
		return ""
	}

	// 0. 默认配置下（未开启 ask）直接拒绝并返回退出码 3（含本地化中文提示与 --json 机器信封），绝不访问上游。
	defaultCfgPath := filepath.Join(t.TempDir(), "default.toml")
	if err := os.WriteFile(defaultCfgPath, []byte("[providers.deepseek]\nbase_url = \""+srv.URL+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var offOut, offErr bytes.Buffer
	offCode := ExecuteContext(t.Context(),
		[]string{"--config", defaultCfgPath, "--ui-lang", "zh", "ask", "What is new in Go 1.27?"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &offOut, &offErr, envFn)
	if offCode != clikit.ExitConfig || offOut.Len() != 0 || !strings.Contains(offErr.String(), "ask.enabled true") || !strings.Contains(offErr.String(), "ask.cli.enabled true") {
		t.Fatalf("disabled ask must exit 3 with localized enable hints and empty stdout: code=%d out=%q err=%s", offCode, offOut.String(), offErr.String())
	}
	var offJSONOut, offJSONErr bytes.Buffer
	offJSONCode := ExecuteContext(t.Context(),
		[]string{"--config", defaultCfgPath, "ask", "--json", "What is new in Go 1.27?"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &offJSONOut, &offJSONErr, envFn)
	var offEnv core.Envelope
	if offJSONCode != clikit.ExitConfig || offJSONErr.Len() != 0 || json.Unmarshal(offJSONOut.Bytes(), &offEnv) != nil || offEnv.OK || offEnv.Kind != spec.KindAsk || offEnv.Error == nil || offEnv.Error.Code != core.CodeNotEnabled {
		t.Fatalf("disabled ask --json envelope mismatch: code=%d out=%s err=%s", offJSONCode, offJSONOut.String(), offJSONErr.String())
	}
	if hits.Load() != 0 {
		t.Fatalf("disabled ask must never hit upstream server, got %d hits", hits.Load())
	}

	// 1. Markdown 输出 + stderr 摘要。
	var out, errBuf bytes.Buffer
	code := ExecuteContext(context.Background(),
		[]string{"--config", cfgPath, "--ui-lang", "en", "ask", "What is new in Go 1.27?"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
	if code != clikit.ExitOK {
		t.Fatalf("ask md exit=%d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Go 1.27[1] adds json/v2.") || !strings.Contains(out.String(), "## Sources") {
		t.Fatalf("unexpected ask md stdout:\n%s", out.String())
	}
	if !strings.Contains(errBuf.String(), "deepseek/deepseek-flash") || !strings.Contains(errBuf.String(), "80 in (cached 32) / 15 out") {
		t.Fatalf("unexpected ask stderr summary:\n%s", errBuf.String())
	}

	// 2. JSON 输出（含 kind="ask"、answer、usage）。
	out.Reset()
	errBuf.Reset()
	code = ExecuteContext(context.Background(),
		[]string{"--config", cfgPath, "--ui-lang", "en", "ask", "--json", "-s", "example.com", "What is new in Go 1.27?"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
	if code != clikit.ExitOK || errBuf.Len() != 0 {
		t.Fatalf("ask json exit=%d, stderr=%s", code, errBuf.String())
	}
	var env core.Envelope
	if err := json.Unmarshal(out.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal ask json: %v\n%s", err, out.String())
	}
	if !env.OK || env.Kind != spec.KindAsk || env.Answer == nil || len(env.Answer.Citations) != 1 || !env.Answer.Citations[0].OutOfScope {
		t.Fatalf("unexpected ask json envelope: %+v", env)
	}

	// 3. --format urls 输出仅包含已引用 URL。
	out.Reset()
	errBuf.Reset()
	code = ExecuteContext(context.Background(),
		[]string{"--config", cfgPath, "-q", "ask", "--format", "urls", "What is new in Go 1.27?"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
	if code != clikit.ExitOK || out.String() != "https://go.dev/doc/devel/release\n" {
		t.Fatalf("ask urls exit=%d stdout=%q stderr=%q", code, out.String(), errBuf.String())
	}

	// 4. --strict 跳过非原生问答源返回退出码 2 且带参数化中文提示（含缺失维度 sites）。
	out.Reset()
	errBuf.Reset()
	code = ExecuteContext(context.Background(),
		[]string{"--config", cfgPath, "--ui-lang", "zh", "ask", "--strict", "-s", "go.dev", "Go 1.27"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
	if code != clikit.ExitUsage {
		t.Fatalf("ask strict exit=%d, want %d; stderr=%s", code, clikit.ExitUsage, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "--strict") || !strings.Contains(errBuf.String(), "sites") {
		t.Fatalf("expected parameterized --strict dims hint in stderr: %s", errBuf.String())
	}

	// 4.5 负数 --timeout 返回退出码 2。
	out.Reset()
	errBuf.Reset()
	code = ExecuteContext(context.Background(),
		[]string{"--config", cfgPath, "--ui-lang", "en", "ask", "--timeout", "-5s", "Go 1.27"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
	if code != clikit.ExitUsage || !strings.Contains(errBuf.String(), "--timeout") {
		t.Fatalf("ask negative timeout exit=%d, want %d; stderr=%s", code, clikit.ExitUsage, errBuf.String())
	}

	// 5. 拦截疑似 API key 作为问题传入。
	out.Reset()
	errBuf.Reset()
	code = ExecuteContext(context.Background(),
		[]string{"--config", cfgPath, "--ui-lang", "en", "ask", "sk-1234567890abcdefghijklmnop"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
	if code != clikit.ExitUsage {
		t.Fatalf("secret as question exit=%d, want %d", code, clikit.ExitUsage)
	}

	// 6. 中文界面下 stderr ask notes 全部本地化，不泄露内部英文 note 字符串。
	out.Reset()
	errBuf.Reset()
	code = ExecuteContext(context.Background(),
		[]string{"--config", cfgPath, "--ui-lang", "zh", "ask", "-s", "example.com", "-t", "7d", "Go 1.27 变化"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
	if code != clikit.ExitOK {
		t.Fatalf("ask zh notes exit=%d, stderr=%s", code, errBuf.String())
	}
	zhStderr := errBuf.String()
	for _, forbidden := range []string{"prompt constraints applied", "cited source(s) fell outside", "freshness constraint applied via prompt"} {
		if strings.Contains(zhStderr, forbidden) {
			t.Fatalf("raw English ask note leaked in zh stderr:\n%s", zhStderr)
		}
	}
	if !strings.Contains(zhStderr, "提示词约束") || !strings.Contains(zhStderr, "超出过滤条件") {
		t.Fatalf("expected localized zh ask notes in stderr:\n%s", zhStderr)
	}

	// 7. 单厂商 -o 自动定向时中文 stderr 同样本地化输出。
	out.Reset()
	errBuf.Reset()
	code = ExecuteContext(context.Background(),
		[]string{"--config", cfgPath, "--ui-lang", "zh", "ask", "-o", "deepseek.effort=max", "Go 1.27"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
	if code != clikit.ExitOK || !strings.Contains(errBuf.String(), "自动路由至 deepseek") || strings.Contains(errBuf.String(), "auto-routed to") {
		t.Fatalf("expected localized zh auto-routed note: code=%d stderr=%s", code, errBuf.String())
	}

	// 8. 无问答源或自动定向目标未启用时，中文报错与修复提示完全本地化且仅推荐问答源（绝不误推 keenable/exa）。
	out.Reset()
	errBuf.Reset()
	code = ExecuteContext(context.Background(),
		[]string{"--config", cfgPath, "--ui-lang", "zh", "ask", "测试问题"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, func(k string) string {
			if k == spec.EnvZhihuAPIKey {
				return "zhihu-only-key"
			}
			return ""
		})
	if code != clikit.ExitConfig || !strings.Contains(errBuf.String(), "当前没有已启用的问答源") || !strings.Contains(errBuf.String(), "xai") || strings.Contains(errBuf.String(), "keenable") || strings.Contains(errBuf.String(), "ask_enabled") {
		t.Fatalf("expected localized answer-specific no_provider error without deepseek opt-in noise: code=%d stderr=%s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = ExecuteContext(context.Background(),
		[]string{"--config", cfgPath, "--ui-lang", "zh", "ask", "-o", "xai.sources=x", "测试问题"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
	if code != clikit.ExitConfig || !strings.Contains(errBuf.String(), "veri key set xai") || strings.Contains(errBuf.String(), "inferred from option") {
		t.Fatalf("expected localized inferred disabled error: code=%d stderr=%s", code, errBuf.String())
	}

	// 9. deepseek 默认关闭问答（ask_enabled=false）时，显式 -p deepseek 或 -o deepseek.effort 给出精准开启指引而非误导去配 Key。
	dsAskOffCfg := filepath.Join(t.TempDir(), "ds-ask-off.toml")
	if err := os.WriteFile(dsAskOffCfg, []byte("[ask]\nenabled = true\n[providers.deepseek]\nbase_url = \""+srv.URL+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--config", dsAskOffCfg, "--ui-lang", "zh", "ask", "-p", "deepseek", "测试问题"},
		{"--config", dsAskOffCfg, "--ui-lang", "zh", "ask", "-o", "deepseek.effort=max", "测试问题"},
	} {
		out.Reset()
		errBuf.Reset()
		code = ExecuteContext(context.Background(), args, nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
		if code != clikit.ExitConfig || !strings.Contains(errBuf.String(), "providers.deepseek.ask_enabled true") || strings.Contains(errBuf.String(), "veri key set deepseek") {
			t.Fatalf("args=%v: expected deepseek opt-in hint without key hint, code=%d stderr=%s", args, code, errBuf.String())
		}
	}
}

func TestDoctorTieredReadinessCombinations(t *testing.T) {
	cases := []struct {
		name     string
		tomlCfg  string
		env      map[string]string
		wantCode int
		wantOut  []string
		forbid   []string
	}{
		{
			name:     "zero_searchers_zero_answerers_exits_3",
			env:      map[string]string{},
			wantCode: clikit.ExitConfig,
			wantOut:  []string{"No search or answer provider API key configured", "Ask chain (CLI: off, MCP: off): none", "Completed with 1 warning/error item(s)."},
		},
		{
			name:     "zero_searchers_one_answerer_ask_off_exits_3",
			env:      map[string]string{spec.EnvAnthropicAPIKey: "sk-ant-doc-test"},
			wantCode: clikit.ExitConfig,
			wantOut:  []string{"ERROR: No search provider configured and `ask` is disabled (off by default)", "veri config set ask.enabled true", "Ask chain (CLI: off, MCP: off): anthropic"},
		},
		{
			name:     "zero_searchers_one_answerer_ask_cli_on_warns_exits_0",
			tomlCfg:  "[ask.cli]\nenabled = true\n",
			env:      map[string]string{spec.EnvAnthropicAPIKey: "sk-ant-doc-test"},
			wantCode: clikit.ExitOK,
			wantOut:  []string{"WARNING: No search provider configured", "`ask` is enabled", "Ask chain (CLI: on, MCP: off): anthropic", "veri config set ask.mcp.enabled true", "Completed with 1 warning/error item(s)."},
		},
		{
			name:     "one_searcher_zero_answerers_ok_exits_0_no_ask_noise",
			env:      map[string]string{spec.EnvBraveAPIKey: "brv-doc-test"},
			wantCode: clikit.ExitOK,
			wantOut:  []string{"Ask chain (CLI: off, MCP: off): none", "All checks passed (1 searchers, 2 fetchers, 0 answerers enabled)."},
			forbid:   []string{"veri config set ask.enabled true", "veri config set ask.mcp.enabled true", "no answer provider is configured", "ask_enabled"},
		},
		{
			name:     "deepseek_default_search_only_no_ask_noise",
			env:      map[string]string{spec.EnvDeepSeekAPIKey: "sk-ds-doc-test"},
			wantCode: clikit.ExitOK,
			wantOut:  []string{"Ask chain (CLI: off, MCP: off): none", "concurrency=4, ask=off", "All checks passed (1 searchers, 3 fetchers, 0 answerers enabled)."},
			forbid:   []string{"veri config set ask.enabled true", "veri config set ask.mcp.enabled true"},
		},
		{
			name:     "deepseek_default_ask_on_hints_opt_in",
			tomlCfg:  "[ask]\nenabled = true\n",
			env:      map[string]string{spec.EnvDeepSeekAPIKey: "sk-ds-doc-test"},
			wantCode: clikit.ExitOK,
			wantOut:  []string{"Ask chain (CLI: on, MCP: on): none", "providers.deepseek.ask_enabled true", "All checks passed (1 searchers, 3 fetchers, 0 answerers enabled)."},
		},
		{
			name:     "one_searcher_zero_answerers_ask_on_hints_answer_key",
			tomlCfg:  "[ask]\nenabled = true\n",
			env:      map[string]string{spec.EnvBraveAPIKey: "brv-doc-test"},
			wantCode: clikit.ExitOK,
			wantOut:  []string{"Ask chain (CLI: on, MCP: on): none", "no answer provider is configured", "All checks passed (1 searchers, 2 fetchers, 0 answerers enabled)."},
			forbid:   []string{"providers.deepseek.ask_enabled"},
		},
		{
			name:     "one_searcher_one_answerer_default_off_ok_exits_0",
			tomlCfg:  "[providers.deepseek]\nask_enabled = true\n",
			env:      map[string]string{spec.EnvDeepSeekAPIKey: "sk-ds-doc-test"},
			wantCode: clikit.ExitOK,
			wantOut:  []string{"Ask chain (CLI: off, MCP: off): deepseek", "veri config set ask.enabled true", "All checks passed (1 searchers, 3 fetchers, 1 answerers enabled)."},
		},
		{
			name:     "one_searcher_one_answerer_mcp_only_hints_cli",
			tomlCfg:  "[ask.mcp]\nenabled = true\n[providers.deepseek]\nask_enabled = true\n",
			env:      map[string]string{spec.EnvDeepSeekAPIKey: "sk-ds-doc-test"},
			wantCode: clikit.ExitOK,
			wantOut:  []string{"Ask chain (CLI: off, MCP: on): deepseek", "veri config set ask.cli.enabled true", "All checks passed (1 searchers, 3 fetchers, 1 answerers enabled)."},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfgPath := filepath.Join(t.TempDir(), "config.toml")
			if tc.tomlCfg != "" {
				if err := os.WriteFile(cfgPath, []byte(tc.tomlCfg), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var out, errBuf bytes.Buffer
			code := ExecuteContext(context.Background(),
				[]string{"--config", cfgPath, "--no-color", "--ui-lang", "en", "doctor"},
				nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, func(k string) string {
					return tc.env[k]
				})
			if code != tc.wantCode {
				t.Fatalf("%s: exit=%d, want %d\nstdout:\n%s\nstderr:\n%s", tc.name, code, tc.wantCode, out.String(), errBuf.String())
			}
			for _, sub := range tc.wantOut {
				if !strings.Contains(out.String(), sub) {
					t.Fatalf("%s: missing %q in doctor output:\n%s", tc.name, sub, out.String())
				}
			}
			for _, bad := range tc.forbid {
				if strings.Contains(out.String(), bad) {
					t.Fatalf("%s: unexpected %q in doctor output:\n%s", tc.name, bad, out.String())
				}
			}
		})
	}

	// 当 ask.enabled = true 时 doctor 同时展示 CLI/MCP 开启、不再输出未开启提示，且 JSON 中 ask_cli_enabled 与 ask_mcp_enabled 均为 true。
	cfgAskOn := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgAskOn, []byte("[ask]\nenabled = true\n[providers.deepseek]\nask_enabled = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	envDS := func(k string) string {
		if k == spec.EnvDeepSeekAPIKey {
			return "sk-ds-doc-on-test"
		}
		return ""
	}
	var outOn, errOn bytes.Buffer
	codeOn := ExecuteContext(context.Background(),
		[]string{"--config", cfgAskOn, "--no-color", "--ui-lang", "en", "doctor"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &outOn, &errOn, envDS)
	if codeOn != clikit.ExitOK || !strings.Contains(outOn.String(), "Ask chain (CLI: on, MCP: on): deepseek") ||
		strings.Contains(outOn.String(), "veri config set ask.") {
		t.Fatalf("doctor should show CLI/MCP on and hide ask disabled hints: code=%d out:\n%s", codeOn, outOn.String())
	}
	var outOnJSON, errOnJSON bytes.Buffer
	codeOnJSON := ExecuteContext(context.Background(),
		[]string{"--config", cfgAskOn, "doctor", "--json"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &outOnJSON, &errOnJSON, envDS)
	var repOn app.DoctorReport
	if codeOnJSON != clikit.ExitOK || json.Unmarshal(outOnJSON.Bytes(), &repOn) != nil || !repOn.AskCLIEnabled || !repOn.AskMCPEnabled || len(repOn.AskChainGlobal) != 0 {
		t.Fatalf("expected ask_cli_enabled & ask_mcp_enabled true and empty ask_chain_global with single answerer: code=%d rep=%+v", codeOnJSON, repOn)
	}

	// 同时配置 deepseek + xai 时，doctor 展示中文/非中文双问答路由并在 --json 中输出 ask_chain_global。
	envDual := func(k string) string {
		switch k {
		case spec.EnvDeepSeekAPIKey:
			return "sk-ds-doc-dual-test"
		case spec.EnvXAIAPIKey:
			return "xai-doc-dual-test"
		default:
			return ""
		}
	}
	var outDual, errDual bytes.Buffer
	codeDual := ExecuteContext(context.Background(),
		[]string{"--config", cfgAskOn, "--no-color", "--ui-lang", "en", "doctor"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &outDual, &errDual, envDual)
	if codeDual != clikit.ExitOK ||
		!strings.Contains(outDual.String(), "Ask chain (CLI: on, MCP: on, Chinese): deepseek -> xai") ||
		!strings.Contains(outDual.String(), "Ask chain (non-Chinese): xai -> deepseek") {
		t.Fatalf("doctor should show split Chinese/non-Chinese ask chains: code=%d out:\n%s", codeDual, outDual.String())
	}
	var outDualJSON, errDualJSON bytes.Buffer
	codeDualJSON := ExecuteContext(context.Background(),
		[]string{"--config", cfgAskOn, "doctor", "--json"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &outDualJSON, &errDualJSON, envDual)
	var repDual app.DoctorReport
	if codeDualJSON != clikit.ExitOK || json.Unmarshal(outDualJSON.Bytes(), &repDual) != nil ||
		!slices.Equal(repDual.AskChain, []string{spec.ProviderDeepSeek, spec.ProviderXAI}) ||
		!slices.Equal(repDual.AskChainGlobal, []string{spec.ProviderXAI, spec.ProviderDeepSeek}) {
		t.Fatalf("unexpected doctor --json split ask chains: code=%d rep=%+v", codeDualJSON, repDual)
	}

	// 自定义子集 ask.providers=["deepseek"] + ask.providers_global=["xai"] 时，doctor 精确反映主链与非中文链（不混入额外源）。
	cfgSubset := filepath.Join(t.TempDir(), "subset.toml")
	if err := os.WriteFile(cfgSubset, []byte("[ask]\nenabled = true\nproviders = [\"deepseek\"]\nproviders_global = [\"xai\"]\n[providers.deepseek]\nask_enabled = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var outSub, errSub bytes.Buffer
	codeSub := ExecuteContext(context.Background(),
		[]string{"--config", cfgSubset, "--no-color", "--ui-lang", "en", "doctor"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &outSub, &errSub, envDual)
	if codeSub != clikit.ExitOK ||
		!strings.Contains(outSub.String(), "Ask chain (CLI: on, MCP: on, Chinese): deepseek\n") ||
		!strings.Contains(outSub.String(), "Ask chain (non-Chinese): xai\n") {
		t.Fatalf("doctor subset ask chains mismatch: code=%d out:\n%s", codeSub, outSub.String())
	}
}

func TestDoctorCustomHeadersWarningsAndPlaintextAudit(t *testing.T) {
	t.Run("missing env/vault refs warn and sensitive plaintext hints without leaking secret", func(t *testing.T) {
		cfgPath := filepath.Join(t.TempDir(), spec.ConfigFileName)
		const plainSecret = "Bearer raw-gateway-secret-123456"
		tomlCfg := "" +
			"[providers.anthropic.custom_headers]\n" +
			"X-Title = \"veri\"\n" +
			"X-Relay-Secret = \"" + plainSecret + "\"\n" +
			"cf-aig-authorization = \"vault:missing_cf\"\n" +
			"X-Env-Header = \"env:MISSING_GATEWAY_ENV\"\n"
		if err := os.WriteFile(cfgPath, []byte(tomlCfg), 0o600); err != nil {
			t.Fatal(err)
		}
		envFn := func(k string) string {
			if k == spec.EnvDeepSeekAPIKey {
				return "sk-ds-doc-hdr-test"
			}
			return ""
		}

		var out, errBuf bytes.Buffer
		code := ExecuteContext(context.Background(),
			[]string{"--config", cfgPath, "--no-color", "--ui-lang", "en", "doctor"},
			nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
		if code != clikit.ExitOK {
			t.Fatalf("doctor exit=%d, want 0\nstdout:\n%s\nstderr:\n%s", code, out.String(), errBuf.String())
		}
		text := out.String()
		if strings.Contains(text, "raw-gateway-secret-123456") {
			t.Fatalf("doctor leaked plaintext custom header secret:\n%s", text)
		}
		for _, want := range []string{
			"providers.anthropic.custom_headers.X-Relay-Secret",
			"veri key set vault:missing_cf",
			"MISSING_GATEWAY_ENV",
			"Completed with 2 warning/error item(s).",
		} {
			if !strings.Contains(text, want) {
				t.Fatalf("doctor output missing %q:\n%s", want, text)
			}
		}

		// JSON 输出结构化校验
		var jsonOut, jsonErr bytes.Buffer
		code = ExecuteContext(context.Background(),
			[]string{"--config", cfgPath, "doctor", "--json"},
			nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &jsonOut, &jsonErr, envFn)
		if code != clikit.ExitOK || jsonErr.Len() > 0 {
			t.Fatalf("doctor --json failed: code=%d err=%s", code, jsonErr.String())
		}
		var rep app.DoctorReport
		if err := json.Unmarshal(jsonOut.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal doctor --json: %v\n%s", err, jsonOut.String())
		}
		if rep.Issues != 2 || len(rep.MissingHeaderRefs) != 2 || len(rep.PlaintextHeaderKeys) != 1 ||
			rep.PlaintextHeaderKeys[0] != "providers.anthropic.custom_headers.X-Relay-Secret" {
			t.Fatalf("unexpected doctor report: issues=%d missing=%+v plain=%+v", rep.Issues, rep.MissingHeaderRefs, rep.PlaintextHeaderKeys)
		}

		// 当 anthropic 本身处于启用状态时，启动日志（stderr）应精准告警缺失引用且绝不泄露明文
		var activeOut, activeErr bytes.Buffer
		code = ExecuteContext(context.Background(),
			[]string{"--config", cfgPath, "doctor", "--json"},
			nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &activeOut, &activeErr, func(k string) string {
				if k == spec.EnvDeepSeekAPIKey {
					return "sk-ds-doc-hdr-test"
				}
				if k == spec.EnvAnthropicAPIKey {
					return "sk-ant-doc-hdr-test"
				}
				return ""
			})
		if code != clikit.ExitOK || !strings.Contains(activeErr.String(), "provider_custom_header_ref_missing") ||
			strings.Contains(activeErr.String(), "raw-gateway-secret-123456") {
			t.Fatalf("expected active provider startup warn on stderr without secret leak: code=%d err=%s", code, activeErr.String())
		}
	})

	t.Run("non-sensitive plaintext header produces zero warnings", func(t *testing.T) {
		cfgPath := filepath.Join(t.TempDir(), spec.ConfigFileName)
		tomlCfg := "[providers.xai.custom_headers]\nX-Title = \"veri\"\n"
		if err := os.WriteFile(cfgPath, []byte(tomlCfg), 0o600); err != nil {
			t.Fatal(err)
		}
		var out, errBuf bytes.Buffer
		code := ExecuteContext(context.Background(),
			[]string{"--config", cfgPath, "--no-color", "--ui-lang", "en", "doctor"},
			nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, func(k string) string {
				if k == spec.EnvDeepSeekAPIKey {
					return "sk-ds-doc-clean-test"
				}
				return ""
			})
		if code != clikit.ExitOK || !strings.Contains(out.String(), "All checks passed") {
			t.Fatalf("expected clean doctor pass, code=%d out:\n%s\nerr:\n%s", code, out.String(), errBuf.String())
		}
	})

	t.Run("header-only broad permission warning suggests vault:<name> instead of key import --from-config", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Unix chmod permission mode test")
		}
		cfgPath := filepath.Join(t.TempDir(), spec.ConfigFileName)
		tomlCfg := "[providers.anthropic.custom_headers]\nX-Relay-Secret = \"Bearer raw-gateway-secret-654321\"\n"
		if err := os.WriteFile(cfgPath, []byte(tomlCfg), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(cfgPath, 0o644); err != nil {
			t.Fatal(err)
		}
		var out, errBuf bytes.Buffer
		code := ExecuteContext(context.Background(),
			[]string{"--config", cfgPath, "--no-color", "--ui-lang", "zh", "doctor"},
			nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, func(k string) string {
				if k == spec.EnvDeepSeekAPIKey {
					return "sk-ds-doc-perm-test"
				}
				return ""
			})
		if code != clikit.ExitOK {
			t.Fatalf("doctor exit=%d, want 0\nout:\n%s\nerr:\n%s", code, out.String(), errBuf.String())
		}
		if !strings.Contains(out.String(), "veri key set vault:<name>") ||
			errBuf.Len() != 0 ||
			strings.Contains(out.String(), "veri key import --from-config") ||
			strings.Contains(out.String(), "raw-gateway-secret-654321") {
			t.Fatalf("unexpected header-only doctor perm warning output:\nstdout:\n%s\nstderr:\n%s", out.String(), errBuf.String())
		}
		var provOut, provErr bytes.Buffer
		provCode := ExecuteContext(context.Background(),
			[]string{"--config", cfgPath, "--no-color", "--ui-lang", "zh", "providers"},
			nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &provOut, &provErr, func(k string) string {
				if k == spec.EnvDeepSeekAPIKey {
					return "sk-ds-doc-perm-test"
				}
				return ""
			})
		if provCode != clikit.ExitOK || !strings.Contains(provErr.String(), "veri key set vault:<name>") ||
			strings.Contains(provErr.String(), "veri key import --from-config") ||
			strings.Contains(provErr.String(), "raw-gateway-secret-654321") {
			t.Fatalf("unexpected startup header-only perm warning:\ncode=%d\nstderr:\n%s", provCode, provErr.String())
		}
	})
}

func TestAskProgressSinkAndQuotedSecretGuard(t *testing.T) {
	// 1. 含空格引号问题内嵌疑似 API Key 必须被拦截（含 xai- 前缀）
	cfgPath := filepath.Join(t.TempDir(), spec.ConfigFileName)
	for _, q := range []string{
		"why does sk-1234567890abcdefghijklmnop return 401",
		"debug xai-1234567890abcdefghijklmnop error",
	} {
		var out, errBuf bytes.Buffer
		code := ExecuteContext(context.Background(),
			[]string{"--config", cfgPath, "--ui-lang", "en", "ask", q},
			nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, func(string) string { return "" })
		if code != clikit.ExitUsage || strings.Contains(errBuf.String(), "1234567890") {
			t.Fatalf("embedded secret in ask question must exit 2 without echo: q=%q code=%d err=%s", q, code, errBuf.String())
		}
	}

	// 2. 进度条纯 \r + 空格覆盖，无 ANSI CSI 逃逸符，超宽 CJK 按显示列截断且 finish() 清理整行
	var stderrBuf bytes.Buffer
	rt := &runtimeEnv{
		cat:    localeBundle.For(i18n.LocaleZhCN),
		stderr: &stderrBuf,
	}
	sink := &cliAskProgressSink{rt: rt}
	sink.Progress(core.AskStageSearching, strings.Repeat("中文深度检索查询", 15))
	sink.Progress(core.AskStageAnswering, "")
	sink.finish()
	raw := stderrBuf.String()
	if strings.Contains(raw, "\033[") {
		t.Fatalf("progress sink must not emit raw ANSI CSI escapes: %q", raw)
	}
	if !strings.HasPrefix(raw, "\r") || !strings.HasSuffix(raw, "\r") || !strings.Contains(raw, "…") {
		t.Fatalf("unexpected progress sink output: %q", raw)
	}
	if !strings.Contains(raw, "正在组织回答...") {
		t.Fatalf("expected answering stage in progress output: %q", raw)
	}
}

func TestAskXAIHandlesSymmetricNarrowingEndToEnd(t *testing.T) {
	var bodyMu sync.Mutex
	var gotBodies [][]byte
	bodySnapshot := func() [][]byte {
		bodyMu.Lock()
		defer bodyMu.Unlock()
		return slices.Clone(gotBodies)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		bodyMu.Lock()
		gotBodies = append(gotBodies, b)
		bodyMu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp-xh\",\"model\":\"grok-4.3\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"@golang posted Go 1.27 [1](https://x.com/golang/status/1).\",\"annotations\":[{\"type\":\"url_citation\",\"url\":\"https://x.com/golang/status/1\",\"start_index\":23,\"end_index\":55}]}]}],\"usage\":{\"input_tokens\":40,\"output_tokens\":12,\"cost_in_usd_ticks\":10000000}}}\n\n")
	}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	tomlCfg := "[ask]\nenabled = true\n[providers.xai]\nbase_url = \"" + srv.URL + "\"\n"
	if err := os.WriteFile(cfgPath, []byte(tomlCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	envFn := func(k string) string {
		if k == spec.EnvXAIAPIKey {
			return "xai-cli-narrow-test-key"
		}
		return ""
	}

	// 1. 白名单 xai.handles + -t 30d + --strict（省略 -p 与 xai.sources）：自动定向 xai、对称收窄为仅 x_search，原生日期生效且零降级告警。
	var out, errBuf bytes.Buffer
	code := ExecuteContext(t.Context(),
		[]string{"--config", cfgPath, "--ui-lang", "zh", "ask", "-o", "xai.handles=golang", "-t", "30d", "--strict", "最近 @golang 动态"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
	if code != clikit.ExitOK {
		t.Fatalf("xai.handles + -t 30d --strict exit=%d, want 0; stderr=%s", code, errBuf.String())
	}
	if strings.Contains(errBuf.String(), "提示词约束") || strings.Contains(errBuf.String(), "无法事后核查") {
		t.Fatalf("narrowed xai.handles must not emit degraded freshness warnings:\n%s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "自动路由至 xai") {
		t.Fatalf("expected auto-routed note in stderr:\n%s", errBuf.String())
	}
	bodies := bodySnapshot()
	if len(bodies) != 1 {
		t.Fatalf("expected 1 upstream call, got %d", len(bodies))
	}
	var wireReq struct {
		Tools []struct {
			Type            string   `json:"type"`
			AllowedXHandles []string `json:"allowed_x_handles"`
			FromDate        string   `json:"from_date"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(bodies[0], &wireReq); err != nil {
		t.Fatalf("unmarshal xai wire req: %v", err)
	}
	if len(wireReq.Tools) != 1 || wireReq.Tools[0].Type != "x_search" ||
		!slices.Equal(wireReq.Tools[0].AllowedXHandles, []string{"golang"}) || wireReq.Tools[0].FromDate == "" {
		t.Fatalf("expected single narrowed x_search tool with handles & from_date, got %+v", wireReq.Tools)
	}

	// 2. 黑名单 xai.exclude_handles 不收窄 web_search，故带 -t 30d --strict 仍应按交集能力拒绝且不发起网络请求。
	out.Reset()
	errBuf.Reset()
	code = ExecuteContext(t.Context(),
		[]string{"--config", cfgPath, "--ui-lang", "zh", "ask", "-o", "xai.exclude_handles=spambot", "-t", "30d", "--strict", "最近动态"},
		nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
	if code != clikit.ExitUsage || len(bodySnapshot()) != 1 {
		t.Fatalf("exclude_handles + -t 30d --strict must reject without network call: code=%d calls=%d stderr=%s", code, len(bodySnapshot()), errBuf.String())
	}

	// 3. 非法 xai.sources 或渠道冲突配合 --strict 时，必须直接报参数错误，不得被误报为过滤能力不足。
	for _, tc := range []struct {
		args    []string
		wantSub string
	}{
		{
			args:    []string{"--config", cfgPath, "--ui-lang", "zh", "ask", "-o", "xai.sources=twitter", "-t", "30d", "--strict", "q"},
			wantSub: "invalid xAI source",
		},
		{
			args:    []string{"--config", cfgPath, "--ui-lang", "zh", "ask", "-o", "xai.sources=web", "-o", "xai.handles=golang", "-s", "go.dev", "--strict", "q"},
			wantSub: "require x in xai.sources",
		},
	} {
		out.Reset()
		errBuf.Reset()
		code = ExecuteContext(t.Context(), tc.args, nil, BuildInfo{Version: "0.3.0-test"}, strings.NewReader(""), &out, &errBuf, envFn)
		if code != clikit.ExitUsage || !strings.Contains(errBuf.String(), tc.wantSub) || strings.Contains(errBuf.String(), "不支持当前过滤条件") || len(bodySnapshot()) != 1 {
			t.Fatalf("invalid xai opt under --strict (%v): code=%d calls=%d stderr=%s", tc.args, code, len(bodySnapshot()), errBuf.String())
		}
	}
}
