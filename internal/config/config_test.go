package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"veri/clikit/credentials"
	"veri/internal/core"
	"veri/internal/spec"
)

func TestResolvePathUnifiedHomeDotConfig(t *testing.T) {
	p, err := ResolvePath("", func(string) string { return "" })
	if err != nil {
		t.Fatalf("ResolvePath default: %v", err)
	}
	wantSuffix := filepath.Join(".config", "veri", "config.toml")
	if !strings.HasSuffix(p, wantSuffix) {
		t.Fatalf("ResolvePath = %q, want suffix %q across all platforms", p, wantSuffix)
	}
}

func TestWriteTemplateEncryptedVaultAndMCPEnvPrecedence(t *testing.T) {
	tmp := t.TempDir()
	cfgDir := filepath.Join(tmp, ".config", "veri")
	cfgPath := filepath.Join(cfgDir, "config.toml")

	if err := WriteTemplate(cfgPath, false); err != nil {
		t.Fatalf("WriteTemplate: %v", err)
	}
	if err := WriteTemplate(cfgPath, false); err == nil {
		t.Fatal("expected WriteTemplate without force to fail on existing file")
	}

	// 在 ~/.config/veri/secrets/secrets.json 中写入加密密钥（模拟 `veri key set`）
	vault := credentials.NewVault(filepath.Join(cfgDir, spec.SecretsDirName))
	if err := vault.Set("deepseek", "sk-vault-key-1111"); err != nil {
		t.Fatalf("vault.Set deepseek: %v", err)
	}
	if err := vault.Set("exa", "exa-vault-key-2222"); err != nil {
		t.Fatalf("vault.Set exa: %v", err)
	}

	// 1. 未传环境变量（如 MCP 未单独配 env）时自动使用 ~/.config/veri/secrets.json 中的加密密钥
	loadedVault, err := LoadWithEnv(cfgPath, func(string) string { return "" })
	if err != nil {
		t.Fatalf("LoadWithEnv from vault: %v", err)
	}
	if got := loadedVault.Credentials["deepseek"]; len(got.Keys) != 1 || got.Keys[0] != "sk-vault-key-1111" || got.Source != spec.SecretsFileName {
		t.Fatalf("expected deepseek from secrets.json, got %+v", got)
	}
	if got := loadedVault.Credentials["exa"]; len(got.Keys) != 1 || got.Keys[0] != "exa-vault-key-2222" || got.Source != spec.SecretsFileName {
		t.Fatalf("expected exa from secrets.json, got %+v", got)
	}

	// 2. MCP 或 Shell 显式传入环境变量时，环境变量优先于 secrets.json 与 config.toml 明文
	env := map[string]string{
		"DEEPSEEK_API_KEY":        "sk-mcp-override-9999",
		"BRAVE_SEARCH_API_KEY":    "BSA-alias-key-9999",
		"TENCENTCLOUD_WSA_APIKEY": "wsa-alias-8888",
	}
	loadedEnv, err := LoadWithEnv(cfgPath, func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("LoadWithEnv with MCP env: %v", err)
	}
	if got := loadedEnv.Credentials["deepseek"]; len(got.Keys) != 1 || got.Keys[0] != "sk-mcp-override-9999" || got.Source != "env:DEEPSEEK_API_KEY" {
		t.Fatalf("expected MCP env to override secrets.json, got %+v", got)
	}
	// 未被 MCP env 覆盖的其他源继续使用 ~/.config/veri/secrets.json
	if got := loadedEnv.Credentials["exa"]; len(got.Keys) != 1 || got.Keys[0] != "exa-vault-key-2222" || got.Source != spec.SecretsFileName {
		t.Fatalf("expected exa to still load from secrets.json, got %+v", got)
	}
	if got := loadedEnv.Credentials["brave"]; len(got.Keys) != 1 || got.Source != "env:BRAVE_SEARCH_API_KEY" {
		t.Fatalf("unexpected brave alias credential: %+v", got)
	}
	if got := loadedEnv.Credentials["tencent_wsa"]; len(got.Keys) != 1 || got.Source != "env:TENCENTCLOUD_WSA_APIKEY" {
		t.Fatalf("unexpected tencent_wsa alias credential: %+v", got)
	}
	if got := loadedEnv.Credentials["tavily"]; got.Source != "missing" {
		t.Fatalf("expected tavily to be missing, got %+v", got)
	}
}

