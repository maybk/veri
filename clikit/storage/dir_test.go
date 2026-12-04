package storage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestEnsurePrivateDir(t *testing.T) {
	base := t.TempDir()

	if err := EnsurePrivateDir(""); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("EnsurePrivateDir(\"\") err = %v, want os.ErrInvalid", err)
	}

	target := filepath.Join(base, "managed")
	if err := EnsurePrivateDir(target); err != nil {
		t.Fatalf("EnsurePrivateDir(new): %v", err)
	}
	if HasBroadDirPermissions(target) {
		t.Fatal("expected EnsurePrivateDir output not to report broad directory permissions")
	}

	// 普通文件与符号链接目录均必须被拒绝。
	plainFile := filepath.Join(base, "plain.txt")
	if err := os.WriteFile(plainFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivateDir(plainFile); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("EnsurePrivateDir(file) err = %v, want os.ErrInvalid", err)
	}

	extDir := filepath.Join(base, "external")
	if err := os.Mkdir(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(base, "link-dir")
	if err := os.Symlink(extDir, linkDir); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation unavailable on Windows: %v", err)
		}
		t.Fatalf("Symlink dir: %v", err)
	}
	if err := EnsurePrivateDir(linkDir); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("EnsurePrivateDir(symlink) err = %v, want os.ErrInvalid", err)
	}
}

func TestEnsureCacheDirAndTag(t *testing.T) {
	base := t.TempDir()
	cacheDir := filepath.Join(base, "cache")

	if err := EnsureCacheDir(cacheDir); err != nil {
		t.Fatalf("EnsureCacheDir: %v", err)
	}
	if HasBroadDirPermissions(cacheDir) {
		t.Fatal("expected EnsureCacheDir directory not to report broad permissions")
	}

	tagPath := filepath.Join(cacheDir, CacheDirTagFileName)
	raw, info1, err := ReadRegularFileBoundedWithInfo(tagPath, 4096)
	if err != nil {
		t.Fatalf("read CACHEDIR.TAG: %v", err)
	}
	if len(cacheDirTagSignature) != 43 || !bytes.HasPrefix(raw, []byte(cacheDirTagSignature)) {
		t.Fatalf("unexpected CACHEDIR.TAG prefix: %q", string(raw))
	}

	// 再次调用必须幂等且不重写文件。
	oldTime := time.Now().Add(-2 * time.Minute).Truncate(time.Second)
	if err := os.Chtimes(tagPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := EnsureCacheDir(cacheDir); err != nil {
		t.Fatalf("second EnsureCacheDir: %v", err)
	}
	_, info2, err := ReadRegularFileBoundedWithInfo(tagPath, 4096)
	if err != nil {
		t.Fatalf("read CACHEDIR.TAG after second call: %v", err)
	}
	if !info2.ModTime().Equal(oldTime) || info1 == nil {
		t.Fatalf("expected idempotent EnsureCacheDir not to rewrite tag: got=%v want=%v", info2.ModTime(), oldTime)
	}

	// 残缺的 CACHEDIR.TAG 应自动修复。
	if err := os.WriteFile(tagPath, []byte("broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureCacheDir(cacheDir); err != nil {
		t.Fatalf("EnsureCacheDir repair: %v", err)
	}
	repaired, err := ReadRegularFileBounded(tagPath, 4096)
	if err != nil || !bytes.HasPrefix(repaired, []byte(cacheDirTagSignature)) {
		t.Fatalf("expected repaired CACHEDIR.TAG, got=(%q, %v)", string(repaired), err)
	}

	// 符号链接 CACHEDIR.TAG 必须严格拒绝且不改写指向目标。
	extFile := filepath.Join(base, "outside-tag")
	if err := os.WriteFile(extFile, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	symCache := filepath.Join(base, "cache-sym-tag")
	if err := os.Mkdir(symCache, 0o700); err != nil {
		t.Fatal(err)
	}
	symTag := filepath.Join(symCache, CacheDirTagFileName)
	if err := os.Symlink(extFile, symTag); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation unavailable on Windows: %v", err)
		}
		t.Fatalf("Symlink tag: %v", err)
	}
	if err := EnsureCacheDir(symCache); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("EnsureCacheDir(symlink tag) err = %v, want os.ErrInvalid", err)
	}
	if got, err := os.ReadFile(extFile); err != nil || string(got) != "untouched" {
		t.Fatalf("EnsureCacheDir mutated symlink tag target: (%q, %v)", string(got), err)
	}
}

