// Package dbtest gives a test a database whose schema is up to date without
// bringing it up to date in each test.
//
// db.Open applies every step of the migration chain to a new database, each
// in a transaction of its own that the disk is asked to keep. Under the race
// detector, which the tests run under, SQLite is many times slower than in
// the programs, so a test that opens a new home spends most of a second
// there on a Windows runner. Put makes the database once in the test process
// and gives each test a copy of it.
package dbtest

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/mika-rafie/alamino/internal/db"
)

var (
	mu sync.Mutex
	// image is the database db.Open made, read whole once it was closed.
	image []byte
)

// Put writes at path, where no file is yet, the database db.Open would make
// there, with every step of the migration chain applied and nothing in it.
// db.Open then opens it as it is. The file is readable and writable by its
// owner only, as db.Open makes it.
func Put(t testing.TB, path string) {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	if image == nil {
		made, err := migrated(t.TempDir())
		if err != nil {
			t.Fatalf("dbtest: make the database: %v", err)
		}
		image = made
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatalf("dbtest: %v", err)
	}
	_, err = file.Write(image)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatalf("dbtest: %v", err)
	}
}

// migrated makes a database in dir with db.Open and returns its file.
func migrated(dir string) ([]byte, error) {
	path := filepath.Join(dir, "alamino.sqlite")
	d, err := db.Open(path)
	if err != nil {
		return nil, err
	}
	if err := d.Close(); err != nil {
		return nil, err
	}
	// Closing the last connection writes the log into the file and removes
	// it, so the file is the whole database.
	if _, err := os.Stat(path + "-wal"); !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("the write-ahead log is still there after the database was closed")
	}
	return os.ReadFile(path)
}
