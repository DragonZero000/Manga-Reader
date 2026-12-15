//go:build !windows

package storage

import (
	"errors"
	"syscall"
)

// isNoSpace — на диске не хватает места.
func isNoSpace(err error) bool { return errors.Is(err, syscall.ENOSPC) }
