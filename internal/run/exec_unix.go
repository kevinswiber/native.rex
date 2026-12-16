//go:build unix

package run

import (
	"os"
	"os/exec"
	"syscall"
)

// passThrough becomes the program: there is no console to hide, and nothing
// is left in between. It only returns when that failed.
func passThrough(argv []string) (int, error) {
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return 0, err
	}
	return 0, &os.PathError{Op: "exec", Path: path, Err: syscall.Exec(path, argv, os.Environ())}
}
