//go:build unix

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func consoleWindow() uintptr { return 0 }

func processExists(pid int) bool {
	return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

func TestRunSignal(t *testing.T) {
	f := newRunFiles(t)
	cmd := helper("run", "--", "/bin/sh", "-c", "kill -9 $$")
	cmd.Env = append(f.env(), "CLUTCH_NATIVE_TEST_MODE=main")
	if code := exitCode(cmd.Run()); code != 137 {
		t.Fatalf("exit %d, want 137", code)
	}
	if got := read(t, f.exit); got != "137\n" {
		t.Fatalf("exit file %q", got)
	}
}

// A program that isn't executable can't start either.
func TestRunNotExecutable(t *testing.T) {
	f := newRunFiles(t)
	p := filepath.Join(f.dir, "script")
	os.WriteFile(p, []byte("#!/bin/sh\necho hi\n"), 0o644)
	cmd := helper("run", "--", p)
	cmd.Env = append(f.env(), "CLUTCH_NATIVE_TEST_MODE=main")
	if code := exitCode(cmd.Run()); code != 127 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(read(t, f.log), "permission denied") {
		t.Fatalf("log %q", read(t, f.log))
	}
}

func TestLockRefusesLink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	os.WriteFile(target, []byte("keep\n"), 0o666)
	link := filepath.Join(dir, ".oplock")
	os.Symlink(target, link)
	l := startLock(t, link, "id")
	if code := l.end(); l.line != "error "+link+" is not a regular file\n" || code != 2 {
		t.Fatalf("%q, status %d", l.line, code)
	}
	if data, _ := os.ReadFile(target); string(data) != "keep\n" {
		t.Fatalf("target changed: %q", data)
	}
}
