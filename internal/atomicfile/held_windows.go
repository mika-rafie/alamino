package atomicfile

import (
	"errors"
	"io/fs"
	"syscall"
)

// errorSharingViolation is ERROR_SHARING_VIOLATION, which the syscall
// package does not name.
const errorSharingViolation = syscall.Errno(32)

// held says a file could not be moved or removed because another handle
// holds it open: Windows answers access denied for a file replaced while
// open, and a sharing violation for a file moved or removed while open.
func held(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, errorSharingViolation)
}
