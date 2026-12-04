package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"veri/clikit/storage"
	"veri/internal/core"
)

const wantCacheDirTagSignature = "Signature: 8a477f597d28d172789f06886806bc55"

func TestDiskCacheTagPermissionsRuntimeSelfHealAndClear(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "cache")
	dc := newDiskCache(cacheDir, 8<<20, nil)

	key := strings.Repeat("a", 64)
	env := &core.Envelope{
		Schema: "veri/v1",
		OK:     true,
		Kind:   "fetch",
		Page:   &core.Page{URL: "https://example.com/doc", Content: "# Hello"},
	}

	// 1. 首次写盘自动创建受管私有缓存根、v1 子目录与标准 43 字节签名 CACHEDIR.TAG。
	dc.Set(diskCacheKindFetch, key, env, 15*time.Minute)
	tagPath := filepath.Join(cacheDir, storage.CacheDirTagFileName)
	rawTag, err := storage.ReadRegularFileBounded(tagPath, 4096)
	if err != nil || !bytes.HasPrefix(rawTag, []byte(wantCacheDirTagSignature)) {
		t.Fatalf("expected valid CACHEDIR.TAG after Set, got (%q, %v)", string(rawTag), err)
	}
	if storage.HasBroadDirPermissions(cacheDir) || storage.HasBroadDirPermissions(filepath.Join(cacheDir, diskCacheSubdir)) {
		t.Fatal("expected cache root and v1 directory not to have broad permissions")
	}

	// 2. 模拟长驻 MCP 运行期间整个缓存目录被外部删除：下次 Set 必须自愈重建 CACHEDIR.TAG 与 v1 私有权限。
	if err := os.RemoveAll(cacheDir); err != nil {
		t.Fatalf("RemoveAll cacheDir: %v", err)
	}
	key2 := strings.Repeat("b", 64)
	dc.Set(diskCacheKindFetch, key2, env, 15*time.Minute)
	if got, ok := dc.Get(diskCacheKindFetch, key2); !ok || got == nil || got.Page == nil || got.Page.Content != "# Hello" {
		t.Fatalf("expected cache entry readable after runtime directory recreation: got=%+v ok=%v", got, ok)
	}
	if rawTag2, err := storage.ReadRegularFileBounded(tagPath, 4096); err != nil || !bytes.HasPrefix(rawTag2, []byte(wantCacheDirTagSignature)) {
		t.Fatalf("expected CACHEDIR.TAG recreated after runtime deletion, got (%q, %v)", string(rawTag2), err)
	}
	if storage.HasBroadDirPermissions(cacheDir) || storage.HasBroadDirPermissions(filepath.Join(cacheDir, diskCacheSubdir)) {
		t.Fatal("expected recreated cache directories to stay private")
	}

	// 3. ClearDiskCache 仅清空 v1 缓存条目，完整保留缓存根目录的 CACHEDIR.TAG。
	clearRes, err := ClearDiskCache(cacheDir)
	if err != nil || clearRes.RemovedEntries != 1 {
		t.Fatalf("ClearDiskCache = (%+v, %v), want RemovedEntries=1", clearRes, err)
	}
	if rawAfterClear, err := storage.ReadRegularFileBounded(tagPath, 4096); err != nil || !bytes.HasPrefix(rawAfterClear, []byte(wantCacheDirTagSignature)) {
		t.Fatalf("ClearDiskCache must preserve CACHEDIR.TAG, got (%q, %v)", string(rawAfterClear), err)
	}
	if stats := statDiskCache(cacheDir, time.Now()); stats.Entries != 0 {
		t.Fatalf("expected 0 cache entries after ClearDiskCache, got %+v", stats)
	}
}

func TestDiskCacheRejectsSymlinkDirsAndTags(t *testing.T) {
	base := t.TempDir()
	extDir := filepath.Join(base, "external")
	if err := os.Mkdir(extDir, 0o700); err != nil {
		t.Fatal(err)
	}
	seedName := diskCacheKindFetch + "-" + strings.Repeat("c", 64) + ".json.gz"
	seedExternal := filepath.Join(extDir, seedName)
	if err := os.WriteFile(seedExternal, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. 缓存根目录为符号链接：Set 中止写盘，ClearDiskCache 拒绝跟随，外部文件毫发无伤。
	symRoot := filepath.Join(base, "sym-cache-root")
	if err := os.Symlink(extDir, symRoot); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation unavailable on Windows: %v", err)
		}
		t.Fatalf("Symlink root: %v", err)
	}
	dcRoot := newDiskCache(symRoot, 8<<20, nil)
	env := &core.Envelope{Schema: "veri/v1", OK: true, Kind: "fetch", Page: &core.Page{URL: "https://example.com"}}
	dcRoot.Set(diskCacheKindFetch, strings.Repeat("d", 64), env, 15*time.Minute)
	if _, err := os.Lstat(filepath.Join(extDir, storage.CacheDirTagFileName)); !os.IsNotExist(err) {
		t.Fatalf("Set must not write CACHEDIR.TAG into symlink root target, stat err=%v", err)
	}
	if _, err := ClearDiskCache(symRoot); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("ClearDiskCache(symlink root) err = %v, want os.ErrInvalid", err)
	}

	// 2. v1 子目录为符号链接：Set 中止写盘，ClearDiskCache 报错且不删除外部同名文件，statDiskCache 返回空。
	realRoot := filepath.Join(base, "real-cache-root")
	if err := storage.EnsureCacheDir(realRoot); err != nil {
		t.Fatal(err)
	}
	symV1 := filepath.Join(realRoot, diskCacheSubdir)
	if err := os.Symlink(extDir, symV1); err != nil {
		t.Fatalf("Symlink v1: %v", err)
	}
	dcV1 := newDiskCache(realRoot, 8<<20, nil)
	dcV1.Set(diskCacheKindFetch, strings.Repeat("e", 64), env, 15*time.Minute)
	if _, err := os.Lstat(filepath.Join(extDir, diskCacheKindFetch+"-"+strings.Repeat("e", 64)+".json.gz")); !os.IsNotExist(err) {
		t.Fatalf("Set must not write cache file through symlink v1, stat err=%v", err)
	}
	// GetWithMaxAge 遇到符号链接 v1 必须直接未命中，绝不跟随读取或误删外部目录同名损坏文件。
	if got, ok := dcV1.Get(diskCacheKindFetch, strings.Repeat("c", 64)); ok || got != nil {
		t.Fatalf("Get through symlink v1 must miss, got=(%+v, %v)", got, ok)
	}
	if _, err := ClearDiskCache(realRoot); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("ClearDiskCache(symlink v1) err = %v, want os.ErrInvalid", err)
	}
	if got, err := os.ReadFile(seedExternal); err != nil || string(got) != "precious" {
		t.Fatalf("Get/ClearDiskCache must not delete file through symlink v1: (%q, %v)", string(got), err)
	}
	if stats := statDiskCache(realRoot, time.Now()); stats.Entries != 0 {
		t.Fatalf("statDiskCache(symlink v1) expected 0 entries, got %+v", stats)
	}
}
