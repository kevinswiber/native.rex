// Package fsops does the file system work of the serve protocol, with the
// guarantees clutch.rex relies on: a move that never replaces, a removal that
// never goes through a link, an exclusive mkdir.
package fsops

import (
	"errors"
	"os"
	"strings"
)

// Error codes of the protocol.
const (
	NotFound    = "not_found"
	Exists      = "exists"
	Permission  = "permission"
	Busy        = "busy"
	NotDir      = "not_dir"
	IsDir       = "is_dir"
	NotEmpty    = "not_empty"
	Unsupported = "unsupported"
	Invalid     = "invalid"
	Other       = "other"
)

// Error is an error that already knows its protocol code.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func newError(code, msg string) error { return &Error{Code: code, Msg: msg} }

// Code is the protocol code for err. It looks at the error's type and system
// error number, never at its text.
func Code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return sysCode(err)
}

// Kinds of entries, as the protocol names them.
const (
	TypeFile = "file"
	TypeDir  = "directory"
	TypeLink = "link"
	TypeOth  = "other"
)

// Stat is what fs.stat answers.
type Stat struct {
	Type  string
	Size  int64
	MTime int64
}

// Entry is one entry of fs.list. Target is set for links only: a type,
// "missing" or "unknown".
type Entry struct {
	Name   string
	Type   string
	Target string
}

// CheckPath refuses what no operation may get (see checkPath). The lock
// operations use it too.
func CheckPath(p string) error { return checkPath(p) }

// checkPath refuses what no operation should get: an empty path, or one with
// a NUL byte, which the system calls would cut short or reject in a way that
// looks like some other error.
func checkPath(p string) error {
	if p == "" {
		return newError(Invalid, "empty path")
	}
	if strings.IndexByte(p, 0) >= 0 {
		return newError(Invalid, "a path can't hold a NUL byte")
	}
	return checkEncoding(p)
}

// StatPath is fs.stat.
func StatPath(p string, follow bool) (Stat, error) {
	if err := checkPath(p); err != nil {
		return Stat{}, err
	}
	return statPath(trimSeparators(p), follow)
}

// List is fs.list. It answers with every entry or with an error, never with
// part of a directory. Without follow, a link at dir itself is not_dir: the
// open decides that, not a look before it.
func List(dir string, follow bool) ([]Entry, error) {
	if err := checkPath(dir); err != nil {
		return nil, err
	}
	if !follow {
		// "link/" would name what the link points to.
		dir = trimSeparators(dir)
	}
	return list(dir, follow)
}

// NotRegular is the error for a lock file that is anything but a regular
// file: a link, a directory, a FIFO.
func NotRegular(p string) error {
	return &Error{Code: Invalid, Msg: p + " is not a regular file"}
}

// Mkdir is fs.mkdir: one directory, created only when nothing has the name.
// The system call decides, so of several callers exactly one succeeds.
func Mkdir(p string) error {
	if err := checkPath(p); err != nil {
		return err
	}
	return os.Mkdir(p, 0o777)
}

// Mkdirs is fs.mkdirs.
func Mkdirs(p string) error {
	if err := checkPath(p); err != nil {
		return err
	}
	err := os.MkdirAll(p, 0o777)
	if err != nil {
		err = afterChange(err)
		// Go reports a file in the way with an error number that Windows
		// also uses for a missing directory, so say what it is.
		if fi, serr := os.Stat(p); serr == nil && !fi.IsDir() {
			return &Error{Code: NotDir, Msg: err.Error()}
		}
	}
	return err
}

// Rmdir is fs.rmdir: an empty directory, never a file or a link.
func Rmdir(p string) error {
	if err := checkPath(p); err != nil {
		return err
	}
	return afterChange(rmdir(trimSeparators(p)))
}

// Remove is fs.remove.
func Remove(p string) error {
	if err := checkPath(p); err != nil {
		return err
	}
	if err := checkRemovable(p); err != nil {
		return err
	}
	return afterChange(removeAll(trimSeparators(p)))
}

// Rename is fs.rename with noreplace, the only mode there is.
func Rename(from, to string) error {
	if err := checkPath(from); err != nil {
		return err
	}
	if err := checkPath(to); err != nil {
		return err
	}
	return renameNoReplace(trimSeparators(from), trimSeparators(to))
}

// Link is fs.link.
func Link(from, to string) error {
	if err := checkPath(from); err != nil {
		return err
	}
	if err := checkPath(to); err != nil {
		return err
	}
	return os.Link(from, to)
}

// afterChange is for operations that may already have changed something when
// they fail (fs.remove after some entries went, fs.mkdirs after some parents
// were made, fs.rmdir after clearing a read-only flag): they never answer
// unsupported, which promises that nothing changed and lets clutch.rex do the
// work again in Lua.
func afterChange(err error) error {
	if err != nil && Code(err) == Unsupported {
		return &Error{Code: Other, Msg: err.Error()}
	}
	return err
}
