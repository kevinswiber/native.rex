package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Paths arrive as UTF-8, or as WTF-8 when a name holds a lone surrogate (Go
// writes names that way). Anything else would be changed into another name
// on the way to UTF-16, so it is refused instead.
func checkEncoding(p string) error {
	u, err := syscall.UTF16FromString(p)
	if err != nil || syscall.UTF16ToString(u) != p {
		return newError(Invalid, "not a path Windows can name: "+p)
	}
	// Windows drops a trailing dot or space from each name in a path before
	// it looks at the disk, so "x." would act on "x". Such a name exists only
	// if made through \\?\; it is reached only relative to its directory.
	for _, c := range strings.FieldsFunc(p[volumeLen(p):], func(r rune) bool { return r == '\\' || r == '/' }) {
		if c != "." && c != ".." && (strings.HasSuffix(c, ".") || strings.HasSuffix(c, " ")) {
			return newError(Invalid, "a name that ends in a dot or a space names another file on Windows: "+p)
		}
	}
	return nil
}

func isSep(c byte) bool { return c == '\\' || c == '/' }

// volumeLen is the length of p's volume: "C:", "\\server\share", or one of
// those behind "\\?\" or "\\.\" ("\\?\C:", "\\?\UNC\server\share",
// "\\?\Volume{...}"). Go's filepath.VolumeName doesn't see the share in
// "\\?\UNC\server\share", and a root must never pass for a directory in it.
func volumeLen(p string) int {
	if len(p) >= 2 && p[1] == ':' && ('a' <= p[0]|0x20 && p[0]|0x20 <= 'z') {
		return 2
	}
	if len(p) < 2 || !isSep(p[0]) || !isSep(p[1]) {
		return 0
	}
	if len(p) >= 4 && (p[2] == '?' || p[2] == '.') && isSep(p[3]) {
		rest := p[4:]
		if len(rest) >= 3 && strings.EqualFold(rest[:3], "UNC") && (len(rest) == 3 || isSep(rest[3])) {
			if len(rest) == 3 {
				return len(p)
			}
			return 8 + uncLen(rest[4:])
		}
		return 4 + component(rest)
	}
	return 2 + uncLen(p[2:])
}

// uncLen is the length of "server\share" at the start of s.
func uncLen(s string) int {
	n := component(s)
	if n == len(s) {
		return n
	}
	return n + 1 + component(s[n+1:])
}

func component(s string) int {
	if i := strings.IndexAny(s, `\/`); i >= 0 {
		return i
	}
	return len(s)
}

// trimSeparators drops trailing separators, which would make the system
// follow a link at the end of the path, and keeps a root as it is.
func trimSeparators(p string) string {
	v := p[:volumeLen(p)]
	rest := strings.TrimRight(p[len(v):], `\/`)
	if rest == "" && len(p) > len(v) {
		return v + `\`
	}
	return v + rest
}

func checkRemovable(p string) error {
	for _, q := range []string{p, absolute(p)} {
		v := q[:volumeLen(q)]
		rest := q[len(v):]
		if strings.Trim(rest, `\/`) == "" {
			return newError(Invalid, "refusing to remove a root: "+p)
		}
		if len(v) == 2 && v[1] == ':' && !isSep(rest[0]) {
			return newError(Invalid, "refusing to remove a path relative to a drive's current directory: "+p)
		}
		t := strings.TrimRight(rest, `\/`)
		base := t[strings.LastIndexAny(t, `\/`)+1:]
		if base == "." || base == ".." {
			return newError(Invalid, "refusing to remove a path that ends in . or ..: "+p)
		}
	}
	return nil
}

func absolute(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

// winPath is p as CreateFile takes it: absolute, with backslashes, and with
// the \\?\ prefix when it is long enough to need one. Windows resolves . and
// .. by name before it looks at the disk, so cleaning first changes nothing.
func winPath(p string) string {
	a := absolute(p)
	if len(a) < 248 || strings.HasPrefix(a, `\\?\`) || strings.HasPrefix(a, `\\.\`) {
		return a
	}
	if strings.HasPrefix(a, `\\`) {
		return `\\?\UNC\` + a[2:]
	}
	return `\\?\` + a
}

func sysCode(err error) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return Other
	}
	switch errno {
	case windows.ERROR_FILE_NOT_FOUND, windows.ERROR_PATH_NOT_FOUND, windows.ERROR_BAD_NETPATH,
		windows.ERROR_BAD_NET_NAME, windows.ERROR_INVALID_DRIVE:
		return NotFound
	case windows.ERROR_ALREADY_EXISTS, windows.ERROR_FILE_EXISTS, syscall.EEXIST:
		return Exists
	case windows.ERROR_ACCESS_DENIED, windows.ERROR_WRITE_PROTECT, windows.ERROR_PRIVILEGE_NOT_HELD, syscall.EACCES, syscall.EPERM:
		return Permission
	case windows.ERROR_SHARING_VIOLATION, windows.ERROR_LOCK_VIOLATION, windows.ERROR_BUSY:
		return Busy
	case windows.ERROR_DIR_NOT_EMPTY, syscall.ENOTEMPTY:
		return NotEmpty
	case windows.ERROR_DIRECTORY:
		return NotDir
	case windows.ERROR_DIRECTORY_NOT_SUPPORTED, syscall.EISDIR:
		return IsDir
	case windows.ERROR_NOT_SUPPORTED, windows.ERROR_INVALID_FUNCTION, windows.ERROR_CALL_NOT_IMPLEMENTED, syscall.EWINDOWS:
		return Unsupported
	case windows.ERROR_INVALID_NAME, windows.ERROR_INVALID_PARAMETER, windows.ERROR_FILENAME_EXCED_RANGE, syscall.EINVAL:
		return Invalid
	}
	return Other
}

const shareAll = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE

// open opens p itself (with OPEN_REPARSE_POINT) or what it leads to.
func open(op, p string, access uint32, nofollow bool) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(winPath(p))
	if err != nil {
		return 0, &os.PathError{Op: op, Path: p, Err: err}
	}
	flags := uint32(windows.FILE_FLAG_BACKUP_SEMANTICS)
	if nofollow {
		flags |= windows.FILE_FLAG_OPEN_REPARSE_POINT
	}
	h, err := windows.CreateFile(name, access, shareAll, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return 0, &os.PathError{Op: op, Path: p, Err: err}
	}
	return h, nil
}

// openAt opens name in the directory parent, never following a link at name:
// the directory is the handle, not a path that could be swapped meanwhile.
func openAt(parent windows.Handle, name, display string, access uint32) (windows.Handle, error) {
	return openRel(parent, name, display, access, windows.FILE_OPEN_REPARSE_POINT)
}

// openRel opens name in the directory parent with the given extra options.
func openRel(parent windows.Handle, name, display string, access, options uint32) (windows.Handle, error) {
	us, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, &os.PathError{Op: "open", Path: display, Err: err}
	}
	oa := windows.OBJECT_ATTRIBUTES{RootDirectory: parent, ObjectName: us}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var h windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&h, access|windows.SYNCHRONIZE, &oa, &iosb, nil, 0, shareAll, windows.FILE_OPEN,
		options|windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_OPEN_FOR_BACKUP_INTENT, 0, 0)
	if err != nil {
		var st windows.NTStatus
		if errors.As(err, &st) {
			err = st.Errno()
		}
		return 0, &os.PathError{Op: "open", Path: display, Err: err}
	}
	return h, nil
}

type info struct {
	attrs uint32
	tag   uint32
	size  int64
	mtime int64
}

func (i info) isLink() bool {
	return i.attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 &&
		(i.tag == windows.IO_REPARSE_TAG_SYMLINK || i.tag == windows.IO_REPARSE_TAG_MOUNT_POINT)
}

// ioReparseTagAFUnix marks a Unix domain socket.
const ioReparseTagAFUnix = 0x80000023

// typeName is what the protocol calls an object with these attributes.
// Reparse points that aren't links (OneDrive placeholders, deduplicated files)
// are the file or directory they present.
func typeName(attrs, tag uint32) string {
	reparse := attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
	switch {
	case reparse && (tag == windows.IO_REPARSE_TAG_SYMLINK || tag == windows.IO_REPARSE_TAG_MOUNT_POINT):
		return TypeLink
	case reparse && tag == ioReparseTagAFUnix:
		return TypeOth
	case attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0:
		return TypeDir
	}
	return TypeFile
}

type attributeTagInfo struct {
	FileAttributes uint32
	ReparseTag     uint32
}

func handleInfo(h windows.Handle, display string) (info, error) {
	var d windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &d); err != nil {
		return info{}, &os.PathError{Op: "stat", Path: display, Err: err}
	}
	i := info{
		attrs: d.FileAttributes,
		size:  int64(d.FileSizeHigh)<<32 | int64(d.FileSizeLow),
		mtime: d.LastWriteTime.Nanoseconds() / 1e9,
	}
	if i.attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		var t attributeTagInfo
		if err := windows.GetFileInformationByHandleEx(h, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&t)), uint32(unsafe.Sizeof(t))); err != nil {
			return info{}, &os.PathError{Op: "stat", Path: display, Err: err}
		}
		i.tag = t.ReparseTag
	}
	return i, nil
}

func statPath(p string, follow bool) (Stat, error) {
	h, err := open("stat", p, windows.FILE_READ_ATTRIBUTES, !follow)
	if err != nil {
		return Stat{}, err
	}
	defer windows.CloseHandle(h)
	if t, err := windows.GetFileType(h); err == nil && t != windows.FILE_TYPE_DISK {
		return Stat{Type: TypeOth}, nil
	}
	i, err := handleInfo(h, p)
	if err != nil {
		return Stat{}, err
	}
	return Stat{Type: typeName(i.attrs, i.tag), Size: i.size, MTime: i.mtime}, nil
}

// fileFullDirInfo is FILE_FULL_DIR_INFO up to the start of its name.
type fileFullDirInfo struct {
	NextEntryOffset uint32
	FileIndex       uint32
	CreationTime    int64
	LastAccessTime  int64
	LastWriteTime   int64
	ChangeTime      int64
	EndOfFile       int64
	AllocationSize  int64
	FileAttributes  uint32
	FileNameLength  uint32
	EaSize          uint32 // the reparse tag, for a reparse point
}

const fileNameOffset = 68

type dirEnt struct {
	name  string
	attrs uint32
	tag   uint32
}

// readDir reads every entry of the directory h, from the start. Any error is
// an error for the whole listing.
func readDir(h windows.Handle, display string) ([]dirEnt, error) {
	buf := make([]uint64, 8192) // 64 KiB, aligned as the call needs
	class := uint32(windows.FileFullDirectoryRestartInfo)
	var out []dirEnt
	for {
		err := windows.GetFileInformationByHandleEx(h, class, (*byte)(unsafe.Pointer(&buf[0])), uint32(len(buf)*8))
		if err == windows.ERROR_NO_MORE_FILES {
			return out, nil
		}
		if err != nil {
			return nil, &os.PathError{Op: "readdir", Path: display, Err: err}
		}
		class = windows.FileFullDirectoryInfo
		bytes := unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), len(buf)*8)
		off := uint32(0)
		for {
			e := (*fileFullDirInfo)(unsafe.Pointer(&bytes[off]))
			n := e.FileNameLength / 2
			name := unsafe.Slice((*uint16)(unsafe.Pointer(&bytes[off+fileNameOffset])), n)
			s := syscall.UTF16ToString(name)
			if s != "." && s != ".." {
				d := dirEnt{name: s, attrs: e.FileAttributes}
				if d.attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
					d.tag = e.EaSize
				}
				out = append(out, d)
			}
			if e.NextEntryOffset == 0 {
				break
			}
			off += e.NextEntryOffset
		}
	}
}

func list(dir string, follow bool) ([]Entry, error) {
	h, err := open("open", dir, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE, !follow)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	i, err := handleInfo(h, dir)
	if err != nil {
		return nil, err
	}
	// Without follow the handle is on dir itself: a link or junction there
	// isn't a directory to list.
	if i.attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || i.isLink() {
		return nil, &os.PathError{Op: "readdir", Path: dir, Err: windows.ERROR_DIRECTORY}
	}
	ents, err := readDir(h, dir)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(ents))
	for _, e := range ents {
		ent := Entry{Name: e.name, Type: typeName(e.attrs, e.tag)}
		if ent.Type == TypeLink {
			ent.Target = linkTarget(h, e.name, filepath.Join(dir, e.name))
		}
		out = append(out, ent)
	}
	return out, nil
}

// linkTarget follows the link name in the directory dir. It is opened relative
// to the directory's handle: by path, a name that ends in a dot would name
// another file.
// RegularHandle reports whether h is open on a regular file: not a directory,
// not a symbolic link or junction, not a device. The lock uses it.
func RegularHandle(h windows.Handle, p string) (bool, error) {
	if t, err := windows.GetFileType(h); err != nil || t != windows.FILE_TYPE_DISK {
		return false, err
	}
	i, err := handleInfo(h, p)
	if err != nil {
		return false, err
	}
	return !i.isLink() && i.attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 && typeName(i.attrs, i.tag) == TypeFile, nil
}

func linkTarget(dir windows.Handle, name, p string) string {
	h, err := openRel(dir, name, p, windows.FILE_READ_ATTRIBUTES, 0)
	if err != nil {
		if sysCode(err) == NotFound {
			return "missing"
		}
		return "unknown"
	}
	defer windows.CloseHandle(h)
	i, err := handleInfo(h, p)
	if err != nil {
		return "unknown"
	}
	return typeName(i.attrs, i.tag)
}

type fileDispositionInfoEx struct {
	Flags uint32
}

type fileDispositionInfo struct {
	DeleteFile bool
}

type fileBasicInfo struct {
	CreationTime   int64
	LastAccessTime int64
	LastWriteTime  int64
	ChangeTime     int64
	FileAttributes uint32
	_              uint32
}

// markDelete deletes what h is open on: the check that h is what should go
// and the deletion work on the same object, so nothing can be swapped in
// between. Read-only files go too (git's objects are read-only).
func markDelete(h windows.Handle, i info, display string) error {
	ex := fileDispositionInfoEx{Flags: windows.FILE_DISPOSITION_DELETE | windows.FILE_DISPOSITION_POSIX_SEMANTICS |
		windows.FILE_DISPOSITION_IGNORE_READONLY_ATTRIBUTE}
	err := windows.SetFileInformationByHandle(h, windows.FileDispositionInfoEx, (*byte)(unsafe.Pointer(&ex)), uint32(unsafe.Sizeof(ex)))
	if err == nil {
		return nil
	}
	// Before Windows 10 1709, and on filesystems such as FAT, there is only
	// the plain disposition, which refuses read-only files.
	if err != windows.ERROR_INVALID_PARAMETER && err != windows.ERROR_NOT_SUPPORTED && err != windows.ERROR_INVALID_FUNCTION {
		return &os.PathError{Op: "remove", Path: display, Err: err}
	}
	if i.attrs&windows.FILE_ATTRIBUTE_READONLY != 0 {
		b := fileBasicInfo{FileAttributes: i.attrs &^ windows.FILE_ATTRIBUTE_READONLY}
		if b.FileAttributes == 0 {
			b.FileAttributes = windows.FILE_ATTRIBUTE_NORMAL
		}
		if err := windows.SetFileInformationByHandle(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&b)), uint32(unsafe.Sizeof(b))); err != nil {
			return &os.PathError{Op: "chmod", Path: display, Err: err}
		}
	}
	d := fileDispositionInfo{DeleteFile: true}
	if err := windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, (*byte)(unsafe.Pointer(&d)), uint32(unsafe.Sizeof(d))); err != nil {
		return &os.PathError{Op: "remove", Path: display, Err: err}
	}
	return nil
}

func rmdir(p string) error {
	h, err := open("rmdir", p, windows.DELETE|windows.FILE_READ_ATTRIBUTES|windows.FILE_WRITE_ATTRIBUTES, true)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	i, err := handleInfo(h, p)
	if err != nil {
		return err
	}
	if i.isLink() || i.attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return &os.PathError{Op: "rmdir", Path: p, Err: windows.ERROR_DIRECTORY}
	}
	return markDelete(h, i, p)
}

const removeAccess = windows.DELETE | windows.FILE_LIST_DIRECTORY | windows.FILE_READ_ATTRIBUTES |
	windows.FILE_WRITE_ATTRIBUTES | windows.SYNCHRONIZE

// retries is how often a directory is emptied again when something new
// appears in it meanwhile. More than that is an error, not a loop.
const retries = 3

// removeAll removes p without ever going through a link or junction: p is
// opened as itself, and everything below it is opened by name relative to
// its directory's handle, as itself, so a link anywhere is deleted as a link.
func removeAll(p string) error {
	h, err := open("remove", p, removeAccess, true)
	if err != nil {
		if sysCode(err) == NotFound {
			return nil
		}
		return err
	}
	defer windows.CloseHandle(h)
	return removeHandle(h, p)
}

func removeHandle(h windows.Handle, display string) error {
	i, err := handleInfo(h, display)
	if err != nil {
		return err
	}
	if i.isLink() || i.attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return markDelete(h, i, display)
	}
	for try := 0; ; try++ {
		ents, err := readDir(h, display)
		if err != nil {
			return err
		}
		// Like rm -rf, an entry that can't be removed (say a file another
		// program holds open) doesn't stop its siblings. The directory then
		// stays, and the first error is the answer.
		var first error
		for _, e := range ents {
			child := display + `\` + e.name
			ch, err := openAt(h, e.name, child, removeAccess)
			if err == nil {
				err = removeHandle(ch, child)
				windows.CloseHandle(ch)
			}
			if err != nil && sysCode(err) != NotFound && first == nil {
				first = err
			}
		}
		if first != nil {
			return first
		}
		err = markDelete(h, i, display)
		if err == nil || try == retries || sysCode(err) != NotEmpty {
			return err
		}
	}
}

func renameNoReplace(from, to string) error {
	f, err := windows.UTF16PtrFromString(winPath(from))
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	t, err := windows.UTF16PtrFromString(winPath(to))
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	// No MOVEFILE_REPLACE_EXISTING, so Windows refuses a name that is taken;
	// no MOVEFILE_COPY_ALLOWED, so it is one rename or nothing.
	if err := windows.MoveFileEx(f, t, 0); err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}
