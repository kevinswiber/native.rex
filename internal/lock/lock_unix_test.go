//go:build unix

package lock

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The scripts below are oplock.lua's, as they are there.

const holdScript = `
use Fcntl qw(:flock);
my ($path, $id) = @ARGV;
$| = 1;
open(my $fh, ">>", $path) or do { print "error $!\n"; exit 2 };
my $got = 0;
for (1 .. 5) {
  if (flock($fh, LOCK_EX | LOCK_NB)) { $got = 1; last }
  select(undef, undef, undef, 0.01);
}
if (!$got) { print "busy\n"; exit 75 }
truncate($fh, 0);
my $old = select($fh); $| = 1; select($old);
print $fh "$id $$\n";
print "ok $$\n";
close(STDOUT);
1 while sysread(STDIN, my $buf, 4096);
exit 0;
`

const probeScript = `
use Fcntl qw(:flock);
open(my $fh, "<", $ARGV[0]) or exit 0;
exit(flock($fh, LOCK_SH | LOCK_NB) ? 0 : 75);
`

const holdCmd = `printf "%s %s\n" "$1" "$$" >"$2" || exit 2; echo "ok $$"; exec cat >/dev/null`

const wrapScript = `
PATH=/usr/bin:/bin:$PATH
f=$1 id=$2 tool=$3 bin=$4 busy=$5
: >>"$f" || { echo "error cannot open $f"; exit 2; }
i=0
while :; do
  if [ "$tool" = flock ]; then
    "$bin" -n "$f" /bin/sh -c "$6" sh "$id" "$f"
  else
    "$bin" -k -s -t 0 "$f" /bin/sh -c "$6" sh "$id" "$f"
  fi
  c=$?
  [ "$c" -eq "$busy" ] || exit "$c"
  i=$((i + 1))
  if [ "$i" -ge 5 ]; then echo busy; exit 75; fi
  sleep 0.01
done
`

type tool struct {
	name string
	busy string // the tool's own busy status
	bin  string
}

func findTool(name string) string {
	for _, dir := range []string{"/usr/bin", "/bin", "/usr/local/bin", "/opt/homebrew/bin", "/usr/sbin", "/sbin"} {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func tools(t *testing.T) []tool {
	var ts []tool
	for _, tl := range []tool{{name: "flock", busy: "1"}, {name: "lockf", busy: "75"}, {name: "perl", busy: "75"}} {
		if tl.bin = findTool(tl.name); tl.bin != "" {
			ts = append(ts, tl)
		}
	}
	if len(ts) == 0 {
		t.Skip("none of flock, lockf, perl is installed")
	}
	return ts
}

func (tl tool) holdArgv(path, id string) []string {
	if tl.name == "perl" {
		return []string{tl.bin, "-e", holdScript, path, id}
	}
	return []string{"/bin/sh", "-c", wrapScript, "sh", path, id, tl.name, tl.bin, tl.busy, holdCmd}
}

func (tl tool) probeArgv(path string) []string {
	switch tl.name {
	case "flock":
		return []string{tl.bin, "-n", "-s", path, "/bin/sh", "-c", "exit 0"}
	case "lockf":
		return []string{tl.bin, "-k", "-s", "-t", "0", path, "/bin/sh", "-c", "exit 0"}
	}
	return []string{tl.bin, "-e", probeScript, path}
}

// probeBusy runs the tool's probe as oplock.lua does: busy is the tool's
// busy status.
func (tl tool) probeBusy(t *testing.T, path string) bool {
	argv := tl.probeArgv(path)
	err := exec.Command(argv[0], argv[1:]...).Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return false
	case errors.As(err, &ee) && ee.ExitCode() == map[string]int{"flock": 1, "lockf": 75, "perl": 75}[tl.name]:
		return true
	}
	t.Fatalf("%s probe: %v", tl.name, err)
	return false
}

type holder struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	line string
}

func startHold(t *testing.T, argv []string) *holder {
	t.Helper()
	cmd := exec.Command(argv[0], argv[1:]...)
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	return &holder{cmd: cmd, in: in, line: strings.TrimSpace(line)}
}

func (h *holder) release() {
	h.in.Close()
	h.cmd.Wait()
}

func TestAgainstOplockTools(t *testing.T) {
	for _, tl := range tools(t) {
		t.Run(tl.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), ".oplock")

			// The tool holds it: we can't take it, and we see it held.
			h := startHold(t, tl.holdArgv(p, "tool-id"))
			if !strings.HasPrefix(h.line, "ok ") {
				t.Fatalf("%s: %q", tl.name, h.line)
			}
			content, _ := os.ReadFile(p)
			if _, err := Acquire(p, "ours"); !errors.Is(err, ErrBusy) {
				t.Fatalf("acquire while %s holds: %v", tl.name, err)
			}
			if held, err := Held(p); err != nil || !held {
				t.Fatalf("held while %s holds: %v %v", tl.name, held, err)
			}
			if now, _ := os.ReadFile(p); string(now) != string(content) {
				t.Fatalf("the file changed: %q -> %q", content, now)
			}
			h.release()

			// We hold it: the tool can't take it, and its probe sees it held.
			l, err := Acquire(p, "ours")
			if err != nil {
				t.Fatal(err)
			}
			h = startHold(t, tl.holdArgv(p, "tool-id"))
			if h.line != "busy" {
				t.Fatalf("%s took the lock we hold: %q", tl.name, h.line)
			}
			h.release()
			if code := h.cmd.ProcessState.ExitCode(); code != 75 {
				t.Fatalf("%s said busy with status %d", tl.name, code)
			}
			if !tl.probeBusy(t, p) {
				t.Fatalf("%s's probe doesn't see our lock", tl.name)
			}
			l.Release()
			if tl.probeBusy(t, p) {
				t.Fatalf("%s's probe sees a lock after release", tl.name)
			}
		})
	}
}
