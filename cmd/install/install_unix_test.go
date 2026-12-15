//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Identical bytes aren't enough when the installed file can't run or isn't a
// regular file: the new build is published.
func TestInstallRepairsTarget(t *testing.T) {
	dir := t.TempDir()
	target, err := install(root(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(target, 0o644)
	if _, err := install(root(t), dir); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm()&0o111 != 0o111 {
		t.Fatalf("still not executable: %v", fi.Mode())
	}

	// A link to an identical copy is replaced by the file itself.
	copyPath := filepath.Join(t.TempDir(), "copy")
	copyFile(t, target, copyPath)
	os.Remove(target)
	if err := os.Symlink(copyPath, target); err != nil {
		t.Fatal(err)
	}
	if _, err := install(root(t), dir); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(target); !fi.Mode().IsRegular() {
		t.Fatalf("still not a regular file: %v", fi.Mode())
	}
	if err := check(target); err != nil {
		t.Fatal(err)
	}
}

// An installed program that can be run but not read (mode 0111) can't be
// compared: it is replaced.
func TestInstallReplacesUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := t.TempDir()
	target, err := install(root(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(target, 0o111)
	if _, err := install(root(t), dir); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o755 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if err := check(target); err != nil {
		t.Fatal(err)
	}
}
