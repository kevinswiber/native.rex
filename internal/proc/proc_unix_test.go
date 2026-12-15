//go:build unix

package proc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWhichNeedsExecute(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may run any file with an execute bit")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "x")
	os.WriteFile(p, []byte("x"), 0o644)
	if Which([]string{p}) != "" {
		t.Fatal("a file without an execute bit")
	}
	os.Chmod(p, 0o700)
	if Which([]string{p}) != p {
		t.Fatal("an executable file")
	}
}
