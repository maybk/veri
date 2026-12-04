package storage

import (
	"os"
	"path/filepath"
	"strings"
)

// LockFile 持有与目标相邻的跨进程写锁，覆盖整个读改写事务。
// 调用方必须释放锁。锁文件保留原位，保证所有进程使用同一个文件身份。
func LockFile(target string) (unlock func(), err error) {
	if strings.TrimSpace(target) == "" {
		return nil, os.ErrInvalid
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return lockFile(filepath.Join(dir, "."+filepath.Base(target)+".lock"))
}
