package core

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/standin"
	"github.com/mika-rafie/alamino/internal/types"
)

// The programs a run of the cards starts: cmd/fakeagent as claude, which
// resumes a session, and as copilot, which cannot, and the alamino program
// the helper commands of a role call. They are built once, for the tests
// that run cards, and removed when the tests end.
var (
	programsOnce sync.Once
	programsDir  string
	programsErr  error
)

func removePrograms() {
	if programsDir != "" {
		os.RemoveAll(programsDir)
	}
}

func cardPrograms(t *testing.T) string {
	t.Helper()
	programsOnce.Do(func() {
		if programsDir, programsErr = os.MkdirTemp("", "alamino-core-programs-"); programsErr == nil {
			programsErr = buildPrograms(programsDir)
		}
	})
	if programsErr != nil {
		t.Fatal(programsErr)
	}
	return programsDir
}

func buildPrograms(dir string) error {
	build := func(out, pkg string) error {
		cmd := exec.Command("go", "build", "-o", out, pkg)
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if text, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("build %s: %v\n%s", pkg, err, text)
		}
		return nil
	}
	fake := filepath.Join(dir, exe("fakeagent"))
	if err := build(fake, "github.com/mika-rafie/alamino/cmd/fakeagent"); err != nil {
		return err
	}
	for _, name := range []string{"claude", "copilot"} {
		if err := standin.Copy(fake, filepath.Join(dir, exe(name))); err != nil {
			return err
		}
	}
	alamino := filepath.Join(dir, exe("alamino"))
	if err := build(alamino, "github.com/mika-rafie/alamino/cmd/alamino"); err != nil {
		return err
	}
	// Run once, so the first run a turn times is not the one the system
	// checks the new program on.
	if out, err := exec.Command(alamino, "version").CombinedOutput(); err != nil {
		return fmt.Errorf("run the alamino program once: %v\n%s", err, out)
	}
	return nil
}

func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// cardRun is a registered shop whose recipe is confirmed, with the fake
// agent standing in for every agent, ready to start and run cards.
type cardRun struct {
	t        *testing.T
	c        *Core
	home     *paths.Paths
	checkout *gittest.Repo
	bin      string
	// log is where the fake agent writes each call, and runs where it writes
	// each command a call ran.
	log, runs string
	opts      CardOptions
}

// preparable is a recipe that runs on every system: it installs, and
// copies a file git ignores.
func preparable(install string) recipe.Recipe {
	return recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{{
		Path: "api", Install: []string{install}, Test: []string{"exit 9"},
	}}, Copy: []string{"api/.env"}}
}

func newCardRun(t *testing.T, lib *pack.Library, scenario string) *cardRun {
	t.Helper()
	c, home := newCore(t)
	bin := cardPrograms(t)
	c.packs = lib
	c.agentPrograms = map[types.AgentName]string{
		types.AgentClaude:  filepath.Join(bin, exe("claude")),
		types.AgentCopilot: filepath.Join(bin, exe("copilot")),
	}
	checkout, _ := confirmed(t, c, preparable("echo installed> made.txt"))
	f := &cardRun{
		t: t, c: c, home: home, checkout: checkout, bin: bin,
		log: filepath.Join(t.TempDir(), "calls.jsonl"), runs: filepath.Join(t.TempDir(), "runs.jsonl"),
		opts: CardOptions{Program: filepath.Join(bin, exe("alamino")), UntilIdle: true},
	}
	f.scenario(scenario)
	t.Setenv("FAKEAGENT_LOG", f.log)
	t.Setenv("FAKEAGENT_RUNS", f.runs)
	return f
}

// scenario gives the fake agent what to do from now on.
func (f *cardRun) scenario(text string) {
	f.t.Helper()
	file := filepath.Join(f.t.TempDir(), "scenario.yaml")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		f.t.Fatal(err)
	}
	f.t.Setenv("FAKEAGENT_SCENARIO", file)
}

