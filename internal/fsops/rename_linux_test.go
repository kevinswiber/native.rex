package fsops

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// Probe the test filesystem directly so a spurious Unsupported from Rename
// can't silently disable coverage on a kernel that implements the flag.
func hasNoReplace(t *testing.T, dir string) bool {
	t.Helper()
	src := filepath.Join(dir, "probe")
	write(t, filepath.Join(src, "keep"), "")
	err := unix.Renameat2(unix.AT_FDCWD, src, unix.AT_FDCWD, filepath.Join(dir, "probed"), unix.RENAME_NOREPLACE)
	switch err {
	case nil:
		return true
	case unix.ENOSYS, unix.EINVAL, unix.EOPNOTSUPP:
		return false
	default:
		t.Fatalf("probe renameat2: %v", err)
		return false
	}
}
