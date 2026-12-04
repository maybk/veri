package storage

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// CacheDirTagFileName 是 Bryan Ford v0.6 缓存目录备份排除标准标记文件名。
	CacheDirTagFileName = "CACHEDIR.TAG"

	cacheDirTagSignature = "Signature: 8a477f597d28d172789f06886806bc55"
	maxCacheDirTagBytes  = 4096
	cacheDirTagContent   = cacheDirTagSignature + "\n" +
		"# This file is a cache directory tag.\n" +
		"# For information about cache directory tags, see:\n" +
		"#\thttps://bford.info/cachedir/\n"
)

// EnsurePrivateDir 按需创建目标常规目录并幂等施加仅当前用户可访问的私有权限（Unix 0700 / Windows Protected DACL）
// 与 Windows 免索引属性；若目标已存在且为符号链接、重解析点或非目录则立即返回错误。
func EnsurePrivateDir(dir string) error {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return &os.PathError{Op: "mkdir", Path: dir, Err: os.ErrInvalid}
	}
	clean := filepath.Clean(trimmed)
	linfo, err := os.Lstat(clean)
	switch {
	case err == nil:
		if linfo.Mode()&os.ModeSymlink != 0 || !linfo.IsDir() {
			return &os.PathError{Op: "mkdir", Path: clean, Err: os.ErrInvalid}
		}
	case errors.Is(err, fs.ErrNotExist):
		if mkErr := os.MkdirAll(clean, 0o700); mkErr != nil {
			return mkErr
		}
	default:
		return err
	}
	if err := RestrictPrivateDir(clean); err != nil {
		return err
	}
	return MarkDataDirNoIndex(clean)
}

// EnsureCacheDir 按需创建并加固私有缓存根目录，同时幂等写入标准 43 字节签名 CACHEDIR.TAG；
// 若缓存目录或 CACHEDIR.TAG 为符号链接、重解析点或非常规文件则严格拒绝并返回错误。
func EnsureCacheDir(dir string) error {
	if err := EnsurePrivateDir(dir); err != nil {
		return err
	}
	tagPath := filepath.Join(filepath.Clean(strings.TrimSpace(dir)), CacheDirTagFileName)
	raw, err := ReadRegularFileBounded(tagPath, maxCacheDirTagBytes)
	switch {
	case err == nil && bytes.HasPrefix(raw, []byte(cacheDirTagSignature)):
		return nil
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	default:
		return WritePrivateFile(tagPath, []byte(cacheDirTagContent))
	}
}
