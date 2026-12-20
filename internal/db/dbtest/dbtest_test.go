package dbtest

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/mika-rafie/alamino/internal/db"
)

func TestAPutDatabaseIsOneDbOpenWouldMake(t *testing.T) {
	fresh, err := db.Open(filepath.Join(t.TempDir(), "fresh.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	want, err := fresh.SchemaVersion()
	if err != nil {
		t.Fatal(err)
	}

	for range 2 {
		path := filepath.Join(t.TempDir(), "home", "alamino.sqlite")
		Put(t, path)
		if info, err := os.Stat(path); err != nil {
			t.Fatalf("the database put cannot be read: %v", err)
		} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("the database is %v, want 0600", info.Mode().Perm())
		}
		put, err := db.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := put.SchemaVersion()
		put.Close()
		if err != nil || got != want {
			t.Errorf("the schema of the database put is at %d (err %v), want %d", got, err, want)
		}
	}
}
