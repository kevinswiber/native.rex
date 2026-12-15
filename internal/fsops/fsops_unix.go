//go:build unix

package fsops

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func checkEncoding(string) error { return nil }

// trimSeparators drops trailing slashes, which would make the system follow
// a link at the end of the path ("link/" names what the link points to).
func trimSeparators(p string) string {
	t := strings.TrimRight(p, "/")
	if t == "" {
		return "/"
	}
	return t
}

func checkRemovable(p string) error {
	t := strings.TrimRight(p, "/")
	if t == "" || filepath.Clean(t) == "/" {
		return newError(Invalid, "refusing to remove the root: "+p)
	}
	base := t[strings.LastIndexByte(t, '/')+1:]
	if base == "." || base == ".." {
		return newError(Invalid, "refusing to remove a path that ends in . or ..: "+p)
	}
	return nil
}

func sysCode(err error) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return Other
	}
	if errno == unix.EOPNOTSUPP { // the same number as ENOTSUP on Linux
		return Unsupported
	}
	switch errno {
	case unix.ENOENT:
		return NotFound
	case unix.EEXIST:
		return Exists
	case unix.ENOTEMPTY:
		return NotEmpty
	case unix.EACCES, unix.EPERM, unix.EROFS:
		return Permission
	case unix.ENOTDIR:
		return NotDir
	case unix.EISDIR:
		return IsDir
	case unix.ENOSYS, unix.ENOTSUP:
		return Unsupported
	case unix.EINVAL, unix.ENAMETOOLONG:
		return Invalid
	}
	return Other
}

func typeOf(m fs.FileMode) string {
	switch m.Type() {
	case 0:
		return TypeFile
	case fs.ModeDir:
		return TypeDir
	case fs.ModeSymlink:
		return TypeLink
	}
	return TypeOth
}

func statPath(p string, follow bool) (Stat, error) {
	var fi fs.FileInfo
	var err error
	if follow {
		fi, err = os.Stat(p)
	} else {
		fi, err = os.Lstat(p)
	}
	if err != nil {
		return Stat{}, err
	}
	return Stat{Type: typeOf(fi.Mode()), Size: fi.Size(), MTime: fi.ModTime().Unix()}, nil
}

func list(dir string, follow bool) ([]Entry, error) {
	// O_DIRECTORY: anything else is not_dir at once (a FIFO would otherwise
	// block the open until a writer came).
	flags := unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC
	if !follow {
		flags |= unix.O_NOFOLLOW
	}
	fd, err := unix.Open(dir, flags, 0)
	if err != nil {
		// With O_NOFOLLOW a link says ELOOP, or on some systems ENOTDIR or
		// EMLINK: whichever, it isn't a directory to list.
		if !follow && (errors.Is(err, unix.ELOOP) || errors.Is(err, unix.EMLINK)) {
			err = unix.ENOTDIR
		}
		return nil, &os.PathError{Op: "open", Path: dir, Err: err}
	}
	f := os.NewFile(uintptr(fd), dir)
	defer f.Close()
	ents, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	fd = int(f.Fd())
	out := make([]Entry, 0, len(ents))
	for _, e := range ents {
		ent := Entry{Name: e.Name(), Type: typeOf(e.Type())}
		if ent.Type == TypeLink {
			ent.Target = linkTarget(fd, ent.Name)
		}
		out = append(out, ent)
	}
	return out, nil
}

// linkTarget says what the link name in dirfd leads to. "missing" only when
// the system says nothing is there.
func linkTarget(dirfd int, name string) string {
	var st unix.Stat_t
	err := unix.Fstatat(dirfd, name, &st, 0)
	switch {
	case err == nil:
		return modeType(uint32(st.Mode))
	case errors.Is(err, unix.ENOENT), errors.Is(err, unix.ENOTDIR):
		return "missing"
	}
	return "unknown"
}

