//go:build !darwin && !linux && !windows

package storage

import "errors"

func lockFile(string) (func(), error) {
	return nil, errors.ErrUnsupported
}