// start adds a task and starts it with a pack.
func (f *cardRun) start(title, packName string) Task {
	f.t.Helper()
	task := add(f.t, f.c, "shop", title)
	started, err := f.c.StartTask(ctx, task.ID, packName)
	if err != nil {
		f.t.Fatalf("StartTask: %v", err)
	}
	return started
}

// run runs the cards until none has anything to run.
func (f *cardRun) run() {
	f.t.Helper()
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	opts := f.opts
	opts.Problem = func(card int64, err error) { f.t.Errorf("card %d: %v", card, err) }
	if err := f.c.RunCards(runCtx, opts); err != nil {
		f.t.Fatalf("RunCards: %v", err)
	}
	if runCtx.Err() != nil {
		f.t.Fatalf("the cards ran for too long:\n%s", f.ran())
	}
}

// task reads a task again.
func (f *cardRun) task(id int64) Task {
	f.t.Helper()
	task, err := f.c.Task(ctx, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return task
}

// turns returns the role and the step of each turn of a task, in order.
func (f *cardRun) turns(id int64) []string {
	f.t.Helper()
	turns, err := f.c.TurnsOfTask(ctx, id)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, turn := range turns.Turns {
		out = append(out, turn.Role+" "+turn.Step+" "+turn.Kind)
	}
	return out
}

// facts reads what is recorded of the card of a task.
func (f *cardRun) facts(id int64) handoff.Facts {
	f.t.Helper()
	read, err := f.c.cardOfTask(ctx, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return read.facts
}

func roleFacts(facts handoff.Facts, role string) handoff.RoleFacts {
	for _, rf := range facts.Roles {
		if rf.Name == role {
			return rf
		}
	}
	return handoff.RoleFacts{}
}

// fakeCall is one call of the fake agent, as it logs it.
type fakeCall struct {
	Agent  string   `json:"agent"`
	Args   []string `json:"args"`
	Prompt string   `json:"prompt"`
	CWD    string   `json:"cwd"`
	Path   string   `json:"path"`
}

func (f *cardRun) calls() []fakeCall {
	f.t.Helper()
	return readLines[fakeCall](f.t, f.log)
}

// ran is what the commands of the calls printed, for a test that fails.
func (f *cardRun) ran() string {
	var b strings.Builder
	for _, run := range readLines[struct {
		Command []string `json:"command"`
		Exit    int      `json:"exit"`
		Output  string   `json:"output"`
	}](f.t, f.runs) {
		fmt.Fprintf(&b, "%v exited %d:\n%s\n", run.Command, run.Exit, run.Output)
	}
	return b.String()
}

func readLines[T any](t *testing.T, path string) []T {
	t.Helper()
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var out []T
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for scanner.Scan() {
		var v T
		if err := json.Unmarshal(scanner.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	return out
}

// handsOff is the actions of a role that commits a change of a file, hands
// it off to another role and passes the audit gate on its next call, which
// is the audit step. A role knows who it is from SWARMFORGE_ROLE, and its
// next call from the draft it left under tmp/, which the gate leaves there
// until the handoff is queued.
func handsOff(role, to, file string) string {
	draft := "tmp/" + role + ".md"
	return fmt.Sprintf(`  - env: {SWARMFORGE_ROLE: %[1]s}
    missing: [%[4]s]
    edits:
      - {path: %[3]s, new: "changed by %[1]s\n"}
      - {path: %[4]s, new: "type: git_handoff\nto: %[2]s\n\nThe work of %[1]s.\n"}
    git:
      - [add, %[3]s]
      - [-c, user.name=Role, -c, user.email=role@example.invalid, commit, -q, -m, "change by %[1]s"]
    run:
      - [ready_for_next.sh]
      - [swarm_handoff.sh, %[4]s]
  - env: {SWARMFORGE_ROLE: %[1]s}
    exists: [%[4]s]
    run:
      - [swarm_handoff.sh, %[4]s]
`, role, to, file, draft)
}

func TestATwoPackCardGoesDownItsRolesAndIsFullyRun(t *testing.T) {
	f := newCardRun(t, nil, "actions:\n"+handsOff("coder", "cleaner", "feature.txt")+handsOff("cleaner", "coder", "feature.txt"))
	before := snapshot(t, f.checkout.Dir)
	task := f.start("Show the total", "")
	if task.Card == nil || task.Card.Pack != DefaultPack {
		t.Fatalf("the started task has the card %+v", task.Card)
	}

	f.run()

	task = f.task(task.ID)
	if task.Card.Failed != nil || task.Card.Question != nil || !task.Card.FullyRun {
		t.Fatalf("the card ends as %+v, failed %+v:\n%s", task.Card, task.Card.Failed, f.ran())
	}
	if p := task.Card.Preparation; p == nil || p.State != "passed" {
		t.Errorf("the preparation is %+v", p)
	}
	want := []string{"coder work ended", "coder audit ended", "cleaner work ended", "cleaner audit ended"}
	if got := f.turns(task.ID); strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("the turns are %v, want %v", got, want)
	}
	// Each role's first handoff was challenged, so each has one audit.
	facts := f.facts(task.ID)
	for _, role := range []string{"coder", "cleaner"} {
		if rf := roleFacts(facts, role); rf.Audits != 1 || rf.Handoffs != 1 || rf.Waiting+rf.InProcess != 0 {
			t.Errorf("%s: %+v", role, rf)
		}
	}
	calls := f.calls()
	if len(calls) != 4 {
		t.Fatalf("the agent was called %d times, want 4: the cleaner's handback to the coder starts no run", len(calls))
	}
	// The audit step continues the session of the first run, and the
	// cleaner receives its item as a batch.
	if !hasArg(calls[1].Args, "--resume") || !hasArg(calls[3].Args, "--resume") || hasArg(calls[0].Args, "--resume") {
		t.Errorf("the audit steps did not resume the session: %v / %v", calls[1].Args, calls[3].Args)
	}
	if item := inboundItem(calls[2].Prompt); !strings.HasPrefix(item, "BATCH: ") {
		t.Errorf("the cleaner's item is not in the BATCH shape:\n%s", item)
	}
	if item := inboundItem(calls[0].Prompt); !strings.HasPrefix(item, "TASK: ") {
		t.Errorf("the coder's item is not in the TASK shape:\n%s", item)
	}
	for _, call := range calls {
		if paths.Canonical(call.CWD) != paths.Canonical(task.Card.Worktree) {
			t.Errorf("a role ran in %s, want the card's worktree %s", call.CWD, task.Card.Worktree)
		}
		dirs := filepath.SplitList(call.Path)
		if len(dirs) < 2 || dirs[0] != f.home.HelpersDir() || dirs[1] != f.home.ToolsCommands() {
			t.Errorf("the PATH of a role starts with %v, want the helpers then the tools' commands", dirs[:min(2, len(dirs))])
		}
	}
	// The worktree was made ready: its file copied owner-only and passed
	// over by git, and its install run.
	if text, err := os.ReadFile(filepath.Join(task.Card.Worktree, "api", ".env")); err != nil || string(text) != "KEY=from-the-checkout\n" {
		t.Errorf("the copied file reads %q, %v", text, err)
	}
	if _, err := os.Stat(filepath.Join(task.Card.Worktree, "api", "made.txt")); err != nil {
		t.Errorf("the install did not run: %v", err)
	}
	if status := gittest.Run(t, task.Card.Worktree, "status", "--porcelain", "--ignored=no", "--", "api/.env"); status != "" {
		t.Errorf("git sees the copied file: %q", status)
	}
	// Nothing of the person's checkout changed.
	sameSnapshot(t, "the checkout", before, snapshot(t, f.checkout.Dir))
}

// inboundItem is the item at the end of the text of a new run.
func inboundItem(prompt string) string {
	_, item, _ := strings.Cut(prompt, ": the inbound item -----\n")
	return item
}

func hasArg(args []string, arg string) bool {
	for _, a := range args {
		if a == arg {
			return true
		}
	}
	return false
}
