package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/pack/packtest"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/standin"
	"github.com/mika-rafie/alamino/internal/status"
	"github.com/mika-rafie/alamino/internal/types"
)

// The programs a run of the cards starts: cmd/fakeagent as claude, which
// resumes a session, and as copilot, which cannot, and the alamino program
// the helper commands of a role call, with the packs built in or, as
// cmd/fixturealamino, the fixture packs. They are built once, for the tests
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
	// One go build for the three, which compiles and links them side by side
	// and writes each in dir under the name of its package.
	cmd := exec.Command("go", "build", "-o", dir+string(filepath.Separator),
		"github.com/mika-rafie/alamino/cmd/fakeagent",
		"github.com/mika-rafie/alamino/cmd/alamino",
		"github.com/mika-rafie/alamino/cmd/fixturealamino")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if text, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build the programs: %v\n%s", err, text)
	}
	fake := filepath.Join(dir, exe("fakeagent"))
	for _, name := range []string{"claude", "copilot"} {
		if err := standin.Copy(fake, filepath.Join(dir, exe(name))); err != nil {
			return err
		}
	}
	for _, name := range []string{"alamino", "fixturealamino"} {
		program := filepath.Join(dir, exe(name))
		// Run once, so the first run a turn times is not the one the system
		// checks the new program on.
		if out, err := exec.Command(program, "version").CombinedOutput(); err != nil {
			return fmt.Errorf("run %s once: %v\n%s", name, err, out)
		}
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
	// origin is the repository that stands in for the shop's on GitHub.
	origin *gittest.Repo
	bin    string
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
	return newCardRunWith(t, lib, preparable("echo installed> made.txt"), scenario)
}

