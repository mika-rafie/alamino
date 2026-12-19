package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAnActionWritesEachTextToTheFileItsVariableNames(t *testing.T) {
	file := filepath.Join(t.TempDir(), "written")
	t.Setenv("FAKEAGENT_TEST_FILE", file)

	if err := applyActionInDir(t.TempDir(), Action{EnvFiles: map[string]string{"FAKEAGENT_TEST_FILE": "from the agent"}}); err != nil {
		t.Fatalf("applyActionInDir: %v", err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "from the agent" {
		t.Errorf("file holds %q, want %q", data, "from the agent")
	}
}

func TestAnActionRefusesAVariableThatNamesNoFile(t *testing.T) {
	t.Setenv("FAKEAGENT_TEST_FILE", "")
	if err := applyActionInDir(t.TempDir(), Action{EnvFiles: map[string]string{"FAKEAGENT_TEST_FILE": "x"}}); err == nil {
		t.Fatal("applyActionInDir wrote to a variable that names no file")
	}
	if err := applyActionInDir(t.TempDir(), Action{Background: "FAKEAGENT_TEST_FILE"}); err == nil {
		t.Fatal("applyActionInDir started a background process with no file to write")
	}
}

func TestEachNewSessionHasAnIdentityOfItsOwn(t *testing.T) {
	if a, b := newSessionID("s-"), newSessionID("s-"); a == b {
		t.Errorf("two new sessions are both %q", a)
	}
}
