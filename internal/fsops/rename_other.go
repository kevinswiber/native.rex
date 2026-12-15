//go:build unix && !linux && !darwin

package fsops

// renameNoReplace has no system call to stand on here, and a check followed
// by a rename could replace what appeared in between.
func renameNoReplace(from, to string) error {
	return &Error{Code: Unsupported, Msg: "rename without replacing isn't available on this system"}
}
