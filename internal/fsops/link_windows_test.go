package fsops

import (
	"os"
	"os/exec"
	"testing"
)

// dirLink makes link a junction to the directory target: a junction needs no
// privilege, and it is the link Windows users meet most.
func dirLink(t *testing.T, target, link string) {
	t.Helper()
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Fatalf("mklink /J: %v: %s", err, out)
	}
}

// fileLink makes link a symbolic link, when this account may.
func fileLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("can't make a symbolic link here: %v", err)
	}
}
