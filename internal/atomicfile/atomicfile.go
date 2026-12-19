// Package atomicfile moves a file written whole over the one it replaces.
package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"time"
)

// patience is how long Replace keeps trying on Windows while another
// handle holds the file it replaces.
const patience = 5 * time.Second

// Replace moves the file at next over the file at path, so a reader sees
// the old file or the new one and never half of one.
//
// On Windows a file that another handle has open cannot be replaced, and
// the programs read the files they replace (a status read while a setup
// writes its record, a shell reading a script), each for a moment. There
// Replace tries again until the reader is done, for a few seconds at most.
// next is removed when it could not be moved.
func Replace(next, path string) error {
	err := os.Rename(next, path)
	if runtime.GOOS == "windows" {
		for deadline := time.Now().Add(patience); errors.Is(err, fs.ErrPermission) && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
			err = os.Rename(next, path)
		}
	}
	if err != nil {
		os.Remove(next)
	}
	return err
}
