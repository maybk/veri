//go:build windows

package update

import (
	"errors"
	"os"
	"syscall"
)

func isWindowsExecutableInUse(err error) bool {
	// Win32 共享冲突或锁冲突也可能表示映像仍被占用。
	const (
		errorSharingViolation syscall.Errno = 32
		errorLockViolation    syscall.Errno = 33
	)
	return errors.Is(err, os.ErrPermission) || errors.Is(err, errorSharingViolation) || errors.Is(err, errorLockViolation)
}
