//go:build windows

package processor

import (
	"errors"
	"os"
	"syscall"
	"time"
)

const (
	errSharingViolation syscall.Errno = 32
	errLockViolation    syscall.Errno = 33
)

// isTransientRenameError reports whether err is a transient Windows filesystem
// contention error raised when concurrent renames target the same destination.
func isTransientRenameError(err error) bool {
	return errors.Is(err, syscall.ERROR_ACCESS_DENIED) ||
		errors.Is(err, errSharingViolation) ||
		errors.Is(err, errLockViolation)
}

func renameFile(src, dst string) error {
	return renameWithRetry(src, dst, os.Rename, isTransientRenameError, time.Sleep)
}
