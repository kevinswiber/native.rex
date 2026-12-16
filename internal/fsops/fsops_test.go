package fsops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"testing"
)

func write(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %s", code)
	}
	if got := Code(err); got != code {
		t.Fatalf("got %s (%v), want %s", got, err, code)
	}
}

func mustExist(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); err != nil {
		t.Fatalf("%s should still be there: %v", p, err)
	}
}

func mustNotExist(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s should be gone: %v", p, err)
	}
}

// tree makes a small checkout-like tree under dir, with read-only files like
// git's objects, and returns the files it made.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	for _, rel := range []string{"a", "b/c", "b/d/e", ".hidden/f", "g/h/i/j/k"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		write(t, p, rel)
		files = append(files, p)
	}
	ro := filepath.Join(dir, "objects", "pack", "x.pack")
	write(t, ro, "pack")
	if err := os.Chmod(ro, 0o444); err != nil {
		t.Fatal(err)
	}
	return append(files, ro)
}

func TestStat(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "f"), "12345")
	os.Mkdir(filepath.Join(dir, "d"), 0o777)
	dirLink(t, filepath.Join(dir, "d"), filepath.Join(dir, "dl"))

	st, err := StatPath(filepath.Join(dir, "f"), false)
	if err != nil || st.Type != TypeFile || st.Size != 5 || st.MTime < 1 {
		t.Fatalf("file: %+v %v", st, err)
	}
	st, err = StatPath(filepath.Join(dir, "d"), false)
	if err != nil || st.Type != TypeDir {
		t.Fatalf("dir: %+v %v", st, err)
	}
	st, err = StatPath(filepath.Join(dir, "dl"), false)
	if err != nil || st.Type != TypeLink {
		t.Fatalf("link nofollow: %+v %v", st, err)
	}
	st, err = StatPath(filepath.Join(dir, "dl")+string(filepath.Separator), false)
	if err != nil || st.Type != TypeLink {
		t.Fatalf("link nofollow with a trailing separator: %+v %v", st, err)
	}
	st, err = StatPath(filepath.Join(dir, "dl"), true)
	if err != nil || st.Type != TypeDir {
		t.Fatalf("link follow: %+v %v", st, err)
	}
	_, err = StatPath(filepath.Join(dir, "missing"), false)
	wantCode(t, err, NotFound)
	_, err = StatPath(filepath.Join(dir, "missing", "x"), false)
	wantCode(t, err, NotFound)
}

func TestStatDanglingLink(t *testing.T) {
	dir := t.TempDir()
	fileLink(t, filepath.Join(dir, "nowhere"), filepath.Join(dir, "dangle"))
	st, err := StatPath(filepath.Join(dir, "dangle"), false)
	if err != nil || st.Type != TypeLink {
		t.Fatalf("%+v %v", st, err)
	}
	_, err = StatPath(filepath.Join(dir, "dangle"), true)
	wantCode(t, err, NotFound)
}

func listMap(t *testing.T, dir string) map[string]Entry {
	t.Helper()
	ents, err := List(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Entry{}
	for _, e := range ents {
		if _, dup := m[e.Name]; dup {
			t.Fatalf("%q listed twice", e.Name)
		}
		m[e.Name] = e
	}
	return m
}

func TestList(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "f"), "")
	write(t, filepath.Join(dir, ".hidden"), "")
	os.Mkdir(filepath.Join(dir, "d"), 0o777)
	os.Mkdir(filepath.Join(dir, "gone"), 0o777)
	dirLink(t, filepath.Join(dir, "d"), filepath.Join(dir, "dl"))
	dirLink(t, filepath.Join(dir, "gone"), filepath.Join(dir, "gl"))
	os.Remove(filepath.Join(dir, "gone"))

	m := listMap(t, dir)
	want := map[string]Entry{
		"f":       {Name: "f", Type: TypeFile},
		".hidden": {Name: ".hidden", Type: TypeFile},
		"d":       {Name: "d", Type: TypeDir},
		"dl":      {Name: "dl", Type: TypeLink, Target: TypeDir},
		"gl":      {Name: "gl", Type: TypeLink, Target: "missing"},
	}
	if len(m) != len(want) {
		t.Fatalf("got %v, want %v", m, want)
	}
	for k, w := range want {
		if m[k] != w {
			t.Errorf("%s: got %+v, want %+v", k, m[k], w)
		}
	}

	if ents, err := List(t.TempDir(), true); err != nil || len(ents) != 0 {
		t.Fatalf("empty dir: %v %v", ents, err)
	}
	_, err := List(filepath.Join(dir, "f"), true)
	wantCode(t, err, NotDir)
	_, err = List(filepath.Join(dir, "missing"), true)
	wantCode(t, err, NotFound)
}

