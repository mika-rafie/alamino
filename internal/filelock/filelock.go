// Package filelock lets one program at a time do something, among all the
// programs of a machine that agree on a file.
//
// The lock is held by the system on an open file, so it ends when the
// program that holds it ends, however it ends. Nothing is left behind for
// the next program to wonder about.
package filelock

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// Lock is a held lock. Unlock it when the work is done.
type Lock struct {
	file *os.File
}

// TryLock takes the lock of a file, which it creates when it is missing, and
// reports whether it got it. It does not wait: a lock somebody holds is
// reported as not taken, with no error. The holder can be another program
// or this one.
//
// A look of Held counts as a holder for the moment it lasts. A program that
// must not be turned away by a look takes the lock with Wait.
func TryLock(path string) (*Lock, bool, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("open the lock %s: %w", path, err)
	}
	taken, err := tryLock(file, true)
	if err != nil || !taken {
		file.Close()
		if err != nil {
			return nil, false, fmt.Errorf("take the lock %s: %w", path, err)
		}
		return nil, false, nil
	}
	return &Lock{file: file}, true, nil
}

// waitStep is how long Wait waits before it tries a lock again. A look of
// Held lasts far less.
const waitStep = 5 * time.Millisecond

// Wait takes the lock of a file, as TryLock does, and tries again while
// somebody holds it, until it gets it or ctx ends.
func Wait(ctx context.Context, path string) (*Lock, error) {
	for {
		lock, taken, err := TryLock(path)
		if err != nil || taken {
			return lock, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(waitStep):
		}
	}
}

// Held reports whether a program, this one or another, holds the lock of a
// file. It takes the lock from nobody: it asks the system for a share of
// it, which a holder of the lock refuses and other looks allow, and gives
// it back at once. A file that is not there is not locked, and Held does
// not make it.
func Held(path string) (bool, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("open the lock %s: %w", path, err)
	}
	defer file.Close()
	shared, err := tryLock(file, false)
	if err != nil {
		return false, fmt.Errorf("look at the lock %s: %w", path, err)
	}
	// Closing the file gives the share back.
	return !shared, nil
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
