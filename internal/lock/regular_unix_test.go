//go:build unix

package lock

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/kevinswiber/native.rex/internal/fsops"
)

// The lock is taken only on a regular file, never through a link; anything
// else is refused and left as it was.
func TestOnlyRegularFiles(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	os.WriteFile(target, []byte("keep\n"), 0o666)
	link := filepath.Join(dir, "link")
	os.Symlink(target, link)
	dangling := filepath.Join(dir, "dangling")
	os.Symlink(filepath.Join(dir, "nowhere"), dangling)
	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o777)
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o666); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{link, dangling, sub, fifo} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, err := Acquire(p, "id")
			if err == nil || err.Error() != p+" is not a regular file" {
				t.Errorf("acquire %s: %v", p, err)
			}
			_, err = Held(p)
			if err == nil || fsops.Code(err) != fsops.Invalid {
				t.Errorf("held %s: %v", p, err)
			}
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: blocked", p)
		}
	}
	if data, _ := os.ReadFile(target); string(data) != "keep\n" {
		t.Fatalf("the link's target changed: %q", data)
	}
	if _, err := os.Lstat(filepath.Join(dir, "nowhere")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a file was created through the dangling link")
	}
	// The target itself is an ordinary lock file.
	l, err := Acquire(target, "id")
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
}
