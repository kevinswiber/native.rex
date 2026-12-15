package fsops

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// App execution aliases (WindowsApps\winget.exe and the like) are reparse
// points that aren't links, like OneDrive's placeholders: they are listed as
// the file they present.
func TestReparsePointsThatAreNotLinks(t *testing.T) {
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WindowsApps")
	ents, err := List(dir, true)
	if err != nil {
		t.Skipf("no WindowsApps: %v", err)
	}
	seen := 0
	for _, e := range ents {
		p := filepath.Join(dir, e.Name)
		h, err := open("stat", p, windows.FILE_READ_ATTRIBUTES, true)
		if err != nil {
			continue
		}
		i, err := handleInfo(h, p)
		windows.CloseHandle(h)
		if err != nil || i.attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 || i.isLink() {
			continue
		}
		seen++
		want := TypeFile
		if i.attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
			want = TypeDir
		}
		if e.Type != want || e.Target != "" {
			t.Errorf("%s (tag %#x): listed as %+v", e.Name, i.tag, e)
		}
		if st, err := StatPath(p, false); err != nil || st.Type != want {
			t.Errorf("%s: stat %+v %v", e.Name, st, err)
		}
	}
	if seen == 0 {
		t.Skip("no reparse point that isn't a link in WindowsApps")
	}
	t.Logf("%d reparse points that aren't links", seen)
}
