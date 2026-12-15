package lock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAcquireAndHeld(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".oplock")
	if held, err := Held(p); err != nil || held {
		t.Fatalf("no file: %v %v", held, err)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Held created the file")
	}
	l, err := Acquire(p, "123-456-789")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	if want := fmt.Sprintf("123-456-789 %d\n", os.Getpid()); string(data) != want {
		t.Fatalf("content %q, want %q", data, want)
	}
	if held, err := Held(p); err != nil || !held {
		t.Fatalf("while held: %v %v", held, err)
	}
	if _, err := Acquire(p, "other"); !errors.Is(err, ErrBusy) {
		t.Fatalf("second acquire: %v", err)
	}
	if data2, _ := os.ReadFile(p); string(data2) != string(data) {
		t.Fatalf("a busy acquire changed the file: %q", data2)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if held, err := Held(p); err != nil || held {
		t.Fatalf("after release: %v %v", held, err)
	}
	// The file stays, and a shorter line replaces a longer one whole.
	l, err = Acquire(p, "x")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	data, _ = os.ReadFile(p)
	if want := fmt.Sprintf("x %d\n", os.Getpid()); string(data) != want {
		t.Fatalf("content %q, want %q", data, want)
	}
}

func TestBadID(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".oplock")
	for _, id := range []string{"", "a\nb", "a\r"} {
		if _, err := Acquire(p, id); err == nil || errors.Is(err, ErrBusy) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestMissingDir(t *testing.T) {
	p := filepath.Join(t.TempDir(), "missing", ".oplock")
	if _, err := Acquire(p, "x"); err == nil || errors.Is(err, ErrBusy) {
		t.Fatalf("%v", err)
	}
	if held, err := Held(p); err != nil || held {
		t.Fatalf("%v %v", held, err)
	}
}
