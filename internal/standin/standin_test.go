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
	runs := filepath.Join(dir, "runs")
	path, script := filepath.Join(dir, "tool"), "#!/bin/sh\nprintf '%s\\n' \"$2\" >> \"$1\"\n"
	if runtime.GOOS == "windows" {
		path, script = filepath.Join(dir, "tool.cmd"), "@echo off\r\necho %~2>> \"%~1\"\r\n"
	}
	if got := Write(t, path, script); got != path {
		t.Fatalf("Write = %q, want %q", got, path)
	}
	if _, err := os.Stat(runs); !os.IsNotExist(err) {
		t.Fatalf("the warm-up run did more than exit: %v", err)
	}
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

func (r *fatalRecorder) Fatalf(format string, args ...any) {
	r.message = fmt.Sprintf(format, args...)
	runtime.Goexit()
}
