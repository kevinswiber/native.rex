// Command install builds clutch-native for this machine and puts it where
// clutch.rex looks for it:
//
//	go run ./cmd/install [--dir DIR]
//
// It replaces a program that is running without disturbing it, leaves an
// identical one alone, and prints the installed path.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kevinswiber/native.rex/internal/wire"
)

const module = "github.com/kevinswiber/native.rex"

func main() {
	dir := flag.String("dir", "", "where to put the program (default <data>/clutch-native/v1)")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	root, err := moduleRoot()
	if err == nil {
		var target string
		target, err = install(root, *dir)
		if err == nil {
			fmt.Println(target)
			return
		}
	}
	fmt.Fprintln(os.Stderr, "install:", err)
	os.Exit(1)
}

// moduleRoot finds this checkout from the working directory, where `go run
// ./cmd/install` runs.
func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil {
			first, _, _ := strings.Cut(string(data), "\n")
			if strings.TrimSpace(first) == "module "+module {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("run this inside the native.rex checkout")
		}
		dir = parent
	}
}

// defaultDir is <data>/clutch-native/v1, <data> being Rex's data directory.
func defaultDir() (string, error) {
	data := os.Getenv("REX_DATA_DIR")
	if data == "" {
		if x := os.Getenv("XDG_DATA_HOME"); x != "" {
			data = filepath.Join(x, "rex")
		}
	}
	if data == "" && runtime.GOOS == "windows" {
		if l := os.Getenv("LOCALAPPDATA"); l != "" {
			data = filepath.Join(l, "rex")
		}
	}
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		data = filepath.Join(home, ".local", "share", "rex")
	}
	return filepath.Join(data, "clutch-native", "v1"), nil
}

func exeName() string {
	if runtime.GOOS == "windows" {
		return "clutch-native.exe"
	}
	return "clutch-native"
}

// install builds the program from the checkout at root into dir and returns
// the installed path.
func install(root, dir string) (string, error) {
	if dir == "" {
		var err error
		if dir, err = defaultDir(); err != nil {
			return "", err
		}
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return "", err
	}
	target := filepath.Join(dir, exeName())

	// Built beside the target, so that putting it in place is a rename.
	f, err := os.CreateTemp(dir, ".clutch-native-new-*"+filepath.Ext(exeName()))
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	f.Close()
	defer os.Remove(tmp)

	if err := build(root, tmp); err != nil {
		return "", err
	}
	if err := check(tmp); err != nil {
		return "", fmt.Errorf("the program just built doesn't work: %w", err)
	}
	if usable(target) {
		// An installed file that can't be read (mode 0111, say) is replaced.
		old, oerr := os.ReadFile(target)
		built, err := os.ReadFile(tmp)
		if err != nil {
			return "", err
		}
		if oerr == nil && bytes.Equal(old, built) {
			cleanAsides(dir)
			return target, nil
		}
	}
	if err := replace(tmp, target); err != nil {
		return "", err
	}
	cleanAsides(dir)
	return target, nil
}

func build(root, out string) error {
	ldflags := "-s -w"
	if runtime.GOOS == "windows" {
		// A GUI program: Windows opens no console for it, even for a moment.
		// Its standard handles still work when they are pipes.
		ldflags += " -H windowsgui"
	}
	goTool := "go"
	if p := filepath.Join(runtime.GOROOT(), "bin", "go"+filepath.Ext(exeName())); fileExists(p) {
		goTool = p
	}
	cmd := exec.Command(goTool, "build", "-trimpath", "-buildvcs=false", "-ldflags", ldflags, "-o", out, "./cmd/clutch-native")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build: %w", err)
	}
	return os.Chmod(out, 0o755)
}

// usable: the installed file is a regular file (not a link) that can run, so
// identical bytes are enough to leave it alone.
func usable(p string) bool {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || fi.Mode().Perm()&0o111 == 0o111
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// check asks the program for hello, as clutch.rex will.
func check(program string) error {
	cmd := exec.Command(program, "serve")
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		if err := wire.WriteMessage(in, []byte("hello"), []byte("1")); err != nil {
			done <- err
			return
		}
		body, err := wire.ReadMessage(bufio.NewReader(out))
		if err != nil {
			done <- err
			return
		}
		fields, err := wire.Fields(body)
		if err != nil {
			done <- err
			return
		}
		if len(fields) < 4 || string(fields[0]) != "ok" || string(fields[1]) != "clutch-native" || string(fields[2]) != "1" {
			done <- fmt.Errorf("unexpected answer to hello: %q", fields)
			return
		}
		done <- nil
	}()
	select {
	case err = <-done:
	case <-time.After(10 * time.Second):
		err = errors.New("no answer to hello in 10 seconds")
	}
	in.Close()
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}
	_, _ = io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
