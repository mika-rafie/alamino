// Package atomicfile moves and removes files, and folders, that another
// handle may hold open for a moment, which Windows refuses while it does.
package atomicfile

import (
	"os"
	"time"
)

// patience is how long a move or a removal keeps trying on Windows while
// another handle holds a file it touches.
const patience = 5 * time.Second

// Replace moves the file at next over the file at path, so a reader sees
// the old file or the new one and never half of one. next is removed when
// it could not be moved.
//
// On Windows a file that another handle has open cannot be replaced, and
// the programs read the files they replace (a status read while a setup
// writes its record, a shell reading a script, git reading an exclude
// file), each for a moment. Replace tries again until the reader is done,
// for a few seconds at most.
func Replace(next, path string) error {
	err := Rename(next, path)
	if err != nil {
		os.Remove(next)
	}
	return err
}

// Rename moves a file to another name, as os.Rename does, and on Windows
// tries again for a few seconds while another handle holds either file.
// The file is left where it was when it could not be moved.
func Rename(from, to string) error {
	return patiently(func() error { return os.Rename(from, to) })
}

// Remove removes a file, as os.Remove does, and on Windows tries again for
// a few seconds while another handle holds it.
func Remove(path string) error {
	return patiently(func() error { return os.Remove(path) })
}

// RemoveAll removes a folder with everything in it, as os.RemoveAll does,
// and on Windows tries again for a few seconds while another handle holds
// a file in it, as a process killed in it can for a moment.
func RemoveAll(path string) error {
	return patiently(func() error { return os.RemoveAll(path) })
}

// patiently runs do until it succeeds, fails for a reason other than a file
// held open, or the patience runs out.
func patiently(do func() error) error {
	err := do()
	for deadline := time.Now().Add(patience); held(err) && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
		err = do()
	}
	return err
}
