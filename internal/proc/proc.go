// Package proc answers the protocol's questions about programs and
// processes.
package proc

import (
	"os"
	"strconv"

	"github.com/kevinswiber/native.rex/internal/fsops"
)

// Answers of Alive.
const (
	StateAlive   = "alive"
	StateDead    = "dead"
	StateUnknown = "unknown"
)

// ParsePID reads a process ID the way the protocol sends it: decimal digits
// only, at least 1, and no larger than this system's process IDs go. Zero and
// negative numbers mean process groups to kill(2), so they never get through.
func ParsePID(s string) (int, bool) {
	if s == "" || len(s) > 10 {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n < 1 || n > maxPID {
		return 0, false
	}
	return int(n), true
}

// Parent is proc.parent.
func Parent() int { return os.Getppid() }

// Which is proc.which: the first path that is a file this user can run.
func Which(paths []string) string {
	for _, p := range paths {
		// A name Windows would change on the way (a trailing dot or space)
		// counts as one that can't run: it names some other file.
		if fsops.CheckPath(p) == nil && runnable(p) {
			return p
		}
	}
	return ""
}
