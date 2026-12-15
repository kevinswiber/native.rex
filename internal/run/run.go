// Package run is the run mode: start a program detached from any console,
// with its output in a log, and record its process ID and exit status.
package run

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// CannotStart is the exit status, and the recorded one, when the program
// can't be started: what a shell says for a command it can't run.
const CannotStart = 127

// usageStatus is the exit status for a command line run can't read.
const usageStatus = 2

// maxDelay keeps a mistaken delay from parking a run for days.
const maxDelay = 24 * time.Hour

type files struct {
	log, pid, exit string
}

// Main runs `run [--delay-ms N] -- PROGRAM [ARG...]` (args without "run") and
// returns the exit status.
func Main(args []string) int {
	f := files{log: os.Getenv("CLUTCH_JOB_LOG"), pid: os.Getenv("CLUTCH_JOB_PID"), exit: os.Getenv("CLUTCH_JOB_EXIT")}
	delay, argv, err := parse(args)
	if err != nil {
		// Recorded like a failed start, so the run doesn't wait for an exit
		// status that never comes.
		f.fail(nil, "clutch-native run: "+err.Error(), usageStatus)
		return usageStatus
	}
	time.Sleep(delay)

	out, err := openLog(f.log)
	if err != nil {
		f.fail(nil, "clutch-native run: "+err.Error(), CannotStart)
		return CannotStart
	}
	defer out.Close()
	in, err := os.Open(os.DevNull)
	if err != nil {
		f.fail(out, "clutch-native run: "+err.Error(), CannotStart)
		return CannotStart
	}
	defer in.Close()

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, out
	noConsole(cmd)
	if err := cmd.Start(); err != nil {
		f.fail(out, "clutch-native run: "+err.Error(), CannotStart)
		return CannotStart
	}
	if f.pid != "" {
		_ = os.WriteFile(f.pid, []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o666)
	}
	err = cmd.Wait()
	status := 0
	if err != nil {
		status = exitStatus(cmd.ProcessState)
		if cmd.ProcessState == nil {
			fmt.Fprintf(out, "clutch-native run: %v\n", err)
		}
	}
	f.record(status)
	return status
}

func parse(args []string) (time.Duration, []string, error) {
	var delay time.Duration
	if len(args) >= 2 && args[0] == "--delay-ms" {
		ms := args[1]
		n, err := strconv.ParseUint(ms, 10, 32)
		if err != nil || strings.TrimLeft(ms, "0123456789") != "" {
			return 0, nil, fmt.Errorf("--delay-ms takes a number of milliseconds, not %q", ms)
		}
		delay = time.Duration(n) * time.Millisecond
		if delay > maxDelay {
			return 0, nil, fmt.Errorf("--delay-ms %s is more than a day", ms)
		}
		args = args[2:]
	}
	if len(args) < 2 || args[0] != "--" || args[1] == "" {
		return 0, nil, fmt.Errorf("usage: run [--delay-ms N] -- PROGRAM [ARG...]")
	}
	return delay, args[1:], nil
}

// openLog opens the log for both streams, emptied first like the shell's
// redirection the Lua launcher uses. Without a log the output is discarded.
func openLog(path string) (*os.File, error) {
	if path == "" {
		return os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	}
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
}

// fail records a run that never started: the reason in the log, the status
// in the exit file.
func (f files) fail(out *os.File, msg string, status int) {
	fmt.Fprintln(os.Stderr, msg)
	if out == nil && f.log != "" {
		if lf, err := os.OpenFile(f.log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o666); err == nil {
			out = lf
			defer lf.Close()
		}
	}
	if out != nil {
		fmt.Fprintln(out, msg)
	}
	f.record(status)
}

func (f files) record(status int) {
	if f.exit != "" {
		_ = os.WriteFile(f.exit, []byte(strconv.Itoa(status)+"\n"), 0o666)
	}
}
