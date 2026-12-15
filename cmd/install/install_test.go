package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("INSTALL_TEST_SLEEP") != "" {
		time.Sleep(time.Hour)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func root(t *testing.T) string {
	r, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestInstall(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "clutch-native", "v1")
	target, err := install(root(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	if target != filepath.Join(dir, exeName()) {
		t.Fatalf("installed at %s", target)
	}
	if err := check(target); err != nil {
		t.Fatal(err)
	}
	checkLock(t, target)
	before, _ := os.Stat(target)
	if runtime.GOOS != "windows" && before.Mode().Perm()&0o111 == 0 {
		t.Fatalf("not executable: %v", before.Mode())
	}
	// The same build again leaves the installed file alone.
	if _, err := install(root(t), dir); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(target)
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("an identical build replaced the file")
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("left behind: %v", ents)
	}
}

func copyFile(t *testing.T, from, to string) {
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestInstallReplacesRunningProgram(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, exeName())
	// Something else is installed and running there.
	copyFile(t, os.Args[0], target)
	cmd := exec.Command(target)
	cmd.Env = append(os.Environ(), "INSTALL_TEST_SLEEP=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	proc := cmd.Process
	defer proc.Kill()

	got, err := install(root(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != target {
		t.Fatal(got)
	}
	if err := check(target); err != nil {
		t.Fatalf("the new program: %v", err)
	}
	// The old one runs on, untouched.
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	select {
	case <-done:
		t.Fatal("the running program stopped")
	case <-time.After(200 * time.Millisecond):
	}
	proc.Kill()
	<-done

	// On Windows the old program was set aside; once it has stopped, the
	// next install removes it.
	if _, err := install(root(t), dir); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if len(names) != 1 || names[0] != exeName() {
		t.Fatalf("left behind: %v", names)
	}
}

func TestDefaultDir(t *testing.T) {
	for _, v := range []string{"REX_DATA_DIR", "XDG_DATA_HOME", "LOCALAPPDATA"} {
		t.Setenv(v, "")
	}
	home, _ := os.UserHomeDir()
	want := filepath.Join(home, ".local", "share", "rex", "clutch-native", "v1")
	if got, _ := defaultDir(); got != want {
		t.Errorf("no variables: %s, want %s", got, want)
	}
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", `C:\Users\x\AppData\Local`)
		if got, _ := defaultDir(); got != `C:\Users\x\AppData\Local\rex\clutch-native\v1` {
			t.Errorf("LOCALAPPDATA: %s", got)
		}
	}
	t.Setenv("XDG_DATA_HOME", filepath.Join(string(filepath.Separator)+"xdg"))
	if got, _ := defaultDir(); !strings.HasSuffix(got, filepath.Join("xdg", "rex", "clutch-native", "v1")) {
		t.Errorf("XDG_DATA_HOME: %s", got)
	}
	t.Setenv("REX_DATA_DIR", filepath.Join(string(filepath.Separator)+"rexdata"))
	if got, _ := defaultDir(); !strings.HasSuffix(got, filepath.Join("rexdata", "clutch-native", "v1")) {
		t.Errorf("REX_DATA_DIR: %s", got)
	}
}

// The installed program's lock mode talks over pipes too (on Windows it is a
// GUI program, with no console of its own).
func checkLock(t *testing.T, program string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), ".oplock")
	cmd := exec.Command(program, "lock", p, "install-test")
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	if want := fmt.Sprintf("ok %d\n", cmd.Process.Pid); line != want {
		t.Fatalf("lock said %q, want %q", line, want)
	}
	in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("lock: %v", err)
	}
}
