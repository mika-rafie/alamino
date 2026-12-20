package roleturn

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/standin"
	"github.com/mika-rafie/alamino/internal/types"
)

// fakeBin holds cmd/fakeagent under the name of each agent the tests run:
// claude, which resumes a session, and copilot, which cannot.
var fakeBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "alamino-roleturn-")
	if err != nil {
		panic(err)
	}
	fakeBin = dir
	code := 1
	if err := buildFake(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
	} else {
		code = m.Run()
	}
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func buildFake(dir string) error {
	built := filepath.Join(dir, exe("fakeagent"))
	cmd := exec.Command("go", "build", "-o", built, "github.com/mika-rafie/alamino/cmd/fakeagent")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build the fake agent: %v\n%s", err, out)
	}
	for _, name := range []types.AgentName{types.AgentClaude, types.AgentCopilot} {
		if err := standin.Copy(built, fakeProgram(name)); err != nil {
			return err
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

func fakeProgram(name types.AgentName) string {
	return filepath.Join(fakeBin, exe(string(name)))
}

// fixture is one test's home, card worktree, folders for the PATH and fake agent
// log.
type fixture struct {
	t        *testing.T
	home     *paths.Paths
	runner   *Runner
	worktree string
	helpers  string
	tools    string
	calls    string
}

func newFixture(t *testing.T, maxRunning int) *fixture {
	t.Helper()
	t.Parallel()
	home := paths.WithRoot(t.TempDir())
	runner, err := New(Config{
		Home:       home,
		MaxRunning: maxRunning,
		Programs: map[types.AgentName]string{
			types.AgentClaude:  fakeProgram(types.AgentClaude),
			types.AgentCopilot: fakeProgram(types.AgentCopilot),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, home: home, runner: runner, helpers: t.TempDir(), tools: t.TempDir(), calls: filepath.Join(t.TempDir(), "calls.jsonl")}
	f.worktree = f.card("card-1")
	return f
}

// card makes the worktree of a card under the home.
func (f *fixture) card(id string) string {
	f.t.Helper()
	dir := f.home.CardDir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	return dir
}

// request is a turn of the fake agent in the fixture's worktree, acting out
// the scenario given in YAML, or answering "done" for none.
func (f *fixture) request(id string, name types.AgentName, scenario string) Request {
	f.t.Helper()
	env := map[string]string{"FAKEAGENT_LOG": f.calls}
	if scenario != "" {
		file := filepath.Join(f.t.TempDir(), "scenario.yaml")
		if err := os.WriteFile(file, []byte(scenario), 0o600); err != nil {
			f.t.Fatal(err)
		}
		env["FAKEAGENT_SCENARIO"] = file
	}
	return Request{
		ID:          id,
		Worktree:    f.worktree,
		Agent:       Agent{Name: name},
		Prompt:      "Handle the inbound item.",
		PathDirs:    []string{f.helpers, f.tools},
		Env:         env,
		MaxWallTime: time.Minute,
	}
}

func (f *fixture) run(ctx context.Context, req Request) Outcome {
	f.t.Helper()
	out, err := f.runner.Run(ctx, req)
	if err != nil {
		f.t.Fatalf("Run(%s): %v", req.ID, err)
	}
	return out
}

// agentCall is one invocation of the fake agent, as it logged it.
type agentCall struct {
	Agent  string   `json:"agent"`
	Args   []string `json:"args"`
	Prompt string   `json:"prompt"`
	CWD    string   `json:"cwd"`
	Path   string   `json:"path"`
}

func (f *fixture) agentCalls() []agentCall {
	f.t.Helper()
	file, err := os.Open(f.calls)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		f.t.Fatal(err)
	}
	defer file.Close()
	var calls []agentCall
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var c agentCall
		if err := json.Unmarshal(scanner.Bytes(), &c); err != nil {
			f.t.Fatal(err)
		}
		calls = append(calls, c)
	}
	return calls
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestATurnEnds(t *testing.T) {
	f := newFixture(t, 1)
	out := f.run(context.Background(), f.request("turn-1", types.AgentClaude, "actions:\n  - text: the work is committed\n"))

	if out.Kind != Ended || out.Reason != "" {
		t.Fatalf("Kind = %s (%s), want ended", out.Kind, out.Reason)
	}
	if out.SessionID == "" {
		t.Error("the turn reports no session")
	}
	if !out.TokensReported || out.Tokens.InputTokens != 100 || out.Tokens.OutputTokens != 50 {
		t.Errorf("Tokens = %+v (reported %t), want 100 in and 50 out", out.Tokens, out.TokensReported)
	}
	if out.SessionTokens != out.Tokens {
		t.Errorf("SessionTokens = %+v, want the tokens of the one call %+v", out.SessionTokens, out.Tokens)
	}
	if out.WallTime <= 0 {
		t.Errorf("WallTime = %s", out.WallTime)
	}

	calls := f.agentCalls()
	if len(calls) != 1 {
		t.Fatalf("the agent was started %d times, want once", len(calls))
	}
	if calls[0].Prompt != "Handle the inbound item." {
		t.Errorf("the agent was sent %q", calls[0].Prompt)
	}
	if paths.Canonical(calls[0].CWD) != paths.Canonical(f.worktree) {
		t.Errorf("the agent ran in %s, want the worktree %s", calls[0].CWD, f.worktree)
	}

	if out.Log != f.home.TurnLog("turn-1") {
		t.Errorf("Log = %s, want %s", out.Log, f.home.TurnLog("turn-1"))
	}
	data, err := os.ReadFile(out.Log)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"the work is committed", "[alamino]", "ended"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the log does not hold %q:\n%s", want, data)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(out.Log)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("the log has mode %o, want 600", mode)
		}
	}
	if len(f.runner.Turns()) != 0 {
		t.Errorf("Turns() = %+v after the turn returned", f.runner.Turns())
	}
}

func TestTheFoldersOfTheRequestAreFirstOnThePathAndTheVariablesReachTheAgent(t *testing.T) {
	f := newFixture(t, 1)
	written := filepath.Join(t.TempDir(), "written")
	req := f.request("turn-1", types.AgentClaude, "actions:\n  - env_files:\n      ALAMINO_TEST_OUT: from the agent\n")
	req.Env["ALAMINO_TEST_OUT"] = written
	if out := f.run(context.Background(), req); out.Kind != Ended {
		t.Fatalf("Kind = %s (%s), want ended", out.Kind, out.Reason)
	}

	calls := f.agentCalls()
	if len(calls) != 1 {
		t.Fatalf("the agent was started %d times, want once", len(calls))
	}
	dirs := strings.Split(calls[0].Path, string(os.PathListSeparator))
	if len(dirs) < 3 || dirs[0] != f.helpers || dirs[1] != f.tools {
		t.Errorf("the PATH of the agent is %q, want it to start with %q then %q", calls[0].Path, f.helpers, f.tools)
	}
	if data, err := os.ReadFile(written); err != nil || string(data) != "from the agent" {
		t.Errorf("the variable of the request did not reach the agent: %q, %v", data, err)
	}
}

func TestATurnPastItsWallTimeIsStoppedAndFailed(t *testing.T) {
	f := newFixture(t, 1)
	req := f.request("turn-1", types.AgentClaude, "actions:\n  - delay_ms: 120000\n")
	req.MaxWallTime = 500 * time.Millisecond
	start := time.Now()
	out := f.run(context.Background(), req)

	if out.Kind != TimedOut || !out.Kind.IsFailure() {
		t.Fatalf("Kind = %s, want timed out, which is a failure", out.Kind)
	}
	if !strings.Contains(out.Reason, "maximum wall time of 500ms") {
		t.Errorf("Reason = %q, want it to name the maximum wall time", out.Reason)
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("the turn took %s to be stopped", took)
	}
	data, err := os.ReadFile(out.Log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "timed-out") {
		t.Errorf("the log does not say the turn timed out:\n%s", data)
	}
}

func TestATurnBeyondTheCapWaitsWithItsReason(t *testing.T) {
	f := newFixture(t, 1)
	ctxA, stopA := context.WithCancel(context.Background())
	defer stopA()
	doneA := make(chan Outcome, 1)
	go func() {
		out, _ := f.runner.Run(ctxA, f.request("turn-a", types.AgentClaude, "actions:\n  - delay_ms: 120000\n"))
		doneA <- out
	}()
	eventually(t, "the first turn runs", func() bool {
		turns := f.runner.Turns()
		return len(turns) == 1 && turns[0].State == Running
	})

	var mu sync.Mutex
	var states []Turn
	reqB := f.request("turn-b", types.AgentClaude, "")
	reqB.Worktree = f.card("card-2")
	reqB.OnState = func(turn Turn) {
		mu.Lock()
		defer mu.Unlock()
		states = append(states, turn)
	}
	doneB := make(chan Outcome, 1)
	go func() {
		out, _ := f.runner.Run(context.Background(), reqB)
		doneB <- out
	}()
	eventually(t, "the second turn is queued", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(states) > 0
	})

	ctxC, stopC := context.WithCancel(context.Background())
	reqC := f.request("turn-c", types.AgentClaude, "")
	reqC.Worktree = f.card("card-3")
	doneC := make(chan Outcome, 1)
	go func() {
		out, _ := f.runner.Run(ctxC, reqC)
		doneC <- out
	}()
	eventually(t, "the third turn is queued", func() bool { return len(f.runner.Turns()) == 3 })

	turns := f.runner.Turns()
	if got := []string{turns[0].ID, turns[1].ID, turns[2].ID}; !slices.Equal(got, []string{"turn-a", "turn-b", "turn-c"}) {
		t.Fatalf("Turns() = %v, want the running turn, then the queued ones in order", got)
	}
	if turns[1].State != Queued || turns[1].Reason != "1 turn of a role runs at one time, and one is running." {
		t.Errorf("the second turn is %s with the reason %q", turns[1].State, turns[1].Reason)
	}
	if turns[2].State != Queued || !strings.Contains(turns[2].Reason, "1 other waits before this one") {
		t.Errorf("the third turn is %s with the reason %q", turns[2].State, turns[2].Reason)
	}
	mu.Lock()
	if states[0].State != Queued || states[0].Reason == "" {
		t.Errorf("the second turn was first told %+v, want queued with its reason", states[0])
	}
	mu.Unlock()

	stopC()
	outC := <-doneC
	if outC.Kind != Stopped || outC.Reason != "the run was stopped before it started" {
		t.Errorf("the third turn ended %s (%s), want stopped before it started", outC.Kind, outC.Reason)
	}

	stopA()
	if outA := <-doneA; outA.Kind != Stopped {
		t.Errorf("the first turn ended %s (%s), want stopped", outA.Kind, outA.Reason)
	}
	outB := <-doneB
	if outB.Kind != Ended {
		t.Errorf("the second turn ended %s (%s), want ended once a slot was free", outB.Kind, outB.Reason)
	}
	if outB.Queued <= 0 {
		t.Errorf("the second turn reports it waited %s", outB.Queued)
	}
	mu.Lock()
	last := states[len(states)-1]
	mu.Unlock()
	if last.State != Running || last.Deadline.IsZero() {
		t.Errorf("the second turn was last told %+v, want running with a deadline", last)
	}
	for _, c := range f.agentCalls() {
		if paths.Canonical(c.CWD) == paths.Canonical(reqC.Worktree) {
			t.Error("the agent was started for the turn stopped while it was queued")
		}
	}
}

