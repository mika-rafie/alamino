package atomicfile

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestAFileIsReplacedWhileItIsRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "record.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A reader holds the file open while it is replaced, as a look at the
	// status does while a setup writes its record.
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		next := path + ".next"
		if err := os.WriteFile(next, []byte("new"), 0o600); err != nil {
			t.Error(err)
			return
		}
		if err := Replace(next, path); err != nil {
			t.Errorf("Replace: %v", err)
		}
	}()
	time.Sleep(200 * time.Millisecond)
	reader.Close()
	wg.Wait()
	if text, err := os.ReadFile(path); err != nil || string(text) != "new" {
		t.Errorf("the file holds %q, %v, want the new one", text, err)
	}
	if _, err := os.Stat(path + ".next"); !os.IsNotExist(err) {
		t.Errorf("the next file is left: %v", err)
	}
}

func TestANextFileThatCannotBeMovedIsRemoved(t *testing.T) {
	dir := t.TempDir()
	next := filepath.Join(dir, "next")
	if err := os.WriteFile(next, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Replace(next, filepath.Join(dir, "missing", "record.json")); err == nil {
		t.Error("a move into a folder that is not there succeeded")
	}
	if _, err := os.Stat(next); !os.IsNotExist(err) {
		t.Errorf("the next file is left: %v", err)
	}
}

// held opens a file for a moment, as a reader does, and closes it after a
// while in the background.
func heldFor(t *testing.T, path string, d time.Duration) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(d, func() { f.Close() })
	t.Cleanup(func() {
		timer.Stop()
		f.Close()
	})
}

func TestAFileIsMovedAndRemovedWhileItIsRead(t *testing.T) {
	dir := t.TempDir()
	older := filepath.Join(dir, "app.log.1")
	oldest := filepath.Join(dir, "app.log.2")
	for _, path := range []string{older, oldest} {
		if err := os.WriteFile(path, []byte(filepath.Base(path)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	heldFor(t, oldest, 200*time.Millisecond)
	if err := Remove(oldest); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	heldFor(t, older, 200*time.Millisecond)
	if err := Rename(older, oldest); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if text, err := os.ReadFile(oldest); err != nil || string(text) != "app.log.1" {
		t.Errorf("the moved file holds %q, %v", text, err)
	}
	if _, err := os.Stat(older); !os.IsNotExist(err) {
		t.Errorf("the file moved is still at its old name: %v", err)
	}
	if err := Rename(older, oldest); !os.IsNotExist(err) {
		t.Errorf("moving a file that is not there: %v", err)
	}
}

// A process stopped in a working tree can hold a file of it open for a
// moment after it was killed, and Windows refuses to remove the folder until
// it lets go.
func TestAFolderIsRemovedWhileAFileInItIsRead(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tree")
	held := filepath.Join(dir, "src", "main.go")
	if err := os.MkdirAll(filepath.Dir(held), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(held, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	heldFor(t, held, 200*time.Millisecond)
	if err := RemoveAll(dir); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	if err := RemoveAll(dir); err != nil {
		t.Errorf("removing a folder that is gone: %v", err)
	}
}
