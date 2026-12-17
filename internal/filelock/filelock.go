// Package filelock lets one program at a time do something, among all the
// programs of a machine that agree on a file.
//
// The lock is held by the system on an open file, so it ends when the
// program that holds it ends, however it ends. Nothing is left behind for
// the next program to wonder about.
package filelock

import (
	"fmt"
	"os"
)

// Lock is a held lock. Unlock it when the work is done.
type Lock struct {
	file *os.File
}

// TryLock takes the lock of a file, which it creates when it is missing, and
// reports whether it got it. It does not wait: a lock somebody holds is
// reported as not taken, with no error. The holder can be another program
// or this one.
func TryLock(path string) (*Lock, bool, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("open the lock %s: %w", path, err)
	}
	taken, err := tryLock(file)
	if err != nil || !taken {
		file.Close()
		if err != nil {
			return nil, false, fmt.Errorf("take the lock %s: %w", path, err)
		}
		return nil, false, nil
	}
	return &Lock{file: file}, true, nil
}

// Unlock gives the lock back. The file stays, for the next one to lock.
func (l *Lock) Unlock() error {
	if l == nil || l.file == nil {
		return nil
	}
	file := l.file
	l.file = nil
	// Closing the file ends the lock: it was held on this open file alone.
	return file.Close()
}
