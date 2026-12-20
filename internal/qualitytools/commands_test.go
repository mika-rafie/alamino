package qualitytools_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/qualitytools/toolstest"
)

// posixShell is the shell a role runs a command of a tool with. Every runner
// of CI has one, Git Bash on Windows, so a run there proves the commands run
// through one.
func posixShell(t *testing.T) string {
	t.Helper()
	sh, err := exec.LookPath("sh")
	switch {
	case err != nil && os.Getenv("CI") != "":
		t.Fatalf("no POSIX shell to run the commands of the tools with in CI: %v", err)
	case err != nil:
		t.Skip("no POSIX shell to run the commands of the tools with")
	}
	return sh
}

func TestEachToolHasACommandOfItsNameReadableByItsOwnerOnly(t *testing.T) {
	home := paths.WithRoot(filepath.Join(t.TempDir(), "it's home"))
	env := qualitytools.At(home)
	dir, err := env.WriteCommands()
	if err != nil {
		t.Fatal(err)
	}
	// Written again, they replace what was there.
	if _, err := env.WriteCommands(); err != nil {
		t.Fatal(err)
	}
	if dir != home.ToolsCommands() {
		t.Errorf("written in %s, want %s", dir, home.ToolsCommands())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names, want []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	for _, tool := range qualitytools.Tools {
		want = append(want, tool.Name)
	}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Errorf("the folder holds %v, want a command per tool %v", names, want)
	}
	if runtime.GOOS != "windows" {
		for _, name := range append(names, "") {
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if perm := info.Mode().Perm(); perm != 0o700 {
				t.Errorf("%s has mode %v, want it its owner's only", info.Name(), perm)
			}
		}
	}

	// On a home whose tools are not set up, a command says so and runs
	// nothing.
	sh := posixShell(t)
	for _, name := range names {
		cmd := exec.Command(sh, filepath.Join(dir, name), "a.py")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 127 || !strings.Contains(stderr.String(), "not set up") {
			t.Errorf("%s with no setup ended %v and said %q", name, err, stderr.String())
		}
	}
}

func TestTheCommandOfAToolRunsItAsAMeasurementDoes(t *testing.T) {
	toolstest.Python(t)
	sh := posixShell(t)
	home := paths.WithRoot(filepath.Join(t.TempDir(), "it's home"))
	sources := toolstest.Sources(t)
	sources.Tools = toolstest.FakeTools()
	env := qualitytools.From(home, sources)
	if err := env.Setup(ctx, &bytes.Buffer{}, qualitytools.Progress{}); err != nil {
		t.Fatal(err)
	}
	dir, err := env.WriteCommands()
	if err != nil {
		t.Fatal(err)
	}
	tree := t.TempDir()
	if err := os.WriteFile(filepath.Join(tree, "a b.py"), []byte("X = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	record := t.TempDir()
	cmd := exec.Command(sh, filepath.Join(dir, qualitytools.Dryer), "a b.py", "$HOME")
	cmd.Dir = tree
	cmd.Env = append(os.Environ(), toolstest.RecordVariable+"="+record, "GOPROXY=https://proxy.example")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("dryer: %v\n%s", err, out)
	}
	text, err := os.ReadFile(filepath.Join(record, "dryer.json"))
	if err != nil {
		t.Fatal(err)
	}
	var seen struct {
		Args []string          `json:"args"`
		Cwd  string            `json:"cwd"`
		Env  map[string]string `json:"env"`
	}
	if err := json.Unmarshal(text, &seen); err != nil {
		t.Fatal(err)
	}
	// The arguments reach the tool as they were given, and it runs in the
	// folder the command was started in.
	if want := []string{"a b.py", "$HOME"}; !slices.Equal(seen.Args, want) {
		t.Errorf("dryer was given %q, want %q", seen.Args, want)
	}
	if got, want := paths.Canonical(seen.Cwd), paths.Canonical(tree); got != want {
		t.Errorf("dryer ran in %s, want %s", got, want)
	}
	// It has what every run of a tool has in its environment, over what the
	// role had.
	for _, variable := range env.Offline() {
		name, value, _ := strings.Cut(variable, "=")
		got, watched := seen.Env[name]
		if !watched {
			continue
		}
		if filepath.ToSlash(got) != filepath.ToSlash(value) {
			t.Errorf("%s was %q for the tool, want %q", name, got, value)
		}
	}
	if seen.Env["GOPROXY"] != "off" {
		t.Errorf("GOPROXY was %q for the tool, want it off", seen.Env["GOPROXY"])
	}
}
