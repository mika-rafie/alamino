package db

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// watching starts a watch of d and returns a channel that receives a value
// for every change it reports.
func watching(t *testing.T, d *DB) <-chan struct{} {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	changes := make(chan struct{}, 16)
	ended := make(chan error, 1)
	ready := make(chan struct{})
	go func() {
		ended <- d.watch(ctx, 5*time.Millisecond, func() { close(ready) }, func() { changes <- struct{}{} })
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("Watch ended with %v, want nothing once it is stopped", err)
		}
	})
	select {
	case <-ready:
	case err := <-ended:
		t.Fatalf("Watch ended before it started: %v", err)
	}
	return changes
}

func changeReported(t *testing.T, changes <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Fatalf("no change was reported after %s", what)
	}
}

func nothingReported(t *testing.T, changes <-chan struct{}, after string) {
	t.Helper()
	select {
	case <-changes:
		t.Fatalf("a change was reported after %s", after)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestAWatchSeesTheWritesOfBothPrograms(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")
	app := mustOpen(t, path, twoSteps)
	changes := watching(t, app)

	nothingReported(t, changes, "nothing was written")

	if _, err := app.sql.Exec(`INSERT INTO note (body) VALUES ('from the app')`); err != nil {
		t.Fatal(err)
	}
	changeReported(t, changes, "a write of the program that watches")

	command := mustOpen(t, path, twoSteps)
	if _, err := command.sql.Exec(`INSERT INTO note (body) VALUES ('from the command')`); err != nil {
		t.Fatal(err)
	}
	changeReported(t, changes, "a write of the other program")

	var count int
	if err := app.sql.QueryRow(`SELECT count(*) FROM note`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	nothingReported(t, changes, "a read")
}

func TestAWatchEndsWhenItIsStopped(t *testing.T) {
	d := mustOpen(t, filepath.Join(t.TempDir(), "alamino.sqlite"), twoSteps)
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- d.Watch(ctx, time.Hour, func() {}) }()

	cancel()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatalf("Watch returned %v, want nothing", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Watch went on after it was stopped")
	}
}
