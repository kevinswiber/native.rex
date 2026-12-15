package lock

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/kevinswiber/native.rex/internal/fsops"
)

func TestOnlyRegularFiles(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	os.WriteFile(target, []byte("keep\n"), 0o666)
	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o777)
	junction := filepath.Join(dir, "junction")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, sub).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v: %s", err, out)
	}
	paths := []string{sub, junction}
	link := filepath.Join(dir, "link")
	dangling := filepath.Join(dir, "dangling")
	if os.Symlink(target, link) == nil && os.Symlink(filepath.Join(dir, "nowhere"), dangling) == nil {
		paths = append(paths, link, dangling)
	} else {
		t.Log("no symbolic links here; junction and directory only")
	}
	for _, p := range paths {
		_, err := Acquire(p, "id")
		if err == nil || err.Error() != p+" is not a regular file" {
			t.Errorf("acquire %s: %v", p, err)
		}
		_, err = Held(p)
		if err == nil || fsops.Code(err) != fsops.Invalid {
			t.Errorf("held %s: %v", p, err)
		}
	}
	if data, _ := os.ReadFile(target); string(data) != "keep\n" {
		t.Fatalf("the link's target changed: %q", data)
	}
	if _, err := os.Lstat(filepath.Join(dir, "nowhere")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a file was created through the dangling link")
	}
	if ents, _ := os.ReadDir(sub); len(ents) != 0 {
		t.Fatalf("something was created in the junction's target: %v", ents)
	}
	l, err := Acquire(target, "id")
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
}
