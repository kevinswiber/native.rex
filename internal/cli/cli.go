// Package cli is the helper's command line: serve, lock, run, exec and version.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/kevinswiber/native.rex/internal/lock"
	"github.com/kevinswiber/native.rex/internal/run"
	"github.com/kevinswiber/native.rex/internal/serve"
	"github.com/kevinswiber/native.rex/internal/version"
)

// Exit statuses of lock mode, the ones oplock.lua's helpers use.
const (
	lockBusy  = 75
	lockError = 2
)

const usage = `usage:
  clutch-native serve
  clutch-native lock PATH ID
  clutch-native run [--delay-ms N] -- PROGRAM [ARG...]
  clutch-native exec -- PROGRAM [ARG...]
  clutch-native version
`

// Main runs the helper with args (without the program name) and returns its
// exit status.
func Main(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	switch args[0] {
	case "serve":
		if len(args) != 1 {
			break
		}
		return serve.Serve(os.Stdin, os.Stdout, os.Stderr)
	case "lock":
		if len(args) != 3 {
			// Said on standard output too: that is where a caller of lock
			// mode looks for its one line.
			fmt.Println("error usage: clutch-native lock PATH ID")
			return lockError
		}
		return holdLock(args[1], args[2])
	case "run":
		return run.Main(args[1:])
	case "exec":
		return run.Exec(args[1:])
	case "version":
		fmt.Println(version.Version)
		return 0
	}
	fmt.Fprint(os.Stderr, usage)
	return 2
}

// holdLock takes the lock, says so, and holds it until standard input ends,
// which also happens when the program that started it dies.
func holdLock(path, id string) int {
	l, err := lock.Acquire(path, id)
	if errors.Is(err, lock.ErrBusy) {
		fmt.Println("busy")
		return lockBusy
	}
	if err != nil {
		fmt.Println("error " + oneLine(err.Error()))
		return lockError
	}
	fmt.Printf("ok %d\n", os.Getpid())
	// Nothing else is said, and a reader waiting for the end of the output
	// shouldn't have to wait for the lock to go.
	os.Stdout.Close()
	_, _ = io.Copy(io.Discard, os.Stdin)
	_ = l.Release()
	return 0
}

func oneLine(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}
