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
	"time"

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
	_, err = c.SetUpTools(ctx, SetupProgress{})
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
	ready, err := c.SetUpTools(ctx, SetupProgress{})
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
	_, err = c.SetUpTools(ctx, SetupProgress{})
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
	if control.Enabled || control.Reason != "A setup of the tools or a measurement is running in another alamino program. One runs at a time." {
		t.Errorf("setup while the lock is held: %+v", control)
	}
	if stop, _ := tools.Status.Control(status.StopSetup); stop.Enabled || tools.Status.Use != status.ToolsUsedElsewhere {
		t.Errorf("the stop while another program holds the lock: %+v, use %q", stop, tools.Status.Use)
	}
	var refusal *Refusal
	if _, err := c.SetUpTools(ctx, SetupProgress{}); !errors.As(err, &refusal) || refusal.Control != control {
		t.Errorf("a setup while another held the lock: %v, want the refusal of %+v", err, control)
	}
	if _, err := c.StopSetup(ctx); !errors.As(err, &refusal) {
		t.Errorf("a stop of the setup of another program: %v, want a refusal", err)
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
				c.toolsUse()
			}
		})
	}
	defer func() {
		stop()
		looks.Wait()
	}()
	for i := range 2000 {
		_, release, err := c.lockTools(ctx, &runningTools{use: status.SettingUpHere})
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
	if _, err := c.SetUpTools(ctx, SetupProgress{}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(home.ToolsLog()); err != nil {
		t.Errorf("the log cannot be read: %v", err)
	} else if info.Mode().Perm() != 0o600 {
		t.Errorf("the log is %v, want 0600", info.Mode().Perm())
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

// setUpHere starts a setup of the tools in this core whose grammars take
// half a minute to come, and returns once it fetches them, with what the
// setup ends with.
func setUpHere(t *testing.T, c *Core) <-chan error {
	t.Helper()
	c.toolSources = toolstest.Waiting(t, toolstest.Sources(t))
	fetching := make(chan struct{})
	fetched := sync.OnceFunc(func() { close(fetching) })
	ended := make(chan error, 1)
	go func() {
		_, err := c.SetUpTools(ctx, SetupProgress{Running: func(step qualitytools.Step) {
			if strings.HasPrefix(step.Name, "fetch the grammars") {
				fetched()
			}
		}})
		ended <- err
	}()
	select {
	case <-fetching:
	case err := <-ended:
		t.Fatalf("the setup ended with %v before it fetched the grammars", err)
	case <-time.After(60 * time.Second):
		t.Fatal("the setup did not start to fetch the grammars")
	}
	return ended
}

// A setup is stopped by the program that runs it. What it finished is
// kept, and the next setup does only the rest.
func TestASetupIsStoppedByTheProgramThatRunsIt(t *testing.T) {
	toolstest.Python(t)
	c, _ := newCore(t)
	ended := setUpHere(t, c)

	running, err := c.Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	setup, _ := running.Status.Control(status.SetUpTools)
	stop, _ := running.Status.Control(status.StopSetup)
	if running.Status.Use != status.SettingUpHere || setup.Enabled || !stop.Enabled {
		t.Fatalf("the tools while this program sets them up: %+v", running.Status)
	}
	var refusal *Refusal
	if _, err := c.SetUpTools(ctx, SetupProgress{}); !errors.As(err, &refusal) || refusal.Control != setup {
		t.Errorf("a second setup: %v, want the refusal of %+v", err, setup)
	}

	stoppedTools, err := c.StopSetup(ctx)
	if err != nil {
		t.Fatalf("StopSetup: %v", err)
	}
	if stoppedTools.Status.Use != status.ToolsIdle || stoppedTools.Status.State != status.ToolsIncomplete || stoppedTools.SetUpAt != nil {
		t.Errorf("the tools after the stop: %+v, want nothing running and the grammars missing", stoppedTools)
	}
	if err := <-ended; !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "was stopped") {
		t.Errorf("the stopped setup returned %v, want the stop", err)
	}
	if _, err := c.StopSetup(ctx); !errors.As(err, &refusal) || refusal.Control.Reason != "No setup of the tools is running." {
		t.Errorf("a stop with no setup running: %v, want the refusal of the status", err)
	}

	c.toolSources = toolstest.Sources(t)
	var ran []string
	if _, err := c.SetUpTools(ctx, SetupProgress{Ran: func(step qualitytools.Step) {
		if step.Done {
			ran = append(ran, step.Name)
		}
	}}); err != nil {
		t.Fatal(err)
	}
	if len(ran) != 1 || !strings.HasPrefix(ran[0], "fetch the grammars") {
		t.Errorf("the setup after the stop ran %q, want only the fetch of the grammars", ran)
	}
}

// Closing the core, as the app does when it quits, stops the setup it runs
// and waits for it to end, and nothing starts after it.
func TestClosingTheCoreStopsItsSetup(t *testing.T) {
	toolstest.Python(t)
	c, home := newCore(t)
	ended := setUpHere(t, c)

	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("the setup ended with %v, want the stop", err)
		}
	default:
		t.Error("Close returned before the setup ended")
	}
	if held, err := filelock.Held(home.ToolsRunning()); err != nil || held {
		t.Errorf("the lock of the tools is held after the core closed: %v %v", held, err)
	}
	if _, err := c.SetUpTools(ctx, SetupProgress{}); err == nil {
		t.Error("a closed core started a setup")
	}
}

// A setup writes nothing to the database, and a measurement nothing until
// it ends, so the watch of the window tells of one that starts and ends
// from the lock it holds, in either program.
func TestTheWatchTellsWhenASetupOrAMeasurementStartsAndEnds(t *testing.T) {
	c, home := newCore(t)
	if err := os.MkdirAll(home.ToolsDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	watching, stop := context.WithCancel(ctx)
	changes := make(chan struct{}, 16)
	ended := make(chan error, 1)
	go func() { ended <- c.WatchChanges(watching, func() { changes <- struct{}{} }) }()
	defer func() {
		stop()
		if err := <-ended; err != nil {
			t.Errorf("WatchChanges: %v", err)
		}
	}()
	told := func(what string) {
		t.Helper()
		select {
		case <-changes:
		case <-time.After(10 * time.Second):
			t.Fatalf("the watch did not tell when %s", what)
		}
	}
	// The watch looks first, so what is held after it started is a change.
	time.Sleep(2 * changeCheck)

	// The watch holds a share of the lock for a moment each time it looks,
	// so the lock is taken as a setup or a check takes it: by waiting for
	// that moment to pass.
	taking, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	lock, err := filelock.Wait(taking, home.ToolsRunning())
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	told("a setup started")
	if err := lock.Unlock(); err != nil {
		t.Fatal(err)
	}
	told("the setup ended")
}