func TestARaisedCapStartsAQueuedTurn(t *testing.T) {
	f := newFixture(t, 1)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		_, _ = f.runner.Run(ctx, f.request("turn-a", types.AgentClaude, "actions:\n  - delay_ms: 120000\n"))
	}()
	eventually(t, "the first turn runs", func() bool { return len(f.runner.Turns()) == 1 })

	reqB := f.request("turn-b", types.AgentClaude, "")
	reqB.Worktree = f.card("card-2")
	doneB := make(chan Outcome, 1)
	go func() {
		out, _ := f.runner.Run(context.Background(), reqB)
		doneB <- out
	}()
	eventually(t, "the second turn is queued", func() bool { return len(f.runner.Turns()) == 2 })

	f.runner.SetMaxRunning(2)
	select {
	case out := <-doneB:
		if out.Kind != Ended {
			t.Errorf("the second turn ended %s (%s)", out.Kind, out.Reason)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the second turn did not start when the cap was raised")
	}
	stop()
}

func TestAResumeContinuesTheSessionOfAnAgentThatCan(t *testing.T) {
	f := newFixture(t, 1)
	if !Resumes(types.AgentClaude) {
		t.Fatal("claude does not resume")
	}
	first := f.run(context.Background(), f.request("turn-1", types.AgentClaude, ""))
	if first.Kind != Ended || first.SessionID == "" {
		t.Fatalf("the first call ended %s with the session %q", first.Kind, first.SessionID)
	}

	req := f.request("turn-1", types.AgentClaude, "")
	req.Prompt = "The answer is the second table."
	req.Resume = &Resume{SessionID: first.SessionID, SessionTokens: first.SessionTokens, FreshPrompt: "a new run with the item, the question and the answer"}
	second := f.run(context.Background(), req)

	if second.Kind != Ended || !second.Resumed || second.Fresh {
		t.Fatalf("the second call ended %s, resumed %t, fresh %t", second.Kind, second.Resumed, second.Fresh)
	}
	if second.SessionID != first.SessionID {
		t.Errorf("the second call is in the session %q, want %q", second.SessionID, first.SessionID)
	}
	if second.SessionTokens.InputTokens != 200 || second.Tokens.InputTokens != 100 {
		t.Errorf("the second call spent %d of the session's %d input tokens, want 100 of 200", second.Tokens.InputTokens, second.SessionTokens.InputTokens)
	}
	calls := f.agentCalls()
	if len(calls) != 2 {
		t.Fatalf("the agent was started %d times, want twice", len(calls))
	}
	if i := slices.Index(calls[1].Args, "--resume"); i < 0 || i+1 >= len(calls[1].Args) || calls[1].Args[i+1] != first.SessionID {
		t.Errorf("the second call was started with %q, want --resume %s", calls[1].Args, first.SessionID)
	}
	if calls[1].Prompt != "The answer is the second table." {
		t.Errorf("the second call was sent %q, want the answer", calls[1].Prompt)
	}
	data, err := os.ReadFile(f.home.TurnLog("turn-1"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), "turn turn-1:"); n != 2 {
		t.Errorf("the log tells %d calls, want both in one log:\n%s", n, data)
	}
}

