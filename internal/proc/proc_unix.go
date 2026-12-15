//go:build unix

package proc

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

const maxPID = 1<<31 - 1

// Alive is proc.alive. EPERM means the process exists and belongs to someone
// else; only ESRCH says it is gone.
func Alive(pid int) string {
	err := unix.Kill(pid, 0)
	switch {
	case err == nil, errors.Is(err, unix.EPERM):
		return StateAlive
	case errors.Is(err, unix.ESRCH):
		return StateDead
	}
	return StateUnknown
}

// runnable: a regular file once links are followed, that the effective user
// may execute.
func runnable(p string) bool {
	if strings.IndexByte(p, 0) >= 0 {
		return false
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	return unix.Faccessat(unix.AT_FDCWD, p, unix.X_OK, unix.AT_EACCESS) == nil
}
