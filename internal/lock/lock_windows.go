package lock

import (
	"errors"
	"os"

	"github.com/kevinswiber/native.rex/internal/fsops"
	"golang.org/x/sys/windows"
)

// take holds path open for writing, sharing only reads: the lock cmd's
// "9>file" takes in win.lua, so each excludes the other, and others may still
// read who holds it. Opening the file is taking the lock. The handle isn't
// inheritable.
func take(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	// OPEN_REPARSE_POINT: a link is opened as itself and then refused, so
	// nothing is created or held at what it points to.
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ, nil,
		windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return nil, ErrBusy
	}
	if err != nil {
		return nil, openError(path, err)
	}
	if err := checkRegular(h, path); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

func checkRegular(h windows.Handle, path string) error {
	ok, err := fsops.RegularHandle(h, path)
	if err != nil {
		return err
	}
	if !ok {
		return fsops.NotRegular(path)
	}
	return nil
}

// openError: a directory or junction can't be opened for writing, and says
// access denied; name it for what it is.
func openError(path string, err error) error {
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		if st, serr := fsops.StatPath(path, false); serr == nil && st.Type != fsops.TypeFile {
			return fsops.NotRegular(path)
		}
	}
	return &os.PathError{Op: "open", Path: path, Err: err}
}

// Held is lock.held: whether some program has the file open for writing
// without sharing that, which is what holding the lock means. It opens the
// file for writing without creating or changing it, and closes it at once.
func Held(path string) (bool, error) {
	if err := fsops.CheckPath(path); err != nil {
		return false, err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, &os.PathError{Op: "open", Path: path, Err: err}
	}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	switch {
	case err == nil:
		defer windows.CloseHandle(h)
		return false, checkRegular(h, path)
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION):
		return true, nil
	case errors.Is(err, windows.ERROR_FILE_NOT_FOUND), errors.Is(err, windows.ERROR_PATH_NOT_FOUND):
		return false, nil
	}
	return false, openError(path, err)
}
