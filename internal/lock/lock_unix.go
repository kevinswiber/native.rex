//go:build unix

package lock

import (
	"errors"
	"os"

	"github.com/kevinswiber/native.rex/internal/fsops"
	"golang.org/x/sys/unix"
)

// openRegular opens path itself, never through a link, and only when it is
// a regular file. O_NONBLOCK keeps a FIFO from blocking the open.
func openRegular(path string, flags int) (*os.File, error) {
	fd, err := unix.Open(path, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0o666)
	if err != nil {
		// A link (ELOOP, or EMLINK on some systems), a directory (EISDIR),
		// or a FIFO no one reads (ENXIO).
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.EMLINK) || errors.Is(err, unix.EISDIR) || errors.Is(err, unix.ENXIO) {
			return nil, fsops.NotRegular(path)
		}
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return nil, &os.PathError{Op: "fstat", Path: path, Err: err}
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		unix.Close(fd)
		return nil, fsops.NotRegular(path)
	}
	return os.NewFile(uintptr(fd), path), nil
}

// take opens path for writing like perl's ">>" in oplock.lua (created when
// missing, never truncated here) and takes flock(2), exclusive, on the whole
// file: what flock(1), lockf -k and perl's flock take there. The file is
// close-on-exec, so a program started later never inherits the lock.
func take(path string) (*os.File, error) {
	f, err := openRegular(path, unix.O_WRONLY|unix.O_CREAT)
	if err != nil {
		return nil, err
	}
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		switch {
		case err == nil:
			return f, nil
		case errors.Is(err, unix.EINTR):
			continue
		}
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, &os.PathError{Op: "flock", Path: path, Err: err}
	}
}

// Held is lock.held: a shared try that is let go at once, like oplock.lua's
// probe. It creates nothing; no file means no lock.
func Held(path string) (bool, error) {
	if err := fsops.CheckPath(path); err != nil {
		return false, err
	}
	f, err := openRegular(path, unix.O_RDONLY)
	var pe *os.PathError
	if errors.As(err, &pe) && errors.Is(pe.Err, unix.ENOENT) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB)
		switch {
		case err == nil:
			return false, nil
		case errors.Is(err, unix.EWOULDBLOCK):
			return true, nil
		case errors.Is(err, unix.EINTR):
			continue
		}
		return false, &os.PathError{Op: "flock", Path: path, Err: err}
	}
}
