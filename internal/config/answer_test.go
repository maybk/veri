package config

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"veri/internal/core"
	"veri/internal/spec"
)

func TestAnswerConfigDefaultsAndKeys(t *testing.T) {
	cfg := Default()
	if cfg.Ask.Enabled || cfg.Ask.EffectiveCLI() || cfg.Ask.EffectiveMCP() {
		t.Fatalf("Ask should default disabled for both CLI and MCP: %+v", cfg.Ask)
	}
	if cfg.Ask.Depth != string(core.AskDepthQuick) {
		t.Fatalf("Ask.Depth = %q, want quick", cfg.Ask.Depth)
	}
	if cfg.Ask.Timeout.Duration != spec.DefaultAnswerTimeout {
		t.Fatalf("Ask.Timeout = %v, want %v", cfg.Ask.Timeout.Duration, spec.DefaultAnswerTimeout)
	}
	if cfg.Ask.DeepTimeout.Duration != spec.DefaultAnswerDeepTimeout {
		t.Fatalf("Ask.DeepTimeout = %v, want %v", cfg.Ask.DeepTimeout.Duration, spec.DefaultAnswerDeepTimeout)
	}
	if cfg.Ask.StrictFilters {
		t.Fatal("Ask.StrictFilters should default false")
	}
	if !slices.Contains(cfg.Ask.Providers, spec.ProviderDeepSeek) {
		t.Fatalf("Ask.Providers = %v, expected %s", cfg.Ask.Providers, spec.ProviderDeepSeek)
	}
	if cfg.MCP.AskMaxChars != spec.DefaultMCPAskMaxChars {
		t.Fatalf("MCP.AskMaxChars = %d, want %d", cfg.MCP.AskMaxChars, spec.DefaultMCPAskMaxChars)
	}
	if cfg.Providers.DeepSeek.AskEnabled {
		t.Fatal("DeepSeek.AskEnabled should default false")
	}
	if cfg.Providers.DeepSeek.AskConcurrency != spec.DefaultAnswerConcurrency {
		t.Fatalf("DeepSeek.AskConcurrency = %d, want %d", cfg.Providers.DeepSeek.AskConcurrency, spec.DefaultAnswerConcurrency)
	}
	if cfg.Providers.DeepSeek.DeepEffort != spec.DeepSeekEffortHigh {
		t.Fatalf("DeepSeek.DeepEffort = %q, want high", cfg.Providers.DeepSeek.DeepEffort)
	}

	depthKey, ok := LookupKey("ask.depth")
	if !ok || !slices.Equal(depthKey.EnumValues, []string{"quick", "deep"}) {
		t.Fatalf("ask.depth key = %+v (ok=%v)", depthKey, ok)
	}
	effortKey, ok := LookupKey("providers.deepseek.deep_effort")
	if !ok || !slices.Equal(effortKey.EnumValues, []string{"low", "high", "max"}) {
		t.Fatalf("providers.deepseek.deep_effort key = %+v (ok=%v)", effortKey, ok)
	}
	for _, k := range []string{"ask.enabled", "ask.cli.enabled", "ask.mcp.enabled", "providers.deepseek.ask_enabled"} {
		info, found := LookupKey(k)
		if !found || info.Type != TypeBool {
			t.Fatalf("%s key = %+v (ok=%v)", k, info, found)
		}
	}
	for _, legacy := range []string{"mcp.ask", "answer.depth", "providers.deepseek.answer_concurrency", "providers.deepseek.answer_model"} {
		if _, found := LookupKey(legacy); found {
			t.Fatalf("legacy key %q must not exist", legacy)
		}
	}
}

func TestAnswerConfigValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		toml string
		want string
	}{
		{
			name: "invalid depth",
			toml: "[ask]\ndepth = \"ultra\"\n",
			want: "invalid ask depth",
		},
		{
			name: "zero timeout",
			toml: "[ask]\ntimeout = \"0s\"\n",
			want: "ask.timeout",
		},
		{
			name: "zero deep timeout",
			toml: "[ask]\ndeep_timeout = \"0s\"\n",
			want: "ask.deep_timeout",
		},
		{
			name: "non-ask provider",
			toml: "[ask]\nproviders = [\"tavily\"]\n",
			want: "does not support ask",
		},
		{
			name: "negative mcp ask_max_chars",
			toml: "[mcp]\nask_max_chars = -1\n",
			want: "mcp budget",
		},
		{
			name: "invalid deep_effort",
			toml: "[providers.deepseek]\ndeep_effort = \"extreme\"\n",
			want: "providers.deepseek.deep_effort",
		},
		{
			name: "negative ask_concurrency",
			toml: "[providers.deepseek]\nask_concurrency = -2\n",
			want: "providers.deepseek.ask_concurrency",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte(tc.toml), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadWithEnv(p, func(string) string { return "" })
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}

	// 旧版或未识别配置项不阻断加载，而是记入 UnknownKeys 供警告与 doctor 提示，且不触发旧行为。
	legacyCases := []struct {
		name    string
		toml    string
		wantKey string
	}{
		{name: "legacy answer section", toml: "[answer]\ndepth = \"deep\"\n", wantKey: "answer.depth"},
		{name: "legacy mcp.ask", toml: "[mcp]\nask = true\n", wantKey: "mcp.ask"},
		{name: "legacy answer_concurrency", toml: "[providers.deepseek]\nanswer_concurrency = 2\n", wantKey: "providers.deepseek.answer_concurrency"},
		{name: "legacy answer_model", toml: "[providers.deepseek]\nanswer_model = \"deepseek-flash\"\n", wantKey: "providers.deepseek.answer_model"},
	}
	for _, tc := range legacyCases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte(tc.toml), 0o600); err != nil {
				t.Fatal(err)
			}
			loaded, err := LoadWithEnv(p, func(string) string { return "" })
			if err != nil {
				t.Fatalf("legacy unknown key must not fail load: %v", err)
			}
			if !slices.Equal(loaded.UnknownKeys, []string{tc.wantKey}) {
				t.Fatalf("UnknownKeys = %v, want [%s]", loaded.UnknownKeys, tc.wantKey)
			}
		})
	}
}

