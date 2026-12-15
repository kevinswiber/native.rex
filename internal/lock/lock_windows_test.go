package lock

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
)

// The lines are win.lua's HOLD and PROBE, run the way Win.command runs them:
// cmd /d /v:on /c with each !NAME! read from CLUTCH_NAME, and the path in
// quotes inside the variable.
const (
	winHold  = "2>nul 9>!A! ( >&9 echo !ID! 0& echo ok 0& more >nul& exit 0 ) & echo busy& exit 75"
	winProbe = "2>nul 9>>!A! ( exit 0 ) & exit 75"
)

func cmdLine(line string, path, id string) *exec.Cmd {
	comspec := os.Getenv("ComSpec")
	if comspec == "" {
		comspec = "cmd.exe"
	}
	line = regexp.MustCompile(`!([A-Z][A-Z0-9_]*)!`).ReplaceAllString(line, "!CLUTCH_$1!")
	cmd := exec.Command(comspec)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + comspec + `" /d /v:on /c ` + strings.Join(strings.Fields(line), " ")}
	cmd.Env = append(os.Environ(), `CLUTCH_A="`+path+`"`, "CLUTCH_ID="+id)
	return cmd
}

type cmdHolder struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	line string
}

func startCmdHold(t *testing.T, path string) *cmdHolder {
	t.Helper()
	cmd := cmdLine(winHold, path, "cmd-id")
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	return &cmdHolder{cmd: cmd, in: in, line: strings.TrimSpace(line)}
}

func (h *cmdHolder) release() int {
	h.in.Close()
	h.cmd.Wait()
	return h.cmd.ProcessState.ExitCode()
}

func probe(t *testing.T, path string) int {
	err := cmdLine(winProbe, path, "").Run()
	var ee *exec.ExitError
	if err == nil {
		return 0
	}
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	t.Fatal(err)
	return -1
}

func TestAgainstCmd(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".oplock")

	// cmd holds it.
	h := startCmdHold(t, p)
	if h.line != "ok 0" {
		t.Fatalf("cmd HOLD: %q", h.line)
	}
	if _, err := Acquire(p, "ours"); !errors.Is(err, ErrBusy) {
		t.Fatalf("acquire while cmd holds: %v", err)
	}
	if held, err := Held(p); err != nil || !held {
		t.Fatalf("held while cmd holds: %v %v", held, err)
	}
	if code := h.release(); code != 0 {
		t.Fatalf("cmd HOLD exited %d", code)
	}
	if code := probe(t, p); code != 0 {
		t.Fatalf("PROBE after cmd let go: %d", code)
	}

	// We hold it.
	l, err := Acquire(p, "ours")
	if err != nil {
		t.Fatal(err)
	}
	h = startCmdHold(t, p)
	if h.line != "busy" {
		t.Fatalf("cmd took the lock we hold: %q", h.line)
	}
	if code := h.release(); code != 75 {
		t.Fatalf("cmd HOLD said busy with %d", code)
	}
	if code := probe(t, p); code != 75 {
		t.Fatalf("PROBE while we hold: %d", code)
	}
	// Others may still read who holds it (Fs.read_file in oplock.lua).
	if data, err := os.ReadFile(p); err != nil || !strings.HasPrefix(string(data), "ours ") {
		t.Fatalf("reading while held: %q %v", data, err)
	}
	l.Release()
	if code := probe(t, p); code != 0 {
		t.Fatalf("PROBE after release: %d", code)
	}
	if held, err := Held(p); err != nil || held {
		t.Fatalf("held after release: %v %v", held, err)
	}
}

func TestTrailingDotRefused(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".oplock.")
	if _, err := Acquire(p, "x"); err == nil || errors.Is(err, ErrBusy) {
		t.Fatalf("acquire: %v", err)
	}
	if _, err := Held(p); err == nil {
		t.Fatal("held: no error")
	}
}
