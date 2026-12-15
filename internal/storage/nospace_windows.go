package storage

import (
	"errors"
	"syscall"

	"golang.org/x/sys/windows"
)

// isNoSpace — на диске не хватает места.
func isNoSpace(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) ||
		errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) ||
		errors.Is(err, syscall.ENOSPC)
}
