package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/standin"
)

func readRuns(t *testing.T, path string) []commandRun {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var runs []commandRun
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var run commandRun
		if err := json.Unmarshal(scanner.Bytes(), &run); err != nil {
			t.Fatal(err)
		}
		runs = append(runs, run)
	}
	return runs
}

// A role runs its helper commands by the names its role files give them,
// which are shell scripts on its PATH.
func TestAnActionRunsItsCommandsFromThePathAsAnAgentWould(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("no POSIX shell to run a helper command with in CI: %v", err)
		}
		t.Skip("no POSIX shell to run a helper command with")
	}
	bin, wd := t.TempDir(), t.TempDir()
	standin.Write(t, filepath.Join(bin, "helper.sh"), "#!/bin/sh\necho \"helper got $1 in $(basename \"$PWD\")\"\n[ -f made.txt ] && echo made\nexit 3\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	runs := filepath.Join(t.TempDir(), "runs.jsonl")
	t.Setenv("FAKEAGENT_RUNS", runs)

	err := applyActionInDir(wd, Action{
		RunFirst: [][]string{{"helper.sh", "first; $HOME"}},
		Edits:    []Edit{{Path: "made.txt", New: "x"}},
		Run:      [][]string{{"helper.sh", "second"}},
	})
	if err != nil {
		t.Fatalf("applyActionInDir: %v", err)
	}
	got := readRuns(t, runs)
	if len(got) != 2 {
		t.Fatalf("%d commands were recorded, want 2: %+v", len(got), got)
	}
	// The first ran before the edit and the second after it, each in the
	// working directory, with its argument as one word, and a command that
	// fails does not stop the action.
	here := filepath.Base(wd)
	if want := "helper got first; $HOME in " + here + "\n"; strings.ReplaceAll(got[0].Output, "\r\n", "\n") != want || got[0].Exit != 3 {
		t.Errorf("the first command gave %q and %d, want %q and 3", got[0].Output, got[0].Exit, want)
	}
	if want := "helper got second in " + here + "\nmade\n"; strings.ReplaceAll(got[1].Output, "\r\n", "\n") != want {
		t.Errorf("the second command gave %q, want %q", got[1].Output, want)
	}

	if err := applyActionInDir(wd, Action{Run: [][]string{{"no-such-helper.sh"}}}); err == nil {
		t.Error("a command that is not on PATH was passed over")
	}
	if err := applyActionInDir(wd, Action{Run: [][]string{{}}}); err == nil {
		t.Error("a command that names no program was passed over")
	}
}

func TestAnActionMatchesByItsVariablesAndByWhatIsInTheWorkingDirectory(t *testing.T) {
	wd := t.TempDir()
	t.Chdir(wd)
	t.Setenv("FAKEAGENT_TEST_ROLE", "maker")
	s := &Scenario{Actions: []Action{
		{Env: map[string]string{"FAKEAGENT_TEST_ROLE": "checker"}, Text: "another role"},
		{Env: map[string]string{"FAKEAGENT_TEST_ROLE": "maker"}, Exists: []string{"tmp/draft.md"}, Text: "second call"},
		{Env: map[string]string{"FAKEAGENT_TEST_ROLE": "maker"}, Missing: []string{"tmp/draft.md"}, Text: "first call"},
		{Text: "anything else"},
	}}
	if got := s.Match("a prompt").Text; got != "first call" {
		t.Errorf("with no draft the action is %q, want the first call", got)
	}
	if err := os.MkdirAll("tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("tmp", "draft.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.Match("a prompt").Text; got != "second call" {
		t.Errorf("with a draft the action is %q, want the second call", got)
	}
	t.Setenv("FAKEAGENT_TEST_ROLE", "closer")
	if got := s.Match("a prompt").Text; got != "anything else" {
		t.Errorf("for another role the action is %q, want the catch-all", got)
	}
}
