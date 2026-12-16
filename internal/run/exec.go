package run

import (
	"fmt"
	"os"
)

// Exec runs `exec -- PROGRAM [ARG...]` (args without "exec"): the program
// gets this one's standard streams, directory and environment, and no console
// window. It returns the exit status.
//
// Unlike a run it belongs to whoever waits for it, who may kill the helper
// (a timeout). On Windows that ends the program and everything it started. On
// Unix the helper has become the program, so it is as if the caller had started
// the program itself: what that started isn't reached.
func Exec(args []string) int {
	if len(args) < 2 || args[0] != "--" || args[1] == "" {
		fmt.Fprintln(os.Stderr, "clutch-native exec: usage: exec -- PROGRAM [ARG...]")
		return usageStatus
	}
	status, err := passThrough(args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "clutch-native exec: "+err.Error())
		return CannotStart
	}
	return status
}