func TestAnswerConfigSetAndUnset(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	noEnv := func(string) string { return "" }

	// 默认未设置时，ask.cli.enabled 与 ask.mcp.enabled 继承 ask.enabled = false。
	defLoaded, err := LoadWithEnv(p, noEnv)
	if err != nil {
		t.Fatalf("LoadWithEnv default: %v", err)
	}
	for _, subKey := range []string{"ask.cli.enabled", "ask.mcp.enabled"} {
		got, gErr := GetValue(defLoaded, subKey)
		if gErr != nil || got.Formatted != "false" || got.Source != "inherited" {
			t.Fatalf("GetValue(%s) = (%+v, %v), want false/inherited", subKey, got, gErr)
		}
	}

	if _, err := SetValue(p, "ask.enabled", "true", noEnv); err != nil {
		t.Fatalf("SetValue ask.enabled: %v", err)
	}
	if _, err := SetValue(p, "ask.depth", "deep", noEnv); err != nil {
		t.Fatalf("SetValue ask.depth: %v", err)
	}
	if _, err := SetValue(p, "ask.timeout", "90s", noEnv); err != nil {
		t.Fatalf("SetValue ask.timeout: %v", err)
	}
	if _, err := SetValue(p, "ask.providers", "deepseek", noEnv); err != nil {
		t.Fatalf("SetValue ask.providers: %v", err)
	}
	if _, err := SetValue(p, "providers.deepseek.ask_enabled", "true", noEnv); err != nil {
		t.Fatalf("SetValue ask_enabled: %v", err)
	}
	if _, err := SetValue(p, "providers.deepseek.deep_effort", "max", noEnv); err != nil {
		t.Fatalf("SetValue deep_effort: %v", err)
	}
	if _, err := SetValue(p, "providers.deepseek.ask_concurrency", "3", noEnv); err != nil {
		t.Fatalf("SetValue ask_concurrency: %v", err)
	}
	if _, err := SetValue(p, "providers.deepseek.ask_model", "deepseek-flash", noEnv); err != nil {
		t.Fatalf("SetValue ask_model: %v", err)
	}

	if _, err := SetValue(p, "ask.providers", "brave", noEnv); err == nil {
		t.Fatal("expected SetValue ask.providers=brave to fail")
	}

	loaded, err := LoadWithEnv(p, noEnv)
	if err != nil {
		t.Fatalf("LoadWithEnv: %v", err)
	}
	if !loaded.Config.Ask.Enabled || !loaded.Config.Ask.EffectiveCLI() || !loaded.Config.Ask.EffectiveMCP() {
		t.Fatalf("expected ask.enabled=true to enable both CLI and MCP: %+v", loaded.Config.Ask)
	}
	if loaded.Config.Ask.Depth != "deep" || loaded.Config.Ask.Timeout.Duration != 90*time.Second {
		t.Fatalf("loaded ask = %+v", loaded.Config.Ask)
	}
	if !loaded.Config.Providers.DeepSeek.AskEnabled || loaded.Config.Providers.DeepSeek.DeepEffort != "max" || loaded.Config.Providers.DeepSeek.AskConcurrency != 3 || loaded.Config.Providers.DeepSeek.AskModel != "deepseek-flash" {
		t.Fatalf("loaded deepseek = %+v", loaded.Config.Providers.DeepSeek)
	}
	gotMCPInherited, err := GetValue(loaded, "ask.mcp.enabled")
	if err != nil || gotMCPInherited.Formatted != "true" || gotMCPInherited.Source != "inherited" {
		t.Fatalf("GetValue(ask.mcp.enabled) = (%+v, %v), want true/inherited", gotMCPInherited, err)
	}

	// 单独关闭 MCP（CLI 保持开启），再关闭顶层并单独开启 MCP。
	if _, err := SetValue(p, "ask.mcp.enabled", "false", noEnv); err != nil {
		t.Fatalf("SetValue ask.mcp.enabled=false: %v", err)
	}
	loaded, err = LoadWithEnv(p, noEnv)
	if err != nil {
		t.Fatalf("LoadWithEnv after ask.mcp.enabled=false: %v", err)
	}
	if !loaded.Config.Ask.EffectiveCLI() || loaded.Config.Ask.EffectiveMCP() {
		t.Fatalf("expected CLI=true MCP=false, got cli=%v mcp=%v", loaded.Config.Ask.EffectiveCLI(), loaded.Config.Ask.EffectiveMCP())
	}
	gotMCPOverride, err := GetValue(loaded, "ask.mcp.enabled")
	if err != nil || gotMCPOverride.Formatted != "false" || gotMCPOverride.Source != "config" {
		t.Fatalf("GetValue(ask.mcp.enabled) override = (%+v, %v), want false/config", gotMCPOverride, err)
	}
	if cliOn, mcpOn := PeekAskEnabled(p, noEnv); !cliOn || mcpOn {
		t.Fatalf("PeekAskEnabled = (cli=%v, mcp=%v), want (true, false)", cliOn, mcpOn)
	}
	if overridesTOML, count := FormatOverridesTOML(loaded); count == 0 || !strings.Contains(overridesTOML, "[ask.mcp]") || !strings.Contains(overridesTOML, "enabled = false") {
		t.Fatalf("FormatOverridesTOML missing ask.mcp.enabled=false (count=%d):\n%s", count, overridesTOML)
	}
	if redactedTOML, err := loaded.FormatRedactedTOML(); err != nil || !strings.Contains(redactedTOML, "[ask.mcp]") || !strings.Contains(redactedTOML, "enabled = false") {
		t.Fatalf("FormatRedactedTOML missing ask.mcp.enabled=false: err=%v\n%s", err, redactedTOML)
	}

	if _, err := SetValue(p, "ask.enabled", "false", noEnv); err != nil {
		t.Fatalf("SetValue ask.enabled=false: %v", err)
	}
	if _, err := SetValue(p, "ask.mcp.enabled", "true", noEnv); err != nil {
		t.Fatalf("SetValue ask.mcp.enabled=true: %v", err)
	}
	loaded, err = LoadWithEnv(p, noEnv)
	if err != nil {
		t.Fatalf("LoadWithEnv MCP-only: %v", err)
	}
	if loaded.Config.Ask.EffectiveCLI() || !loaded.Config.Ask.EffectiveMCP() {
		t.Fatalf("expected CLI=false MCP=true, got cli=%v mcp=%v", loaded.Config.Ask.EffectiveCLI(), loaded.Config.Ask.EffectiveMCP())
	}

	// unset ask.mcp.enabled 恢复继承 ask.enabled = false。
	if res, err := UnsetValue(p, "ask.mcp.enabled"); err != nil || !res.Changed {
		t.Fatalf("UnsetValue ask.mcp.enabled = %+v, err=%v", res, err)
	}
	loaded, err = LoadWithEnv(p, noEnv)
	if err != nil {
		t.Fatalf("LoadWithEnv after unset ask.mcp.enabled: %v", err)
	}
	if loaded.Config.Ask.EffectiveMCP() {
		t.Fatal("expected ask.mcp.enabled to resume inheriting false after unset")
	}

	// 回归：providers.openai.deep_effort 支持显式设为空串 "" 与 "none" 关闭 reasoning，config set 校验与 show 序列化不丢值。
	if res, err := SetValue(p, "providers.openai.deep_effort", "", noEnv); err != nil || res.Formatted != "" {
		t.Fatalf("SetValue providers.openai.deep_effort empty = %+v, err=%v", res, err)
	}
	loadedEmpty, err := LoadWithEnv(p, noEnv)
	if err != nil || loadedEmpty.Config.Providers.OpenAI.DeepEffort != "" {
		t.Fatalf("LoadWithEnv empty deep_effort: val=%q err=%v", loadedEmpty.Config.Providers.OpenAI.DeepEffort, err)
	}
	if shownTOML, err := loadedEmpty.FormatRedactedTOML(); err != nil || !strings.Contains(shownTOML, `deep_effort = ""`) {
		t.Fatalf("FormatRedactedTOML must preserve explicit empty deep_effort: err=%v\n%s", err, shownTOML)
	}
	if res, err := SetValue(p, "providers.openai.deep_effort", "NONE", noEnv); err != nil || res.Formatted != spec.OpenAIEffortNone {
		t.Fatalf("SetValue providers.openai.deep_effort none = %+v, err=%v", res, err)
	}

	// 回归：误把 API Key 写入 ask.depth 时必须报错且脱敏，绝不回显明文密钥。
	const accidentalSecret = "sk-accidental-depth-secret-987654321"
	if _, err := SetValue(p, "ask.depth", accidentalSecret, noEnv); err == nil || strings.Contains(err.Error(), "987654321") {
		t.Fatalf("expected scrubbed error when accidental secret passed to ask.depth, got %v", err)
	}
}

