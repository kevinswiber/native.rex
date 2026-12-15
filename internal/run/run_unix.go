//go:build unix

package run

import (
	"os"
	"os/exec"
	"syscall"
)

func noConsole(*exec.Cmd) {}

// exitStatus is what a shell reports: the exit code, or 128 plus the signal
// that ended the program.
func exitStatus(ps *os.ProcessState) int {
	if ps == nil {
		return 1
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ps.ExitCode()
}
