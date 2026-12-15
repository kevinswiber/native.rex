package run

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// noConsole starts the program without a console window. The helper itself
// is built as a GUI program, so it has none either.
func noConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}

func exitStatus(ps *os.ProcessState) int {
	if ps == nil {
		return 1
	}
	return ps.ExitCode()
}