func TestAResumeStartsANewRunForAnAgentThatCannot(t *testing.T) {
	f := newFixture(t, 1)
	if Resumes(types.AgentCopilot) {
		t.Fatal("copilot resumes")
	}
	first := f.run(context.Background(), f.request("turn-1", types.AgentCopilot, ""))
	if first.Kind != Ended || first.SessionID != "" {
		t.Fatalf("the first call ended %s with the session %q, want none", first.Kind, first.SessionID)
	}

	req := f.request("turn-1", types.AgentCopilot, "")
	req.Prompt = "The answer is the second table."
	req.Resume = &Resume{SessionID: first.SessionID, FreshPrompt: "The item, the question and the answer."}
	second := f.run(context.Background(), req)

	if second.Kind != Ended || second.Resumed || !second.Fresh {
		t.Fatalf("the second call ended %s, resumed %t, fresh %t", second.Kind, second.Resumed, second.Fresh)
	}
	calls := f.agentCalls()
	if len(calls) != 2 {
		t.Fatalf("the agent was started %d times, want twice", len(calls))
	}
	if calls[1].Prompt != "The item, the question and the answer." {
		t.Errorf("the new run was sent %q, want the prompt for a new run", calls[1].Prompt)
	}
}

func TestAResumeWithNoSessionStartsANewSession(t *testing.T) {
	f := newFixture(t, 1)
	req := f.request("turn-1", types.AgentClaude, "")
	req.Resume = &Resume{FreshPrompt: "Start over with the item."}
	out := f.run(context.Background(), req)

	if out.Kind != Ended || out.Resumed || !out.Fresh || out.SessionID == "" {
		t.Fatalf("the call ended %s, resumed %t, fresh %t, session %q", out.Kind, out.Resumed, out.Fresh, out.SessionID)
	}
	calls := f.agentCalls()
	if len(calls) != 1 || calls[0].Prompt != "Start over with the item." || slices.Contains(calls[0].Args, "--resume") {
		t.Errorf("the agent was started as %+v, want a new session with the prompt for a new run", calls)
	}
}

