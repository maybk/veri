//go:build !windows

package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestUnixRestrictPrivateFileAndBroadPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secret.key")
	if err := os.WriteFile(path, []byte("synthetic\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if !HasBroadPermissions(path) {
		t.Fatal("expected 0644 file to report broad permissions")
	}
	if err := RestrictPrivateFile(path); err != nil {
		t.Fatalf("RestrictPrivateFile: %v", err)
	}
	if HasBroadPermissions(path) {
		t.Fatal("expected tightened 0600 file not to report broad permissions")
	}

	privatePath := filepath.Join(dir, "private.json")
	if err := WritePrivateFile(privatePath, []byte(`{"ok":true}`+"\n")); err != nil {
		t.Fatalf("WritePrivateFile: %v", err)
	}
	if HasBroadPermissions(privatePath) {
		t.Fatal("expected WritePrivateFile output not to report broad permissions")
	}
	if err := RestrictPrivateFile(dir); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("RestrictPrivateFile(dir) err = %v, want os.ErrInvalid", err)
	}

	// 验证对符号链接拒绝收紧且绝不篡改目标文件权限。
	target := filepath.Join(dir, "outside.txt")
	if err := os.WriteFile(target, []byte("outside\n"), 0o644); err != nil {
		t.Fatalf("WriteFile target: %v", err)
	}
	link := filepath.Join(dir, "link.key")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	if HasBroadPermissions(link) {
		t.Fatal("expected symlink not to report broad permissions")
	}
	if err := RestrictPrivateFile(link); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("RestrictPrivateFile(symlink) err = %v, want os.ErrInvalid", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("Stat target: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("symlink target permission mutated to %04o, want 0644", info.Mode().Perm())
	}
}

func TestUnixRestrictPrivateDirAndSyncHelpers(t *testing.T) {
	parent := t.TempDir()
	dataDir := filepath.Join(parent, "data")
	if err := os.Mkdir(dataDir, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	if err := os.Chmod(dataDir, 0o755); err != nil {
		t.Fatalf("Chmod 0755: %v", err)
	}
	if !HasBroadDirPermissions(dataDir) {
		t.Fatal("expected 0755 dir to report broad permissions")
	}

	if err := RestrictPrivateDir(dataDir); err != nil {
		t.Fatalf("RestrictPrivateDir: %v", err)
	}
	if HasBroadDirPermissions(dataDir) {
		t.Fatal("expected tightened 0700 dir not to report broad permissions")
	}
	info, err := os.Lstat(dataDir)
	if err != nil {
		t.Fatalf("Lstat dataDir: %v", err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("dataDir mode = %04o, want 0700", info.Mode().Perm())
	}
	// 幂等重复调用应直接成功。
	if err := RestrictPrivateDir(dataDir); err != nil {
		t.Fatalf("second RestrictPrivateDir: %v", err)
	}

	// 拒绝普通文件与目录符号链接，且绝不篡改符号链接指向目录的权限。
	filePath := filepath.Join(parent, "regular.txt")
	if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := RestrictPrivateDir(filePath); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("RestrictPrivateDir(file) err = %v, want os.ErrInvalid", err)
	}
	extDir := filepath.Join(parent, "ext")
	if err := os.Mkdir(extDir, 0o755); err != nil {
		t.Fatalf("Mkdir ext: %v", err)
	}
	if err := os.Chmod(extDir, 0o755); err != nil {
		t.Fatalf("Chmod ext 0755: %v", err)
	}
	dirLink := filepath.Join(parent, "dir-link")
	if err := os.Symlink(extDir, dirLink); err != nil {
		t.Fatalf("Symlink dir: %v", err)
	}
	if err := RestrictPrivateDir(dirLink); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("RestrictPrivateDir(symlink) err = %v, want os.ErrInvalid", err)
	}
	if HasBroadDirPermissions(dirLink) {
		t.Fatal("expected symlink dir not to report broad permissions")
	}
	extInfo, err := os.Lstat(extDir)
	if err != nil || extInfo.Mode().Perm() != 0o755 {
		t.Fatalf("symlink target dir permission mutated: info=%v err=%v", extInfo, err)
	}

	// MarkDataDirNoIndex 在类 Unix 仅校验常规目录且不生成多余隐藏标记文件。
	if err := MarkDataDirNoIndex(dataDir); err != nil {
		t.Fatalf("MarkDataDirNoIndex(dataDir): %v", err)
	}
	if entries, err := os.ReadDir(dataDir); err != nil || len(entries) != 0 {
		t.Fatalf("expected no extra hidden marker files on Unix, entries=%v err=%v", entries, err)
	}
	if err := MarkDataDirNoIndex(filePath); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("MarkDataDirNoIndex(file) err = %v, want os.ErrInvalid", err)
	}
	if err := MarkDataDirNoIndex(dirLink); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("MarkDataDirNoIndex(symlink) err = %v, want os.ErrInvalid", err)
	}
	if err := MarkDataDirNoIndex(filepath.Join(parent, "missing-dir")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("MarkDataDirNoIndex(missing) err = %v, want os.ErrNotExist", err)
	}

	if err := SyncDir(dataDir); err != nil {
		t.Fatalf("SyncDir(dataDir): %v", err)
	}
	for _, ignorable := range []error{
		syscall.EINVAL,
		syscall.EBADF,
		syscall.EROFS,
		syscall.ENOTSUP,
		syscall.EOPNOTSUPP,
		fmt.Errorf("wrapped: %w", syscall.EINVAL),
	} {
		if !isIgnorableDirSyncError(ignorable) {
			t.Errorf("expected isIgnorableDirSyncError(%v) = true", ignorable)
		}
	}
	if isIgnorableDirSyncError(syscall.EIO) {
		t.Error("expected EIO not to be ignored by SyncDir")
	}
}