func TestWritePrivateFileRejectsSymlinkAndPreservesParentDir(t *testing.T) {
	base := t.TempDir()

	if err := WritePrivateFile("", []byte("x")); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("WritePrivateFile(\"\") err = %v, want os.ErrInvalid", err)
	}

	// 已存在的共享父目录权限不得被文件级写原语隐式改写，同时目标文件自身仍收紧为私有权限。
	sharedDir := filepath.Join(base, "shared")
	if err := os.Mkdir(sharedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(sharedDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	privateFile := filepath.Join(sharedDir, "token.txt")
	if err := WritePrivateFile(privateFile, []byte("secret\n")); err != nil {
		t.Fatalf("WritePrivateFile(shared dir): %v", err)
	}
	if HasBroadPermissions(privateFile) {
		t.Fatal("expected WritePrivateFile output not to report broad permissions")
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(sharedDir); err != nil || info.Mode().Perm() != 0o755 {
			t.Fatalf("expected WritePrivateFile not to alter existing parent dir mode: info=%v err=%v", info, err)
		}
	}

	// 目标为目录或符号链接时，WritePrivateFile 必须严格拒绝。
	if err := WritePrivateFile(sharedDir, []byte("overwrite")); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("WritePrivateFile(dir target) err = %v, want os.ErrInvalid", err)
	}
	extFile := filepath.Join(base, "outside.json")
	if err := os.WriteFile(extFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	fileLink := filepath.Join(sharedDir, "secrets.json")
	if err := os.Symlink(extFile, fileLink); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation unavailable on Windows: %v", err)
		}
		t.Fatalf("Symlink file: %v", err)
	}
	if err := WritePrivateFile(fileLink, []byte("overwrite")); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("WritePrivateFile(symlink target) err = %v, want os.ErrInvalid", err)
	}
	if got, err := os.ReadFile(extFile); err != nil || string(got) != "keep" {
		t.Fatalf("WritePrivateFile mutated symlink target: (%q, %v)", string(got), err)
	}
}

func TestOpenRegularDirNoFollow(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real-dir")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	realFile := filepath.Join(realDir, "config.toml")
	if err := os.WriteFile(realFile, []byte("[ui]\nlang = \"zh\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	d, dInfo, err := OpenRegularDirNoFollow(realDir)
	if err != nil {
		t.Fatalf("OpenRegularDirNoFollow: %v", err)
	}
	entries, rdErr := d.ReadDir(-1)
	_ = d.Close()
	if rdErr != nil || !dInfo.IsDir() || len(entries) != 1 || entries[0].Name() != "config.toml" {
		t.Fatalf("OpenRegularDirNoFollow ReadDir = (%v, %v, %v)", entries, dInfo, rdErr)
	}
	if f, _, err := OpenRegularDirNoFollow(realFile); !errors.Is(err, os.ErrInvalid) {
		if f != nil {
			_ = f.Close()
		}
		t.Fatalf("OpenRegularDirNoFollow(file) err = %v, want os.ErrInvalid", err)
	}

	dirLink := filepath.Join(base, "link-dir")
	if err := os.Symlink(realDir, dirLink); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation unavailable on Windows: %v", err)
		}
		t.Fatalf("Symlink dir: %v", err)
	}
	if f, _, err := OpenRegularDirNoFollow(dirLink); !errors.Is(err, os.ErrInvalid) {
		if f != nil {
			_ = f.Close()
		}
		t.Fatalf("OpenRegularDirNoFollow(symlink dir) err = %v, want os.ErrInvalid", err)
	}
}
