package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mika-rafie/alamino/internal/standin"
)

func TestMain(m *testing.M) {
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	globalConfigDir, err := os.MkdirTemp("", "alamino-fakeagent-tests-")
	if err != nil {
		panic(err)
	}
	os.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(globalConfigDir, "gitconfig"))
	// Git reads these from the environment ahead of any config file. A test
	// run started from a git hook, from `git rebase --exec`, or by a tool that
	// injects config inherits them, so they are cleared for the whole test
	// process. A test that needs one sets it with t.Setenv.
	for _, key := range []string{
		"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS",
		"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR",
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX",
		"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_AUTHOR_DATE",
		"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "GIT_COMMITTER_DATE",
	} {
		os.Unsetenv(key)
	}
	code := m.Run()
	os.RemoveAll(globalConfigDir)
	os.Exit(code)
}

func TestTheWarmUpRunDoesNothing(t *testing.T) {
	if warmUp != standin.WarmUp {
		t.Fatalf("warmUp = %q, want standin.WarmUp %q", warmUp, standin.WarmUp)
	}
	log := filepath.Join(t.TempDir(), "calls.jsonl")
	t.Setenv("FAKEAGENT_LOG", log)
	for _, name := range []string{"claude", "codex", "grok", "pi", "agy", "opencode", "gh", "unknown"} {
		if code := run([]string{name, standin.WarmUp}); code != 0 {
			t.Errorf("the warm-up run as %s exited %d, want 0", name, code)
		}
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("the warm-up run logged a call: %v", err)
	}
}
