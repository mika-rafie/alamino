package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/qualitytools/toolstest"
	"github.com/mika-rafie/alamino/internal/status"
)

// withoutPython hides every interpreter from the core.
func withoutPython(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv(qualitytools.PythonVariable, filepath.Join(t.TempDir(), "no-python"))
}

func TestToolsThatWereNeverSetUpSayWhatIsMissing(t *testing.T) {
	c, home := newCore(t)
	withoutPython(t)
	tools, err := c.Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if tools.Status.State != status.ToolsNoPython || tools.Python != nil || tools.SetUpAt != nil {
		t.Errorf("the tools on a machine with no Python: %+v", tools)
	}
	if len(tools.Status.Missing) == 0 || !strings.Contains(tools.Status.Missing[0], "Python 3.11 or later was not found") {
		t.Errorf("what is missing does not start with Python: %q", tools.Status.Missing)
	}
	if tools.Folder != home.ToolsDir() || tools.Log != "" || tools.Grammars == nil {
		t.Errorf("the tools are said to be at %q with the log %q and grammars %v", tools.Folder, tools.Log, tools.Grammars)
	}
}

// Whatever the status of the tools says of a setup is what the core does.
func TestTheCoreDoesExactlyWhatTheToolsStatusEnables(t *testing.T) {
	c, _ := newCore(t)
	withoutPython(t)
	tools, err := c.Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	control, _ := tools.Status.Control(status.SetUpTools)
	_, err = c.SetUpTools(ctx, nil)
	var refusal *Refusal
	if control.Enabled || !errors.As(err, &refusal) || refusal.Control != control {
		t.Fatalf("a setup with no Python: %v, want the refusal of %+v", err, control)
	}
	if !strings.Contains(err.Error(), "Python 3.11 or later was not found") {
		t.Errorf("the refusal does not say Python is missing: %v", err)
	}
}

func TestToolsThatAreSetUpAreNotSetUpAgain(t *testing.T) {
	toolstest.Python(t)
	c, _ := newCore(t)
	c.toolSources = toolstest.Sources(t)
	ready, err := c.SetUpTools(ctx, nil)
	if err != nil {
		t.Fatalf("SetUpTools: %v", err)
	}
	if ready.Status.State != status.ToolsReady || len(ready.Status.Missing) != 0 || ready.Python == nil || ready.SetUpAt == nil || ready.Log == "" {
		t.Errorf("after a setup: %+v", ready)
	}
	if !slices.Equal(ready.Grammars, sortedCopy(lang.Grammars())) {
		t.Errorf("after a setup the grammars are %q", ready.Grammars)
	}
	control, _ := ready.Status.Control(status.SetUpTools)
	_, err = c.SetUpTools(ctx, nil)
	var refusal *Refusal
	if control.Enabled || !errors.As(err, &refusal) || refusal.Control != control {
		t.Errorf("a setup with nothing missing: %v, want the refusal of %+v", err, control)
	}
}

func TestOneSetupOrMeasurementRunsAtATime(t *testing.T) {
	toolstest.Python(t)
	c, home := newCore(t)
	c.toolSources = toolstest.Sources(t)
	toolsElsewhere(t, home)

	tools, err := c.Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	control, _ := tools.Status.Control(status.SetUpTools)
	if control.Enabled || control.Reason != "A setup of the tools or a measurement is running." {
		t.Errorf("setup while the lock is held: %+v", control)
	}
	if _, err := c.SetUpTools(ctx, nil); err == nil {
		t.Error("a setup ran while another held the lock")
	}
	if _, err := os.Stat(home.ToolsState()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused setup wrote its record: %v", err)
	}
}

// A look at the status of the tools, from either program, never turns a
// setup or a measurement away: only another setup or measurement does.
func TestALookAtTheToolsNeverTurnsASetupAway(t *testing.T) {
	c, _ := newCore(t)
	looking, stop := context.WithCancel(ctx)
	var looks sync.WaitGroup
	for range 4 {
		looks.Go(func() {
			for looking.Err() == nil {
				c.toolsBusy()
			}
		})
	}
	defer func() {
		stop()
		looks.Wait()
	}()
	for i := range 2000 {
		release, err := c.lockTools(ctx)
		if err != nil {
			t.Fatalf("take %d of the lock of the tools, with looks at the status: %v", i, err)
		}
		if err := release(); err != nil {
			t.Fatal(err)
		}
	}
}

// toolsElsewhere holds the locks a setup or a measurement holds, as the
// other program does while it runs one, until the test ends.
func toolsElsewhere(t *testing.T, home *paths.Paths) {
	t.Helper()
	if err := os.MkdirAll(home.ToolsDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{home.ToolsLock(), home.ToolsRunning()} {
		lock, held, err := filelock.TryLock(file)
		if err != nil || !held {
			t.Fatalf("TryLock %s: %v %v", file, held, err)
		}
		t.Cleanup(func() { lock.Unlock() })
	}
}

func TestTheLogOfASetupIsReadableByItsOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits for others")
	}
	toolstest.Python(t)
	c, home := newCore(t)
	c.toolSources = toolstest.Sources(t)
	if err := os.MkdirAll(home.LogsDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	// A log another program left readable by everyone narrows.
	if err := os.WriteFile(home.ToolsLog(), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetUpTools(ctx, nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(home.ToolsLog())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the log is %v (err %v), want 0600", info.Mode().Perm(), err)
	}
	text, _ := os.ReadFile(home.ToolsLog())
	if strings.HasPrefix(string(text), "old") || !strings.Contains(string(text), "pip") {
		t.Errorf("the log is not written anew by the setup:\n%s", text)
	}
}

func sortedCopy(list []string) []string {
	list = slices.Clone(list)
	slices.Sort(list)
	return list
}