func TestStoppingATurnLeavesNoProcess(t *testing.T) {
	f := newFixture(t, 1)
	beat := filepath.Join(t.TempDir(), "beat")
	req := f.request("turn-1", types.AgentClaude, "actions:\n  - background: ALAMINO_TEST_BEAT\n    delay_ms: 120000\n")
	req.Env["ALAMINO_TEST_BEAT"] = beat
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan Outcome, 1)
	go func() { done <- f.run(ctx, req) }()
	eventually(t, "the agent's background process runs", func() bool {
		_, err := os.Stat(beat)
		return err == nil
	})

	stop()
	out := <-done
	if out.Kind != Stopped || out.Reason != "the run was stopped" {
		t.Errorf("Kind = %s (%s), want stopped", out.Kind, out.Reason)
	}
	assertStill(t, beat)
}

func TestATurnThatEndsLeavesNoProcess(t *testing.T) {
	f := newFixture(t, 1)
	beat := filepath.Join(t.TempDir(), "beat")
	req := f.request("turn-1", types.AgentClaude, "actions:\n  - background: ALAMINO_TEST_BEAT\n")
	req.Env["ALAMINO_TEST_BEAT"] = beat
	if out := f.run(context.Background(), req); out.Kind != Ended {
		t.Fatalf("Kind = %s (%s), want ended", out.Kind, out.Reason)
	}
	assertStill(t, beat)
}

