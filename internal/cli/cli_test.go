package cli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kevinswiber/native.rex/internal/wire"
)

// The test binary stands in for the helper (mode "main") and for the
// programs the tests start (modes "child" and "parent").
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "__child":
			os.Exit(child())
		case "__parent":
			os.Exit(parent(os.Args[2:]))
		}
	}
	if os.Getenv("CLUTCH_NATIVE_TEST_MODE") == "main" {
		os.Exit(Main(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// child prints to both streams, records its process ID, what it read on
// standard input and whether it has a console, and exits as asked.
func child() int {
	fmt.Println("to stdout")
	fmt.Fprintln(os.Stderr, "to stderr")
	in, _ := io.ReadAll(os.Stdin)
	report := fmt.Sprintf("pid=%d stdin=%d console=%d env=%s args=%q\n", os.Getpid(), len(in), consoleWindow(),
		os.Getenv("CLUTCH_NATIVE_TEST_ENV"), os.Args[2:])
	os.WriteFile(os.Getenv("CLUTCH_NATIVE_TEST_REPORT"), []byte(report), 0o666)
	if os.Getenv("CLUTCH_NATIVE_TEST_HANG") != "" {
		time.Sleep(time.Hour)
	}
	code, _ := strconv.Atoi(os.Getenv("CLUTCH_NATIVE_TEST_EXIT"))
	return code
}

// parent starts the helper's lock mode with a pipe of its own as the
// helper's standard input, passes on the helper's first line, and waits to be
// killed: then only the system can close that pipe.
func parent(args []string) int {
	cmd := helper(args...)
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		return 1
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	fmt.Print(line)
	_ = in
	time.Sleep(time.Hour)
	return 0
}

func helper(args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "CLUTCH_NATIVE_TEST_MODE=main")
	return cmd
}

func exitCode(err error) int {
	var ee *exec.ExitError
	if err == nil {
		return 0
	}
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

func TestServeProcess(t *testing.T) {
	var in bytes.Buffer
	wire.WriteMessage(&in, []byte("hello"), []byte("1"))
	wire.WriteMessage(&in, []byte("proc.parent"))
	cmd := helper("serve")
	cmd.Stdin = &in
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("%v: %s", err, errb.String())
	}
	br := bufio.NewReader(&out)
	for i, want := range []string{"ok", "ok"} {
		body, err := wire.ReadMessage(br)
		if err != nil {
			t.Fatal(err)
		}
		f, _ := wire.Fields(body)
		if string(f[0]) != want {
			t.Fatalf("answer %d: %q", i, f)
		}
		if i == 1 && string(f[1]) != strconv.Itoa(os.Getpid()) {
			t.Fatalf("proc.parent: %q, want %d", f[1], os.Getpid())
		}
	}
	if rest, _ := io.ReadAll(br); len(rest) != 0 {
		t.Fatalf("more on stdout than answers: %q", rest)
	}

	cmd = helper("serve")
	cmd.Stdin = strings.NewReader("5\nab")
	if code := exitCode(cmd.Run()); code == 0 {
		t.Fatal("exit 0 on broken framing")
	}
}

type lockProc struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	line string
}

func startLock(t *testing.T, path, id string) *lockProc {
	t.Helper()
	cmd := helper("lock", path, id)
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	return &lockProc{cmd: cmd, in: in, line: line}
}

func (l *lockProc) end() int {
	l.in.Close()
	return exitCode(l.cmd.Wait())
}

func TestLockMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".oplock")
	a := startLock(t, p, "first")
	if want := fmt.Sprintf("ok %d\n", a.cmd.Process.Pid); a.line != want {
		t.Fatalf("holder said %q, want %q", a.line, want)
	}
	data, _ := os.ReadFile(p)
	if want := fmt.Sprintf("first %d\n", a.cmd.Process.Pid); string(data) != want {
		t.Fatalf("lock file %q, want %q", data, want)
	}
	b := startLock(t, p, "second")
	if code := b.end(); b.line != "busy\n" || code != 75 {
		t.Fatalf("second copy: %q, status %d", b.line, code)
	}
	if code := a.end(); code != 0 {
		t.Fatalf("holder exited %d", code)
	}
	b = startLock(t, p, "second")
	if !strings.HasPrefix(b.line, "ok ") {
		t.Fatalf("after release: %q", b.line)
	}
	b.end()

	u := helper("lock", p)
	out, _ := u.Output()
	if code := u.ProcessState.ExitCode(); !strings.HasPrefix(string(out), "error ") || code != 2 {
		t.Fatalf("lock without an ID: %q, status %d", out, code)
	}

	e := startLock(t, filepath.Join(t.TempDir(), "missing", ".oplock"), "x")
	if code := e.end(); !strings.HasPrefix(e.line, "error ") || code != 2 {
		t.Fatalf("missing dir: %q, status %d", e.line, code)
	}
}

// eventually retries take for a few seconds: the system releases a dead
// process's lock a moment after it dies.
func eventually(t *testing.T, p string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		b := startLock(t, p, "next")
		b.end()
		if strings.HasPrefix(b.line, "ok ") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("lock still held: %q", b.line)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestLockReleasedWhenHolderKilled(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".oplock")
	a := startLock(t, p, "first")
	if !strings.HasPrefix(a.line, "ok ") {
		t.Fatal(a.line)
	}
	a.cmd.Process.Kill()
	a.cmd.Wait()
	eventually(t, p)
}

