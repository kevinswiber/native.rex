//go:build unix

package fsops

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
)

// While a tree is removed, another goroutine keeps swapping a directory in
// it for a link to a directory outside the tree. Whatever the timing, nothing
// outside may be touched.
func TestRemoveSwapRace(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside")
	kept := tree(t, outside)
	for round := 0; round < 200; round++ {
		root := filepath.Join(dir, "plugin")
		tree(t, root)
		sub := filepath.Join(root, "b")
		aside := filepath.Join(dir, "aside")
		os.RemoveAll(aside)
		stop := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if os.Rename(sub, aside) == nil {
					os.Symlink(outside, sub)
					os.Remove(sub)
					os.Rename(aside, sub)
				}
				os.Symlink(outside, sub)
			}
		}()
		err := Remove(root)
		close(stop)
		wg.Wait()
		if err != nil {
			// Losing a race is allowed to fail; touching outside is not.
			t.Logf("round %d: %v", round, err)
		}
		os.RemoveAll(root)
		for _, p := range kept {
			mustExist(t, p)
		}
	}
}

func TestMkdirMode(t *testing.T) {
	old := syscall.Umask(0o027)
	defer syscall.Umask(old)
	dir := t.TempDir()
	if err := Mkdir(filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	if err := Mkdirs(filepath.Join(dir, "b", "c")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"a", "b", "b/c"} {
		fi, err := os.Stat(filepath.Join(dir, p))
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != 0o750 {
			t.Errorf("%s: mode %o, want 750", p, got)
		}
	}
}

func TestStatOther(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o666); err != nil {
		t.Skip(err)
	}
	st, err := StatPath(fifo, false)
	if err != nil || st.Type != TypeOth {
		t.Fatalf("%+v %v", st, err)
	}
	m := listMap(t, dir)
	if m["fifo"].Type != TypeOth {
		t.Fatalf("%+v", m["fifo"])
	}
}

func TestRemoveUnreadableDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "plugin", "locked")
	write(t, filepath.Join(locked, "x"), "")
	os.Chmod(locked, 0o000)
	defer os.Chmod(locked, 0o755)
	wantCode(t, Remove(filepath.Join(dir, "plugin")), Permission)
	os.Chmod(locked, 0o755)
	mustExist(t, filepath.Join(locked, "x"))
}

// Like rm -rf: what can go goes, a directory whose contents couldn't all go
// stays, and the answer is the first error.
func TestRemoveContinuesPastErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may remove from any directory")
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "plugin")
	write(t, filepath.Join(root, "a.txt"), "")
	write(t, filepath.Join(root, "m-locked", "b.txt"), "")
	write(t, filepath.Join(root, "z.txt"), "")
	write(t, filepath.Join(root, "zz", "c.txt"), "")
	locked := filepath.Join(root, "m-locked")
	os.Chmod(locked, 0o555)
	defer os.Chmod(locked, 0o755)
	wantCode(t, Remove(root), Permission)
	mustNotExist(t, filepath.Join(root, "a.txt"))
	mustNotExist(t, filepath.Join(root, "z.txt"))
	mustNotExist(t, filepath.Join(root, "zz"))
	mustExist(t, filepath.Join(locked, "b.txt"))
}

func TestRemoveUnreadableEmptyDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "plugin")
	empty := filepath.Join(root, "empty")
	os.MkdirAll(empty, 0o755)
	os.Chmod(empty, 0o000)
	defer os.Chmod(empty, 0o755)
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, root)
}

func TestListFIFO(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o666); err != nil {
		t.Skip(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := List(fifo, true)
		if Code(err) == NotDir {
			_, err = List(fifo, false)
		}
		done <- err
	}()
	select {
	case err := <-done:
		wantCode(t, err, NotDir)
	case <-time.After(5 * time.Second):
		t.Fatal("listing a FIFO blocked")
	}
}

var unsupportedErrno = syscall.ENOTSUP
