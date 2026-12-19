package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/qualitytools/toolstest"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

// openCoreFetchingFrom opens the core of the home useHome gave, with the
// tools set up from the stand-ins given in the place of PyPI and the host of
// the grammars.
func openCoreFetchingFrom(t *testing.T, sources qualitytools.Sources) *core.Core {
	t.Helper()
	c, err := core.OpenWithSources(home(t), sources)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// told keeps what the page is told, as it comes.
type told[T any] struct {
	mu    sync.Mutex
	steps []T
	// running is told each step that starts.
	running chan T
	starts  func(T) bool
}

func newTold[T any](starts func(T) bool) *told[T] {
	return &told[T]{running: make(chan T, 32), starts: starts}
}

func (s *told[T]) tell(step T) {
	s.mu.Lock()
	s.steps = append(s.steps, step)
	s.mu.Unlock()
	if s.starts(step) {
		s.running <- step
	}
}

func (s *told[T]) all() []T {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.steps)
}

// waitRunning waits for a step that starts.
func (s *told[T]) waitRunning(t *testing.T) T {
	t.Helper()
	select {
	case step := <-s.running:
		return step
	case <-time.After(60 * time.Second):
		t.Fatal("no step started")
		var none T
		return none
	}
}

// The window shows the tools and the quality of a project as the command
// does, because both ask the same functions, and it shows the words the
// command prints before a setup.
func TestTheWindowGetsTheToolsAndTheQualityTheCommandShows(t *testing.T) {
	useHome(t)
	t.Setenv(qualitytools.PythonVariable, filepath.Join(t.TempDir(), "no-python"))
	shop(t)
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()

	tools, err := service.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	sameAsPrinted(t, "the tools", tools, command(t, "tools", "status", "--json"))
	quality, err := service.Quality(ctx, "shop")
	if err != nil {
		t.Fatalf("Quality: %v", err)
	}
	sameAsPrinted(t, "the quality of the shop", quality, command(t, "quality", "show", "--project", "shop", "--json"))
	if notice := service.ToolsNotice(); !slices.Equal(notice, core.ToolsNotice) {
		t.Errorf("the window is told %q before a setup, want the words of the command", notice)
	}

	// What the status disables, the core refuses, with the reason shown.
	var refusal *core.Refusal
	setUp, _ := tools.Status.Control(status.SetUpTools)
	if _, err := service.SetUpTools(ctx); setUp.Enabled || !errors.As(err, &refusal) || refusal.Control != setUp {
		t.Errorf("a setup with no Python: %v, want the refusal of %+v", err, setUp)
	}
	for _, refused := range []struct {
		what    string
		control status.Control
		call    func() error
	}{
		{"a stop of no setup", control(t, tools.Status.Controls, status.StopSetup), func() error { _, err := service.StopSetup(ctx); return err }},
		{"a measurement with no tools", control(t, quality.Status.Controls, status.Measure), func() error { _, err := service.MeasureQuality(ctx, "shop"); return err }},
		{"a stop of no measurement", control(t, quality.Status.Controls, status.StopMeasurement), func() error {
			_, err := service.StopMeasurement(ctx, "shop")
			return err
		}},
	} {
		if err := refused.call(); refused.control.Enabled || !errors.As(err, &refusal) || refusal.Control != refused.control {
			t.Errorf("%s: %v, want the refusal of %+v", refused.what, err, refused.control)
		}
	}
}

func control(t *testing.T, controls []status.Control, action status.Action) status.Control {
	t.Helper()
	for _, c := range controls {
		if c.Action == action {
			return c
		}
	}
	t.Fatalf("no control of %s in %+v", action, controls)
	return status.Control{}
}