func modeType(mode uint32) string {
	switch mode & unix.S_IFMT {
	case unix.S_IFREG:
		return TypeFile
	case unix.S_IFDIR:
		return TypeDir
	case unix.S_IFLNK:
		return TypeLink
	}
	return TypeOth
}

func rmdir(p string) error {
	// rmdir(2) never removes a file or a link (ENOTDIR), and with the trailing
	// slashes gone it never looks through a link either.
	err := unix.Rmdir(p)
	if errors.Is(err, unix.EEXIST) {
		// POSIX lets rmdir say EEXIST for a directory that isn't empty.
		err = unix.ENOTEMPTY
	}
	if err != nil {
		return &os.PathError{Op: "rmdir", Path: p, Err: err}
	}
	return nil
}

// removeAll removes p without ever going through a link: every step below p
// works on a directory descriptor opened with O_NOFOLLOW, so a link swapped in
// at any point is removed as a link, and what it points to is never touched.
func removeAll(p string) error {
	dir, base := filepath.Split(p)
	if dir == "" {
		dir = "."
	}
	pfd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) {
			// No parent directory, so nothing at p.
			return nil
		}
		return &os.PathError{Op: "open", Path: dir, Err: err}
	}
	defer unix.Close(pfd)
	return removeAt(pfd, base, p)
}

// retries is how often removeAt starts over on one name when something else
// changes it in between two steps. More than that is an error, not a loop.
const retries = 3

func removeAt(dirfd int, name, display string) error {
	for try := 0; ; try++ {
		again := try < retries
		var st unix.Stat_t
		err := unix.Fstatat(dirfd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		if err != nil {
			return &os.PathError{Op: "lstat", Path: display, Err: err}
		}
		if st.Mode&unix.S_IFMT != unix.S_IFDIR {
			err = unix.Unlinkat(dirfd, name, 0)
			if err == nil || errors.Is(err, unix.ENOENT) {
				return nil
			}
			// A directory was put there after the look (Linux says EISDIR,
			// macOS EPERM).
			if again && (errors.Is(err, unix.EISDIR) || errors.Is(err, unix.EPERM)) {
				continue
			}
			return &os.PathError{Op: "unlink", Path: display, Err: err}
		}
		fd, err := unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		if again && (errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR)) {
			// A link or a file was put there after the look.
			continue
		}
		if errors.Is(err, unix.EACCES) {
			// rm -rf removes an empty directory it can't read.
			if unix.Unlinkat(dirfd, name, unix.AT_REMOVEDIR) == nil {
				return nil
			}
		}
		if err != nil {
			return &os.PathError{Op: "open", Path: display, Err: err}
		}
		// A directory whose contents couldn't all go stays, and so does every
		// directory above it.
		if err := removeContents(os.NewFile(uintptr(fd), display), display); err != nil {
			return err
		}
		err = unix.Unlinkat(dirfd, name, unix.AT_REMOVEDIR)
		if err == nil || errors.Is(err, unix.ENOENT) {
			return nil
		}
		// Something was put inside, or the directory was swapped for a link,
		// after it was emptied: look again.
		if again && (errors.Is(err, unix.ENOTEMPTY) || errors.Is(err, unix.EEXIST) || errors.Is(err, unix.ENOTDIR)) {
			continue
		}
		if errors.Is(err, unix.EEXIST) {
			err = unix.ENOTEMPTY
		}
		return &os.PathError{Op: "rmdir", Path: display, Err: err}
	}
}

// removeContents removes everything it can in the directory d, like rm -rf:
// an entry that can't be removed doesn't stop its siblings. It answers with
// the first error, and closes d.
func removeContents(d *os.File, display string) error {
	defer d.Close()
	names, err := d.Readdirnames(-1)
	if err != nil {
		return &os.PathError{Op: "readdir", Path: display, Err: unwrapPath(err)}
	}
	fd := int(d.Fd())
	var first error
	for _, name := range names {
		if err := removeAt(fd, name, display+"/"+name); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func unwrapPath(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
