// Package lock is clutch.rex's operation lock: the same kernel lock the Lua
// helpers take, so a helper and they exclude each other.
package lock

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kevinswiber/native.rex/internal/fsops"
)

// ErrBusy means another program holds the lock.
var ErrBusy = errors.New("busy")

// A held() probe holds the lock for an instant, so taking it is tried this
// often, this far apart, before the answer is busy.
const (
	tries = 5
	pause = 10 * time.Millisecond
)

// Lock is a held lock. It lasts until Release or until this process ends.
type Lock struct {
	f *os.File
}

// Release lets the lock go. The file stays.
func (l *Lock) Release() error { return l.f.Close() }

// Acquire takes the lock on path, creating the file if needed, and once it
// holds it replaces the file's content with "ID PID\n". The file itself is
// never removed or replaced.
func Acquire(path, id string) (*Lock, error) {
	if err := fsops.CheckPath(path); err != nil {
		return nil, err
	}
	if id == "" || strings.ContainsAny(id, "\r\n") {
		return nil, errors.New("the ID must be one line and not empty")
	}
	var f *os.File
	for try := 1; ; try++ {
		var err error
		f, err = take(path)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrBusy) || try == tries {
			return nil, err
		}
		time.Sleep(pause)
	}
	line := id + " " + strconv.Itoa(os.Getpid()) + "\n"
	if err := f.Truncate(0); err != nil {
		f.Close()
		return nil, err
	}
	if _, err := f.WriteAt([]byte(line), 0); err != nil {
		f.Close()
		return nil, err
	}
	return &Lock{f: f}, nil
}
