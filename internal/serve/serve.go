// Package serve answers protocol requests read from standard input.
package serve

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"sort"
	"strconv"

	"github.com/kevinswiber/native.rex/internal/fsops"
	"github.com/kevinswiber/native.rex/internal/lock"
	"github.com/kevinswiber/native.rex/internal/proc"
	"github.com/kevinswiber/native.rex/internal/version"
	"github.com/kevinswiber/native.rex/internal/wire"
)

// Protocol is the protocol version this helper speaks.
const Protocol = "1"

type handler struct {
	nargs int // -1: any number
	run   func(args []string) ([]string, error)
}

var ops = map[string]handler{
	"fs.stat":     {nargs: 2, run: fsStat},
	"fs.list":     {nargs: 2, run: fsList},
	"fs.mkdir":    {nargs: 1, run: func(a []string) ([]string, error) { return nil, fsops.Mkdir(a[0]) }},
	"fs.mkdirs":   {nargs: 1, run: func(a []string) ([]string, error) { return nil, fsops.Mkdirs(a[0]) }},
	"fs.rmdir":    {nargs: 1, run: func(a []string) ([]string, error) { return nil, fsops.Rmdir(a[0]) }},
	"fs.remove":   {nargs: 1, run: func(a []string) ([]string, error) { return nil, fsops.Remove(a[0]) }},
	"fs.rename":   {nargs: 3, run: fsRename},
	"fs.link":     {nargs: 2, run: func(a []string) ([]string, error) { return nil, fsops.Link(a[0], a[1]) }},
	"hash.sha256": {nargs: 1, run: hashSHA256},
	"proc.which":  {nargs: -1, run: func(a []string) ([]string, error) { return []string{proc.Which(a)}, nil }},
	"proc.parent": {nargs: 0, run: func([]string) ([]string, error) { return []string{strconv.Itoa(proc.Parent())}, nil }},
	"proc.alive":  {nargs: 1, run: procAlive},
	"lock.held":   {nargs: 1, run: lockHeld},
}

// Modes are named in hello's answer beside the operations.
var modes = []string{"lock", "run", "exec"}

func invalid(format string, a ...any) error {
	return &fsops.Error{Code: fsops.Invalid, Msg: fmt.Sprintf(format, a...)}
}

func followArg(op, s string) (bool, error) {
	switch s {
	case "follow":
		return true, nil
	case "nofollow":
		return false, nil
	}
	return false, invalid("%s takes follow or nofollow, not %q", op, s)
}

func fsStat(a []string) ([]string, error) {
	follow, err := followArg("fs.stat", a[1])
	if err != nil {
		return nil, err
	}
	st, err := fsops.StatPath(a[0], follow)
	if err != nil {
		return nil, err
	}
	return []string{st.Type, strconv.FormatInt(st.Size, 10), strconv.FormatInt(st.MTime, 10)}, nil
}

func fsList(a []string) ([]string, error) {
	follow, err := followArg("fs.list", a[1])
	if err != nil {
		return nil, err
	}
	ents, err := fsops.List(a[0], follow)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, 3*len(ents))
	for _, e := range ents {
		out = append(out, e.Name, e.Type, e.Target)
	}
	return out, nil
}

func fsRename(a []string) ([]string, error) {
	if a[2] != "noreplace" {
		return nil, invalid("fs.rename only moves without replacing (noreplace), not %q", a[2])
	}
	return nil, fsops.Rename(a[0], a[1])
}

func hashSHA256(a []string) ([]string, error) {
	sum := sha256.Sum256([]byte(a[0]))
	return []string{hex.EncodeToString(sum[:])}, nil
}

func procAlive(a []string) ([]string, error) {
	pid, ok := proc.ParsePID(a[0])
	if !ok {
		return nil, invalid("not a process ID: %q", a[0])
	}
	return []string{proc.Alive(pid)}, nil
}

func lockHeld(a []string) ([]string, error) {
	held, err := lock.Held(a[0])
	if err != nil {
		return nil, err
	}
	if held {
		return []string{"yes"}, nil
	}
	return []string{"no"}, nil
}

func hello(a []string) ([]string, error) {
	if len(a) != 1 {
		return nil, invalid("hello takes the protocol version")
	}
	if a[0] != Protocol {
		return nil, &fsops.Error{Code: fsops.Unsupported, Msg: "this helper speaks protocol version " + Protocol + ", not " + a[0]}
	}
	names := make([]string, 0, len(ops)+len(modes))
	for name := range ops {
		names = append(names, name)
	}
	sort.Strings(names)
	names = append(names, modes...)
	return append([]string{"clutch-native", Protocol, version.Version}, names...), nil
}

// answer runs one request. A panic becomes an "other" error for this request
// alone; its trace goes to standard error, never to standard output.
func answer(fields [][]byte, errw io.Writer) (out []string, err error) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(errw, "clutch-native: panic: %v\n%s", r, debug.Stack())
			out, err = nil, &fsops.Error{Code: fsops.Other, Msg: fmt.Sprintf("internal error: %v", r)}
		}
	}()
	if len(fields) == 0 {
		return nil, invalid("a request needs an operation")
	}
	name := string(fields[0])
	args := make([]string, len(fields)-1)
	for i, f := range fields[1:] {
		args[i] = string(f)
	}
	if name == "hello" {
		return hello(args)
	}
	h, ok := ops[name]
	if !ok {
		return nil, &fsops.Error{Code: fsops.Unsupported, Msg: fmt.Sprintf("unknown operation %q", name)}
	}
	if h.nargs >= 0 && len(args) != h.nargs {
		return nil, invalid("%s takes %d arguments, not %d", name, h.nargs, len(args))
	}
	return h.run(args)
}

func reply(w io.Writer, out []string, err error) error {
	if err != nil {
		return wire.WriteMessage(w, []byte("error"), []byte(fsops.Code(err)), []byte(err.Error()))
	}
	fields := make([][]byte, 0, len(out)+1)
	fields = append(fields, []byte("ok"))
	for _, s := range out {
		fields = append(fields, []byte(s))
	}
	return wire.WriteMessage(w, fields...)
}

// Serve answers requests from r on w until r ends. It returns the process's
// exit status: 0 at a clean end, 1 when the framing broke or w failed.
func Serve(r io.Reader, w io.Writer, errw io.Writer) int {
	br := bufio.NewReaderSize(r, 64<<10)
	bw := bufio.NewWriterSize(w, 64<<10)
	for {
		body, err := wire.ReadMessage(br)
		if errors.Is(err, io.EOF) {
			return 0
		}
		if err != nil {
			fmt.Fprintf(errw, "clutch-native: %v\n", err)
			return 1
		}
		var out []string
		fields, ferr := wire.Fields(body)
		if ferr != nil {
			err = invalid("%v", ferr)
		} else {
			out, err = answer(fields, errw)
		}
		if err := reply(bw, out, err); err != nil {
			fmt.Fprintf(errw, "clutch-native: %v\n", err)
			return 1
		}
		if err := bw.Flush(); err != nil {
			fmt.Fprintf(errw, "clutch-native: %v\n", err)
			return 1
		}
	}
}
