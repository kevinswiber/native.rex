package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestParsePID(t *testing.T) {
	for _, s := range []string{"", "0", "-1", "+1", " 1", "1 ", "1.0", "0x10", "abc", "99999999999", "4294967296"} {
		if _, ok := ParsePID(s); ok {
			t.Errorf("%q accepted", s)
		}
	}
	for s, want := range map[string]int{"1": 1, "007": 7, "2147483647": 2147483647} {
		if got, ok := ParsePID(s); !ok || got != want {
			t.Errorf("%q: %d %v", s, got, ok)
		}
	}
}

func TestAlive(t *testing.T) {
	if got := Alive(os.Getpid()); got != StateAlive {
		t.Fatalf("self: %s", got)
	}
	// A process of another user, or of the system: still alive.
	other := 1
	if runtime.GOOS == "windows" {
		other = 4 // System
	}
	if got := Alive(other); got != StateAlive {
		t.Fatalf("pid %d: %s", other, got)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	cmd.Wait()
	if got := Alive(pid); got != StateDead {
		t.Fatalf("exited: %s", got)
	}
}

func TestParent(t *testing.T) {
	if Parent() != os.Getppid() || Parent() < 1 {
		t.Fatal(Parent())
	}
}

func TestWhich(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	plain := filepath.Join(dir, "plain")
	if runtime.GOOS == "windows" {
		exe += ".exe"
		plain += ".txt"
	}
	os.WriteFile(exe, []byte("x"), 0o755)
	os.WriteFile(plain, []byte("x"), 0o644)
	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o755)
	if runtime.GOOS == "windows" {
		os.Mkdir(sub+".exe", 0o755)
		sub += ".exe"
	}
	missing := filepath.Join(dir, "missing")
	if got := Which([]string{missing, plain, sub, "", exe, plain}); got != exe {
		t.Fatalf("got %q, want %q", got, exe)
	}
	if got := Which([]string{missing, plain}); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := Which(nil); got != "" {
		t.Fatalf("got %q", got)
	}
	link := filepath.Join(dir, "link")
	if runtime.GOOS == "windows" {
		link += ".exe"
	}
	if err := os.Symlink(exe, link); err == nil {
		if got := Which([]string{link}); got != link {
			t.Fatalf("link: %q", got)
		}
	}
}
