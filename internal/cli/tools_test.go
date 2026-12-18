package cli

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/status"
)

func TestToolsStatusSaysWhatIsMissingAndChangesNothing(t *testing.T) {
	// Status itself makes the home and its folders, and nothing in them.
	home := useHome(t)
	t.Setenv("PATH", t.TempDir())
	t.Setenv(qualitytools.PythonVariable, filepath.Join(t.TempDir(), "no-python"))

	code, stdout, stderr := run(t, "tools", "status")
	if code != 0 || stderr != "" {
		t.Fatalf("tools status: code %d, stderr %q", code, stderr)
	}
	for _, want := range []string{
		"The quality tools: no python.",
		"Python    none that the tools run on",
		"What a measurement needs and is not there",
		"Python 3.11 or later was not found",
		"The grammars of python, javascript, typescript, tsx, go are not fetched.",
		"You cannot\n  Set up the tools",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("tools status does not say %q:\n%s", want, stdout)
		}
	}

	code, stdout, _ = run(t, "tools", "status", "--json")
	var tools core.Tools
	if code != 0 || json.Unmarshal([]byte(stdout), &tools) != nil {
		t.Fatalf("tools status --json: code %d\n%s", code, stdout)
	}
	if tools.Status.State != status.ToolsNoPython || tools.Folder != filepath.Join(home, "tools") || tools.Grammars == nil {
		t.Errorf("tools status --json: %+v", tools)
	}
	if entries := filesIn(t, filepath.Join(home, "tools")); len(entries) > 0 {
		t.Errorf("tools status wrote %q", entries)
	}
}

func TestToolsSetupWithNoPythonSaysSoAndFetchesNothing(t *testing.T) {
	home := useHome(t)
	t.Setenv("PATH", t.TempDir())
	t.Setenv(qualitytools.PythonVariable, filepath.Join(t.TempDir(), "no-python"))

	code, stdout, stderr := run(t, "tools", "setup")
	if code != 1 || !strings.Contains(stderr, "Set up the tools is not possible for the quality tools.") ||
		!strings.Contains(stderr, "Python 3.11 or later was not found") {
		t.Errorf("tools setup with no Python: code %d, stderr %q", code, stderr)
	}
	// The notice is for a setup that runs: a refused one says only why.
	if stdout != "" {
		t.Errorf("a refused setup printed:\n%s", stdout)
	}
	if entries := filesIn(t, filepath.Join(home, "tools")); len(entries) > 0 {
		t.Errorf("a refused setup wrote %q", entries)
	}
}

// filesIn lists the names in a folder, and none for a folder that is not
// there.
func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}