func TestListFileLinks(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "f"), "")
	fileLink(t, filepath.Join(dir, "f"), filepath.Join(dir, "fl"))
	fileLink(t, filepath.Join(dir, "nothing"), filepath.Join(dir, "dangle"))
	m := listMap(t, dir)
	if m["fl"] != (Entry{Name: "fl", Type: TypeLink, Target: TypeFile}) {
		t.Errorf("fl: %+v", m["fl"])
	}
	if m["dangle"] != (Entry{Name: "dangle", Type: TypeLink, Target: "missing"}) {
		t.Errorf("dangle: %+v", m["dangle"])
	}
}

func TestListOddNames(t *testing.T) {
	dir := t.TempDir()
	names := []string{"with space", "ünïcödé", "日本"}
	if runtime.GOOS != "windows" {
		names = append(names, "new\nline", "tab\tand\\backslash", "colon:")
	}
	if runtime.GOOS == "linux" {
		names = append(names, "not utf-8 \xff\xfe")
	}
	for _, n := range names {
		write(t, filepath.Join(dir, n), "")
	}
	var got []string
	for n := range listMap(t, dir) {
		got = append(got, n)
	}
	sort.Strings(got)
	sort.Strings(names)
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", names) {
		t.Fatalf("got %q, want %q", got, names)
	}
}

func TestListMany(t *testing.T) {
	dir := t.TempDir()
	const n = 3000 // more than one buffer's worth on Windows
	for i := 0; i < n; i++ {
		write(t, filepath.Join(dir, fmt.Sprintf("entry-with-a-fairly-long-name-%05d", i)), "")
	}
	if m := listMap(t, dir); len(m) != n {
		t.Fatalf("%d entries, want %d", len(m), n)
	}
}

func TestMkdir(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x")
	if err := Mkdir(p); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Mkdir(p), Exists)
	write(t, filepath.Join(dir, "f"), "")
	wantCode(t, Mkdir(filepath.Join(dir, "f")), Exists)
	wantCode(t, Mkdir(filepath.Join(dir, "missing", "x")), NotFound)
	fileLink(t, filepath.Join(dir, "nowhere"), filepath.Join(dir, "dangle"))
	wantCode(t, Mkdir(filepath.Join(dir, "dangle")), Exists)
}

func TestMkdirRace(t *testing.T) {
	dir := t.TempDir()
	const workers, rounds = 16, 100
	for r := 0; r < rounds; r++ {
		p := filepath.Join(dir, fmt.Sprint(r))
		var wg sync.WaitGroup
		var mu sync.Mutex
		wins, exists := 0, 0
		start := make(chan struct{})
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				err := Mkdir(p)
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					wins++
				} else if Code(err) == Exists {
					exists++
				} else {
					t.Errorf("round %d: %v", r, err)
				}
			}()
		}
		close(start)
		wg.Wait()
		if wins != 1 || exists != workers-1 {
			t.Fatalf("round %d: %d won, %d said exists", r, wins, exists)
		}
	}
}

