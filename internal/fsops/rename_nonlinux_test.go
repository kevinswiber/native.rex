//go:build !linux

package fsops

import "testing"

func hasNoReplace(t *testing.T, dir string) bool { return true }
