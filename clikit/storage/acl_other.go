//go:build !windows

package storage

import "os"

// RestrictPrivateFile 以不跟随符号链接的句柄将类 Unix 常规文件权限收紧至 0600。
func RestrictPrivateFile(path string) error {
	f, _, err := OpenRegularFileNoFollow(path)
	if err != nil {
		return err
	}
	chmodErr := f.Chmod(0o600)
	closeErr := f.Close()
	if chmodErr != nil {
		return chmodErr
	}
	return closeErr
}

// RestrictPrivateDir 以不跟随符号链接的原子句柄方式将类 Unix 常规目录权限幂等收紧至 0700，
// 拒绝普通文件、管道与符号链接，避免篡改符号链接指向的目标目录。
func RestrictPrivateDir(path string) error {
	f, info, err := openRegularDirNoFollow(path)
	if err != nil {
		return err
	}
	var chmodErr error
	if info.Mode().Perm() != 0o700 {
		chmodErr = f.Chmod(0o700)
	}
	closeErr := f.Close()
	if chmodErr != nil {
		return chmodErr
	}
	return closeErr
}

// HasBroadPermissions 检查类 Unix 常规私有文件是否向当前用户以外的主体暴露了读写执行权限（宽于 0600）。
func HasBroadPermissions(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false
	}
	return (info.Mode().Perm() & 0o077) != 0
}

// HasBroadDirPermissions 检查类 Unix 常规私有目录是否向当前用户以外的主体暴露了访问权限（宽于 0700）。
func HasBroadDirPermissions(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return false
	}
	return (info.Mode().Perm() & 0o077) != 0
}
