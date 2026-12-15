package fsops

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestVolumeLen(t *testing.T) {
	for p, want := range map[string]string{
		`C:\x`:                   `C:`,
		`c:`:                     `c:`,
		`C:x`:                    `C:`,
		`\\server\share\x`:       `\\server\share`,
		`//server/share/x`:       `//server/share`,
		`\\server`:               `\\server`,
		`\\?\C:\x`:               `\\?\C:`,
		`\\.\C:\x`:               `\\.\C:`,
		`\\?\UNC\server\share\x`: `\\?\UNC\server\share`,
		`\\?\unc\server\share`:   `\\?\unc\server\share`,
		`//?/UNC/server/share/x`: `//?/UNC/server/share`,
		`\\?\UNC`:                `\\?\UNC`,
		`\\?\Volume{1234}\x`:     `\\?\Volume{1234}`,
		`\x`:                     ``,
		`x\y`:                    ``,
		`\\?\UNCdir\x`:           `\\?\UNCdir`,
	} {
		if got := p[:volumeLen(p)]; got != want {
			t.Errorf("%s: got %q, want %q", p, got, want)
		}
	}
	for _, p := range []string{`//server/share/`, `//?/C:/`, `\\?\Volume{1234}\`, `\\.\PhysicalDrive0`} {
		if err := checkRemovable(p); err == nil {
			t.Errorf("%s: not refused", p)
		}
	}
}

// A junction inside a directory that is itself reached through a junction,
// in a tree with read-only and hidden files: only the tree goes.
func TestRemoveNestedJunctions(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside")
	kept := tree(t, outside)
	root := filepath.Join(dir, "plugin")
	tree(t, root)
	inner := filepath.Join(root, "b", "d")
	dirLink(t, outside, filepath.Join(inner, "j1"))
	dirLink(t, filepath.Join(outside, "b"), filepath.Join(inner, "j2"))
	os.Chmod(filepath.Join(root, "a"), 0o444)
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, root)
	for _, p := range kept {
		mustExist(t, p)
	}
}

// A file another program holds open without delete sharing can't go, but its
// siblings still do; the directories above it stay and the answer is busy.
func TestRemoveContinuesPastErrors(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "plugin")
	write(t, filepath.Join(root, "a.txt"), "")
	write(t, filepath.Join(root, "m-held", "b.txt"), "")
	write(t, filepath.Join(root, "z.txt"), "")
	write(t, filepath.Join(root, "zz", "c.txt"), "")
	held := filepath.Join(root, "m-held", "b.txt")
	name, _ := windows.UTF16PtrFromString(held)
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	wantCode(t, Remove(root), Busy)
	mustNotExist(t, filepath.Join(root, "a.txt"))
	mustNotExist(t, filepath.Join(root, "z.txt"))
	mustNotExist(t, filepath.Join(root, "zz"))
	mustExist(t, held)
	windows.CloseHandle(h)
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, root)
}

var unsupportedErrno = windows.ERROR_NOT_SUPPORTED

// Windows drops a trailing dot or space from a name in a path, so a path to
// "demo.rex." would act on "demo.rex". Such paths are refused everywhere;
// fs.remove of their directory still removes them, through its handle.
func TestTrailingDotOrSpace(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "demo.rex", "keep")
	write(t, keep, "keep")
	for _, name := range []string{"demo.rex.", "demo.rex ", "demo.rex. ."} {
		if err := os.Mkdir(`\\?\`+filepath.Join(dir, name), 0o777); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		wantCode(t, Remove(p), Invalid)
		wantCode(t, Rmdir(p), Invalid)
		_, err := StatPath(p, false)
		wantCode(t, err, Invalid)
		_, err = List(p, true)
		wantCode(t, err, Invalid)
		wantCode(t, Mkdir(filepath.Join(p, "x")), Invalid)
		wantCode(t, Mkdirs(filepath.Join(p, "x")), Invalid)
		wantCode(t, Rename(p, filepath.Join(dir, "moved")), Invalid)
		wantCode(t, Rename(filepath.Join(dir, "nothing"), p+"x."), Invalid)
		wantCode(t, Link(keep, filepath.Join(p, "x")), Invalid)
		mustExist(t, keep)
	}
	// "." and ".." are fine.
	if _, err := StatPath(filepath.Join(dir, "demo.rex", "..", "demo.rex", ".", "keep"), false); err != nil {
		t.Fatal(err)
	}

	// The listing gives the exact names.
	m := listMap(t, dir)
	for _, name := range []string{"demo.rex", "demo.rex.", "demo.rex "} {
		if m[name].Type != TypeDir {
			t.Errorf("%q: %+v", name, m[name])
		}
	}

	// Removing the parent removes all of them.
	if err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, dir)
}

// A link whose own name ends in a dot is followed relative to its directory,
// not by a path that would name another file.
func TestListLinkWithTrailingDot(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "target"), 0o777)
	write(t, filepath.Join(dir, "x"), "a file named like the link without its dot")
	if err := os.Symlink(filepath.Join(dir, "target"), `\\?\`+filepath.Join(dir, "x.")); err != nil {
		t.Skipf("can't make a symbolic link here: %v", err)
	}
	if e := listMap(t, dir)["x."]; e.Type != TypeLink || e.Target != TypeDir {
		t.Fatalf("%+v", e)
	}
}
