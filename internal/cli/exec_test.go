package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func execChild(t *testing.T, extra ...string) (*exec.Cmd, string) {
	report := filepath.Join(t.TempDir(), "report")
	cmd := helper("exec", "--", os.Args[0], "__child", "arg with space", `quote"and\backslash\`, "")
	cmd.Env = append(cmd.Env, append(extra, "CLUTCH_NATIVE_TEST_REPORT="+report)...)
	return cmd, report
}

func TestExecMode(t *testing.T) {
	cmd, report := execChild(t, "CLUTCH_NATIVE_TEST_EXIT=7", "CLUTCH_NATIVE_TEST_ENV=passed")
	cmd.Stdin = strings.NewReader("12345")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if code := exitCode(cmd.Run()); code != 7 {
		t.Fatalf("exit %d, want 7: %s", code, errb.String())
	}
	if out.String() != "to stdout\n" || errb.String() != "to stderr\n" {
		t.Fatalf("stdout %q, stderr %q", out.String(), errb.String())
	}
	got := read(t, report)
	if !strings.Contains(got, " stdin=5 ") || !strings.Contains(got, " env=passed ") ||
		!strings.Contains(got, ` args=["arg with space" "quote\"and\\backslash\\" ""]`) {
		t.Fatalf("child report %q", got)
	}
	if !strings.Contains(got, " console=0 ") {
		t.Errorf("the program has a console window: %q", got)
	}
}

func TestExecCannotStart(t *testing.T) {
	cmd := helper("exec", "--", filepath.Join(t.TempDir(), "no-such-program"))
	out, err := cmd.CombinedOutput()
	if code := exitCode(err); code != 127 || !strings.Contains(string(out), "no-such-program") {
		t.Fatalf("exit %d: %q", code, out)
	}
	for _, args := range [][]string{{"exec"}, {"exec", "prog"}, {"exec", "--"}, {"exec", "--", ""}} {
		if code := exitCode(helper(args...).Run()); code != 2 {
			t.Errorf("%q: exit %d, want 2", args, code)
		}
	}
}

// A caller that gives up kills the helper, the only process it knows.
func TestExecKilled(t *testing.T) {
	cmd, report := execChild(t, "CLUTCH_NATIVE_TEST_HANG=1")
	killAndExpectGone(t, cmd, report)
}

// killAndExpectGone starts cmd, kills it once the child has reported, and
// waits for that child to be gone.
func killAndExpectGone(t *testing.T, cmd *exec.Cmd, report string) {
	t.Helper()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	var pid int
	for pid == 0 {
		data, _ := os.ReadFile(report)
		if f := strings.Fields(string(data)); len(f) > 1 {
			pid, _ = strconv.Atoi(strings.TrimPrefix(f[0], "pid="))
		}
		if time.Now().After(deadline) {
			t.Fatal("the program didn't start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cmd.Process.Kill()
	cmd.Wait()
	for processExists(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("program %d outlived the helper", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
