package db

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

var twoSteps = []migration{
	{name: "notes", sql: `CREATE TABLE note (id INTEGER PRIMARY KEY, body TEXT NOT NULL)`},
	{name: "note tags", sql: `CREATE TABLE tag (id INTEGER PRIMARY KEY, note_id INTEGER NOT NULL REFERENCES note(id), name TEXT NOT NULL); CREATE INDEX tag_note ON tag(note_id)`},
}

func mustOpen(t *testing.T, path string, steps []migration) *DB {
	t.Helper()
	d, err := open(path, steps)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func version(t *testing.T, d *DB) int {
	t.Helper()
	v, err := d.SchemaVersion()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOpenCreatesTheDatabaseAndItsDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not", "yet", "alamino.sqlite")
	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	if got := version(t, d); got != len(migrations) {
		t.Errorf("schema version = %d, want %d", got, len(migrations))
	}
}

func TestOpenAcceptsAPathWithSpacesAndURLCharacters(t *testing.T) {
	names := []string{"with space", "hash#tag", "percent%20", "plus+sign", "amp&ersand"}
	if runtime.GOOS != "windows" {
		names = append(names, "question?mark") // not a legal file name on Windows
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), name)
			d := mustOpen(t, filepath.Join(dir, "alamino.sqlite"), twoSteps)
			if _, err := d.sql.Exec(`INSERT INTO note (body) VALUES ('kept')`); err != nil {
				t.Fatal(err)
			}
			d.Close()
			// The file is where the caller asked, not at a path cut at the
			// first character a URL treats as special.
			if _, err := os.Stat(filepath.Join(dir, "alamino.sqlite")); err != nil {
				t.Fatalf("the database is not at the requested path: %v", err)
			}
			// The same file is found again: nothing was written under another name.
			again := mustOpen(t, filepath.Join(dir, "alamino.sqlite"), twoSteps)
			var n int
			if err := again.sql.QueryRow(`SELECT count(*) FROM note`).Scan(&n); err != nil || n != 1 {
				t.Errorf("reopened database has %d notes (err %v), want 1", n, err)
			}
		})
	}
}

func TestMigrationsApplyInOrderAndOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")

	first := mustOpen(t, path, twoSteps[:1])
	if got := version(t, first); got != 1 {
		t.Fatalf("after one step the version is %d, want 1", got)
	}
	if _, err := first.sql.Exec(`INSERT INTO note (body) VALUES ('kept')`); err != nil {
		t.Fatal(err)
	}
	first.Close()

	// A later program knows one more step: only that step runs, and the
	// rows of the first one are still there.
	second := mustOpen(t, path, twoSteps)
	if got := version(t, second); got != 2 {
		t.Fatalf("after two steps the version is %d, want 2", got)
	}
	var body string
	if err := second.sql.QueryRow(`SELECT body FROM note`).Scan(&body); err != nil || body != "kept" {
		t.Errorf("note after the second step = %q (err %v), want kept", body, err)
	}
	if _, err := second.sql.Exec(`INSERT INTO tag (note_id, name) VALUES (1, 'x')`); err != nil {
		t.Errorf("the second step's table is missing: %v", err)
	}
	second.Close()

	// Opening again applies nothing.
	third := mustOpen(t, path, twoSteps)
	if got := version(t, third); got != 2 {
		t.Errorf("reopening changed the version to %d", got)
	}
}

func TestAFailedStepLeavesNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")
	broken := []migration{
		twoSteps[0],
		{name: "broken", sql: `CREATE TABLE half (id INTEGER PRIMARY KEY); CREATE TABLE note (id INTEGER PRIMARY KEY)`},
	}
	if _, err := open(path, broken); err == nil || !strings.Contains(err.Error(), "step 2 (broken)") {
		t.Fatalf("open with a broken step: err = %v, want it to name step 2 (broken)", err)
	}

	// The first step stayed, and no part of the broken one did.
	d := mustOpen(t, path, twoSteps[:1])
	if got := version(t, d); got != 1 {
		t.Errorf("version after a failed step = %d, want 1", got)
	}
	var n int
	if err := d.sql.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'half'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("the failed step left its first table behind (count %d, err %v)", n, err)
	}
}

func TestOpenRefusesADatabaseNewerThanTheProgram(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")
	mustOpen(t, path, twoSteps).Close()

	_, err := open(path, twoSteps[:1])
	if err == nil {
		t.Fatal("an older program opened a newer database")
	}
	for _, want := range []string{"schema version 2", "knows 1", "update alamino"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not say %q", err, want)
		}
	}
}

func TestForeignKeysAreEnforced(t *testing.T) {
	d := mustOpen(t, filepath.Join(t.TempDir(), "alamino.sqlite"), twoSteps)
	if _, err := d.sql.Exec(`INSERT INTO tag (note_id, name) VALUES (999, 'orphan')`); err == nil {
		t.Error("a row pointing at a missing note was accepted")
	}
}

// The app and the command open the same file. Two programs that start
// together must both end up with the whole schema, applied once.
func TestTwoProgramsStartingTogetherMigrateOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")
	const programs = 6
	var wg sync.WaitGroup
	errs := make([]error, programs)
	for i := range programs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := open(path, twoSteps)
			if err == nil {
				err = d.Close()
			}
			errs[i] = err
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("program %d: %v", i, err)
		}
	}
	if got := version(t, mustOpen(t, path, twoSteps)); got != 2 {
		t.Errorf("version = %d, want 2", got)
	}
}

// One program holds a write open while the other writes: the second waits
// for the first instead of failing.
func TestAWriteWaitsForTheOtherProgram(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")
	a := mustOpen(t, path, twoSteps)
	b := mustOpen(t, path, twoSteps)

	tx, err := a.sql.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO note (body) VALUES ('from a')`); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := b.sql.Exec(`INSERT INTO note (body) VALUES ('from b')`)
		done <- err
	}()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the second program's write failed instead of waiting: %v", err)
	}
	var n int
	if err := a.sql.QueryRow(`SELECT count(*) FROM note`).Scan(&n); err != nil || n != 2 {
		t.Errorf("notes = %d (err %v), want 2", n, err)
	}
}