// A process a turn left is stopped with what came of it in the log of the
// turn, and nothing reaches the default logger, which the command-line
// program leaves on its standard error: a process's command line is text
// from outside.
func TestAProcessATurnLeftIsSaidInTheLogOfTheTurnAndNowhereElse(t *testing.T) {
	f := newFixture(t, 1)
	var logged syncBuffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(was)
	beat := filepath.Join(t.TempDir(), "beat")
	req := f.request("turn-1", types.AgentClaude, "actions:\n  - background: ALAMINO_TEST_BEAT\n")
	req.Env["ALAMINO_TEST_BEAT"] = beat
	out := f.run(context.Background(), req)
	if out.Kind != Ended {
		t.Fatalf("Kind = %s (%s), want ended", out.Kind, out.Reason)
	}
	assertStill(t, beat)
	if text := logged.String(); text != "" {
		t.Errorf("the turn wrote to the default logger:\n%s", text)
	}
	if runtime.GOOS == "windows" {
		// The job object of the agent took the process with it.
		return
	}
	text, err := os.ReadFile(out.Log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "stopped a process left in the worktree: pid ") {
		t.Errorf("the log of the turn does not say the process it stopped:\n%s", text)
	}
}

// syncBuffer is a buffer a logger writes to from any goroutine.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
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
	after, err := os.ReadFile(beat)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("a process of the turn still runs after Run returned: its count went from %s to %s", before, after)
	}
}

func TestAProviderNeedsItsSettingsFileInTheWorktree(t *testing.T) {
	f := newFixture(t, 1)
	req := f.request("turn-1", types.AgentClaude, "")
	req.Agent.Provider = "other"
	out := f.run(context.Background(), req)
	if out.Kind != Failed || !strings.Contains(out.Reason, ".claude/providers/other.json") {
		t.Fatalf("Kind = %s (%s), want failed for the missing settings file", out.Kind, out.Reason)
	}
	if len(f.agentCalls()) != 0 {
		t.Fatal("the agent was started without the settings of its provider")
	}

	settings := ProviderSettings(f.worktree, "other")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"env":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := f.run(context.Background(), req); out.Kind != Ended {
		t.Fatalf("Kind = %s (%s), want ended", out.Kind, out.Reason)
	}
	calls := f.agentCalls()
	if len(calls) != 1 {
		t.Fatalf("the agent was started %d times, want once", len(calls))
	}
	if i := slices.Index(calls[0].Args, "--settings"); i < 0 || i+1 >= len(calls[0].Args) || calls[0].Args[i+1] != settings {
		t.Errorf("the agent was started with %q, want --settings %s", calls[0].Args, settings)
	}
}

