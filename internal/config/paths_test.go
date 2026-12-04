package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"veri/internal/spec"
)

func TestResolveSecretsDirPrecedence(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("XDG_CONFIG_HOME", "")

	// 1. 默认路径：config.toml 在 ~/.config/veri/，凭据目录在 ~/.config/veri/secrets/。
	cfgPath, err := ResolvePath("", func(string) string { return "" })
	if err != nil {
		t.Fatalf("ResolvePath default: %v", err)
	}
	wantCfgDir := filepath.Join(tmpHome, ".config", spec.ConfigDirName)
	if cfgPath != filepath.Join(wantCfgDir, spec.ConfigFileName) {
		t.Fatalf("ResolvePath = %q, want %q", cfgPath, filepath.Join(wantCfgDir, spec.ConfigFileName))
	}
	secretsDir, err := ResolveSecretsDir("", func(string) string { return "" })
	if err != nil {
		t.Fatalf("ResolveSecretsDir default: %v", err)
	}
	wantSecretsDir := filepath.Join(wantCfgDir, spec.SecretsDirName)
	if secretsDir != wantSecretsDir {
		t.Fatalf("ResolveSecretsDir default = %q, want %q", secretsDir, wantSecretsDir)
	}

	// 2. 自定义 --config 自动按 Profile 隔离到 <cfgDir>/secrets/。
	customDir := filepath.Join(t.TempDir(), "profile-a")
	customCfg := filepath.Join(customDir, "veri.toml")
	profileSecrets, err := ResolveSecretsDir(customCfg, func(string) string { return "" })
	if err != nil || profileSecrets != filepath.Join(customDir, spec.SecretsDirName) {
		t.Fatalf("ResolveSecretsDir custom = (%q, %v), want %q", profileSecrets, err, filepath.Join(customDir, spec.SecretsDirName))
	}

	// 3. 显式 VERI_SECRETS_DIR 直接指向该目录，不再重复套一层 secrets/。
	sharedDir := filepath.Join(t.TempDir(), "shared-secrets")
	overrideSecrets, err := ResolveSecretsDir(customCfg, func(k string) string {
		if k == spec.EnvSecretsDir {
			return sharedDir
		}
		return ""
	})
	if err != nil || overrideSecrets != sharedDir {
		t.Fatalf("ResolveSecretsDir VERI_SECRETS_DIR = (%q, %v), want %q", overrideSecrets, err, sharedDir)
	}
}

func TestConfigUnsetAndImportLazyNoSideEffects(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "absent-profile")
	missingCfg := filepath.Join(missingDir, spec.ConfigFileName)

	unsetRes, err := UnsetValue(missingCfg, "search.count")
	if err != nil || unsetRes.Changed {
		t.Fatalf("UnsetValue on absent config = (%+v, %v), want Changed=false nil", unsetRes, err)
	}
	if _, statErr := os.Lstat(missingDir); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("UnsetValue on absent config must not create directory, stat err=%v", statErr)
	}

	impRes, err := ImportKeysFromConfig(missingCfg, ImportOptions{})
	if err != nil || len(impRes.Entries) != 0 {
		t.Fatalf("ImportKeysFromConfig on absent config = (%+v, %v)", impRes, err)
	}
	if _, statErr := os.Lstat(missingDir); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("ImportKeysFromConfig on absent config must not create directory, stat err=%v", statErr)
	}
}

func TestConfigBOMAndSymlinkReadAndSecretsDirPermWarning(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "dotfiles")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realCfg := filepath.Join(realDir, "veri.toml")
	bomTOML := append([]byte{0xEF, 0xBB, 0xBF}, []byte("[ui]\nlang = \"en\"\n[search]\ncount = 9\n")...)
	if err := os.WriteFile(realCfg, bomTOML, 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. UTF-8 BOM 配置文件在 PeekUILang 与 LoadWithEnv 下均正常解码。
	if got := PeekUILang(realCfg, func(string) string { return "" }); got != "en" {
		t.Fatalf("PeekUILang(BOM) = %q, want en", got)
	}
	loadedBOM, err := LoadWithEnv(realCfg, func(string) string { return "" })
	if err != nil || loadedBOM.Config.UI.Lang != "en" || loadedBOM.Config.Search.Count != 9 {
		t.Fatalf("LoadWithEnv(BOM) = (%+v, %v)", loadedBOM, err)
	}

	// 2. dotfiles 符号链接配置文件在 PeekUILang 与 LoadWithEnv 下均保持兼容。
	profileDir := filepath.Join(base, "profile")
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		t.Fatal(err)
	}
	linkCfg := filepath.Join(profileDir, spec.ConfigFileName)
	if err := os.Symlink(realCfg, linkCfg); err == nil {
		if got := PeekUILang(linkCfg, func(string) string { return "" }); got != "en" {
			t.Fatalf("PeekUILang(symlink) = %q, want en", got)
		}
		loadedLink, err := LoadWithEnv(linkCfg, func(string) string { return "" })
		if err != nil || loadedLink.Config.Search.Count != 9 {
			t.Fatalf("LoadWithEnv(symlink) = (%+v, %v)", loadedLink, err)
		}
	} else if runtime.GOOS != "windows" {
		t.Fatalf("Symlink config.toml: %v", err)
	}

	// 3. secrets/ 目录自身权限过宽（0755）也必须触发 VaultPermWarning。
	if runtime.GOOS != "windows" {
		secDir := filepath.Join(profileDir, spec.SecretsDirName)
		if _, err := SaveVaultKey(secDir, spec.ProviderDeepSeek, "sk-perm-test-1111", false); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(secDir, 0o755); err != nil {
			t.Fatal(err)
		}
		loadedBroad, err := LoadWithEnv(linkCfg, func(string) string { return "" })
		if err != nil {
			t.Fatalf("LoadWithEnv(broad secrets dir): %v", err)
		}
		if !loadedBroad.VaultPermWarning {
			t.Fatal("expected 0755 secrets/ directory to trigger VaultPermWarning")
		}
	}
}
