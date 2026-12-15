package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// A handle still open on a process that has exited keeps its ID from being
// reused, and OpenProcess still opens it: it must count as dead.
func TestAliveExitedWithHandleOpen(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	cmd.Wait()
	if got := Alive(cmd.Process.Pid); got != StateDead {
		t.Fatalf("got %s", got)
	}
}

// "tool.exe." names tool.exe once Windows has dropped the dot: it doesn't
// count as a program that can run.
func TestWhichTrailingDotOrSpace(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool.exe")
	os.WriteFile(exe, []byte("x"), 0o755)
	for _, p := range []string{exe + ".", exe + " ", exe + ". "} {
		if got := Which([]string{p}); got != "" {
			t.Errorf("%q: got %q", p, got)
		}
	}
	if got := Which([]string{exe + ".", exe}); got != exe {
		t.Fatalf("got %q", got)
	}
}
