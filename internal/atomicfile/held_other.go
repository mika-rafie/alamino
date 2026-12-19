//go:build !windows

package atomicfile

// held is false on systems that move and remove a file another handle
// holds open.
func held(error) bool { return false }