// newCardRunWith is newCardRun with a recipe of its own.
func newCardRunWith(t *testing.T, lib *pack.Library, r recipe.Recipe, scenario string) *cardRun {
	t.Helper()
	c, home := newCore(t)
	bin := cardPrograms(t)
	if lib != nil {
		c.UsePacks(lib)
	}
	c.agentPrograms = map[types.AgentName]string{
		types.AgentClaude:  filepath.Join(bin, exe("claude")),
		types.AgentCopilot: filepath.Join(bin, exe("copilot")),
	}
	checkout, origin := confirmed(t, c, r)
	// The helper commands of a role call a program that carries the packs
	// the core carries.
	program := "alamino"
	if lib != nil {
		program = "fixturealamino"
	}
	f := &cardRun{
		t: t, c: c, home: home, checkout: checkout, origin: origin, bin: bin,
		log: filepath.Join(t.TempDir(), "calls.jsonl"), runs: filepath.Join(t.TempDir(), "runs.jsonl"),
		opts: CardOptions{Program: filepath.Join(bin, exe(program)), UntilIdle: true},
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
	if waitOf(task, status.WaitFailed) != nil || waitOf(task, status.WaitQuestion) != nil || !fullyRun(task) {
		t.Fatalf("the card ends as %+v:\n%s", task.Status, f.ran())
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

// eventually waits for a condition, and fails when it does not come.
// fullyRun says the status of a task says its card went down its whole
// pack.
func fullyRun(task Task) bool { return task.Status.State == status.FullyRun }

// waitOf returns the first thing of a kind that waits on the person about a
// task, or nil.
func waitOf(task Task, kind status.WaitKind) *status.Wait {
	for i, w := range task.Status.Waits {
		if w.Kind == kind {
			return &task.Status.Waits[i]
		}
	}
	return nil
}

// failedAt returns the step of the line of a task that failed, or nil.
func failedAt(task Task) *status.Step {
	for i, step := range task.Status.Steps {
		if step.State == status.StepFailed {
			return &task.Status.Steps[i]
		}
	}
	return nil
}

// stepCan says a step holds the control of an action, enabled.
func stepCan(step status.Step, action status.Action) bool {
	for _, control := range step.Controls {
		if control.Action == action {
			return control.Enabled
		}
	}
	return false
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// background runs the cards until the function it returns is called, which
// waits for the run to end.
func (f *cardRun) background() (stop func()) {
	f.t.Helper()
	runCtx, cancel := context.WithCancel(ctx)
	opts := f.opts
	opts.UntilIdle = false
	opts.Problem = func(card int64, err error) { f.t.Errorf("card %d: %v", card, err) }
	done := make(chan error, 1)
	go func() { done <- f.c.RunCards(runCtx, opts) }()
	return func() {
		cancel()
		if err := <-done; err != nil {
			f.t.Errorf("RunCards: %v", err)
		}
	}
}

// reopen closes the core, as quitting alamino does, and opens the home
// again.
func (f *cardRun) reopen() {
	f.t.Helper()
	if err := f.c.Close(); err != nil {
		f.t.Fatalf("Close: %v", err)
	}
	c, err := Open(f.home)
	if err != nil {
		f.t.Fatalf("Open: %v", err)
	}
	f.t.Cleanup(func() { c.Close() })
	c.now, c.sessions, c.packs, c.agentPrograms = f.c.now, f.c.sessions, f.c.packs, f.c.agentPrograms
	f.c = c
}

func TestAChangedCandidateIsChallengedAgainAndAFixturePackRuns(t *testing.T) {
	// The maker changes its work in its audit step, so its handoff is
	// challenged a second time, and passes on the third call.
	f := newCardRun(t, packtest.Library(t), `actions:
  - env: {SWARMFORGE_ROLE: maker}
    exists: [tmp/maker.md]
    missing: [tmp/maker-changed]
    edits:
      - {path: feature.txt, new: "changed again by maker\n"}
      - {path: tmp/maker-changed, new: "yes\n"}
    git:
      - [add, feature.txt]
      - [-c, user.name=Role, -c, user.email=role@example.invalid, commit, -q, -m, "change again by maker"]
    run:
      - [swarm_handoff.sh, tmp/maker.md]
`+handsOff("maker", "checker", "feature.txt")+handsOff("checker", "maker", "feature.txt"))
	task := f.start("Count the items", "pair")
	f.run()

	task = f.task(task.ID)
	if !fullyRun(task) {
		t.Fatalf("the card ends as %+v:\n%s", task.Status, f.ran())
	}
	want := []string{"maker work ended", "maker audit ended", "maker audit ended", "checker work ended", "checker audit ended"}
	if got := f.turns(task.ID); strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("the turns are %v, want %v", got, want)
	}
	facts := f.facts(task.ID)
	if maker := roleFacts(facts, "maker"); maker.Audits != 2 || maker.Handoffs != 1 {
		t.Errorf("maker: %+v, want two audits and one handoff", maker)
	}
	if checker := roleFacts(facts, "checker"); checker.Audits != 1 || checker.Handoffs != 1 {
		t.Errorf("checker: %+v", checker)
	}
	// The turns are read per role, in the order of the pack.
	turns, err := f.c.TurnsOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns.Roles) != 2 || turns.Roles[0].Role != "maker" || turns.Roles[0].Calls != 3 || turns.Roles[1].Calls != 2 {
		t.Errorf("the turns by role are %+v", turns.Roles)
	}
}

func TestARunStoppedMidTurnIsResumedAndItsItemDoneOnce(t *testing.T) {
	beat := filepath.Join(t.TempDir(), "beat")
	t.Setenv("ALAMINO_TEST_BEAT", beat)
	// The first call of the coder never ends by itself, and leaves a process
	// running. Once the program is restarted, the marker the test leaves
	// lets the coder do its work.
	f := newCardRun(t, nil, `actions:
  - env: {SWARMFORGE_ROLE: coder}
    missing: [tmp/restarted]
    background: ALAMINO_TEST_BEAT
    delay_ms: 120000
`+handsOff("coder", "cleaner", "feature.txt")+handsOff("cleaner", "coder", "feature.txt"))
	task := f.start("Show the total", "")
	stop := f.background()
	eventually(t, "the coder's turn runs", func() bool {
		turn := f.task(task.ID).Card.Turn
		return turn != nil && !turn.Queued && fileExists(beat)
	})
	if card := f.task(task.ID).Card; card.Runner != Here {
		t.Errorf("the card is run %q, want here", card.Runner)
	}
	// alamino quits in the middle of the turn.
	stop()
	f.reopen()
	assertStill(t, beat)
	if card := f.task(task.ID).Card; card.Runner != Nowhere || card.Turn != nil {
		t.Errorf("after the program stopped the card shows the runner %q and the turn %+v", card.Runner, card.Turn)
	}

	worktree := f.task(task.ID).Card.Worktree
	if err := os.MkdirAll(filepath.Join(worktree, "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "tmp", "restarted"), []byte("yes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.run()

	task = f.task(task.ID)
	if !fullyRun(task) {
		t.Fatalf("the card ends as %+v:\n%s", task.Status, f.ran())
	}
	want := []string{"coder work stopped", "coder resume ended", "coder audit ended", "cleaner work ended", "cleaner audit ended"}
	if got := f.turns(task.ID); strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("the turns are %v, want %v", got, want)
	}
	// The item the coder had in process is the one it finished: the resumed
	// run was given it again, handed it off once and committed its work
	// once.
	read, err := f.c.cardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	var mine []db.RoleTurn
	for _, turn := range read.turns {
		if turn.Role == "coder" {
			mine = append(mine, turn)
		}
	}
	if len(mine) != 3 || mine[0].ItemID != mine[1].ItemID || mine[1].ItemID != mine[2].ItemID {
		t.Errorf("the coder's turns were for other items: %+v", mine)
	}
	if coder := roleFacts(read.facts, "coder"); coder.Handoffs != 1 {
		t.Errorf("coder: %+v, want one handoff", coder)
	}
	if log := gittest.Run(t, worktree, "log", "--format=%s"); strings.Count(log, "change by coder") != 1 {
		t.Errorf("the coder's work was committed other than once:\n%s", log)
	}
	// The stopped run was cut off before it reported its session, so the
	// run that resumes it starts anew with the whole text and the same item.
	calls := f.calls()
	if len(calls) < 2 || hasArg(calls[1].Args, "--resume") || !strings.HasPrefix(inboundItem(calls[1].Prompt), "TASK: ") {
		t.Errorf("the run after the restart is not a new run on the same item: %+v", calls[min(1, len(calls)-1)].Args)
	}
	if turns, _ := f.c.TurnsOfTask(ctx, task.ID); len(turns.Turns) < 2 || !turns.Turns[1].Fresh {
		t.Errorf("the run after the restart is not recorded as a new run in the place of a resume: %+v", turns.Turns)
	}
}

// A card whose worktree cannot be cleared of what a program that stopped
// left there waits for a retry with the reason, while the run goes on and
// the other cards run; the retry tries again.
func TestACardWhoseWorktreeCannotBeClearedWaitsAndTheOthersRun(t *testing.T) {
	f := newCardRun(t, nil, `actions:
  - env: {SWARMFORGE_ROLE: coder}
    missing: [tmp/restarted]
    delay_ms: 120000
`+handsOff("coder", "cleaner", "feature.txt")+handsOff("cleaner", "coder", "feature.txt"))
	held, other := f.start("Show the total", ""), f.start("Show the count", "")
	stop := f.background()
	eventually(t, "the coders' turns run", func() bool {
		a, b := f.task(held.ID).Card.Turn, f.task(other.ID).Card.Turn
		return a != nil && !a.Queued && b != nil && !b.Queued
	})
	stop()
	for _, task := range []Task{held, other} {
		dir := filepath.Join(f.task(task.ID).Card.Worktree, "tmp")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "restarted"), []byte("yes\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A program that was killed left a turn of the first card going on.
	read, err := f.c.cardOfTask(ctx, held.ID)
	if err != nil {
		t.Fatal(err)
	}
	last := read.turns[len(read.turns)-1]
	left, err := f.c.db.AddRoleTurn(ctx, db.NewRoleTurn{
		CardID: read.card.ID, Role: last.Role, ItemID: last.ItemID, Step: stepResume, Agent: last.Agent, Run: last.Run, QueuedAt: f.c.now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.c.db.StartRoleTurn(ctx, left, f.c.now()); err != nil {
		t.Fatal(err)
	}
	heldDir := paths.Canonical(f.c.home.CardDir(itoa(read.card.ID)))
	cannot := errors.New("ps cannot be run")
	f.c.stopping = func(dir string) (int, error) {
		if paths.Canonical(dir) == heldDir {
			return 0, cannot
		}
		return stopProcesses(dir)
	}
	var told []string
	opts := f.opts
	opts.Problem = func(card int64, err error) { told = append(told, fmt.Sprintf("card %d: %v", card, err)) }
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if err := f.c.RunCards(runCtx, opts); err != nil {
		t.Fatalf("RunCards: %v", err)
	}

	if task := f.task(other.ID); !fullyRun(task) {
		t.Errorf("the other card ends as %+v:\n%s", task.Status, f.ran())
	}
	task := f.task(held.ID)
	failed, why := failedAt(task), waitOf(task, status.WaitFailed)
	if failed == nil || failed.Label != "coder" || why == nil || !strings.Contains(why.Text, "could not be stopped") || !strings.Contains(why.Text, cannot.Error()) {
		t.Fatalf("the held card ends as %+v", task.Status)
	}
	if !stepCan(*failed, status.Retry) {
		t.Errorf("the held step does not hold an enabled Retry: %+v", failed.Controls)
	}
	want := []string{"coder work stopped", "coder resume stopped", "coder resume failed"}
	if got := f.turns(held.ID); strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("the turns of the held card are %v, want %v", got, want)
	}
	if len(told) != 1 || !strings.HasPrefix(told[0], fmt.Sprintf("card %d: ", read.card.ID)) || !strings.Contains(told[0], cannot.Error()) {
		t.Errorf("the run told %q, want the worktree that could not be cleared", told)
	}

	// Once the processes can be looked at again, a retry runs the turn.
	f.c.stopping = nil
	if _, err := f.c.RetryTask(ctx, held.ID); err != nil {
		t.Fatalf("RetryTask: %v", err)
	}
	f.run()
	if task := f.task(held.ID); !fullyRun(task) {
		t.Errorf("the retried card ends as %+v:\n%s", task.Status, f.ran())
	}
}

// assertStill fails when the file a background process writes still
// changes, which it does as long as the process lives.
func assertStill(t *testing.T, beat string) {
	t.Helper()
	before, err := os.ReadFile(beat)
	if err != nil {
		t.Fatalf("the background process never wrote: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	if after, err := os.ReadFile(beat); err != nil || string(before) != string(after) {
		t.Errorf("a process of a turn still runs: its count went from %s to %s (err %v)", before, after, err)
	}
}

// asksThenHandsOff is a pair card whose maker asks the person a question
// first, and does its work once it has the answer.
const asksThenHandsOff = `actions:
  - env: {SWARMFORGE_ROLE: maker}
    missing: [tmp/asked]
    edits:
      - {path: tmp/question.txt, new: "How many items does a page show?\n"}
      - {path: tmp/asked, new: "yes\n"}
    run:
      - [pack_dashboard_request.sh, clarify, tmp/question.txt]
`

func TestAnAnswerResumesTheSessionOfAnAgentThatResumes(t *testing.T) {
	for _, tc := range []struct {
		agent types.AgentName
		// resumed says the call after the answer continues the session.
		resumed bool
	}{
		{types.AgentClaude, true},
		{types.AgentCopilot, false},
	} {
		t.Run(string(tc.agent), func(t *testing.T) {
			f := newCardRun(t, packtest.Library(t), asksThenHandsOff+handsOff("maker", "checker", "feature.txt")+handsOff("checker", "maker", "feature.txt"))
			f.opts.DefaultAgent = tc.agent
			task := f.start("Page the items", "pair")
			f.run()

			task = f.task(task.ID)
			q := waitOf(task, status.WaitQuestion)
			if q == nil || q.What != "maker asks a question." || q.Text != "How many items does a page show?" {
				t.Fatalf("the card waits on %+v, the status is %+v:\n%s", q, task.Status, f.ran())
			}
			if control, _ := task.Status.Control(status.Answer); !control.Enabled {
				t.Fatalf("a card that waits for an answer cannot be answered: %+v", control)
			}
			if _, err := f.c.AnswerTask(ctx, task.ID, "Twenty-five."); err != nil {
				t.Fatalf("AnswerTask: %v", err)
			}
			f.run()

			task = f.task(task.ID)
			if !fullyRun(task) || waitOf(task, status.WaitQuestion) != nil {
				t.Fatalf("the card ends as %+v:\n%s", task.Card, f.ran())
			}
			want := []string{"maker work ended", "maker answer ended", "maker audit ended", "checker work ended", "checker audit ended"}
			if got := f.turns(task.ID); strings.Join(got, ", ") != strings.Join(want, ", ") {
				t.Errorf("the turns are %v, want %v", got, want)
			}
			calls := f.calls()
			answered := calls[1]
			if answered.Agent != string(tc.agent) || hasArg(answered.Args, "--resume") != tc.resumed {
				t.Errorf("the call with the answer is %s %v, want resumed %v", answered.Agent, answered.Args, tc.resumed)
			}
			if !strings.Contains(answered.Prompt, "Twenty-five.") {
				t.Errorf("the call with the answer does not give it:\n%s", answered.Prompt)
			}
			// An agent that cannot resume starts again with the whole text,
			// the question and its answer in it.
			if !tc.resumed && (!strings.Contains(answered.Prompt, "How many items does a page show?") || inboundItem(answered.Prompt) == "") {
				t.Errorf("the new run in the place of a resume lacks the question or the item:\n%s", answered.Prompt)
			}
		})
	}
}

// A question can be answered as soon as the status offers Answer, while
// the turn that asked it still runs, and the role is resumed with the
// answer once that turn ends.
func TestAQuestionIsAnsweredWhileTheTurnThatAskedItStillRuns(t *testing.T) {
	f := newCardRun(t, packtest.Library(t), `actions:
  - env: {SWARMFORGE_ROLE: maker}
    missing: [tmp/asked]
    edits:
      - {path: tmp/question.txt, new: "How many items does a page show?\n"}
      - {path: tmp/asked, new: "yes\n"}
    run:
      - [pack_dashboard_request.sh, clarify, tmp/question.txt]
    delay_after_ms: 3000
`+handsOff("maker", "checker", "feature.txt")+handsOff("checker", "maker", "feature.txt"))
	task := f.start("Page the items", "pair")
	stop := f.background()
	defer stop()
	eventually(t, "the question waits while its turn runs", func() bool {
		task := f.task(task.ID)
		control, _ := task.Status.Control(status.Answer)
		return control.Enabled && task.Card.Turn != nil && !task.Card.Turn.Queued
	})
	if _, err := f.c.AnswerTask(ctx, task.ID, "Twenty-five."); err != nil {
		t.Fatalf("the status offered Answer and AnswerTask refused it: %v", err)
	}
	want := strings.Join([]string{"maker work ended", "maker answer ended", "maker audit ended", "checker work ended", "checker audit ended"}, ", ")
	eventually(t, "the card is fully run and its last turn ended", func() bool {
		return fullyRun(f.task(task.ID)) && strings.Join(f.turns(task.ID), ", ") == want
	})
}

func TestATurnPastItsWallTimeFailsAndIsRetried(t *testing.T) {
	f := newCardRun(t, packtest.Library(t), `actions:
  - env: {SWARMFORGE_ROLE: maker}
    missing: [tmp/retried]
    delay_ms: 120000
`)
	f.opts.MaxWallTime = 2 * time.Second
	task := f.start("Count the items", "pair")
	f.run()

	task = f.task(task.ID)
	failed := failedAt(task)
	if failed == nil || failed.Label != "maker" || !strings.Contains(failed.Note, "2s") {
		t.Fatalf("the card ends as %+v", task.Status)
	}
	if !stepCan(*failed, status.Retry) {
		t.Errorf("the failed step does not hold an enabled Retry: %+v", failed.Controls)
	}
	if got := f.turns(task.ID); strings.Join(got, ", ") != "maker work timed-out" {
		t.Errorf("the turns are %v", got)
	}
	if control, _ := task.Status.Control(status.Retry); !control.Enabled {
		t.Fatalf("a failed turn cannot be retried: %+v", control)
	}
	// Running again does not retry on its own.
	f.run()
	if got := f.turns(task.ID); len(got) != 1 {
		t.Fatalf("a failed turn ran again without a retry: %v", got)
	}

	f.scenario(`actions:
` + handsOff("maker", "checker", "feature.txt") + handsOff("checker", "maker", "feature.txt"))
	// The turns of the retried card do their work, which on a slow machine
	// takes more than the short wall time the turn that hung was given.
	f.opts.MaxWallTime = 0
	if _, err := f.c.RetryTask(ctx, task.ID); err != nil {
		t.Fatalf("RetryTask: %v", err)
	}
	if _, err := f.c.RetryTask(ctx, task.ID); err == nil {
		t.Error("a turn was retried twice")
	}
	f.run()
	task = f.task(task.ID)
	if !fullyRun(task) {
		t.Fatalf("the retried card ends as %+v:\n%s", task.Status, f.ran())
	}
	want := []string{"maker work timed-out", "maker retry ended", "maker audit ended", "checker work ended", "checker audit ended"}
	if got := f.turns(task.ID); strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("the turns are %v, want %v", got, want)
	}
	if calls := f.calls(); len(calls) < 2 || hasArg(calls[1].Args, "--resume") {
		t.Errorf("the retry resumed the session of the turn that failed")
	}
}

func TestATurnBeyondTheCapIsQueuedWithItsReason(t *testing.T) {
	f := newCardRun(t, packtest.Library(t), `actions:
  - env: {SWARMFORGE_ROLE: maker}
    missing: [tmp/waited]
    edits:
      - {path: tmp/waited, new: "yes\n"}
    delay_ms: 1500
`+handsOff("maker", "checker", "feature.txt")+handsOff("checker", "maker", "feature.txt"))
	f.opts.MaxRunning = 1
	first, second := f.start("First", "pair"), f.start("Second", "pair")
	stop := f.background()
	defer stop()
	var queued *CardTurn
	eventually(t, "a turn is queued", func() bool {
		for _, id := range []int64{first.ID, second.ID} {
			if turn := f.task(id).Card.Turn; turn != nil && turn.Queued {
				queued = turn
				return true
			}
		}
		return false
	})
	if !strings.Contains(queued.Reason, "1") || queued.Role != "maker" {
		t.Errorf("the queued turn is %+v, want a reason that names the cap of 1", queued)
	}
	eventually(t, "both cards are fully run", func() bool {
		return fullyRun(f.task(first.ID)) && fullyRun(f.task(second.ID))
	})
}

// A file an earlier preparation copied stays passed over by git while the
// worktree may hold it, whatever becomes of a retry: here the second
// preparation is refused, since the recipe was changed and not confirmed,
// and the next list the clone passes over still holds the copy.
func TestACopiedFileStaysExcludedAcrossAFailedAndARefusedPreparation(t *testing.T) {
	f := newCardRunWith(t, nil, preparable("exit 3"), "actions:\n"+handsOff("coder", "cleaner", "feature.txt"))
	task := f.start("Show the total", "")
	f.run()
	excluded := func(when string) {
		t.Helper()
		text, err := os.ReadFile(filepath.Join(f.home.CloneDir("1"), "info", "exclude"))
		if err != nil || !strings.Contains(string(text), "\n/api/.env\n") {
			t.Errorf("%s, the clone passes over %q (err %v), want the copied api/.env", when, text, err)
		}
	}
	excluded("after the failed preparation")

	changed := preparable("exit 3")
	changed.Copy = nil
	if _, err := f.c.SetRecipe(ctx, "shop", changed); err != nil {
		t.Fatal(err)
	}
	if _, err := f.c.RetryTask(ctx, task.ID); err != nil {
		t.Fatalf("RetryTask: %v", err)
	}
	f.run()
	if prep := f.task(task.ID).Card.Preparation; prep == nil || !strings.Contains(prep.Reason, "Confirm the recipe") {
		t.Fatalf("the retry with a recipe not confirmed ended as %+v", prep)
	}
	// The next list written, here by a preparation of a recipe that copies
	// nothing, still holds what the worktree may hold.
	project, err := f.c.db.Project(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.c.exclude(ctx, project, nil); err != nil {
		t.Fatal(err)
	}
	excluded("after the refused preparation")
}

// A run that ends when nothing is left to run does not end while a step
// that ended during its read of the cards left a turn to run: here the
// coder's turn ends while the run reads the cards, and the cleaner still
// runs.
func TestARunUntilIdleDoesNotEndWhileAStepEndsDuringItsRead(t *testing.T) {
	f := newCardRun(t, nil, `actions:
  - env: {SWARMFORGE_ROLE: coder}
    missing: [tmp/waited]
    edits:
      - {path: tmp/waited, new: "yes\n"}
    delay_ms: 1500
`+handsOff("coder", "cleaner", "feature.txt")+handsOff("cleaner", "coder", "feature.txt"))
	task := f.start("Show the total", "")
	// When a read of the cards started nothing while a step runs, the step
	// ends before the run looks at whether anything runs.
	f.c.scanned = func(started bool, busy func(int64) bool) {
		if started || !busy(task.ID) {
			return
		}
		for deadline := time.Now().Add(time.Minute); busy(task.ID) && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
	}
	f.run()
	if task := f.task(task.ID); !fullyRun(task) {
		t.Fatalf("the run ended with the card at %+v:\n%s", task.Status, f.ran())
	}
}

// The app runs the cards while it is open. The command started at the same
// time is refused, sees the cards run elsewhere, and a card it starts is
// taken up by the app.
func TestOneProgramRunsTheCardsAndTakesUpACardTheOtherStarted(t *testing.T) {
	f := newCardRun(t, nil, "actions:\n"+handsOff("coder", "cleaner", "feature.txt")+handsOff("cleaner", "coder", "feature.txt"))
	stop := f.background()
	defer stop()
	eventually(t, "the run of the cards starts", func() bool { return f.c.cardsRunBy() == Here })

	other, err := Open(f.home)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.now, other.sessions = f.c.now, f.c.sessions
	if err := other.RunCards(ctx, CardOptions{Program: f.opts.Program, UntilIdle: true}); err != ErrCardsRunElsewhere {
		t.Fatalf("the second program runs the cards too: %v", err)
	}
	task := add(t, other, "shop", "Show the total")
	started, err := other.StartTask(ctx, task.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if started.Card.Runner != Elsewhere {
		t.Errorf("the other program sees the cards run %q, want elsewhere", started.Card.Runner)
	}
	eventually(t, "the card is fully run", func() bool {
		task := f.task(task.ID)
		return fullyRun(task) || task.Status.State == status.Failed
	})
	if task := f.task(task.ID); !fullyRun(task) {
		t.Fatalf("the card ends as %+v", task.Status)
	}
}

func TestAFailedPreparationWaitsForARetryAndIsRunAgain(t *testing.T) {
	f := newCardRunWith(t, nil, preparable("echo ran>> ran.txt && exit 3"), "actions:\n"+handsOff("coder", "cleaner", "feature.txt"))
	task := f.start("Show the total", "")
	f.run()

	task = f.task(task.ID)
	failed, why, prep := failedAt(task), waitOf(task, status.WaitFailed), task.Card.Preparation
	if failed == nil || failed.Label != "coder" || why == nil || prep == nil || prep.State != "failed" || why.Text != prep.Reason {
		t.Fatalf("the card ends as %+v, preparation %+v", task.Status, prep)
	}
	if !stepCan(*failed, status.Retry) {
		t.Errorf("the failed step does not hold an enabled Retry: %+v", failed.Controls)
	}
	if want := "1 of the 1 installs of the recipe did not pass. The log of the setup holds what they printed."; prep.Reason != want {
		t.Errorf("the preparation failed with %q, want %q", prep.Reason, want)
	}
	if info, err := os.Stat(prep.Log); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Errorf("the log of the preparation is %v (err %v), want a file its owner alone reads", info, err)
	}
	if len(f.calls()) != 0 {
		t.Error("a role ran in a worktree whose preparation failed")
	}
	if _, err := f.c.RetryTask(ctx, task.ID); err != nil {
		t.Fatalf("RetryTask: %v", err)
	}
	f.run()
	if text, err := os.ReadFile(filepath.Join(task.Card.Worktree, "api", "ran.txt")); err != nil || strings.Count(string(text), "ran") != 2 {
		t.Errorf("the install ran %q (err %v), want twice", text, err)
	}
	if again := f.task(task.ID); failedAt(again) == nil || again.Card.Preparation.State != "failed" {
		t.Errorf("the second preparation did not fail as the first: %+v", again.Status)
	}
}

// A preparation that runs again first stops what the last one may have left
// running in the worktree, and does not run its installs when it cannot.
func TestAPreparationThatRunsAgainDoesNotStartWhenItsWorktreeCannotBeCleared(t *testing.T) {
	f := newCardRunWith(t, nil, preparable("echo ran>> ran.txt && exit 3"), "actions:\n"+handsOff("coder", "cleaner", "feature.txt"))
	task := f.start("Show the total", "")
	f.run()
	cannot := errors.New("ps cannot be run")
	f.c.stopping = func(string) (int, error) { return 0, cannot }
	if _, err := f.c.RetryTask(ctx, task.ID); err != nil {
		t.Fatalf("RetryTask: %v", err)
	}
	f.run()

	task = f.task(task.ID)
	prep := task.Card.Preparation
	if failedAt(task) == nil || prep == nil || prep.State != "failed" || !strings.Contains(prep.Reason, "could not be stopped") || !strings.Contains(prep.Reason, cannot.Error()) {
		t.Fatalf("the card ends as %+v, preparation %+v", task.Status, prep)
	}
	if text, err := os.ReadFile(filepath.Join(task.Card.Worktree, "api", "ran.txt")); err != nil || strings.Count(string(text), "ran") != 1 {
		t.Errorf("the install ran %q (err %v), want once", text, err)
	}
}

// A role that never finishes its item is resumed up to the bound, and the
// status, given the count and the bound, says it failed: the cards run no
// more of it, and Retry runs it anew.
func TestARoleResumedUpToTheBoundFailsAndIsRetried(t *testing.T) {
	f := newCardRun(t, nil, "actions:\n  - text: idle\n")
	task := f.start("Show the total", "")
	f.run()

	task = f.task(task.ID)
	step := failedAt(task)
	if step == nil || !strings.Contains(step.Note, fmt.Sprintf("resumed %d times in a row", maxAutomatic)) || !stepCan(*step, status.Retry) {
		t.Fatalf("the card stands at %+v, want the role failed after %d resumes, with Retry", task.Status, maxAutomatic)
	}
	want := []string{"coder work ended"}
	for range maxAutomatic {
		want = append(want, "coder continue ended")
	}
	if got := f.turns(task.ID); strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("the turns are %v, want %v", got, want)
	}
	if done, _ := task.Status.Control(status.MarkDone); done.Enabled || strings.Contains(done.Reason, "running") {
		t.Errorf("Done of a card whose role failed is %+v", done)
	}

	if _, err := f.c.RetryTask(ctx, task.ID); err != nil {
		t.Fatalf("RetryTask: %v", err)
	}
	f.run()
	if got := f.turns(task.ID); len(got) <= len(want) || got[len(want)] != "coder retry ended" {
		t.Errorf("after Retry the turns are %v, want a retry of the coder after %v", got, want)
	}
}