func TestXAIConfigSourcesAndCustomHeaders(t *testing.T) {
	t.Run("reject invalid custom_headers entries and warn on legacy headers key", func(t *testing.T) {
		legacyPath := filepath.Join(t.TempDir(), "legacy.toml")
		if err := os.WriteFile(legacyPath, []byte("[providers.xai.headers]\nX-Title = \"veri\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if loaded, err := LoadWithEnv(legacyPath, func(string) string { return "" }); err != nil || !slices.Equal(loaded.UnknownKeys, []string{"providers.xai.headers.X-Title"}) {
			t.Fatalf("legacy headers key should warn without failing: loaded=%+v err=%v", loaded, err)
		}

		badCases := []struct {
			name string
			toml string
			want string
		}{
			{"forbidden_authorization", "[providers.xai.custom_headers]\nAuthorization = \"env:CUSTOM_AUTH\"\n", "forbidden header"},
			{"forbidden_proxy_authorization", "[providers.xai.custom_headers]\nProxy-Authorization = \"vault:proxy_tok\"\n", "forbidden header"},
			{"duplicate_case_insensitive", "[providers.xai.custom_headers]\nX-Title = \"a\"\nx-title = \"b\"\n", "duplicate header"},
			{"empty_value", "[providers.xai.custom_headers]\nX-Title = \"   \"\n", "must not be empty"},
			{"crlf_injection", "[providers.xai.custom_headers]\nX-Title = \"ok\\r\\nEvil: 1\"\n", "control characters"},
			{"del_control_char", "[providers.xai.custom_headers]\nX-Title = \"ok\\u007fval\"\n", "control characters"},
			{"leading_crlf_in_name", "[providers.xai.custom_headers]\n\"\\r\\nX-Title\" = \"veri\"\n", "forbidden header"},
			{"invalid_env_ref", "[providers.xai.custom_headers]\nX-Tok = \"env:123BAD\"\n", "invalid env reference"},
			{"empty_env_ref", "[providers.xai.custom_headers]\nX-Tok = \"env:\"\n", "invalid env reference"},
			{"invalid_vault_ref", "[providers.xai.custom_headers]\nX-Tok = \"vault:bad name!\"\n", "invalid vault reference"},
			{"empty_vault_ref", "[providers.xai.custom_headers]\nX-Tok = \"vault:\"\n", "invalid vault reference"},
			{"invalid_sources", "[providers.xai]\nsources = [\"web\", \"reddit\"]\n", "providers.xai.sources"},
		}
		for _, tc := range badCases {
			t.Run(tc.name, func(t *testing.T) {
				p := filepath.Join(t.TempDir(), "config.toml")
				if err := os.WriteFile(p, []byte(tc.toml), 0o600); err != nil {
					t.Fatal(err)
				}
				_, err := LoadWithEnv(p, func(string) string { return "" })
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("%s: got err=%v, want %q", tc.name, err, tc.want)
				}
			})
		}
	})

	t.Run("reject resolved env value containing CRLF without echoing secret", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "config.toml")
		body := "[providers.xai.custom_headers]\nX-Relay-Token = \"env:BAD_RELAY\"\n"
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadWithEnv(p, func(k string) string {
			if k == "BAD_RELAY" {
				return "secretTop999\r\nX-Injected: evil"
			}
			return ""
		})
		if err == nil || !strings.Contains(err.Error(), "invalid control characters") || strings.Contains(err.Error(), "secretTop999") {
			t.Fatalf("expected scrubbed control-char error, got %v", err)
		}
	})

	t.Run("three-mode custom_headers resolution, tiered redaction, and permission audit", func(t *testing.T) {
		const (
			vaultSecret   = "Bearer cf-aig,comma,secret-9999"
			envSecret     = "relay-env-secret-value-8888"
			plainSecret   = "Bearer plain-gateway-secret-7777"
			urlPassSecret = "urlPass99Secret"
		)
		dir := t.TempDir()
		secretsDir := filepath.Join(dir, spec.SecretsDirName)
		if _, err := SaveNamedVaultSecret(secretsDir, "vault:cf_aig_token", vaultSecret); err != nil {
			t.Fatalf("SaveNamedVaultSecret: %v", err)
		}
		if _, err := SaveNamedVaultSecret(secretsDir, "vault:unused_entry", "unused-vault-secret-6666"); err != nil {
			t.Fatalf("SaveNamedVaultSecret(unused): %v", err)
		}
		p := filepath.Join(dir, "config.toml")
		body := "" +
			"[providers.xai]\nsources = [\"web\", \"x\"]\n" +
			"[providers.xai.custom_headers]\n" +
			"X-Title = \"veri\"\n" +
			"X-Author = \"alice\"\n" +
			"X-Bypass-Cache = \"true\"\n" +
			"X-Design = \"v2\"\n" +
			"HTTP-Referer = \"https://user:" + urlPassSecret + "@example.com/app?token=qTok88\"\n" +
			"X-Gateway-Token = \"" + plainSecret + "\"\n" +
			"cf-aig-authorization = \"vault:cf_aig_token\"\n" +
			"X-Relay-Token = \"env:MY_RELAY_SECRET\"\n"
		mode := os.FileMode(0o600)
		if runtime.GOOS != "windows" {
			mode = 0o644
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" {
			_ = os.Chmod(p, 0o644)
		}
		loaded, err := LoadWithEnv(p, func(k string) string {
			if k == "MY_RELAY_SECRET" {
				return envSecret
			}
			return ""
		})
		if err != nil {
			t.Fatalf("LoadWithEnv: %v", err)
		}

		hdrs := loaded.HeadersFor(spec.ProviderXAI)
		if hdrs["X-Title"] != "veri" || hdrs["X-Author"] != "alice" || hdrs["X-Bypass-Cache"] != "true" || hdrs["X-Design"] != "v2" ||
			hdrs["cf-aig-authorization"] != vaultSecret || hdrs["X-Relay-Token"] != envSecret ||
			hdrs["X-Gateway-Token"] != plainSecret {
			t.Fatalf("HeadersFor(xai) mismatch: %+v", hdrs)
		}

		// 1. 敏感值及其 Bearer 内层令牌均纳入 AllSecrets，包括未使用的 vault 条目；非敏感普通文本不得污染 AllSecrets。
		for _, wantSecret := range []string{
			vaultSecret, "cf-aig,comma,secret-9999",
			envSecret,
			plainSecret, "plain-gateway-secret-7777",
			urlPassSecret,
			"unused-vault-secret-6666",
		} {
			if !slices.Contains(loaded.AllSecrets, wantSecret) {
				t.Fatalf("expected %q in AllSecrets, got %v", wantSecret, loaded.AllSecrets)
			}
		}
		for _, nonSecret := range []string{"veri", "alice", "true", "v2"} {
			if slices.Contains(loaded.AllSecrets, nonSecret) {
				t.Fatalf("non-sensitive header value %q must not enter AllSecrets: %v", nonSecret, loaded.AllSecrets)
			}
		}

		// 2. 分级明文审计：仅敏感明文头与含凭据 URL（含仅查询串敏感参数）记入 PlaintextHeaderKeys；Unix 宽权限触发 PermWarning。
		wantPlain := []string{
			"providers.xai.custom_headers.HTTP-Referer",
			"providers.xai.custom_headers.X-Gateway-Token",
		}
		if !slices.Equal(loaded.PlaintextHeaderKeys, wantPlain) {
			t.Fatalf("PlaintextHeaderKeys = %v, want %v", loaded.PlaintextHeaderKeys, wantPlain)
		}
		if !slices.Contains(loaded.AllSecrets, "qTok88") {
			t.Fatalf("expected URL sensitive query param qTok88 in AllSecrets, got %v", loaded.AllSecrets)
		}
		if runtime.GOOS != "windows" && !loaded.PermWarning {
			t.Fatal("expected PermWarning=true for 0644 config containing sensitive plaintext custom_headers")
		}

		// 3. NamedVaultEntries 不暴露明文且不包含在 VaultProviders 中。
		if loaded.VaultProviders["vault:cf_aig_token"] {
			t.Fatalf("named vault entry must not pollute VaultProviders: %v", loaded.VaultProviders)
		}
		if len(loaded.NamedVaultEntries) != 2 ||
			loaded.NamedVaultEntries[0].Ref != "vault:cf_aig_token" ||
			!slices.Equal(loaded.NamedVaultEntries[0].UsedBy, []string{"providers.xai.custom_headers.cf-aig-authorization"}) ||
			loaded.NamedVaultEntries[1].Ref != "vault:unused_entry" ||
			len(loaded.NamedVaultEntries[1].UsedBy) != 0 {
			t.Fatalf("unexpected NamedVaultEntries: %+v", loaded.NamedVaultEntries)
		}

		// 4. FormatRedactedTOML：保留 vault:/env:/非敏感明文，遮蔽敏感明文与 URL 账密。
		redactedTOML, err := loaded.FormatRedactedTOML()
		if err != nil {
			t.Fatalf("FormatRedactedTOML: %v", err)
		}
		for _, leaked := range []string{vaultSecret, envSecret, plainSecret, "plain-gateway-secret-7777", urlPassSecret, "qTok88"} {
			if strings.Contains(redactedTOML, leaked) {
				t.Fatalf("secret %q leaked in FormatRedactedTOML:\n%s", leaked, redactedTOML)
			}
		}
		for _, preserved := range []string{
			`X-Title = "veri"`,
			`X-Author = "alice"`,
			`X-Bypass-Cache = "true"`,
			`X-Design = "v2"`,
			`cf-aig-authorization = "vault:cf_aig_token"`,
			`X-Relay-Token = "env:MY_RELAY_SECRET"`,
		} {
			if !strings.Contains(redactedTOML, preserved) {
				t.Fatalf("expected %q preserved in FormatRedactedTOML:\n%s", preserved, redactedTOML)
			}
		}

		// 5. veri config show --overrides（TOML 与 JSON Map）须完整包含并脱敏 custom_headers。
		overridesTOML, count := FormatOverridesTOML(loaded)
		if count < 8 || !strings.Contains(overridesTOML, "[providers.xai.custom_headers]") ||
			!strings.Contains(overridesTOML, `X-Author = "alice"`) ||
			!strings.Contains(overridesTOML, `cf-aig-authorization = "vault:cf_aig_token"`) {
			t.Fatalf("FormatOverridesTOML missing custom_headers (count=%d):\n%s", count, overridesTOML)
		}
		for _, leaked := range []string{vaultSecret, envSecret, plainSecret, "plain-gateway-secret-7777", urlPassSecret, "qTok88"} {
			if strings.Contains(overridesTOML, leaked) {
				t.Fatalf("secret %q leaked in FormatOverridesTOML:\n%s", leaked, overridesTOML)
			}
		}
		ovMap := OverridesMap(loaded)
		provMap, _ := ovMap["providers"].(map[string]any)
		xaiMap, _ := provMap["xai"].(map[string]any)
		chMap, _ := xaiMap["custom_headers"].(map[string]string)
		if chMap["X-Title"] != "veri" || chMap["X-Author"] != "alice" || chMap["cf-aig-authorization"] != "vault:cf_aig_token" ||
			strings.Contains(chMap["X-Gateway-Token"], "plain-gateway-secret") {
			t.Fatalf("unexpected OverridesMap custom_headers: %+v", chMap)
		}
	})

	t.Run("overrides view works when config.toml only defines custom_headers", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(p, []byte("[providers.anthropic.custom_headers]\nX-Title = \"veri\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		loaded, err := LoadWithEnv(p, func(string) string { return "" })
		if err != nil {
			t.Fatalf("LoadWithEnv: %v", err)
		}
		text, count := FormatOverridesTOML(loaded)
		if count != 1 || !strings.Contains(text, "[providers.anthropic.custom_headers]") || !strings.Contains(text, `X-Title = "veri"`) {
			t.Fatalf("expected custom_headers-only overrides output, count=%d text=\n%s", count, text)
		}
	})
}

