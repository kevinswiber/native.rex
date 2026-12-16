package cli

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

var getConsoleWindow = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow")

func consoleWindow() uintptr {
	h, _, _ := getConsoleWindow.Call()
	return h
}

func processExists(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, _ := windows.WaitForSingleObject(h, 0)
	return ev == uint32(windows.WAIT_TIMEOUT)
}

// Here the whole tree goes: the child of the program the helper started, too.
func TestExecKilledTree(t *testing.T) {
	report := filepath.Join(t.TempDir(), "report")
	cmd := helper("exec", "--", "cmd.exe", "/d", "/c", os.Args[0], "__child")
	cmd.Env = append(cmd.Env, "CLUTCH_NATIVE_TEST_HANG=1", "CLUTCH_NATIVE_TEST_REPORT="+report)
	killAndExpectGone(t, cmd, report)
}
