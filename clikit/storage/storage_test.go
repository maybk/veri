package storage

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveConfigFilePrecedence(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)

	defPath, err := ResolveConfigFile("demoapp", "config.toml", "", "DEMO_CONFIG", func(string) string { return "" })
	if err != nil {
		t.Fatalf("ResolveConfigFile default failed: %v", err)
	}
	wantDef := filepath.Join(tmpHome, ".config", "demoapp", "config.toml")
	if defPath != wantDef {
		t.Fatalf("default path = %q, want %q", defPath, wantDef)
	}

	xdgDir := filepath.Join(tmpHome, "xdg")
	xdgPath, err := ResolveConfigFile("demoapp", "config.toml", "", "DEMO_CONFIG", func(k string) string {
		if k == "XDG_CONFIG_HOME" {
			return xdgDir
		}
		return ""
	})
	if err != nil || xdgPath != filepath.Join(xdgDir, "demoapp", "config.toml") {
		t.Fatalf("XDG path = (%q, %v)", xdgPath, err)
	}

	envPath, err := ResolveConfigFile("demoapp", "config.toml", "", "DEMO_CONFIG", func(k string) string {
		if k == "DEMO_CONFIG" {
			return "~/custom.toml"
		}
		return ""
	})
	if err != nil || envPath != filepath.Join(tmpHome, "custom.toml") {
		t.Fatalf("env path = (%q, %v)", envPath, err)
	}

	expPath, err := ResolveConfigFile("demoapp", "config.toml", filepath.Join(tmpHome, "flag.toml"), "DEMO_CONFIG", func(string) string {
		return "~/ignored.toml"
	})
	if err != nil || expPath != filepath.Join(tmpHome, "flag.toml") {
		t.Fatalf("explicit path = (%q, %v)", expPath, err)
	}
}