func TestMkdirs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a", "b", "c")
	if err := Mkdirs(p); err != nil {
		t.Fatal(err)
	}
	if err := Mkdirs(p); err != nil {
		t.Fatalf("again: %v", err)
	}
	write(t, filepath.Join(dir, "f"), "")
	wantCode(t, Mkdirs(filepath.Join(dir, "f")), NotDir)
}

func TestRmdir(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty")
	os.Mkdir(empty, 0o777)
	full := filepath.Join(dir, "full")
	write(t, filepath.Join(full, "x"), "")
	write(t, filepath.Join(dir, "f"), "")
	target := filepath.Join(dir, "target")
	os.Mkdir(target, 0o777)
	link := filepath.Join(dir, "link")
	dirLink(t, target, link)

	wantCode(t, Rmdir(full), NotEmpty)
	mustExist(t, filepath.Join(full, "x"))
	wantCode(t, Rmdir(filepath.Join(dir, "f")), NotDir)
	mustExist(t, filepath.Join(dir, "f"))
	wantCode(t, Rmdir(link), NotDir)
	wantCode(t, Rmdir(link+"/"), NotDir)
	wantCode(t, Rmdir(link+string(filepath.Separator)), NotDir)
	mustExist(t, link)
	mustExist(t, target)
	wantCode(t, Rmdir(filepath.Join(dir, "missing")), NotFound)
	if err := Rmdir(empty); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, empty)
}

func TestRmdirFileLink(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "f"), "")
	fileLink(t, filepath.Join(dir, "f"), filepath.Join(dir, "fl"))
	fileLink(t, filepath.Join(dir, "nowhere"), filepath.Join(dir, "dangle"))
	wantCode(t, Rmdir(filepath.Join(dir, "fl")), NotDir)
	wantCode(t, Rmdir(filepath.Join(dir, "dangle")), NotDir)
	mustExist(t, filepath.Join(dir, "fl"))
	mustExist(t, filepath.Join(dir, "dangle"))
}

func TestRename(t *testing.T) {
	dir := t.TempDir()
	taken := Exists
	if !hasNoReplace(t, dir) {
		taken = Unsupported
	}
	src := filepath.Join(dir, "src")
	write(t, filepath.Join(src, "keep"), "src")

	// Every kind of taken name is refused, and both sides stay as they were.
	takers := map[string]func(p string){
		"file":      func(p string) { write(t, p, "dest") },
		"empty dir": func(p string) { os.Mkdir(p, 0o777) },
		"full dir":  func(p string) { write(t, filepath.Join(p, "inside"), "dest") },
		"dangling link": func(p string) {
			fileLink(t, filepath.Join(dir, "nowhere"), p)
		},
		"dir link": func(p string) {
			os.Mkdir(filepath.Join(dir, "linked"), 0o777)
			dirLink(t, filepath.Join(dir, "linked"), p)
		},
	}
	for name, take := range takers {
		t.Run(name, func(t *testing.T) {
			dest := filepath.Join(dir, "dest-"+name)
			take(dest)
			before, _ := os.Lstat(dest)
			wantCode(t, Rename(src, dest), taken)
			mustExist(t, filepath.Join(src, "keep"))
			after, err := os.Lstat(dest)
			if err != nil || before.Mode() != after.Mode() {
				t.Fatalf("dest changed: %v %v", before, after)
			}
		})
	}

	dest := filepath.Join(dir, "moved")
	if taken == Unsupported {
		wantCode(t, Rename(src, dest), Unsupported)
		mustExist(t, filepath.Join(src, "keep"))
		mustNotExist(t, dest)
		return
	}
	if err := Rename(src, dest); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, src)
	mustExist(t, filepath.Join(dest, "keep"))
	wantCode(t, Rename(src, filepath.Join(dir, "again")), NotFound)

	// Files move too.
	write(t, filepath.Join(dir, "f1"), "1")
	if err := Rename(filepath.Join(dir, "f1"), filepath.Join(dir, "f2")); err != nil {
		t.Fatal(err)
	}
}

