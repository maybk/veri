//go:build !windows

package storage

import (
	"errors"
	"os"
	"syscall"
)

// RenameWithRetry 在类 Unix 系统上执行 POSIX 原子重命名。
func RenameWithRetry(src, dst string) error {
	return os.Rename(src, dst)
}

// SyncDir 刷新类 Unix 父目录元数据至持久化存储，
// 自动忽略特殊文件系统（tmpfs/FAT/FUSE 等）不支持目录 fsync 时的良性错误。
func SyncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // G304: dir 为本地存储父目录，仅用于同步目录元数据
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil && !isIgnorableDirSyncError(syncErr) {
		return syncErr
	}
	return closeErr
}

// MarkDataDirNoIndex 在类 Unix 平台上仅校验目标为常规非符号链接目录后返回 nil：
// 现代 macOS 上 .metadata_never_index 仅对卷根目录生效且对普通子目录无效，
// Linux 上桌面索引器对隐藏点目录通常默认跳过，因此不在类 Unix 目录中写入无实质作用的隐藏标记文件。
func MarkDataDirNoIndex(dir string) error {
	linfo, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if linfo.Mode()&os.ModeSymlink != 0 || !linfo.IsDir() {
		return &os.PathError{Op: "open", Path: dir, Err: os.ErrInvalid}
	}
	return nil
}

func isIgnorableDirSyncError(err error) bool {
	return errors.Is(err, syscall.EINVAL) ||
		errors.Is(err, syscall.EBADF) ||
		errors.Is(err, syscall.EROFS) ||
		errors.Is(err, syscall.ENOTSUP) ||
		errors.Is(err, syscall.EOPNOTSUPP)
}