// The window sets the tools up as the command does, and the page is told
// each step as it starts and as it ends. What the setup ran printed is in
// its log only.
func TestTheWindowSetsTheToolsUpAndIsToldEachStep(t *testing.T) {
	toolstest.Python(t)
	useHome(t)
	steps := newTold(func(s SetupStep) bool { return s.Kind == StepRunning })
	service := New(Options{Core: openCoreFetchingFrom(t, toolstest.Sources(t)), SettingUp: steps.tell})

	tools, err := service.SetUpTools(context.Background())
	if err != nil {
		t.Fatalf("SetUpTools: %v", err)
	}
	if tools.Status.State != status.ToolsReady || tools.Status.Use != status.ToolsIdle {
		t.Errorf("the tools after the setup: %+v, want them ready and nothing running", tools.Status)
	}
	var got []string
	for _, step := range steps.all() {
		line := step.Kind
		if step.Step != nil {
			line += " " + strings.Fields(step.Step.Name)[0]
		}
		got = append(got, line)
	}
	want := []string{
		"started",
		"running make", "ran make",
		"running install", "ran install",
		"running write", "ran write",
		"running fetch", "ran fetch",
		"ended",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the page was told\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	all := steps.all()
	if first, last := all[0], all[len(all)-1]; first.Log != tools.Log || last.Error != "" {
		t.Errorf("the setup was told to start as %+v and to end as %+v, want the log and no error", first, last)
	}
	for i, step := range all[1 : len(all)-1] {
		if step.Index != i/2 {
			t.Errorf("the step %+v is told at %d, want %d", step, step.Index, i/2)
		}
	}
}

// The page stops the setup it started. It is told the setup ended and why,
// and what the setup finished is kept.
func TestTheWindowStopsTheSetupItStarted(t *testing.T) {
	toolstest.Python(t)
	useHome(t)
	steps := newTold(func(s SetupStep) bool {
		return s.Kind == StepRunning && strings.HasPrefix(s.Step.Name, "fetch the grammars")
	})
	service := New(Options{Core: openCoreFetchingFrom(t, toolstest.Waiting(t, toolstest.Sources(t))), SettingUp: steps.tell})
	ctx := context.Background()

	ended := make(chan error, 1)
	go func() {
		_, err := service.SetUpTools(ctx)
		ended <- err
	}()
	steps.waitRunning(t)
	running, err := service.Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stop, _ := running.Status.Control(status.StopSetup); running.Status.Use != status.SettingUpHere || !stop.Enabled {
		t.Fatalf("the tools while the window sets them up: %+v, want the stop enabled", running.Status)
	}

	stopped, err := service.StopSetup(ctx)
	if err != nil {
		t.Fatalf("StopSetup: %v", err)
	}
	if stopped.Status.Use != status.ToolsIdle || stopped.Status.State != status.ToolsIncomplete {
		t.Errorf("the tools after the stop: %+v, want nothing running and the grammars missing", stopped.Status)
	}
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("the stopped setup returned %v, want the stop", err)
	}
	all := steps.all()
	if last := all[len(all)-1]; last.Kind != StepEnded || !strings.Contains(last.Error, "was stopped") {
		t.Errorf("the page was last told %+v, want the end of the setup and why", last)
	}
}

// measuredShop registers the shop with a confirmed recipe of the commands
// given, and opens a core whose tools are set up with the stand-in tools.
func measuredShop(t *testing.T, install string, tell func(MeasureStep)) *Service {
	t.Helper()
	toolstest.Python(t)
	confirmedShop(t, install, "exit 0", marked)
	sources := toolstest.Sources(t)
	sources.Tools = toolstest.FakeTools()
	t.Setenv(toolstest.RecordVariable, t.TempDir())
	c := openCoreFetchingFrom(t, sources)
	if _, err := c.SetUpTools(context.Background(), core.SetupProgress{}); err != nil {
		t.Fatalf("SetUpTools: %v", err)
	}
	return New(Options{Core: c, Measuring: tell})
}

