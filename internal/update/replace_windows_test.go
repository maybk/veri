//go:build windows

package update

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

const runningExecutableMarker = "veri-update-test-child"

func TestReplaceRunningWindowsExecutable(t *testing.T) {
	if slices.Contains(os.Args, runningExecutableMarker) {
		fmt.Println(runningExecutableMarker)
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "veri.exe")
	staged := filepath.Join(dir, "staged.exe")
	if err := os.WriteFile(target, current, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("replacement"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	//nolint:gosec // G204: 仅运行本测试二进制在临时目录中的副本。
	child := exec.CommandContext(ctx, target, "-test.run=^TestReplaceRunningWindowsExecutable$", "--", runningExecutableMarker)
	in, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		_ = child.Wait()
	})
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || line != runningExecutableMarker+"\n" {
		t.Fatalf("test process did not start: %q %v", line, err)
	}
	if err := ReplaceExecutable(target, staged, "windows"); err != nil {
		t.Fatalf("ReplaceExecutable failed: %v (cause: %v)", err, errors.Unwrap(err))
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "replacement" {
		t.Fatalf("updated executable is not at the original path: %v", err)
	}
}

func TestIsWindowsExecutableInUse(t *testing.T) {
	t.Parallel()

	for _, err := range []error{
		os.ErrPermission,
		syscall.Errno(5),
		syscall.Errno(32),
		syscall.Errno(33),
		syscall.Errno(1224),
		&os.LinkError{Op: "rename", Old: "veri.exe", New: "veri.exe.old", Err: syscall.Errno(32)},
		&os.LinkError{Op: "rename", Old: "tmp", New: "veri.exe", Err: syscall.Errno(5)},
		&os.PathError{Op: "remove", Path: "veri.exe.old", Err: syscall.Errno(32)},
	} {
		if !isWindowsExecutableInUse(err) {
			t.Errorf("expected isWindowsExecutableInUse(%v) to be true", err)
		}
	}
	for _, err := range []error{
		os.ErrNotExist,
		&os.LinkError{Op: "rename", Old: "missing", New: "veri.exe", Err: os.ErrNotExist},
	} {
		if isWindowsExecutableInUse(err) {
			t.Errorf("expected isWindowsExecutableInUse(%v) to be false", err)
		}
	}
}
