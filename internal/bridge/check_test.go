package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/cli"
	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

// marked is a command whose text holds markup and the characters a shell
// obeys. It passes on every system.
const marked = `echo "<b>linted</b>" && exit 0`

// printsTheSecret is a command that prints the file the recipe copies.
func printsTheSecret() string {
	if runtime.GOOS == "windows" {
		return "type .env"
	}
	return "cat .env"
}

// waits is a command that runs for half a minute unless it is stopped.
func waits() string {
	if runtime.GOOS == "windows" {
		return "ping -n 31 127.0.0.1 > NUL"
	}
	return "sleep 30"
}

// confirmedShop registers the shop with a file git ignores in its checkout,
// gives it a recipe of the commands given and confirms it, with the command.
// It returns the repository that stands in for the shop on GitHub.
func confirmedShop(t *testing.T, install, test, lint string) *gittest.Repo {
	t.Helper()
	origin := shopWithSecrets(t)
	confirmRecipe(t, install, test, lint)
	return origin
}

// confirmRecipe gives the shop a recipe of the commands given and confirms
// it, with the command.
func confirmRecipe(t *testing.T, install, test, lint string) {
	t.Helper()
	written, err := json.Marshal(map[string]any{"recipe": map[string]any{
		"version": 1,
		"folders": []map[string]any{{"path": ".", "install": []string{install}, "test": []string{test}, "lint": []string{lint}}},
		"copy":    []string{".env"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "recipe.json")
	if err := os.WriteFile(file, written, 0o600); err != nil {
		t.Fatal(err)
	}
	command(t, "recipe", "set", "--project", "shop", "--from", file)
	var shown core.ProjectRecipe
	if err := json.Unmarshal([]byte(command(t, "recipe", "show", "--project", "shop", "--json")), &shown); err != nil {
		t.Fatal(err)
	}
	command(t, "recipe", "confirm", "--project", "shop", shown.Fingerprint)
}

// steps keeps the steps of a check the page is told, as they come.
type steps struct {
	mu   sync.Mutex
	told []CheckStep
	// running is told each command that starts.
	running chan setup.Command
}

func newSteps() *steps { return &steps{running: make(chan setup.Command, 16)} }

func (s *steps) tell(step CheckStep) {
	s.mu.Lock()
	s.told = append(s.told, step)
	s.mu.Unlock()
	if step.Kind == CheckRunning {
		s.running <- *step.Command
	}
}

func (s *steps) all() []CheckStep {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.told)
}

// waitRunning waits for the first command of a check to start.
func (s *steps) waitRunning(t *testing.T) setup.Command {
	t.Helper()
	select {
	case command := <-s.running:
		return command
	case <-time.After(30 * time.Second):
		t.Fatal("no command of the check started")
		return setup.Command{}
	}
}

// home is the home useHome gave.
func home(t *testing.T) *paths.Paths {
	t.Helper()
	h, err := paths.New()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// The window checks a recipe as the command does, and the page is told
// each command as it starts and as it ends, as typed. What the commands
// printed is in the log only, and reaches neither the page nor the answer.
func TestTheWindowChecksTheRecipeAndIsToldEachCommand(t *testing.T) {
	useHome(t)
	confirmedShop(t, "echo installed> made.txt", printsTheSecret(), marked)
	told := newSteps()
	service := New(Options{Core: openCore(t), Checking: told.tell})

	checked, err := service.CheckRecipe(context.Background(), "shop")
	if err != nil {
		t.Fatalf("CheckRecipe: %v", err)
	}
	sameAsPrinted(t, "the checked recipe", checked, command(t, "recipe", "show", "--project", "shop", "--json"))
	if checked.Check == nil || !checked.Check.Passed || checked.Status.Checking != status.NotChecking {
		t.Fatalf("the checked recipe is %+v, want a check that passed and none running", checked)
	}

	var got []string
	for _, step := range told.all() {
		line := step.Kind
		if step.Command != nil {
			line += " " + strconv.Itoa(step.Index) + " " + string(step.Command.Step) + " " + step.Command.Command + ": " + string(step.Command.Outcome)
		}
		got = append(got, line)
	}
	want := []string{
		"started",
		"running 0 install echo installed> made.txt: running",
		"ran 0 install echo installed> made.txt: passed",
		"running 1 test " + printsTheSecret() + ": running",
		"ran 1 test " + printsTheSecret() + ": passed",
		"running 2 lint " + marked + ": running",
		"ran 2 lint " + marked + ": passed",
		"ended",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the page was told\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	all := told.all()
	if first, last := all[0], all[len(all)-1]; first.Commit != checked.Check.Commit || first.Log != checked.Check.Log || first.Project != "shop" || last.Error != "" {
		t.Errorf("the check was told to start as %+v and to end as %+v, want the commit, the log and no error", first, last)
	}

	// The log holds what was printed, and nothing the page is told does.
	printed, err := os.ReadFile(checked.Check.Log)
	if err != nil || !strings.Contains(string(printed), "not-a-real-one") || !strings.Contains(string(printed), "<b>linted</b>") {
		t.Fatalf("the log holds %q (err %v), want what the commands printed", printed, err)
	}
	for what, value := range map[string]any{"the steps": all, "the answer": checked} {
		text, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(text, []byte("not-a-real-one")) {
			t.Errorf("%s hold what a command printed: %s", what, text)
		}
	}
	if _, err := os.Stat(home(t).CheckDir("1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the working tree of the check is still there: %v", err)
	}
}

// The page stops the check it started. It is told the check ended and why
// nothing was kept, and the tree is gone when the stop answers.
func TestTheWindowStopsTheCheckItStarted(t *testing.T) {
	useHome(t)
	confirmedShop(t, waits(), "exit 0", "exit 0")
	told := newSteps()
	service := New(Options{Core: openCore(t), Checking: told.tell})
	ctx := context.Background()

	ended := make(chan error, 1)
	go func() {
		_, err := service.CheckRecipe(ctx, "shop")
		ended <- err
	}()
	told.waitRunning(t)

	running, err := service.Recipe(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if stop, _ := running.Status.Control(status.StopCheck); running.Status.Checking != status.CheckingHere || !stop.Enabled {
		t.Fatalf("the status while the window checks is %+v, want it checking here with stop enabled", running.Status)
	}

	stopped, err := service.StopCheck(ctx, "shop")
	if err != nil {
		t.Fatalf("StopCheck: %v", err)
	}
	if stopped.Status.Checking != status.NotChecking || stopped.Check != nil {
		t.Errorf("the recipe after the stop is %+v, want no check running and none kept", stopped)
	}
	if _, err := os.Stat(home(t).CheckDir("1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the working tree of the check is still there after the stop: %v", err)
	}
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("the stopped check returned %v, want the stop", err)
	}
	all := told.all()
	if last := all[len(all)-1]; last.Kind != CheckEnded || !strings.Contains(last.Error, "nothing of it is kept") {
		t.Errorf("the page was last told %+v, want the end of the check and why nothing was kept", last)
	}

	if _, err := service.StopCheck(ctx, "shop"); !errors.As(err, new(*core.Refusal)) {
		t.Errorf("stopping when no check runs returned %v, want the refusal of the status", err)
	}
}

// A check run by alamino recipe check, in another program, shows in the
// window as running: the check control is disabled with its reason, the core
// refuses a second check and a stop from the window, and once the command's
// check ends the window can check again.
func TestACheckOfTheCommandShowsInTheWindow(t *testing.T) {
	useHome(t)
	confirmedShop(t, waits(), "exit 0", "exit 0")
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()

	commanding, stopCommand := context.WithCancel(ctx)
	defer stopCommand()
	commandEnded := make(chan int, 1)
	go func() {
		var out, errOut bytes.Buffer
		commandEnded <- cli.Run(commanding, []string{"recipe", "check", "--project", "shop"}, strings.NewReader(""), &out, &errOut)
	}()

	var shown core.ProjectRecipe
	for deadline := time.Now().Add(30 * time.Second); ; {
		var err error
		if shown, err = service.Recipe(ctx, "shop"); err != nil {
			t.Fatal(err)
		}
		if shown.Status.Checking == status.CheckingElsewhere {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the window never saw the check of the command: %+v", shown.Status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	check, _ := shown.Status.Control(status.CheckRecipe)
	if check.Enabled || !strings.Contains(check.Reason, "another alamino program") {
		t.Errorf("the check control is %+v, want it disabled for the check that runs", check)
	}
	var refusal *core.Refusal
	if _, err := service.CheckRecipe(ctx, "shop"); !errors.As(err, &refusal) || refusal.Control != check {
		t.Errorf("a check from the window returned %v, want the refusal of the control shown", err)
	}
	stop, _ := shown.Status.Control(status.StopCheck)
	if _, err := service.StopCheck(ctx, "shop"); stop.Enabled || !errors.As(err, &refusal) || refusal.Control != stop {
		t.Errorf("the stop control is %+v and a stop from the window returned %v, want it refused", stop, err)
	}

	stopCommand()
	if code := <-commandEnded; code == 0 {
		t.Error("the stopped command exited with 0")
	}
	after, err := service.Recipe(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if check, _ := after.Status.Control(status.CheckRecipe); after.Status.Checking != status.NotChecking || !check.Enabled {
		t.Errorf("after the command's check the status is %+v, want a check enabled again", after.Status)
	}
}

// The page types a step by hand in frontend/src/core.ts, as the bindings do
// not see an event, so its shape is pinned here: every field is always
// there, and a step without a command has null in its place.
func TestACheckStepIsWrittenAsThePageReadsIt(t *testing.T) {
	for _, tc := range []struct {
		step CheckStep
		want string
	}{
		{
			CheckStep{Project: "shop", Kind: CheckStarted, Commit: "c0ffee", Log: "/home/logs/check-1.log"},
			`{"project":"shop","kind":"started","commit":"c0ffee","log":"/home/logs/check-1.log","index":0,"command":null,"error":""}`,
		},
		{
			CheckStep{Project: "shop", Kind: CheckRan, Index: 2, Command: &setup.Command{
				Folder: "web", Step: "lint", Command: "pnpm lint", Outcome: setup.Failed, ExitCode: 1, Millis: 1200,
			}},
			`{"project":"shop","kind":"ran","commit":"","log":"","index":2,"command":{"folder":"web","step":"lint",` +
				`"command":"pnpm lint","outcome":"failed","exitCode":1,"millis":1200,"note":""},"error":""}`,
		},
		{
			CheckStep{Project: "shop", Kind: CheckEnded, Error: "stopped"},
			`{"project":"shop","kind":"ended","commit":"","log":"","index":0,"command":null,"error":"stopped"}`,
		},
	} {
		if text, err := json.Marshal(tc.step); err != nil || string(text) != tc.want {
			t.Errorf("a step is written as\n%s (err %v)\nwant\n%s", text, err, tc.want)
		}
	}
}
