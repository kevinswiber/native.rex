//go:build unix

package fsops

import (
	"os"
	"testing"
)

// dirLink makes link point to the directory target.
func dirLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// fileLink makes link a symbolic link to target, which may be missing.
func fileLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}