func TestAnAgentThatCannotStartFails(t *testing.T) {
	f := newFixture(t, 1)
	f.runner.programs[types.AgentClaude] = filepath.Join(t.TempDir(), exe("missing"))
	out := f.run(context.Background(), f.request("turn-1", types.AgentClaude, ""))
	if out.Kind != Failed || out.Reason == "" {
		t.Fatalf("Kind = %s (%s), want failed with a reason", out.Kind, out.Reason)
	}
}

func TestAWrongRequestIsRefusedAndRunsNothing(t *testing.T) {
	f := newFixture(t, 1)
	for name, change := range map[string]func(*Request){
		"a worktree outside the cards": func(r *Request) { r.Worktree = t.TempDir() },
		"the cards folder itself":      func(r *Request) { r.Worktree = f.home.CardsDir() },
		"a relative worktree":          func(r *Request) { r.Worktree = "card-1" },
		"an ID that names no file":     func(r *Request) { r.ID = "../turn" },
		"no folder for the PATH":       func(r *Request) { r.PathDirs = nil },
		"a relative folder for PATH":   func(r *Request) { r.PathDirs = []string{"bin"} },
		"a missing folder for PATH":    func(r *Request) { r.PathDirs = []string{filepath.Join(f.helpers, "missing")} },
		"no prompt":                    func(r *Request) { r.Prompt = "" },
		"a resume with no new prompt":  func(r *Request) { r.Resume = &Resume{SessionID: "s"} },
		"the default agent":            func(r *Request) { r.Agent.Name = "default" },
		"an unknown agent":             func(r *Request) { r.Agent.Name = "unknown" },
		"a provider on copilot":        func(r *Request) { r.Agent = Agent{Name: types.AgentCopilot, Provider: "other"} },
		"the runner's PATH":            func(r *Request) { r.Env["PATH"] = "/bin" },
		"an effort claude cannot take": func(r *Request) { r.Agent.Effort = "extreme" },
	} {
		req := f.request("turn-1", types.AgentClaude, "")
		change(&req)
		if _, err := f.runner.Run(context.Background(), req); err == nil {
			t.Errorf("%s: Run took the request", name)
		}
	}
	if len(f.agentCalls()) != 0 {
		t.Error("a refused request started the agent")
	}
}

func TestTwoTurnsInOneWorktreeAreRefused(t *testing.T) {
	f := newFixture(t, 2)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = f.runner.Run(ctx, f.request("turn-a", types.AgentClaude, "actions:\n  - delay_ms: 120000\n"))
	}()
	eventually(t, "the first turn runs", func() bool { return len(f.runner.Turns()) == 1 })

	if _, err := f.runner.Run(context.Background(), f.request("turn-b", types.AgentClaude, "")); err == nil {
		t.Error("a second turn ran in the worktree of the first")
	}
	other := f.request("turn-a", types.AgentClaude, "")
	other.Worktree = f.card("card-2")
	if _, err := f.runner.Run(context.Background(), other); err == nil {
		t.Error("a second turn of the same ID ran")
	}
	stop()
	<-done
}

func TestATurnStoppedBeforeItIsRunStartsNoAgent(t *testing.T) {
	f := newFixture(t, 1)
	ctx, stop := context.WithCancel(context.Background())
	stop()
	out := f.run(ctx, f.request("turn-1", types.AgentClaude, ""))
	if out.Kind != Stopped {
		t.Errorf("Kind = %s (%s), want stopped", out.Kind, out.Reason)
	}
	if len(f.agentCalls()) != 0 {
		t.Error("the agent was started for a turn stopped before it was run")
	}
}
