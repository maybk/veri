//go:build windows

package storage

import (
	"os"

	"golang.org/x/sys/windows"
)

func openRegularNoFollow(path string) (*os.File, os.FileInfo, error) {
	h, err := openRegularHandleNoFollow(path, windows.GENERIC_READ)
	if err != nil {
		return nil, nil, err
	}
	f := os.NewFile(uintptr(h), path)
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, nil, &os.PathError{Op: "open", Path: path, Err: os.ErrInvalid}
	}
	return f, info, nil
}

func openRegularDirNoFollow(path string) (*os.File, os.FileInfo, error) {
	h, err := openRegularDirHandleNoFollow(path, windows.GENERIC_READ)
	if err != nil {
		return nil, nil, err
	}
	f := os.NewFile(uintptr(h), path)
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if !info.IsDir() {
		_ = f.Close()
		return nil, nil, &os.PathError{Op: "open", Path: path, Err: os.ErrInvalid}
	}
	return f, info, nil
}
