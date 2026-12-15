//go:build !windows

package main

import "os"

// replace renames the new program over the old one in one step. A program
// that is running keeps its own copy, and the path is never missing.
func replace(tmp, target string) error {
	return os.Rename(tmp, target)
}

func cleanAsides(string) {}