func TestUnknownKeyWarningAndPermissionWarning(t *testing.T) {
	tmp := t.TempDir()
	unknownPath := filepath.Join(tmp, "unknown.toml")
	unknownTOML := "" +
		"[search]\n" +
		"count = 6\n" +
		"typo_option = true\n\n" +
		"[future]\n" +
		"enabled = true\n" +
		"[future.nested]\n" +
		"mode = \"v2\"\n\n" +
		"[future_empty]\n"
	if err := os.WriteFile(unknownPath, []byte(unknownTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	unknownLoaded, err := LoadWithEnv(unknownPath, func(string) string { return "" })
	if err != nil {
		t.Fatalf("unknown config keys must not block loading, got err=%v", err)
	}
	if unknownLoaded.Config.Search.Count != 6 {
		t.Fatalf("known key must still take effect alongside unknown keys: count=%d", unknownLoaded.Config.Search.Count)
	}
	wantUnknown := []string{"future.enabled", "future.nested.mode", "future_empty", "search.typo_option"}
	if !slices.Equal(unknownLoaded.UnknownKeys, wantUnknown) {
		t.Fatalf("UnknownKeys = %v, want %v", unknownLoaded.UnknownKeys, wantUnknown)
	}

	plainPath := filepath.Join(tmp, "plain.toml")
	if err := os.WriteFile(plainPath, []byte("[providers.deepseek]\napi_key = \"sk-plaintextsecret1234\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(plainPath, 0o644)

	loaded, err := LoadWithEnv(plainPath, func(string) string { return "" })
	if err != nil {
		t.Fatalf("LoadWithEnv plain: %v", err)
	}
	if runtime.GOOS != "windows" && !loaded.PermWarning {
		t.Fatal("expected PermWarning=true when plaintext key is stored with 0644")
	}
	if got := loaded.Credentials["deepseek"]; got.Source != spec.ConfigFileName {
		t.Fatalf("expected plaintext key source %q, got %+v", spec.ConfigFileName, got)
	}

	// 即便 config.toml 写了明文，当 MCP 内传入 DEEPSEEK_API_KEY 时仍优先生效
	mcpOverride, err := LoadWithEnv(plainPath, func(k string) string {
		if k == "DEEPSEEK_API_KEY" {
			return "sk-mcp-wins-5678"
		}
		return ""
	})
	if err != nil || mcpOverride.Credentials["deepseek"].Keys[0] != "sk-mcp-wins-5678" {
		t.Fatalf("expected MCP env to override plaintext config.toml, got %+v err=%v", mcpOverride, err)
	}

	if runtime.GOOS != "windows" && !mcpOverride.PermWarning {
		t.Fatal("expected PermWarning=true even when env overrides plaintext config.toml")
	}

	redactedTOML, err := loaded.FormatRedactedTOML()
	if err != nil {
		t.Fatalf("FormatRedactedTOML: %v", err)
	}
	if strings.Contains(redactedTOML, "plaintextsecret") || !strings.Contains(redactedTOML, "sk-…1234") {
		t.Fatalf("FormatRedactedTOML leaked secret: %s", redactedTOML)
	}
}

func TestByteSizeOverflowMultilineMaskAndValidation(t *testing.T) {
	if _, err := ParseByteSize("999999999999GB"); err == nil {
		t.Fatal("expected ParseByteSize overflow to fail")
	}
	if masked := maskSpec("sk-firstsecret1111\nsk-secondsecret2222"); !strings.Contains(masked, ",") || strings.Contains(masked, "firstsecret") {
		t.Fatalf("expected multiline maskSpec to mask each key individually, got %q", masked)
	}

	tmp := t.TempDir()
	for name, body := range map[string]string{
		"bad_prov.toml":        "[search]\nproviders = [\"no_such_provider\"]\n",
		"bad_search_role.toml": "[search]\nproviders = [\"local\"]\n",
		"bad_fetch_role.toml":  "[fetch]\nproviders = [\"brave\"]\n",
		"bad_weight.toml":      "[providers.deepseek]\nweight = 0\n",
		"bad_qps.toml":         "[providers.exa]\nqps = -1\n",
		"bad_cidr.toml":        "[network]\nfake_ip_cidrs = [\"not-a-cidr\"]\n",
		"bad_proxy.toml":       "[network]\nproxy = \"ftp://127.0.0.1:21\"\n",
	} {
		p := filepath.Join(tmp, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadWithEnv(p, func(string) string { return "" }); err == nil {
			t.Fatalf("expected %s to fail validation", name)
		}
	}

	// 验证畸形 network.proxy 与含 URL 凭据的 TOML 解码错误不会回显明文凭据
	badSecretProxy := filepath.Join(tmp, "bad_secret_proxy.toml")
	if err := os.WriteFile(badSecretProxy, []byte("[network]\nproxy = \"http://proxyadmin:UltraSecretProxy77@bad host\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWithEnv(badSecretProxy, func(string) string { return "" }); err == nil || strings.Contains(err.Error(), "UltraSecretProxy77") {
		t.Fatalf("expected invalid proxy error with redacted password, got %v", err)
	}
	badTOMLWithURL := filepath.Join(tmp, "bad_toml_url.toml")
	if err := os.WriteFile(badTOMLWithURL, []byte("[search]\ntimeout = \"socks5://u:TomlLeakPass88@127.0.0.1:1080\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWithEnv(badTOMLWithURL, func(string) string { return "" }); err == nil || strings.Contains(err.Error(), "TomlLeakPass88") {
		t.Fatalf("expected TOML decode error to redact embedded proxy credentials, got %v", err)
	}
}

func TestPeekUILangPosixLocaleAndBilingualTemplates(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[ui]\nlang = \"en\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 写入损坏的 secrets/secrets.json，验证 PeekUILang 完全不触碰或解密凭据库即可读取语言
	secretsDir := filepath.Join(dir, spec.SecretsDirName)
	if err := os.MkdirAll(secretsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(secretsDir, spec.SecretsFileName), []byte("{corrupted-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := PeekUILang(cfgPath, func(string) string { return "" }); got != "en" {
		t.Fatalf("PeekUILang = %q, want en", got)
	}

	// 验证标准 POSIX Locale（如 zh_CN.UTF-8 / system）及环境变量代理密码收集
	cleanDir := t.TempDir()
	cleanCfg := filepath.Join(cleanDir, "config.toml")
	loaded, err := LoadWithEnv(cleanCfg, func(k string) string {
		switch k {
		case "VERI_LANG":
			return "zh_CN.UTF-8"
		case "HTTPS_PROXY":
			return "http://corp:EnvProxySecret888@127.0.0.1:7890"
		default:
			return ""
		}
	})
	if err != nil {
		t.Fatalf("LoadWithEnv with VERI_LANG=zh_CN.UTF-8 failed: %v", err)
	}
	if !slices.Contains(loaded.AllSecrets, "EnvProxySecret888") {
		t.Fatal("expected HTTPS_PROXY password to be registered in Loaded.AllSecrets")
	}
}

func TestAllProviderSecretsRedactedAndRegisteredInConfig(t *testing.T) {
	cfg := Default()
	canary := "CanaryLeakCheckSecret99887766"
	cfg.Network.Proxy = "socks5://proxyuser:" + canary + "@127.0.0.1:1080"
	cfg.Providers.DeepSeek.BaseURL = "https://relay.example.com/v1?api_key=" + canary
	cfg.Providers.TinyFish.SearchURL = "https://relay.example.com/search?token=" + canary

	secretFieldCount := 0
	seenProviders := make(map[string]bool)
	_ = walkProviderFields(&cfg.Providers, func(provName, fieldTag string, val reflect.Value) error {
		seenProviders[provName] = true
		if isSecretTOMLTag(fieldTag) && val.Kind() == reflect.String {
			secretFieldCount++
			val.SetString("sk-" + canary + "-tail")
		}
		return nil
	})
	if secretFieldCount != len(spec.CredentialProviders()) {
		t.Fatalf("expected %d secret fields on ProvidersConfig, got %d", len(spec.CredentialProviders()), secretFieldCount)
	}
	for _, info := range spec.Providers() {
		if !seenProviders[info.Name] {
			t.Errorf("provider %q from spec.Providers() missing toml section on config.ProvidersConfig", info.Name)
		}
		if !Default().Providers.IsEnabled(info.Name) {
			t.Errorf("Default() provider %s should have enabled=true", info.Name)
		}
		if info.OwnsCredential() && Default().Providers.CredentialSpec(info.Name) != spec.DefaultEnvRef(info.Name) {
			t.Errorf("Default() credential spec for %s = %q, want %q", info.Name, Default().Providers.CredentialSpec(info.Name), spec.DefaultEnvRef(info.Name))
		}
	}

	customPath := filepath.Join(t.TempDir(), "custom.toml")
	customBody := "[fetch]\nproviders_global = [\"exa\", \"tinyfish\"]\n[providers.local]\nenabled = false\n"
	if err := os.WriteFile(customPath, []byte(customBody), 0o600); err != nil {
		t.Fatal(err)
	}
	loadedCustom, err := LoadWithEnv(customPath, func(k string) string {
		if k == spec.EnvFetchProviders {
			return "tinyfish, deepseek"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("LoadWithEnv custom: %v", err)
	}
	if loadedCustom.Config.Fetch.Strategy != "api_first" {
		t.Fatalf("default fetch.strategy = %q, want api_first", loadedCustom.Config.Fetch.Strategy)
	}
	if !slices.Equal(loadedCustom.Config.Fetch.Providers, []string{"tinyfish", "deepseek"}) {
		t.Fatalf("VERI_FETCH_PROVIDERS override failed: %v", loadedCustom.Config.Fetch.Providers)
	}
	if !slices.Equal(loadedCustom.Config.Fetch.ProvidersGlobal, []string{"exa", "tinyfish"}) {
		t.Fatalf("fetch.providers_global decode failed: %v", loadedCustom.Config.Fetch.ProvidersGlobal)
	}
	if loadedCustom.Config.Providers.IsEnabled(spec.ProviderLocal) || !loadedCustom.Config.Providers.IsEnabled(spec.ProviderGitHub) {
		t.Fatalf("unexpected enabled flags: local=%v github=%v", loadedCustom.Config.Providers.Local.Enabled, loadedCustom.Config.Providers.GitHub.Enabled)
	}

	// 显式写入与默认同序的 fetch.providers（且未写 providers_global）时，关闭默认全球分链
	explicitPath := filepath.Join(t.TempDir(), "explicit.toml")
	explicitBody := "[fetch]\nproviders = [\"deepseek\", \"tinyfish\", \"tavily\", \"exa\"]\n"
	if err := os.WriteFile(explicitPath, []byte(explicitBody), 0o600); err != nil {
		t.Fatal(err)
	}
	loadedExplicit, err := LoadWithEnv(explicitPath, func(string) string { return "" })
	if err != nil {
		t.Fatalf("LoadWithEnv explicit: %v", err)
	}
	if !loadedExplicit.FetchProvidersExplicit || len(loadedExplicit.Config.Fetch.ProvidersGlobal) != 0 {
		t.Fatalf("expected explicit fetch.providers without providers_global to disable default global reorder, got explicit=%v global=%v",
			loadedExplicit.FetchProvidersExplicit, loadedExplicit.Config.Fetch.ProvidersGlobal)
	}
	if Default().Providers.DeepSeek.FetchTimeout.Duration != spec.DefaultDeepSeekFetchTimeout {
		t.Fatalf("default deepseek fetch_timeout = %v, want %v", Default().Providers.DeepSeek.FetchTimeout.Duration, spec.DefaultDeepSeekFetchTimeout)
	}

	loaded := &Loaded{Config: cfg}
	tomlOut, err := loaded.FormatRedactedTOML()
	if err != nil {
		t.Fatalf("FormatRedactedTOML: %v", err)
	}
	if strings.Contains(tomlOut, canary) {
		t.Fatalf("Redacted TOML leaked canary secret:\n%s", tomlOut)
	}

	// 验证无协议前缀的非法 network.proxy 报错脱敏，以及无协议 HTTPS_PROXY 环境变量密码被纳入 AllSecrets
	badProxyPath := filepath.Join(t.TempDir(), "bad-proxy.toml")
	if err := os.WriteFile(badProxyPath, []byte("[network]\nproxy = \"proxyuser:NoSchemeProxyPass99@proxy.local:8080\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWithEnv(badProxyPath, func(string) string { return "" }); err == nil || strings.Contains(err.Error(), "NoSchemeProxyPass99") {
		t.Fatalf("expected redacted scheme-less proxy validation error, got %v", err)
	}

	envLoaded, err := LoadWithEnv(filepath.Join(t.TempDir(), "missing.toml"), func(k string) string {
		if k == "HTTPS_PROXY" {
			return "proxyuser:EnvNoSchemePass99@127.0.0.1:8080"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("LoadWithEnv with scheme-less HTTPS_PROXY: %v", err)
	}
	if !slices.Contains(envLoaded.AllSecrets, "EnvNoSchemePass99") {
		t.Fatalf("expected scheme-less HTTPS_PROXY password collected in AllSecrets, got %v", envLoaded.AllSecrets)
	}
}

func TestConfigValidatesProviderBaseURLsAndRedactsCredentials(t *testing.T) {
	dir := t.TempDir()
	noEnv := func(string) string { return "" }

	// 1. 拒绝非回环明文 http://（如局域网自托管 Firecrawl 未套 TLS）
	lanHTTP := filepath.Join(dir, "lan_http.toml")
	if err := os.WriteFile(lanHTTP, []byte("[providers.firecrawl]\nbase_url = \"http://192.168.1.50:3002\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWithEnv(lanHTTP, noEnv); core.AsError(err).Code != core.CodeInvalidArgument {
		t.Fatalf("expected non-loopback http base_url rejected at config load, got %v", err)
	}

	// 2. 拒绝带凭据的 base_url 且错误文案必须脱敏
	credURL := filepath.Join(dir, "cred_url.toml")
	if err := os.WriteFile(credURL, []byte("[providers.firecrawl]\nbase_url = \"https://admin:SecretBasePass99@firecrawl.example.com\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWithEnv(credURL, noEnv); err == nil || strings.Contains(err.Error(), "SecretBasePass99") {
		t.Fatalf("expected credentialed base_url rejected and scrubbed, got %v", err)
	}

	// 3. 放行本机回环 http:// 与远程 https://
	for i, raw := range []string{"http://localhost:3002", "http://127.0.0.1:3002", "https://firecrawl.internal:8443"} {
		p := filepath.Join(dir, "ok_"+string(rune('a'+i))+".toml")
		if err := os.WriteFile(p, []byte("[providers.firecrawl]\nbase_url = \""+raw+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadWithEnv(p, noEnv); err != nil {
			t.Fatalf("expected valid base_url %q to pass config validation, got %v", raw, err)
		}
	}

	// 4. 校验 providers.parallel.mode 枚举边界
	badParallel := filepath.Join(dir, "bad_parallel_mode.toml")
	if err := os.WriteFile(badParallel, []byte("[providers.parallel]\nmode = \"ultra\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWithEnv(badParallel, noEnv); core.AsError(err).Code != core.CodeInvalidArgument {
		t.Fatalf("expected invalid providers.parallel.mode rejected, got %v", err)
	}
	okParallel := filepath.Join(dir, "ok_parallel_mode.toml")
	if err := os.WriteFile(okParallel, []byte("[providers.parallel]\nmode = \"turbo\"\nbase_url = \"https://eu.parallel.ai\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if loaded, err := LoadWithEnv(okParallel, noEnv); err != nil || loaded.Config.Providers.Parallel.Mode != spec.ParallelModeTurbo {
		t.Fatalf("expected valid parallel config loaded, got cfg=%+v err=%v", loaded, err)
	}

	// 5. 验证内置默认 search.providers_global / fusion_providers_global 与显式覆盖边界（与 fetch.providers_global 完全对称）
	emptyLoaded, err := LoadWithEnv(filepath.Join(dir, "nonexistent.toml"), noEnv)
	if err != nil {
		t.Fatalf("LoadWithEnv default: %v", err)
	}
	if !slices.Equal(emptyLoaded.Config.Search.ProvidersGlobal, spec.DefaultSearchProvidersGlobal()) || emptyLoaded.SearchProvidersExplicit || emptyLoaded.FusionProvidersGlobalExplicit {
		t.Fatalf("unexpected default search.providers_global: explicit=%v fgExplicit=%v global=%v",
			emptyLoaded.SearchProvidersExplicit, emptyLoaded.FusionProvidersGlobalExplicit, emptyLoaded.Config.Search.ProvidersGlobal)
	}

	explicitSearch := filepath.Join(dir, "explicit_search.toml")
	if err := os.WriteFile(explicitSearch, []byte("[search]\nproviders = [\"deepseek\", \"exa\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loadedExplicitSearch, err := LoadWithEnv(explicitSearch, noEnv)
	if err != nil || !loadedExplicitSearch.SearchProvidersExplicit || len(loadedExplicitSearch.Config.Search.ProvidersGlobal) != 0 {
		t.Fatalf("explicit search.providers without providers_global must disable default global chain: explicit=%v global=%v err=%v",
			loadedExplicitSearch.SearchProvidersExplicit, loadedExplicitSearch.Config.Search.ProvidersGlobal, err)
	}

	envSearchLoaded, err := LoadWithEnv(filepath.Join(dir, "nonexistent2.toml"), func(k string) string {
		if k == spec.EnvProviders {
			return "tavily, brave"
		}
		return ""
	})
	if err != nil || !envSearchLoaded.SearchProvidersExplicit || !slices.Equal(envSearchLoaded.Config.Search.Providers, []string{"tavily", "brave"}) || len(envSearchLoaded.Config.Search.ProvidersGlobal) != 0 {
		t.Fatalf("VERI_PROVIDERS without file providers_global must disable default global chain: explicit=%v p=%v global=%v err=%v",
			envSearchLoaded.SearchProvidersExplicit, envSearchLoaded.Config.Search.Providers, envSearchLoaded.Config.Search.ProvidersGlobal, err)
	}

	disableGlobal := filepath.Join(dir, "disable_global.toml")
	if err := os.WriteFile(disableGlobal, []byte("[search]\nproviders_global = []\nfusion_providers_global = []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loadedDisableGlobal, err := LoadWithEnv(disableGlobal, noEnv)
	if err != nil || len(loadedDisableGlobal.Config.Search.ProvidersGlobal) != 0 || !loadedDisableGlobal.FusionProvidersGlobalExplicit || !slices.Equal(loadedDisableGlobal.Config.Search.Providers, spec.DefaultSearchProviders()) {
		t.Fatalf("providers_global/fusion_providers_global = [] failed: p=%v g=%v fgExp=%v err=%v",
			loadedDisableGlobal.Config.Search.Providers, loadedDisableGlobal.Config.Search.ProvidersGlobal, loadedDisableGlobal.FusionProvidersGlobalExplicit, err)
	}

	customGlobal := filepath.Join(dir, "custom_global.toml")
	if err := os.WriteFile(customGlobal, []byte("[search]\nproviders_global = [\"exa\", \"parallel\"]\nfusion_providers_global = [\"exa\", \"brave\"]\nsummary_max_chars = 600\n[fetch]\nmin_content_chars = 200\n[providers.deepseek]\nqps = 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loadedCustomGlobal, err := LoadWithEnv(customGlobal, func(k string) string {
		if k == spec.EnvProviders {
			return "deepseek, zhihu"
		}
		return ""
	})
	if err != nil || !slices.Equal(loadedCustomGlobal.Config.Search.Providers, []string{"deepseek", "zhihu"}) ||
		!slices.Equal(loadedCustomGlobal.Config.Search.ProvidersGlobal, []string{"exa", "parallel"}) ||
		!slices.Equal(loadedCustomGlobal.Config.Search.FusionProvidersGlobal, []string{"exa", "brave"}) ||
		!loadedCustomGlobal.FusionProvidersGlobalExplicit ||
		loadedCustomGlobal.Config.Search.SummaryMaxChars != 600 ||
		loadedCustomGlobal.Config.Fetch.MinContentChars != 200 ||
		loadedCustomGlobal.Config.Providers.DeepSeek.QPS != 3 {
		t.Fatalf("explicit global/chars/qps config failed: cfg=%+v err=%v", loadedCustomGlobal, err)
	}
}

func TestSaveVaultKeyOverwriteAppendAndDedupe(t *testing.T) {
	dir := t.TempDir()

	// 1. 不支持的 Provider 与仅含空白/逗号的空输入必须被拒绝；大小写自动归一。
	if _, err := SaveVaultKey(dir, "unknown-prov", "sk-any", false); core.AsError(err) == nil || core.AsError(err).MsgKey != "err.unsupported_provider" {
		t.Fatalf("expected err.unsupported_provider, got %v", err)
	}
	for _, emptyRaw := range []string{"", "   ", " , \n , "} {
		if _, err := SaveVaultKey(dir, spec.ProviderDeepSeek, emptyRaw, false); core.AsError(err) == nil || core.AsError(err).MsgKey != "err.empty_api_key" {
			t.Fatalf("expected err.empty_api_key for %q, got %v", emptyRaw, err)
		}
	}

	// 2. 首次 append（尚无旧密钥）应归一 Provider 并直接写入去重。
	res1, err := SaveVaultKey(dir, "DeepSeek", "sk-ds-1111, sk-ds-1111", true)
	if err != nil || res1.Provider != spec.ProviderDeepSeek || !res1.Changed || res1.Added != 1 || res1.Duplicates != 1 || res1.Total != 1 {
		t.Fatalf("first append = (%+v, %v)", res1, err)
	}

	// 3. 再次追加完全相同的密钥必须幂等返回 Changed=false 且不重写 secrets.json。
	beforeRaw, err := os.ReadFile(res1.SecretsPath)
	if err != nil {
		t.Fatalf("read secrets.json: %v", err)
	}
	dupRes, err := SaveVaultKey(dir, spec.ProviderDeepSeek, " sk-ds-1111 ", true)
	if err != nil || dupRes.Changed || dupRes.Added != 0 || dupRes.Duplicates != 1 || dupRes.Total != 1 {
		t.Fatalf("duplicate append = (%+v, %v)", dupRes, err)
	}
	afterRaw, err := os.ReadFile(res1.SecretsPath)
	if err != nil || string(afterRaw) != string(beforeRaw) {
		t.Fatalf("duplicate append must not rewrite secrets.json: err=%v", err)
	}

	// 4. 追加部分重复多密钥应保序合并去重。
	addRes, err := SaveVaultKey(dir, spec.ProviderDeepSeek, "sk-ds-1111, sk-ds-2222\nsk-ds-3333, sk-ds-2222", true)
	if err != nil || !addRes.Changed || addRes.Added != 2 || addRes.Duplicates != 2 || addRes.Total != 3 {
		t.Fatalf("partial duplicate append = (%+v, %v)", addRes, err)
	}
	got, err := credentials.NewVault(dir).Get(spec.ProviderDeepSeek)
	if err != nil || got != "sk-ds-1111,sk-ds-2222,sk-ds-3333" {
		t.Fatalf("vault value after append = (%q, %v)", got, err)
	}

	// 5. 覆盖模式（appendMode=false）替换全部旧密钥并规范去重。
	overRes, err := SaveVaultKey(dir, spec.ProviderDeepSeek, "sk-ds-new-1, sk-ds-new-2, sk-ds-new-1", false)
	if err != nil || !overRes.Changed || overRes.Added != 2 || overRes.Duplicates != 1 || overRes.Total != 2 {
		t.Fatalf("overwrite multi-key = (%+v, %v)", overRes, err)
	}
	if got, _ = credentials.NewVault(dir).Get(spec.ProviderDeepSeek); got != "sk-ds-new-1,sk-ds-new-2" {
		t.Fatalf("vault value after overwrite = %q", got)
	}

	// 6. 共享凭据子源（zhihu_web / zhihu-web）自动归一至主槽位 zhihu，并在加载后由 CredentialFor 共享解析。
	sharedCfgDir := t.TempDir()
	sharedSecretsDir := filepath.Join(sharedCfgDir, spec.SecretsDirName)
	zhRes, err := SaveVaultKey(sharedSecretsDir, spec.ProviderZhihuWeb, "sk-zhihu-shared-1111", false)
	if err != nil || zhRes.Provider != spec.ProviderZhihu || zhRes.Total != 1 {
		t.Fatalf("SaveVaultKey(zhihu_web) = (%+v, %v)", zhRes, err)
	}
	loadedShared, err := LoadWithEnv(filepath.Join(sharedCfgDir, spec.ConfigFileName), func(string) string { return "" })
	if err != nil {
		t.Fatalf("LoadWithEnv shared credential: %v", err)
	}
	zhWebCred := loadedShared.CredentialFor(spec.ProviderZhihuWeb)
	zhCred := loadedShared.CredentialFor(spec.ProviderZhihu)
	if zhWebCred.Source != spec.SecretsFileName || !slices.Equal(zhWebCred.Keys, []string{"sk-zhihu-shared-1111"}) || !slices.Equal(zhWebCred.Keys, zhCred.Keys) {
		t.Fatalf("expected zhihu_web to share zhihu vault credential, got zhihu_web=%+v zhihu=%+v", zhWebCred, zhCred)
	}

	// 7. 损坏的 secrets.json 在 append 模式下必须报错拒绝，绝不静默覆盖。
	damagedDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(damagedDir, spec.SecretsFileName), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveVaultKey(damagedDir, spec.ProviderDeepSeek, "sk-ds-9999", true); core.AsError(err) == nil || core.AsError(err).MsgKey != "err.vault_corrupted" {
		t.Fatalf("expected err.vault_corrupted on corrupt vault append, got %v", err)
	}
}

func TestVaultDiagnosticErrorClassification(t *testing.T) {
	seedDir := t.TempDir()
	if _, err := SaveVaultKey(seedDir, spec.ProviderDeepSeek, "sk-ds-1111", false); err != nil {
		t.Fatalf("seed deepseek: %v", err)
	}
	if _, err := SaveVaultKey(seedDir, spec.ProviderExa, "exa-2222", false); err != nil {
		t.Fatalf("seed exa: %v", err)
	}
	seedSecrets, err := os.ReadFile(filepath.Join(seedDir, spec.SecretsFileName))
	if err != nil {
		t.Fatalf("read seed secrets: %v", err)
	}

	// 1. 仅复制 secrets.json 漏拷 secret.key -> err.vault_key_missing / hint.vault_key_missing，且不产生垃圾 secret.key。
	missingCfgDir := t.TempDir()
	missingKeyDir := filepath.Join(missingCfgDir, spec.SecretsDirName)
	if err := os.MkdirAll(missingKeyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(missingKeyDir, spec.SecretsFileName), seedSecrets, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWithEnv(filepath.Join(missingCfgDir, spec.ConfigFileName), func(string) string { return "" }); core.AsError(err) == nil || core.AsError(err).MsgKey != "err.vault_key_missing" || core.AsError(err).HintKey != "hint.vault_key_missing" {
		t.Fatalf("LoadWithEnv missing key = %+v, want err.vault_key_missing", err)
	}
	if _, err := SaveVaultKey(missingKeyDir, spec.ProviderDeepSeek, "sk-ds-new", false); core.AsError(err) == nil || core.AsError(err).MsgKey != "err.vault_key_missing" {
		t.Fatalf("partial SaveVaultKey overwrite without secret.key = %+v, want err.vault_key_missing", err)
	}
	if _, statErr := os.Stat(filepath.Join(missingKeyDir, spec.SecretKeyFileName)); !os.IsNotExist(statErr) {
		t.Fatalf("expected no secret.key created on missing-key failure, stat err=%v", statErr)
	}

	// 2. 无效 secret.key（模拟旧版 DPAPI 长字节或损坏内容） -> err.vault_key_invalid / hint.vault_key_invalid。
	invalidCfgDir := t.TempDir()
	invalidKeyDir := filepath.Join(invalidCfgDir, spec.SecretsDirName)
	if err := os.MkdirAll(invalidKeyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(invalidKeyDir, spec.SecretsFileName), seedSecrets, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(invalidKeyDir, spec.SecretKeyFileName), []byte("invalid-key-content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWithEnv(filepath.Join(invalidCfgDir, spec.ConfigFileName), func(string) string { return "" }); core.AsError(err) == nil || core.AsError(err).MsgKey != "err.vault_key_invalid" || core.AsError(err).HintKey != "hint.vault_key_invalid" {
		t.Fatalf("LoadWithEnv invalid key = %+v, want err.vault_key_invalid", err)
	}

	// 3. 合法但未配对的 secret.key -> err.vault_decrypt_failed / hint.vault_decrypt_failed。
	mismatchCfgDir := t.TempDir()
	mismatchDir := filepath.Join(mismatchCfgDir, spec.SecretsDirName)
	if err := os.MkdirAll(mismatchDir, 0o700); err != nil {
		t.Fatal(err)
	}
	otherSeed := t.TempDir()
	if _, err := SaveVaultKey(otherSeed, spec.ProviderTavily, "tvly-other", false); err != nil {
		t.Fatal(err)
	}
	otherKeyRaw, err := os.ReadFile(filepath.Join(otherSeed, spec.SecretKeyFileName))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mismatchDir, spec.SecretsFileName), seedSecrets, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mismatchDir, spec.SecretKeyFileName), otherKeyRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWithEnv(filepath.Join(mismatchCfgDir, spec.ConfigFileName), func(string) string { return "" }); core.AsError(err) == nil || core.AsError(err).MsgKey != "err.vault_decrypt_failed" || core.AsError(err).HintKey != "hint.vault_decrypt_failed" {
		t.Fatalf("LoadWithEnv mismatched key = %+v, want err.vault_decrypt_failed", err)
	}

	// 4. 损坏的 secrets.json 在 DeleteVaultKey 时也返回精准 err.vault_corrupted。
	corruptDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(corruptDir, spec.SecretsFileName), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := DeleteVaultKey(corruptDir, spec.ProviderDeepSeek); core.AsError(err) == nil || core.AsError(err).MsgKey != "err.vault_corrupted" {
		t.Fatalf("DeleteVaultKey corrupt vault = %+v, want err.vault_corrupted", err)
	}
}