// The window measures a project as the command does, and the page is told
// each command of the recipe and each run of a tool as it starts and as it
// ends. What they printed is in the log only, and the sample the window gets
// is the one the command shows.
func TestTheWindowMeasuresAndIsToldEachCommandAndTool(t *testing.T) {
	useHome(t)
	steps := newTold(func(s MeasureStep) bool { return s.Kind == StepRunning })
	service := measuredShop(t, printsTheSecret(), steps.tell)
	ctx := context.Background()

	sample, err := service.MeasureQuality(ctx, "shop")
	if err != nil {
		t.Fatalf("MeasureQuality: %v", err)
	}
	quality, err := service.Quality(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if len(quality.Samples) != 1 || quality.Status.Use != status.ToolsIdle {
		t.Fatalf("the quality after the measurement: %+v, want its one sample and nothing running", quality)
	}
	// The command carries the tools it was built with, and the window here
	// the stand-ins, so the two agree on what was kept and not on whether
	// the tools are set up.
	var printed core.Quality
	if err := json.Unmarshal([]byte(command(t, "quality", "show", "--project", "shop", "--json")), &printed); err != nil {
		t.Fatal(err)
	}
	sameAsPrinted(t, "the sample", sample, mustJSON(t, printed.Samples[0]))

	var got []string
	for _, step := range steps.all() {
		line := step.Kind
		switch {
		case step.Command != nil:
			line += " " + string(step.Command.Step) + ": " + string(step.Command.Outcome)
		case step.Tool != nil:
			line += " " + step.Tool.Tool + ": " + string(step.Tool.Outcome)
		}
		got = append(got, line)
	}
	want := []string{
		"started",
		"running install: running", "ran install: passed",
		"running test: running", "ran test: passed",
		"running lint: running", "ran lint: passed",
		"running crapper: running", "ran crapper: passed",
		"running dryer: running", "ran dryer: passed",
	}
	for range sample.Detail.Mutated[:min(1, len(sample.Detail.Mutated))] {
		want = append(want, "running mutator: running", "ran mutator: passed")
	}
	want = append(want, "ended")
	if !slices.Equal(got, want) {
		t.Errorf("the page was told\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	all := steps.all()
	if first, last := all[0], all[len(all)-1]; first.Commit != sample.Commit || first.Log != quality.Log || first.Project != "shop" || last.Error != "" {
		t.Errorf("the measurement was told to start as %+v and to end as %+v, want the commit, the log and no error", first, last)
	}
	for i, step := range all[1 : len(all)-1] {
		if step.Index != i/2 {
			t.Errorf("the step %+v is told at %d, want %d", step, step.Index, i/2)
		}
	}

	// The log holds what was printed, and nothing the page is told does.
	printedText, err := os.ReadFile(quality.Log)
	if err != nil || !strings.Contains(string(printedText), "not-a-real-one") {
		t.Fatalf("the log holds %q (err %v), want what the commands printed", printedText, err)
	}
	for what, value := range map[string]any{"the steps": all, "the answer": sample} {
		if text := mustJSON(t, value); strings.Contains(text, "not-a-real-one") || strings.Contains(text, "SECRET-FROM-A-TOOL") {
			t.Errorf("%s hold what a command or a tool printed: %s", what, text)
		}
	}
	if _, err := os.Stat(home(t).MeasureDir("1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the working tree of the measurement is still there: %v", err)
	}
}

// The page stops the measurement it started. It is told the measurement
// ended and why nothing was kept, and the tree is gone when the stop answers.
func TestTheWindowStopsTheMeasurementItStarted(t *testing.T) {
	useHome(t)
	steps := newTold(func(s MeasureStep) bool { return s.Kind == StepRunning })
	service := measuredShop(t, waits(), steps.tell)
	ctx := context.Background()

	ended := make(chan error, 1)
	go func() {
		_, err := service.MeasureQuality(ctx, "shop")
		ended <- err
	}()
	steps.waitRunning(t)
	running, err := service.Quality(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if stop, _ := running.Status.Control(status.StopMeasurement); running.Status.Use != status.MeasuringHere || running.Status.Measured != "shop" || !stop.Enabled {
		t.Fatalf("the quality while the window measures: %+v, want the stop enabled", running.Status)
	}

	stopped, err := service.StopMeasurement(ctx, "shop")
	if err != nil {
		t.Fatalf("StopMeasurement: %v", err)
	}
	if stopped.Status.Use != status.ToolsIdle || len(stopped.Samples) != 0 {
		t.Errorf("the quality after the stop: %+v, want nothing running and no sample", stopped)
	}
	if _, err := os.Stat(home(t).MeasureDir("1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the working tree of the measurement is still there after the stop: %v", err)
	}
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("the stopped measurement returned %v, want the stop", err)
	}
	all := steps.all()
	if last := all[len(all)-1]; last.Kind != StepEnded || !strings.Contains(last.Error, "nothing of it is kept") {
		t.Errorf("the page was last told %+v, want the end of the measurement and why nothing was kept", last)
	}
}

// The page types the steps by hand in frontend/src/core.ts, as the bindings
// do not see an event, so their shape is pinned here: every field is always
// there, and what a step is not about is null.
func TestASetupStepAndAMeasureStepAreWrittenAsThePageReadsIt(t *testing.T) {
	for _, tc := range []struct {
		step any
		want string
	}{
		{
			SetupStep{Kind: StepStarted, Log: "/home/logs/tools.log"},
			`{"kind":"started","log":"/home/logs/tools.log","index":0,"step":null,"error":""}`,
		},
		{
			SetupStep{Kind: StepRan, Index: 1, Step: &qualitytools.Step{Name: "install the pinned packages", Done: true, Millis: 1200}},
			`{"kind":"ran","log":"","index":1,"step":{"name":"install the pinned packages","done":true,"millis":1200},"error":""}`,
		},
		{
			MeasureStep{Project: "shop", Kind: StepStarted, Commit: "c0ffee", Log: "/home/logs/measure-1.log"},
			`{"project":"shop","kind":"started","commit":"c0ffee","log":"/home/logs/measure-1.log","index":0,"command":null,"tool":null,"error":""}`,
		},
		{
			MeasureStep{Project: "shop", Kind: StepRunning, Index: 3, Tool: &core.ToolRun{Tool: "crapper", Outcome: setup.Running}},
			`{"project":"shop","kind":"running","commit":"","log":"","index":3,"command":null,` +
				`"tool":{"tool":"crapper","outcome":"running","exitCode":0,"millis":0,"note":""},"error":""}`,
		},
		{
			MeasureStep{Project: "shop", Kind: StepEnded, Error: "stopped"},
			`{"project":"shop","kind":"ended","commit":"","log":"","index":0,"command":null,"tool":null,"error":"stopped"}`,
		},
	} {
		if text, err := json.Marshal(tc.step); err != nil || string(text) != tc.want {
			t.Errorf("a step is written as\n%s (err %v)\nwant\n%s", text, err, tc.want)
		}
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(value); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}
