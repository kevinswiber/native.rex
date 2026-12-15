package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const asidePrefix = ".clutch-native-old-"

// replace puts the new program in place. Windows doesn't let a running
// program be overwritten or deleted, but it can be renamed: the old one goes
// aside, the new one in, and the old one back if that fails.
func replace(tmp, target string) error {
	if _, err := os.Lstat(target); os.IsNotExist(err) {
		return os.Rename(tmp, target)
	}
	f, err := os.CreateTemp(filepath.Dir(target), asidePrefix+"*.exe")
	if err != nil {
		return err
	}
	aside := f.Name()
	f.Close()
	if err := os.Rename(target, aside); err != nil {
		os.Remove(aside)
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		if rerr := os.Rename(aside, target); rerr != nil {
			return fmt.Errorf("%w; and putting the old program back failed: %v (it is at %s)", err, rerr, aside)
		}
		return err
	}
	return nil
}

// cleanAsides removes old programs set aside earlier. One that still runs
// can't be removed yet; a later install tries again.
func cleanAsides(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), asidePrefix) && strings.HasSuffix(e.Name(), ".exe") {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