func TestRenameLinkMovesTheLink(t *testing.T) {
	dir := t.TempDir()
	if !hasNoReplace(t, dir) {
		t.Skip("atomic no-replace rename unavailable")
	}
	target := filepath.Join(dir, "target")
	write(t, filepath.Join(target, "x"), "")
	dirLink(t, target, filepath.Join(dir, "link"))
	if err := Rename(filepath.Join(dir, "link")+string(filepath.Separator), filepath.Join(dir, "moved")); err != nil {
		t.Fatal(err)
	}
	st, err := StatPath(filepath.Join(dir, "moved"), false)
	if err != nil || st.Type != TypeLink {
		t.Fatalf("moved: %+v %v", st, err)
	}
	mustExist(t, filepath.Join(target, "x"))
}

func TestRenameRace(t *testing.T) {
	dir := t.TempDir()
	if !hasNoReplace(t, dir) {
		t.Skip("atomic no-replace rename unavailable")
	}
	const workers, rounds = 16, 50
	for r := 0; r < rounds; r++ {
		dest := filepath.Join(dir, fmt.Sprintf("dest-%d", r))
		srcs := make([]string, workers)
		for w := range srcs {
			srcs[w] = filepath.Join(dir, fmt.Sprintf("src-%d-%d", r, w))
			write(t, filepath.Join(srcs[w], "id"), fmt.Sprint(w))
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		winner := -1
		start := make(chan struct{})
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				err := Rename(srcs[w], dest)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil:
					if winner != -1 {
						t.Errorf("round %d: %d and %d both won", r, winner, w)
					}
					winner = w
				case Code(err) == Exists:
				default:
					t.Errorf("round %d: %v", r, err)
				}
			}()
		}
		close(start)
		wg.Wait()
		if winner == -1 {
			t.Fatalf("round %d: no winner", r)
		}
		id, err := os.ReadFile(filepath.Join(dest, "id"))
		if err != nil || string(id) != fmt.Sprint(winner) {
			t.Fatalf("round %d: dest holds %q, winner %d", r, id, winner)
		}
		for w, s := range srcs {
			if w != winner {
				mustExist(t, filepath.Join(s, "id"))
			}
		}
	}
}

func TestRemoveTree(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "plugin")
	tree(t, root)
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, root)
	if err := Remove(root); err != nil {
		t.Fatalf("nothing there: %v", err)
	}
	if err := Remove(filepath.Join(dir, "no", "parent")); err != nil {
		t.Fatalf("no parent: %v", err)
	}
	f := filepath.Join(dir, "ro")
	write(t, f, "")
	os.Chmod(f, 0o444)
	if err := Remove(f); err != nil {
		t.Fatalf("read-only file: %v", err)
	}
	mustNotExist(t, f)
}

func TestRemoveNeverFollowsLinks(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside")
	kept := tree(t, outside)

	root := filepath.Join(dir, "plugin")
	tree(t, root)
	dirLink(t, outside, filepath.Join(root, "b", "link"))
	dirLink(t, outside, filepath.Join(root, "top-link"))
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, root)

	// The path itself a link, with and without trailing separators.
	for _, suffix := range []string{"", "/", "//", string(filepath.Separator)} {
		link := filepath.Join(dir, "link")
		dirLink(t, outside, link)
		if err := Remove(link + suffix); err != nil {
			t.Fatalf("%q: %v", suffix, err)
		}
		mustNotExist(t, link)
	}
	for _, p := range kept {
		mustExist(t, p)
	}
}

func TestRemoveLongPath(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "plugin")
	p := root
	for i := 0; i < 12; i++ {
		p = filepath.Join(p, "a-directory-name-of-some-length-"+fmt.Sprint(i))
	}
	if err := os.MkdirAll(p, 0o777); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p, "f"), "")
	if len(p) < 300 {
		t.Fatalf("not long enough: %d", len(p))
	}
	m := listMap(t, p)
	if len(m) != 1 {
		t.Fatalf("listing a long path: %v", m)
	}
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, root)
}

