//go:build windows

package storage

import (
	"os"

	"golang.org/x/sys/windows"
)

func lockFile(path string) (func(), error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, mapWindowsPathError("open", path, err)
	}
	handle, err := windows.CreateFile(
		name,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_ALWAYS,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return nil, mapWindowsPathError("open", path, err)
	}
	if ft, ftErr := windows.GetFileType(handle); ftErr != nil || ft != windows.FILE_TYPE_DISK {
		_ = windows.CloseHandle(handle)
		if ftErr != nil {
			return nil, mapWindowsPathError("lock", path, ftErr)
		}
		return nil, &os.PathError{Op: "lock", Path: path, Err: os.ErrInvalid}
	}
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(handle, &info); err == nil &&
		info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		err = os.ErrInvalid
	}
	var offset windows.Overlapped
	if err == nil {
		err = windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &offset)
	}
	if err != nil {
		_ = windows.CloseHandle(handle)
		return nil, mapWindowsPathError("lock", path, err)
	}
	return func() {
		_ = windows.UnlockFileEx(handle, 0, 1, 0, &offset)
		_ = windows.CloseHandle(handle)
	}, nil
}
