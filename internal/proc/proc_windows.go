package proc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

const maxPID = 1<<32 - 2

// Alive is proc.alive. ERROR_INVALID_PARAMETER is how OpenProcess says no
// such process; access denied means it exists. A handle can stay open on a
// process that has exited, so an opened process is alive only while waiting
// on it times out (an exit status of STILL_ACTIVE proves nothing).
func Alive(pid int) string {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		switch {
		case errors.Is(err, windows.ERROR_INVALID_PARAMETER):
			return StateDead
		case errors.Is(err, windows.ERROR_ACCESS_DENIED):
			return StateAlive
		}
		return StateUnknown
	}
	defer windows.CloseHandle(h)
	ev, err := windows.WaitForSingleObject(h, 0)
	switch {
	case err != nil:
		return StateUnknown
	case ev == windows.WAIT_OBJECT_0:
		return StateDead
	case ev == uint32(windows.WAIT_TIMEOUT):
		return StateAlive
	}
	return StateUnknown
}

// runnable: a regular file once links are followed, with an extension
// Windows runs (PATHEXT).
func runnable(p string) bool {
	if strings.IndexByte(p, 0) >= 0 {
		return false
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	ext := strings.ToLower(filepath.Ext(p))
	if ext == "" {
		return false
	}
	exts := os.Getenv("PATHEXT")
	if exts == "" {
		exts = ".com;.exe;.bat;.cmd"
	}
	for _, e := range strings.Split(strings.ToLower(exts), ";") {
		if e == ext {
			return true
		}
	}
	return false
}
