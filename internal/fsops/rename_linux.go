package fsops

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// renameNoReplace is renameat2(RENAME_NOREPLACE): the kernel refuses a
// destination that is taken, by anything, in the same step as the move.
func renameNoReplace(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	if err == nil {
		return nil
	}
	// Old kernels don't have renameat2 (ENOSYS), and some filesystems don't
	// take the flag (EINVAL). Nothing was moved.
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.EOPNOTSUPP) {
		return &Error{Code: Unsupported, Msg: (&os.LinkError{Op: "renameat2", Old: from, New: to, Err: err}).Error()}
	}
	return &os.LinkError{Op: "renameat2", Old: from, New: to, Err: err}
}
