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