func TestRemoveFileLinks(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "target"), "keep")
	root := filepath.Join(dir, "plugin")
	write(t, filepath.Join(root, "x"), "")
	fileLink(t, filepath.Join(dir, "target"), filepath.Join(root, "fl"))
	fileLink(t, filepath.Join(dir, "nowhere"), filepath.Join(root, "dangle"))
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, root)
	mustExist(t, filepath.Join(dir, "target"))
}

func TestRemoveRefuses(t *testing.T) {
	refused := []string{"", ".", "..", "./", "../", "a/..", "a/.", "a/../", "/", "//", "///"}
	if runtime.GOOS == "windows" {
		refused = append(refused, `C:`, `C:\`, `C:/`, `c:\\`, `\`, `\\server\share`, `\\server\share\`,
			`\\?\C:\`, `\\?\C:`, `\\?\UNC\server\share`, `\\?\UNC\server\share\`, `\\.\C:\`, `C:foo`, `a\..`, `a\.`,
			`C:\Windows\..`)
	}
	for _, p := range refused {
		var err error
		if p == "" {
			err = checkPath(p)
		} else {
			err = checkRemovable(p)
		}
		if err == nil || Code(err) != Invalid {
			t.Errorf("%q: %v, want invalid", p, err)
		}
	}
	// Remove itself refuses before it looks at anything. Only names that
	// can't reach anything real are passed to it.
	wantCode(t, Remove(""), Invalid)
	wantCode(t, Remove("x\x00y"), Invalid)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "keep"), "")
	wantCode(t, Remove(filepath.Join(dir, "sub", "..")+string(filepath.Separator)+"."), Invalid)
	mustExist(t, filepath.Join(dir, "keep"))
}

func TestLink(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "f"), "x")
	if err := Link(filepath.Join(dir, "f"), filepath.Join(dir, "g")); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Link(filepath.Join(dir, "f"), filepath.Join(dir, "g")), Exists)
	wantCode(t, Link(filepath.Join(dir, "missing"), filepath.Join(dir, "h")), NotFound)
}

// unsupported promises nothing changed; operations that may have changed
// something before failing say other instead, with the same message.
func TestAfterChangeNeverUnsupported(t *testing.T) {
	in := &Error{Code: Unsupported, Msg: "not here"}
	out := afterChange(in)
	if Code(out) != Other || out.Error() != "not here" {
		t.Fatalf("%s %q", Code(out), out.Error())
	}
	sys := &os.PathError{Op: "unlink", Path: "x", Err: unsupportedErrno}
	if Code(sys) != Unsupported {
		t.Fatalf("the system's error number isn't unsupported: %s", Code(sys))
	}
	if out := afterChange(sys); Code(out) != Other || out.Error() != sys.Error() {
		t.Fatalf("%s %q", Code(out), out.Error())
	}
	nf := &os.PathError{Op: "unlink", Path: "x", Err: os.ErrNotExist}
	if afterChange(nf) != error(nf) || afterChange(nil) != nil {
		t.Fatal("other errors must pass through")
	}
}

// nofollow: a link (or junction) at the directory itself is not_dir, with or
// without trailing separators; follow lists what it points to.
func TestListNoFollow(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	write(t, filepath.Join(target, "x"), "")
	link := filepath.Join(dir, "link")
	dirLink(t, target, link)
	for _, p := range []string{link, link + "/", link + "//", link + string(filepath.Separator)} {
		_, err := List(p, false)
		wantCode(t, err, NotDir)
		if ents, err := List(p, true); err != nil || len(ents) != 1 {
			t.Fatalf("follow %q: %v %v", p, ents, err)
		}
	}
	if ents, err := List(target, false); err != nil || len(ents) != 1 {
		t.Fatalf("a real directory: %v %v", ents, err)
	}
	_, err := List(filepath.Join(target, "x"), false)
	wantCode(t, err, NotDir)
	_, err = List(filepath.Join(dir, "missing"), false)
	wantCode(t, err, NotFound)
}
