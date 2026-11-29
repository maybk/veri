//go:build !windows

package update

func isWindowsExecutableInUse(error) bool { return false }
