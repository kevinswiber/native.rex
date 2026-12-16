package serve

import (
	"bufio"
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/kevinswiber/native.rex/internal/wire"
)

func msg(fields ...string) []byte {
	var b bytes.Buffer
	bs := make([][]byte, len(fields))
	for i, f := range fields {
		bs[i] = []byte(f)
	}
	_ = wire.WriteMessage(&b, bs...)
	return b.Bytes()
}

func answers(t *testing.T, out []byte) [][]string {
	t.Helper()
	br := bufio.NewReader(bytes.NewReader(out))
	var all [][]string
	for {
		body, err := wire.ReadMessage(br)
		if err == io.EOF {
			return all
		}
		if err != nil {
			t.Fatalf("answers aren't framed: %v in %q", err, out)
		}
		fields, err := wire.Fields(body)
		if err != nil {
			t.Fatal(err)
		}
		a := make([]string, len(fields))
		for i, f := range fields {
			a[i] = string(f)
		}
		all = append(all, a)
	}
}

func run(t *testing.T, r io.Reader) ([][]string, int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Serve(r, &out, &errb)
	return answers(t, out.Bytes()), code, errb.String()
}

func TestHello(t *testing.T) {
	got, code, _ := run(t, bytes.NewReader(msg("hello", "1")))
	if code != 0 || len(got) != 1 {
		t.Fatalf("code %d, answers %q", code, got)
	}
	a := got[0]
	if a[0] != "ok" || a[1] != "clutch-native" || a[2] != "1" || a[3] == "" {
		t.Fatalf("hello: %q", a)
	}
	names := strings.Join(a[4:], " ")
	for _, want := range []string{"fs.stat", "fs.list", "fs.mkdir", "fs.mkdirs", "fs.rmdir", "fs.remove", "fs.rename",
		"fs.link", "hash.sha256", "proc.which", "proc.parent", "proc.alive", "lock.held", "lock", "run", "exec"} {
		if !strings.Contains(" "+names+" ", " "+want+" ") {
			t.Errorf("hello doesn't name %s: %q", want, names)
		}
	}
	got, _, _ = run(t, bytes.NewReader(msg("hello", "2")))
	if got[0][0] != "error" || got[0][1] != "unsupported" {
		t.Fatalf("hello 2: %q", got[0])
	}
}

func TestBadRequestsKeepServing(t *testing.T) {
	var in []byte
	in = append(in, []byte("0\n")...)            // a body with no fields
	in = append(in, []byte("3\nabc")...)         // a body that isn't fields
	in = append(in, msg("")...)                  // an empty operation
	in = append(in, msg("no.such")...)           // unknown
	in = append(in, msg("fs.stat", "/")...)      // too few arguments
	in = append(in, msg("fs.stat", "/", "x")...) // a wrong argument
	in = append(in, msg("fs.list", "/")...)
	in = append(in, msg("fs.list", "/", "x")...)
	in = append(in, msg("fs.rename", "a", "b", "replace")...)
	in = append(in, msg("proc.alive", "0")...)
	in = append(in, msg("proc.alive", "-5")...)
	in = append(in, msg("proc.alive", "+5")...)
	in = append(in, msg("proc.alive", "99999999999")...)
	in = append(in, msg("fs.stat", "a\x00b", "follow")...)
	in = append(in, msg("fs.stat", "", "follow")...)
	in = append(in, msg("hash.sha256", "abc")...)
	got, code, _ := run(t, bytes.NewReader(in))
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := []string{"invalid", "invalid", "unsupported", "unsupported", "invalid", "invalid", "invalid", "invalid", "invalid", "invalid",
		"invalid", "invalid", "invalid", "invalid", "invalid"}
	if len(got) != len(want)+1 {
		t.Fatalf("%d answers: %q", len(got), got)
	}
	for i, w := range want {
		if got[i][0] != "error" || got[i][1] != w || len(got[i]) != 3 {
			t.Errorf("request %d: %q, want error %s", i, got[i], w)
		}
	}
	last := got[len(got)-1]
	if last[0] != "ok" || last[1] != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("sha256: %q", last)
	}
}

func TestSplitAndJoinedWrites(t *testing.T) {
	in := append(msg("hash.sha256", "a\nb\x00\xff"), msg("hash.sha256", "")...)
	for _, r := range []io.Reader{iotest.OneByteReader(bytes.NewReader(in)), bytes.NewReader(in)} {
		got, code, _ := run(t, r)
		if code != 0 || len(got) != 2 || got[1][1] != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
			t.Fatalf("code %d, %q", code, got)
		}
	}
}

func TestBrokenFramingExits(t *testing.T) {
	in := append(msg("hash.sha256", ""), []byte("12x\n")...)
	in = append(in, msg("hash.sha256", "")...)
	got, code, stderr := run(t, bytes.NewReader(in))
	if code == 0 {
		t.Fatal("exit 0 after broken framing")
	}
	if len(got) != 1 {
		t.Fatalf("answers before the break: %q", got)
	}
	if stderr == "" {
		t.Error("nothing said on standard error")
	}
	_, code, _ = run(t, bytes.NewReader([]byte("10\nshort")))
	if code == 0 {
		t.Fatal("exit 0 for a message cut short")
	}
}

func TestPanicIsOther(t *testing.T) {
	ops["test.panic"] = handler{nargs: 0, run: func([]string) ([]string, error) { panic("boom\nwith a newline") }}
	defer delete(ops, "test.panic")
	in := append(msg("test.panic"), msg("hash.sha256", "")...)
	got, code, stderr := run(t, bytes.NewReader(in))
	if code != 0 || len(got) != 2 {
		t.Fatalf("code %d, %q", code, got)
	}
	if got[0][0] != "error" || got[0][1] != "other" {
		t.Fatalf("panic answer: %q", got[0])
	}
	if got[1][0] != "ok" {
		t.Fatalf("after the panic: %q", got[1])
	}
	if !strings.Contains(stderr, "boom") {
		t.Errorf("no trace on standard error: %q", stderr)
	}
}

func TestWhichEmpty(t *testing.T) {
	got, _, _ := run(t, bytes.NewReader(msg("proc.which")))
	if len(got[0]) != 2 || got[0][0] != "ok" || got[0][1] != "" {
		t.Fatalf("%q", got[0])
	}
}
