package fsops

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// renameNoReplace is renamex_np(RENAME_EXCL): the kernel refuses a
// destination that is taken, by anything, in the same step as the move.
func renameNoReplace(from, to string) error {
	err := unix.RenamexNp(from, to, unix.RENAME_EXCL)
	if err == nil {
		return nil
	}
	// A filesystem that can't do it says ENOTSUP. Nothing was moved.
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) {
		return &Error{Code: Unsupported, Msg: (&os.LinkError{Op: "renamex_np", Old: from, New: to, Err: err}).Error()}
	}
	return &os.LinkError{Op: "renamex_np", Old: from, New: to, Err: err}
}
