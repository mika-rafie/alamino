package standin

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestWriteRunsTheStandInOnceAndLeavesItWorking(t *testing.T) {
	dir := t.TempDir()
	path, script := recorder(dir, "tool")
	if got := Write(t, path, script); got != path {
		t.Fatalf("Write = %q, want %q", got, path)
	}
	assertRunsOnlyWhenAsked(t, path)
}

func TestCopyRunsTheCopyOnceAndLeavesItWorking(t *testing.T) {
	dir := t.TempDir()
	path, script := recorder(dir, "built")
	copied := filepath.Join(dir, filepath.Base(path)+"-copy"+filepath.Ext(path))
	if err := Copy(Write(t, path, script), copied); err != nil {
		t.Fatal(err)
	}
	assertRunsOnlyWhenAsked(t, copied)
	if err := Copy(filepath.Join(dir, "missing"), filepath.Join(dir, "other")); err == nil {
		t.Fatal("Copy of a program that is not there succeeded")
	}
}

// recorder is a stand-in that appends its second argument to the file its
// first argument names.
func recorder(dir, name string) (path, script string) {
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, name+".cmd"), "@echo off\r\necho %~2>> \"%~1\"\r\n"
	}
	return filepath.Join(dir, name), "#!/bin/sh\nprintf '%s\\n' \"$2\" >> \"$1\"\n"
}

// assertRunsOnlyWhenAsked checks that the warm-up run of a recorder did
// nothing and that the recorder still records when run for real.
func assertRunsOnlyWhenAsked(t *testing.T, path string) {
	t.Helper()
	// Past its first line, the warm-up run would have recorded into a file
	// named WarmUp in the folder it ran from.
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), WarmUp)); !os.IsNotExist(err) {
		t.Fatalf("the warm-up run did more than exit: %v", err)
	}
	runs := filepath.Join(t.TempDir(), "runs")
	out, err := exec.Command(path, runs, "after").CombinedOutput()
	if err != nil {
		t.Fatalf("run the stand-in: %v\n%s", err, out)
	}
	got, err := os.ReadFile(runs)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "after" {
		t.Fatalf("the stand-in recorded %q, want its arguments", got)
	}
}

func TestWriteFailsWhereTheStandInCannotStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an interpreter line is a Unix thing")
	}
	dir := t.TempDir()
	failed := fatalOf(func(t testing.TB) {
		Write(t, filepath.Join(dir, "tool"), "#!"+filepath.Join(dir, "missing")+"\nexit 0\n")
	})
	if !strings.Contains(failed, "run stand-in") {
		t.Fatalf("Write of a program that cannot start = %q, want it to fail on the run", failed)
	}
}

func TestWriteRefusesAProgramItCannotGiveTheWarmUpExit(t *testing.T) {
	dir := t.TempDir()
	failed := fatalOf(func(t testing.TB) {
		Write(t, filepath.Join(dir, "tool"), "exit 0\n")
	})
	if !strings.Contains(failed, "neither a script") {
		t.Fatalf("Write of a program with no interpreter line = %q, want a refusal", failed)
	}
}

func TestTheWarmUpExitComesFirst(t *testing.T) {
	for _, tc := range []struct{ path, script, want string }{
		{"tool", "#!/bin/sh\necho hi\n", "#!/bin/sh\n[ \"$1\" = " + WarmUp + " ] && exit 0\necho hi\n"},
		{"tool", "#!/bin/sh", "#!/bin/sh\n[ \"$1\" = " + WarmUp + " ] && exit 0\n"},
		{"tool.cmd", "@echo off\r\necho hi\r\n", "@if \"%~1\"==\"" + WarmUp + "\" exit /b 0\r\n@echo off\r\necho hi\r\n"},
		{"TOOL.BAT", "echo hi", "@if \"%~1\"==\"" + WarmUp + "\" exit /b 0\r\necho hi"},
	} {
		got, err := withWarmUpExit(tc.path, tc.script)
		if err != nil || got != tc.want {
			t.Errorf("withWarmUpExit(%q, %q) = %q, %v; want %q", tc.path, tc.script, got, err, tc.want)
		}
	}
}

// fatalOf runs f with a testing.TB whose Fatalf records its message and ends
// f, and returns that message.
func fatalOf(f func(testing.TB)) string {
	rec := &fatalRecorder{}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		f(rec)
	}()
	wg.Wait()
	return rec.message
}

type fatalRecorder struct {
	testing.TB
	message string
}

func (r *fatalRecorder) Helper() {}

func (r *fatalRecorder) Fatal(args ...any) {
	r.message = fmt.Sprint(args...)
	runtime.Goexit()
}

func (r *fatalRecorder) Fatalf(format string, args ...any) {
	r.message = fmt.Sprintf(format, args...)
	runtime.Goexit()
}