func TestWriteFileAtomicAndPermissions(t *testing.T) {
	target := filepath.Join(t.TempDir(), "nested", "secrets.json")
	if err := WritePrivateFile(target, []byte("hello\n")); err != nil {
		t.Fatalf("WritePrivateFile failed: %v", err)
	}
	raw, err := os.ReadFile(target)
	if err != nil || string(raw) != "hello\n" {
		t.Fatalf("ReadFile = (%q, %v)", string(raw), err)
	}
	if HasBroadPermissions(target) {
		t.Fatal("expected WritePrivateFile output not to report broad permissions")
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(target, 0o644); err != nil {
			t.Fatalf("Chmod 0644 failed: %v", err)
		}
		if !HasBroadPermissions(target) {
			t.Fatal("expected 0644 file to report broad permissions on Unix")
		}
	}

	// 校验 WriteFileAtomicWithHook 在重命名前调用钩子；钩子失败时不得覆盖已有文件且自动清理临时文件。
	var seenTmp string
	hookErr := os.ErrPermission
	if err := WriteFileAtomicWithHook(target, []byte("updated\n"), 0o700, 0o600, func(tmpPath string) error {
		seenTmp = tmpPath
		if tmpPath == target {
			t.Fatal("beforeRename hook must run on temp path before rename")
		}
		return hookErr
	}); !errors.Is(err, hookErr) {
		t.Fatalf("expected hook error %v, got %v", hookErr, err)
	}
	if _, statErr := os.Stat(seenTmp); !os.IsNotExist(statErr) {
		t.Fatalf("expected temp file %q cleaned up on hook error, stat err=%v", seenTmp, statErr)
	}
	if afterFail, err := os.ReadFile(target); err != nil || string(afterFail) != "hello\n" {
		t.Fatalf("original file must remain untouched on hook error: (%q, %v)", string(afterFail), err)
	}

	hookRan := false
	if err := WriteFileAtomicWithHook(target, []byte("updated\n"), 0o700, 0o600, func(tmpPath string) error {
		hookRan = true
		if _, err := os.Stat(tmpPath); err != nil {
			return err
		}
		return nil
	}); err != nil || !hookRan {
		t.Fatalf("WriteFileAtomicWithHook success path failed: err=%v hookRan=%v", err, hookRan)
	}
	if afterOK, err := os.ReadFile(target); err != nil || string(afterOK) != "updated\n" {
		t.Fatalf("ReadFile after hook = (%q, %v)", string(afterOK), err)
	}

	bomPayload := append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"bom":true}`)...)
	if got := string(StripUTF8BOM(bomPayload)); got != `{"bom":true}` {
		t.Fatalf("StripUTF8BOM = %q, want %q", got, `{"bom":true}`)
	}
	if got := string(StripUTF8BOM([]byte(`{"plain":true}`))); got != `{"plain":true}` {
		t.Fatalf("StripUTF8BOM(plain) = %q", got)
	}
}

func TestResolveCacheDirPrecedence(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)

	defDir, err := ResolveCacheDir("demoapp", "", "DEMO_CACHE_DIR", func(string) string { return "" })
	if err != nil {
		t.Fatalf("ResolveCacheDir default failed: %v", err)
	}
	wantDef := filepath.Join(tmpHome, ".cache", "demoapp")
	if runtime.GOOS == "windows" {
		wantDef = filepath.Join(tmpHome, "AppData", "Local", "demoapp", "cache")
	}
	if defDir != wantDef {
		t.Fatalf("default cache dir = %q, want %q", defDir, wantDef)
	}

	xdgDir := filepath.Join(tmpHome, "xdg-cache")
	gotXDG, err := ResolveCacheDir("demoapp", "", "DEMO_CACHE_DIR", func(k string) string {
		if k == "XDG_CACHE_HOME" {
			return xdgDir
		}
		return ""
	})
	if err != nil || gotXDG != filepath.Join(xdgDir, "demoapp") {
		t.Fatalf("XDG cache dir = (%q, %v)", gotXDG, err)
	}

	gotEnv, err := ResolveCacheDir("demoapp", "", "DEMO_CACHE_DIR", func(k string) string {
		switch k {
		case "DEMO_CACHE_DIR":
			return "~/env-cache"
		case "XDG_CACHE_HOME":
			return xdgDir
		default:
			return ""
		}
	})
	if err != nil || gotEnv != filepath.Join(tmpHome, "env-cache") {
		t.Fatalf("env cache dir = (%q, %v)", gotEnv, err)
	}

	gotExplicit, err := ResolveCacheDir("demoapp", "~/explicit-cache", "DEMO_CACHE_DIR", func(string) string {
		return "~/ignored-cache"
	})
	if err != nil || gotExplicit != filepath.Join(tmpHome, "explicit-cache") {
		t.Fatalf("explicit cache dir = (%q, %v)", gotExplicit, err)
	}
}

func TestResolveCacheDirPlatformDefaults(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)

	localAppData := filepath.Join(tmpHome, "LocalAppData")
	xdgDir := filepath.Join(tmpHome, "xdg-cache")

	// macOS / Linux 始终使用 ~/.cache/<app>，不受 LOCALAPPDATA 干扰。
	for _, goos := range []string{"darwin", "linux"} {
		got, err := resolveCacheDirForOS(goos, "demoapp", "", "DEMO_CACHE_DIR", func(k string) string {
			if k == "LOCALAPPDATA" {
				return localAppData
			}
			return ""
		})
		want := filepath.Join(tmpHome, ".cache", "demoapp")
		if err != nil || got != want {
			t.Fatalf("resolveCacheDirForOS(%s) = (%q, %v), want %q", goos, got, err, want)
		}
	}

	// Windows 默认优先使用 %LOCALAPPDATA%\<app>\cache（兼容 LOCALAPPDATA 与 LocalAppData 大小写）。
	for _, envKey := range []string{"LOCALAPPDATA", "LocalAppData"} {
		got, err := resolveCacheDirForOS("windows", "demoapp", "", "DEMO_CACHE_DIR", func(k string) string {
			if k == envKey {
				return localAppData
			}
			return ""
		})
		want := filepath.Join(localAppData, "demoapp", "cache")
		if err != nil || got != want {
			t.Fatalf("resolveCacheDirForOS(windows, %s) = (%q, %v), want %q", envKey, got, err, want)
		}
	}

	// Windows 下 LOCALAPPDATA 未设置时回退到 %USERPROFILE%\AppData\Local\<app>\cache。
	gotFallback, err := resolveCacheDirForOS("windows", "demoapp", "", "DEMO_CACHE_DIR", func(string) string { return "" })
	wantFallback := filepath.Join(tmpHome, "AppData", "Local", "demoapp", "cache")
	if err != nil || gotFallback != wantFallback {
		t.Fatalf("resolveCacheDirForOS(windows fallback) = (%q, %v), want %q", gotFallback, err, wantFallback)
	}

	// Windows 下显式设置 XDG_CACHE_HOME / 应用环境变量时优先级高于 LOCALAPPDATA。
	gotWinXDG, err := resolveCacheDirForOS("windows", "demoapp", "", "DEMO_CACHE_DIR", func(k string) string {
		switch k {
		case "XDG_CACHE_HOME":
			return xdgDir
		case "LOCALAPPDATA":
			return localAppData
		default:
			return ""
		}
	})
	if err != nil || gotWinXDG != filepath.Join(xdgDir, "demoapp") {
		t.Fatalf("resolveCacheDirForOS(windows XDG) = (%q, %v)", gotWinXDG, err)
	}

	gotWinEnv, err := resolveCacheDirForOS("windows", "demoapp", "", "DEMO_CACHE_DIR", func(k string) string {
		switch k {
		case "DEMO_CACHE_DIR":
			return "~/win-env-cache"
		case "XDG_CACHE_HOME":
			return xdgDir
		case "LOCALAPPDATA":
			return localAppData
		default:
			return ""
		}
	})
	if err != nil || gotWinEnv != filepath.Join(tmpHome, "win-env-cache") {
		t.Fatalf("resolveCacheDirForOS(windows env) = (%q, %v)", gotWinEnv, err)
	}
}
