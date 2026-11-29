//go:build windows

package update

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
		t.Fatal(err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "replacement" {
		t.Fatalf("updated executable is not at the original path: %v", err)
	}
}