func TestLockReleasedWhenParentDies(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".oplock")
	cmd := exec.Command(os.Args[0], "__parent", "lock", p, "first")
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	if !strings.HasPrefix(line, "ok ") {
		t.Fatalf("holder said %q", line)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "ok ")))
	cmd.Process.Kill()
	cmd.Wait()
	eventually(t, p)
	// And the holder itself is gone, not just its lock.
	deadline := time.Now().Add(5 * time.Second)
	for processExists(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("holder %d still runs after its parent died", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type runFiles struct {
	dir, log, pid, exit, report string
}

func newRunFiles(t *testing.T) runFiles {
	d := t.TempDir()
	return runFiles{dir: d, log: filepath.Join(d, "log"), pid: filepath.Join(d, "pid"), exit: filepath.Join(d, "exit"), report: filepath.Join(d, "report")}
}

func (f runFiles) env(extra ...string) []string {
	return append(append(os.Environ(), "CLUTCH_JOB_LOG="+f.log, "CLUTCH_JOB_PID="+f.pid, "CLUTCH_JOB_EXIT="+f.exit,
		"CLUTCH_NATIVE_TEST_REPORT="+f.report), extra...)
}

func read(t *testing.T, p string) string {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRunMode(t *testing.T) {
	f := newRunFiles(t)
	write := func(p, s string) { os.WriteFile(p, []byte(s), 0o666) }
	write(f.log, "an old log that must go\n")
	cmd := helper("run", "--delay-ms", "300", "--", os.Args[0], "__child", "arg with space", `quote"and\backslash\`)
	cmd.Env = f.env("CLUTCH_NATIVE_TEST_MODE=main", "CLUTCH_NATIVE_TEST_EXIT=7", "CLUTCH_NATIVE_TEST_ENV=passed")
	// The child must not get the run's standard input.
	cmd.Stdin = strings.NewReader("not for the child")
	start := time.Now()
	code := exitCode(cmd.Run())
	if elapsed := time.Since(start); elapsed < 300*time.Millisecond {
		t.Errorf("the delay wasn't kept: %v", elapsed)
	}
	if code != 7 {
		t.Fatalf("exit %d, want 7", code)
	}
	if got := read(t, f.exit); got != "7\n" {
		t.Fatalf("exit file %q", got)
	}
	log := read(t, f.log)
	if !strings.Contains(log, "to stdout") || !strings.Contains(log, "to stderr") || strings.Contains(log, "old log") {
		t.Fatalf("log %q", log)
	}
	report := read(t, f.report)
	pid := strings.TrimSpace(read(t, f.pid))
	if !strings.HasPrefix(report, "pid="+pid+" ") {
		t.Fatalf("pid file %q, child says %q", pid, report)
	}
	if pid == strconv.Itoa(cmd.Process.Pid) {
		t.Fatal("the pid file names the helper, not the program")
	}
	if !strings.Contains(report, " stdin=0 ") || !strings.Contains(report, " env=passed ") ||
		!strings.Contains(report, ` args=["arg with space" "quote\"and\\backslash\\"]`) {
		t.Fatalf("child report %q", report)
	}
	if !strings.Contains(report, " console=0 ") {
		t.Errorf("the program has a console window: %q", report)
	}
}

func TestRunCannotStart(t *testing.T) {
	f := newRunFiles(t)
	cmd := helper("run", "--", filepath.Join(f.dir, "no-such-program"))
	cmd.Env = append(f.env(), "CLUTCH_NATIVE_TEST_MODE=main")
	if code := exitCode(cmd.Run()); code != 127 {
		t.Fatalf("exit %d, want 127", code)
	}
	if got := read(t, f.exit); got != "127\n" {
		t.Fatalf("exit file %q", got)
	}
	if log := read(t, f.log); !strings.Contains(log, "no-such-program") {
		t.Fatalf("log %q", log)
	}
	if _, err := os.Stat(f.pid); err == nil {
		t.Fatal("a pid file for a program that never started")
	}
}

func TestRunUsage(t *testing.T) {
	for _, args := range [][]string{{"run"}, {"run", "prog"}, {"run", "--"}, {"run", "--delay-ms", "x", "--", "prog"},
		{"run", "--delay-ms", "-5", "--", "prog"}, {"run", "--delay-ms", "999999999", "--", "prog"}} {
		f := newRunFiles(t)
		cmd := helper(args...)
		cmd.Env = append(f.env(), "CLUTCH_NATIVE_TEST_MODE=main")
		if code := exitCode(cmd.Run()); code != 2 {
			t.Errorf("%q: exit %d, want 2", args, code)
		}
		if got := read(t, f.exit); got != "2\n" {
			t.Errorf("%q: exit file %q", args, got)
		}
	}
}

func TestRunWithoutFiles(t *testing.T) {
	f := newRunFiles(t)
	cmd := helper("run", "--", os.Args[0], "__child")
	cmd.Env = append(os.Environ(), "CLUTCH_NATIVE_TEST_MODE=main", "CLUTCH_NATIVE_TEST_REPORT="+f.report, "CLUTCH_NATIVE_TEST_EXIT=0")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if code := exitCode(cmd.Run()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	// Without a log the output is discarded, not passed through.
	if out.Len() != 0 {
		t.Fatalf("output %q", out.String())
	}
}