func TestAnthropicConfigValidationMissingRefsAndSetValuePreservesHeaders(t *testing.T) {
	// 1. 默认值验证
	def := Default()
	if def.Providers.OpenAI.BaseURL != spec.DefaultOpenAIBaseURL ||
		def.Providers.OpenAI.WireAPI != spec.OpenAIWireAPIResponses ||
		def.Providers.OpenAI.AuthHeader != spec.OpenAIAuthHeaderAuthorization ||
		def.Providers.OpenAI.WebSearchTool != spec.OpenAIWebSearchToolDefault ||
		def.Providers.OpenAI.DeepEffort != spec.OpenAIEffortHigh {
		t.Fatalf("unexpected openai defaults: %+v", def.Providers.OpenAI)
	}
	if ki, ok := LookupKey("providers.openai.deep_effort"); !ok || !slices.Contains(ki.EnumValues, spec.OpenAIEffortNone) {
		t.Fatalf("expected providers.openai.deep_effort enum to include none, got %+v", ki)
	}
	if def.Providers.Anthropic.BaseURL != spec.DefaultAnthropicBaseURL ||
		def.Providers.Anthropic.AuthHeader != spec.AnthropicAuthHeaderAPIKey ||
		!slices.Equal(def.Ask.Providers, spec.DefaultAnswerProviders()) ||
		!slices.Equal(def.Ask.ProvidersGlobal, spec.DefaultAnswerProvidersGlobal()) {
		t.Fatalf("unexpected anthropic/ask defaults: anthropic=%+v providers=%v global=%v", def.Providers.Anthropic, def.Ask.Providers, def.Ask.ProvidersGlobal)
	}

	// 2. 校验非法字段
	badCases := []struct {
		name string
		toml string
		want string
	}{
		{"invalid_openai_wire_api", "[providers.openai]\nwire_api = \"completions\"\n", "wire_api"},
		{"invalid_openai_auth_header", "[providers.openai]\nauth_header = \"basic\"\n", "auth_header"},
		{"invalid_openai_web_search_tool", "[providers.openai]\nweb_search_tool = \"bad tool!\"\n", "web_search_tool"},
		{"invalid_openai_deep_effort", "[providers.openai]\ndeep_effort = \"ultra\"\n", "deep_effort"},
		{"conflict_openai_api_key_header", "[providers.openai]\nauth_header = \"api-key\"\n[providers.openai.custom_headers]\napi-key = \"vault:az\"\n", "conflicts with providers.openai.auth_header"},
		{"invalid_auth_header", "[providers.anthropic]\nauth_header = \"basic\"\n", "auth_header"},
		{"invalid_web_search_tool", "[providers.anthropic]\nweb_search_tool = \"bad tool!\"\n", "web_search_tool"},
		{"invalid_max_uses", "[providers.anthropic]\nmax_uses = 99\n", "max_uses"},
		{"invalid_thinking_budget", "[providers.anthropic]\ndeep_thinking_budget = 512\n", "deep_thinking_budget"},
		{"forbidden_x_api_key_header", "[providers.anthropic.custom_headers]\nx-api-key = \"env:MY_KEY\"\n", "forbidden header"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte(tc.toml), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadWithEnv(p, func(string) string { return "" })
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s: got err=%v, want %q", tc.name, err, tc.want)
			}
		})
	}
	legacyAnthPath := filepath.Join(t.TempDir(), "legacy_anth.toml")
	if err := os.WriteFile(legacyAnthPath, []byte("[providers.anthropic.headers]\nX-Title = \"veri\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if loaded, err := LoadWithEnv(legacyAnthPath, func(string) string { return "" }); err != nil || !slices.Equal(loaded.UnknownKeys, []string{"providers.anthropic.headers.X-Title"}) {
		t.Fatalf("legacy anthropic headers key should warn without failing: loaded=%+v err=%v", loaded, err)
	}

	// 3. 缺失 env: / vault: 引用记录在 MissingHeaderRefs，且 SetValue 不破坏已存在的 custom_headers 表。
	p := filepath.Join(t.TempDir(), "config.toml")
	initial := "" +
		"[providers.xai.custom_headers]\nX-Relay-A = \"env:RELAY_A\"\n\n" +
		"[providers.anthropic]\nauth_header = \"authorization\"\nweb_search_tool = \"deepseek_web_search\"\nmax_uses = 5\ndeep_thinking_budget = 4096\n" +
		"[providers.anthropic.custom_headers]\nX-Relay-B = \"env:RELAY_B\"\ncf-aig-authorization = \"vault:missing_cf\"\n"
	if err := os.WriteFile(p, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	envFn := func(k string) string {
		if k == "RELAY_A" {
			return "val-a"
		}
		return ""
	}
	if _, err := SetValue(p, "ask.depth", "deep", envFn); err != nil {
		t.Fatalf("SetValue ask.depth failed: %v", err)
	}

	loaded, err := LoadWithEnv(p, envFn)
	if err != nil {
		t.Fatalf("LoadWithEnv after SetValue failed: %v", err)
	}
	if loaded.Config.Ask.Depth != "deep" {
		t.Fatalf("Ask.Depth = %q, want deep", loaded.Config.Ask.Depth)
	}
	if loaded.HeadersFor(spec.ProviderXAI)["X-Relay-A"] != "val-a" {
		t.Fatalf("xai custom_headers lost after SetValue: %v", loaded.HeadersFor(spec.ProviderXAI))
	}
	if loaded.Config.Providers.Anthropic.CustomHeaders["X-Relay-B"] != "env:RELAY_B" ||
		loaded.Config.Providers.Anthropic.CustomHeaders["cf-aig-authorization"] != "vault:missing_cf" {
		t.Fatalf("anthropic custom_headers lost after SetValue: %+v", loaded.Config.Providers.Anthropic.CustomHeaders)
	}
	if len(loaded.MissingHeaderRefs) != 2 {
		t.Fatalf("expected 2 MissingHeaderRefs, got %+v", loaded.MissingHeaderRefs)
	}
	if loaded.MissingHeaderRefs[0].Kind != HeaderRefKindEnv || loaded.MissingHeaderRefs[0].Target != "RELAY_B" ||
		loaded.MissingHeaderRefs[1].Kind != HeaderRefKindVault || loaded.MissingHeaderRefs[1].Ref != "vault:missing_cf" {
		t.Fatalf("unexpected MissingHeaderRefs: %+v", loaded.MissingHeaderRefs)
	}
}

func TestAskProvidersGlobalDefaultsAndOverrides(t *testing.T) {
	noEnv := func(string) string { return "" }

	// 1. 空配置默认同时提供 ask.providers（中文优先）与 ask.providers_global（非中文优先）。
	emptyPath := filepath.Join(t.TempDir(), "config.toml")
	emptyLoaded, err := LoadWithEnv(emptyPath, noEnv)
	if err != nil {
		t.Fatalf("LoadWithEnv empty: %v", err)
	}
	if emptyLoaded.AskProvidersExplicit ||
		!slices.Equal(emptyLoaded.Config.Ask.Providers, spec.DefaultAnswerProviders()) ||
		!slices.Equal(emptyLoaded.Config.Ask.ProvidersGlobal, spec.DefaultAnswerProvidersGlobal()) {
		t.Fatalf("unexpected default ask chains: explicit=%v cn=%v global=%v",
			emptyLoaded.AskProvidersExplicit, emptyLoaded.Config.Ask.Providers, emptyLoaded.Config.Ask.ProvidersGlobal)
	}

	// 2. 仅显式配置 ask.providers 时关闭默认非中文分链，且 GetValue / OverridesMap 均保持一致。
	explicitPath := filepath.Join(t.TempDir(), "explicit.toml")
	if err := os.WriteFile(explicitPath, []byte("[ask]\nproviders = [\"openai\", \"deepseek\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	explicitLoaded, err := LoadWithEnv(explicitPath, noEnv)
	if err != nil || !explicitLoaded.AskProvidersExplicit || len(explicitLoaded.Config.Ask.ProvidersGlobal) != 0 {
		t.Fatalf("explicit ask.providers without providers_global must disable default global chain: explicit=%v global=%v err=%v",
			explicitLoaded.AskProvidersExplicit, explicitLoaded.Config.Ask.ProvidersGlobal, err)
	}
	if gotExplicitGlobal, gErr := GetValue(explicitLoaded, "ask.providers_global"); gErr != nil || gotExplicitGlobal.Formatted != "[]" || gotExplicitGlobal.Source != "default" {
		t.Fatalf("GetValue(ask.providers_global) on explicit ask.providers = %+v, err=%v", gotExplicitGlobal, gErr)
	}
	if ovTOML, _ := FormatOverridesTOML(explicitLoaded); strings.Contains(ovTOML, "providers_global") {
		t.Fatalf("FormatOverridesTOML must not emit unset ask.providers_global:\n%s", ovTOML)
	}

	// 2b. 同时显式配置 ask.providers 与 ask.providers_global 时两者共存；非法源经由 validateConfig 拦截。
	bothPath := filepath.Join(t.TempDir(), "both.toml")
	if err := os.WriteFile(bothPath, []byte("[ask]\nproviders = [\"deepseek\"]\nproviders_global = [\"anthropic\", \"openai\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bothLoaded, err := LoadWithEnv(bothPath, noEnv)
	if err != nil || !bothLoaded.AskProvidersExplicit ||
		!slices.Equal(bothLoaded.Config.Ask.Providers, []string{"deepseek"}) ||
		!slices.Equal(bothLoaded.Config.Ask.ProvidersGlobal, []string{"anthropic", "openai"}) {
		t.Fatalf("explicit ask.providers + ask.providers_global must coexist: cn=%v global=%v err=%v",
			bothLoaded.Config.Ask.Providers, bothLoaded.Config.Ask.ProvidersGlobal, err)
	}
	badGlobalPath := filepath.Join(t.TempDir(), "bad_global.toml")
	if err := os.WriteFile(badGlobalPath, []byte("[ask]\nproviders_global = [\"brave\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWithEnv(badGlobalPath, noEnv); err == nil || !strings.Contains(err.Error(), "ask.providers_global") {
		t.Fatalf("expected validateConfig error for invalid ask.providers_global, got %v", err)
	}

	// 3. SetValue / GetValue / UnsetValue 操作 ask.providers_global（含空串关闭与非法源拦截）。
	editPath := filepath.Join(t.TempDir(), "edit.toml")
	if _, err := SetValue(editPath, "ask.providers_global", "openai,anthropic", noEnv); err != nil {
		t.Fatalf("SetValue ask.providers_global: %v", err)
	}
	if _, err := SetValue(editPath, "ask.providers_global", "brave", noEnv); err == nil {
		t.Fatal("expected SetValue ask.providers_global=brave to fail")
	}
	customLoaded, err := LoadWithEnv(editPath, noEnv)
	if err != nil || !slices.Equal(customLoaded.Config.Ask.ProvidersGlobal, []string{"openai", "anthropic"}) {
		t.Fatalf("unexpected custom ask.providers_global: %v err=%v", customLoaded.Config.Ask.ProvidersGlobal, err)
	}
	if gotCustom, gErr := GetValue(customLoaded, "ask.providers_global"); gErr != nil || gotCustom.Formatted != "openai,anthropic" || gotCustom.Source != "config" {
		t.Fatalf("GetValue(custom ask.providers_global) = %+v, err=%v", gotCustom, gErr)
	}
	if _, err := SetValue(editPath, "ask.providers_global", "", noEnv); err != nil {
		t.Fatalf("SetValue ask.providers_global empty: %v", err)
	}
	disabledLoaded, err := LoadWithEnv(editPath, noEnv)
	if err != nil || !disabledLoaded.DefinedKeys["ask.providers_global"] || len(disabledLoaded.Config.Ask.ProvidersGlobal) != 0 {
		t.Fatalf("expected explicit empty ask.providers_global, defined=%v val=%v err=%v",
			disabledLoaded.DefinedKeys["ask.providers_global"], disabledLoaded.Config.Ask.ProvidersGlobal, err)
	}
	if gotEmpty, gErr := GetValue(disabledLoaded, "ask.providers_global"); gErr != nil || gotEmpty.Formatted != "[]" || gotEmpty.Source != "config" {
		t.Fatalf("GetValue(empty ask.providers_global) = %+v, err=%v", gotEmpty, gErr)
	}
	if _, err := UnsetValue(editPath, "ask.providers_global"); err != nil {
		t.Fatalf("UnsetValue ask.providers_global: %v", err)
	}
	restoredLoaded, err := LoadWithEnv(editPath, noEnv)
	if err != nil || !slices.Equal(restoredLoaded.Config.Ask.ProvidersGlobal, spec.DefaultAnswerProvidersGlobal()) {
		t.Fatalf("expected default ask.providers_global restored, got %v err=%v", restoredLoaded.Config.Ask.ProvidersGlobal, err)
	}
	if gotRestored, gErr := GetValue(restoredLoaded, "ask.providers_global"); gErr != nil || gotRestored.Source != "default" {
		t.Fatalf("GetValue(restored ask.providers_global) = %+v, err=%v", gotRestored, gErr)
	}
}
