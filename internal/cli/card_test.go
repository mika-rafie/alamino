package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/procreap"
	"github.com/mika-rafie/alamino/internal/standin"
	"github.com/mika-rafie/alamino/internal/status"
)

// handOn commits a change in the card's worktree and hands it on through
// the audit gate, as a role does with swarm_handoff.sh run twice.
func handOn(t *testing.T, dir, file, to string) {
	t.Helper()
	roleCommit(t, dir, file, "changed for "+to+"\n")
	for range 2 {
		writeDraft(t, dir, "handoff.txt", "type: git_handoff\nto: "+to+"\n")
		ok(t, "handoff", "send", "tmp/handoff.txt")
	}
}

// The status of a card is printed as the board holds it: what waits on the
// person first, then the line of steps of each card above the tasks of its
// project, and the steps of a task when it is shown alone.
func TestTheStepsOfACardAndWhatWaitsArePrinted(t *testing.T) {
	dir := startedCard(t)
	t.Chdir(dir)
	t.Setenv("SWARMFORGE_ROLE", "coder")

	same(t, "the status of a card just started", ok(t, "status"), `shop  acme/shop
  Cards
    1  Holy Hand Grenade
       [>] coder  [ ] cleaner  [ ] Pull request  [ ] Approve
       coder: No turn of coder is running.
  ID  LANE              STATUS  YOU CAN  TASK
  1   coder (two-pack)  Queued  drop     Holy Hand Grenade
`)

	// A question holds what a role wrote: markup, a command, and what a
	// terminal would obey. It is printed as typed and does nothing.
	ok(t, "handoff", "ready")
	writeDraft(t, dir, "question.txt", "Is <b>three</b> the number?\n\t$(touch owned) `touch owned` \x1b[2J\u202e\nOr five?\n")
	ok(t, "handoff", "request", "clarify", "tmp/question.txt")
	asking := ok(t, "status")
	same(t, "the status while a question waits", asking, `Waiting on you
  shop  task 1  Holy Hand Grenade
    Question: coder asks a question.
      Is <b>three</b> the number?
      	$(touch owned) `+"`touch owned`"+` \x1b[2J\u202e
      Or five?

shop  acme/shop
  Cards
    1  Holy Hand Grenade
       [?] coder  [ ] cleaner  [ ] Pull request  [ ] Approve
       coder: 1 question waits for your answer.
  ID  LANE              STATUS          YOU CAN            TASK
  1   coder (two-pack)  Waiting on you  card answer, drop  Holy Hand Grenade
`)
	shown := ok(t, "task", "show", "1")
	same(t, "task show while a question waits", strings.ReplaceAll(timeless(shown), filepath.Join(os.Getenv("ALAMINO_HOME"), "cards", "1"), "HOME/cards/1"), `Task 1: Holy Hand Grenade
  project    shop
  status     Waiting on you
  added      WHEN
  closed     -
  from       -
  card       two-pack pack, on the branch alamino/1-holy-hand-grenade, started WHEN
  worktree   HOME/cards/1
  where      coder asks a question: alamino card answer 1 "<answer>"
  roles run  nowhere: open the app, or run alamino card run

Steps
  [?] coder         Waiting on you  1 question waits for your answer.
  [ ] cleaner       Not reached
  [ ] Pull request  Not reached
  [ ] Approve       Not reached

Waiting on you
  Question: coder asks a question.
    Is <b>three</b> the number?
    	$(touch owned) `+"`touch owned`"+` \x1b[2J\u202e
    Or five?

You can
  Answer  alamino card answer 1 "<answer>"
  Drop    alamino task drop 1

You cannot
  Start  This task was started with the two-pack pack.
  Retry  No step of this task failed.
  Done   A started task is done when its pull request is merged: approve it, or drop the task.
`)
	for name, printed := range map[string]string{"status": asking, "task show": shown} {
		for _, r := range printed {
			if r != '\n' && r != '\t' && (r < 0x20 || r == 0x7f || r == 0x202e) {
				t.Errorf("%s holds the control character %U", name, r)
			}
		}
	}
	if _, err := os.Stat("owned"); !os.IsNotExist(err) {
		t.Error("printing the question ran it")
	}
	// As JSON the question comes back exactly as the role wrote it.
	var board core.Board
	if err := json.Unmarshal([]byte(ok(t, "status", "--json")), &board); err != nil {
		t.Fatal(err)
	}
	if want := "Is <b>three</b> the number?\n\t$(touch owned) `touch owned` \x1b[2J\u202e\nOr five?"; len(board.Attention) != 1 || board.Attention[0].Wait.Text != want {
		t.Errorf("as JSON what waits is %+v, want the question %q", board.Attention, want)
	}
}

// The line of a card moves as its roles hand it on with their helper
// commands, and the command prints the line the board holds, for the board
// and for the task alone.
func TestTheLineOfACardFollowsTheHelperCommandsOfItsRoles(t *testing.T) {
	dir := startedCard(t)
	t.Chdir(dir)
	line := func(when, want string) {
		t.Helper()
		printed := ok(t, "status")
		if !strings.Contains(printed, "\n       "+want+"\n") {
			t.Errorf("%s: the status has no line %q:\n%s", when, want, printed)
		}
		var board core.Board
		if err := json.Unmarshal([]byte(ok(t, "status", "--json")), &board); err != nil {
			t.Fatal(err)
		}
		if len(board.Projects) != 1 || len(board.Projects[0].Cards) != 1 {
			t.Fatalf("%s: the board has no card: %+v", when, board)
		}
		card := board.Projects[0].Cards[0]
		var alone core.Task
		if err := json.Unmarshal([]byte(ok(t, "task", "show", "1", "--json")), &alone); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(alone, card) {
			t.Errorf("%s: the card on the board is\n%+v\nand alone the task is\n%+v", when, card, alone)
		}
		// Every step of the JSON is a line of task show, with its mark.
		shown := ok(t, "task", "show", "1")
		for _, step := range card.Status.Steps {
			if want := fmt.Sprintf("  %s %s", stepMarks[step.State], step.Label); !strings.Contains(shown, want) {
				t.Errorf("%s: task show has no step %q:\n%s", when, want, shown)
			}
		}
	}

	t.Setenv("SWARMFORGE_ROLE", "coder")
	line("started", "[>] coder  [ ] cleaner  [ ] Pull request  [ ] Approve")
	ok(t, "handoff", "ready")
	handOn(t, dir, "grenade.txt", "cleaner")
	line("handed on", "[x] coder  [>] cleaner  [ ] Pull request  [ ] Approve")

	// The second role hands the card back with a note: the first role has
	// it again, and its step stays done.
	t.Setenv("SWARMFORGE_ROLE", "cleaner")
	ok(t, "handoff", "ready")
	writeDraft(t, dir, "note.txt", "type: note\nto: coder\nmessage: Count again.\n")
	ok(t, "handoff", "send", "tmp/note.txt")
	ok(t, "handoff", "done")
	line("handed back", "[x] coder  [>] cleaner  [ ] Pull request  [ ] Approve")
	same(t, "the status of a card handed back", ok(t, "status"), `shop  acme/shop
  Cards
    1  Holy Hand Grenade
       [x] coder  [>] cleaner  [ ] Pull request  [ ] Approve
       cleaner: coder has the card again. No turn of coder is running.
  ID  LANE              STATUS  YOU CAN  TASK
  1   coder (two-pack)  Queued  drop     Holy Hand Grenade
`)

	t.Setenv("SWARMFORGE_ROLE", "coder")
	ok(t, "handoff", "ready")
	handOn(t, dir, "count.txt", "cleaner")
	t.Setenv("SWARMFORGE_ROLE", "cleaner")
	ok(t, "handoff", "ready")
	handOn(t, dir, "clean.txt", "coder")
	line("fully run", "[x] coder  [x] cleaner  [>] Pull request  [ ] Approve")
	same(t, "the status of a card fully run", ok(t, "status"), `shop  acme/shop
  Cards
    1  Holy Hand Grenade
       [x] coder  [x] cleaner  [>] Pull request  [ ] Approve
       Pull request: The pack is fully run, and its pull request is not open yet.
  ID  LANE  STATUS     YOU CAN  TASK
  1   Done  Fully run  drop     Holy Hand Grenade
`)

	// A started task is done by the merge of its pull request.
	if code, _, stderr := run(t, "task", "done", "1"); code == 0 || !strings.Contains(stderr, "A started task is done when its pull request is merged") {
		t.Errorf("task done of a started task: code %d, %q, want it refused with its reason", code, stderr)
	}
}

// A step in a state this program has no mark for is still printed, under
// the name of its state.
// Where a card in review stands is what its status says, and a command is
// named only for what the status says can be done.
func TestWhereACardInReviewStandsIsItsStatus(t *testing.T) {
	inReview := func(note string, waits ...status.Wait) core.Task {
		return core.Task{ID: 3, Card: &core.Card{Pack: "two-pack"}, Status: status.Status{
			State: status.InReview,
			Steps: []status.Step{
				{Kind: status.RoleStep, State: status.StepDone},
				{Kind: status.PullRequestStep, State: status.StepCurrent, Note: note},
				{Kind: status.ApproveStep, State: status.StepNotReached},
			},
			Waits: waits,
		}}
	}
	blocked := "Pull request #4 does not show the card's new commits yet. A measurement is running."
	update := "Pull request #4 waits to be updated with the card's new commits."
	for _, c := range []struct {
		task core.Task
		want string
	}{
		{inReview(blocked), "Pull request #4 does not show the card's new commits yet. A measurement is running"},
		{inReview(update, status.Wait{Kind: status.WaitUpdate, What: update}), "Pull request #4 waits to be updated with the card's new commits: alamino pr open 3"},
		{inReview("", status.Wait{Kind: status.WaitApproval, What: "Pull request #4 waits for your approval."}), "Pull request #4 waits for your approval: alamino pr approve 3"},
		{inReview("A test of the commit shown failed."), "A test of the commit shown failed"},
	} {
		if got := cardState(c.task); got != c.want {
			t.Errorf("cardState = %q, want %q", got, c.want)
		}
	}
}

func TestEveryStateOfAStepHasAMark(t *testing.T) {
	var board core.Board
	dir := startedCard(t)
	t.Chdir(dir)
	if err := json.Unmarshal([]byte(ok(t, "status", "--json")), &board); err != nil {
		t.Fatal(err)
	}
	step := board.Projects[0].Cards[0].Status.Steps[0]
	if got, want := marked(step), "[>] coder"; got != want {
		t.Errorf("a current step is written %q, want %q", got, want)
	}
	step.State = "paused\x1b"
	if got, want := marked(step), `[paused\x1b] coder`; got != want {
		t.Errorf("a step in a state nobody knows is written %q, want %q", got, want)
	}
	for _, mark := range stepMarks {
		if !strings.Contains(stepLegend, mark) {
			t.Errorf("the help does not say what %s means", mark)
		}
	}
}

// The fake agent, built once as claude for the tests that run cards, and
// removed when the tests end. It is built in the environment the tests
// started in, since a test gives HOME a folder of its own.
var (
	startEnv   = os.Environ()
	agentsOnce sync.Once
	agentsDir  string
	agentsErr  error
)

func removeAgents() {
	if agentsDir != "" {
		os.RemoveAll(agentsDir)
	}
}

// fakeClaude puts cmd/fakeagent first on the PATH as claude, doing what a
// scenario says.
func fakeClaude(t *testing.T, scenario string) {
	t.Helper()
	agentsOnce.Do(func() {
		if agentsDir, agentsErr = os.MkdirTemp("", "alamino-cli-agents-"); agentsErr != nil {
			return
		}
		fake := filepath.Join(agentsDir, "fakeagent"+exeSuffix())
		cmd := exec.Command("go", "build", "-o", fake, "github.com/mika-rafie/alamino/cmd/fakeagent")
		cmd.Env = append(startEnv, "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			agentsErr = fmt.Errorf("build the fake agent: %v\n%s", err, out)
			return
		}
		agentsErr = standin.Copy(fake, filepath.Join(agentsDir, "claude"+exeSuffix()))
	})
	if agentsErr != nil {
		t.Fatal(agentsErr)
	}
	t.Setenv("PATH", agentsDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	file := filepath.Join(t.TempDir(), "scenario.yaml")
	if err := os.WriteFile(file, []byte(scenario), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKEAGENT_SCENARIO", file)
	t.Setenv("FAKEAGENT_LOG", filepath.Join(t.TempDir(), "calls.jsonl"))
	// The helper commands of a role call this test binary as the command.
	t.Setenv(asProgram, "1")
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// roleHandsOff is what a role does with the fake agent: it commits a change,
// hands it off and passes the audit gate on its next call.
func roleHandsOff(role, to string) string {
	draft := "tmp/" + role + ".md"
	return fmt.Sprintf(`  - env: {SWARMFORGE_ROLE: %[1]s}
    missing: [%[3]s]
    edits:
      - {path: feature.txt, new: "changed by %[1]s\n"}
      - {path: %[3]s, new: "type: git_handoff\nto: %[2]s\n\nThe work of %[1]s.\n"}
    git:
      - [add, feature.txt]
      - [-c, user.name=Role, -c, user.email=role@example.invalid, commit, -q, -m, "change by %[1]s"]
    run:
      - [ready_for_next.sh]
      - [swarm_handoff.sh, %[3]s]
  - env: {SWARMFORGE_ROLE: %[1]s}
    exists: [%[3]s]
    run:
      - [swarm_handoff.sh, %[3]s]
`, role, to, draft)
}

// confirmedShop registers the shop with a recipe that installs one thing in
// api, and confirms it.
func confirmedShop(t *testing.T) {
	t.Helper()
	registered(t)
	set := ok(t, "recipe", "set", "--project", "shop", "--folder", "api", "--install", "echo installed> made.txt", "--drop-folder", "web")
	if strings.Count(set, "  install  ") != 1 {
		t.Fatalf("the recipe installs more than the one thing:\n%s", set)
	}
	found := fingerprint.FindStringSubmatch(ok(t, "recipe", "confirm", "--project", "shop"))
	if found == nil {
		t.Fatal("recipe confirm printed no fingerprint")
	}
	ok(t, "recipe", "confirm", "--project", "shop", found[1])
}

// With --json the notice goes to the standard error, still before the task
// starts, and the standard output holds the started task alone.
func TestATaskStartedForJSONIsToldTheNoticeOnTheStandardError(t *testing.T) {
	confirmedShop(t)
	ok(t, "task", "add", "--project", "shop", "Show the total")
	code, stdout, stderr := run(t, "task", "start", "1", "--json")
	if code != 0 || stderr != strings.Join(core.StartNotice, "\n")+"\n\n" {
		t.Fatalf("task start --json: code %d, stderr %q, want the notice", code, stderr)
	}
	var started core.Task
	if err := json.Unmarshal([]byte(stdout), &started); err != nil || started.Card == nil {
		t.Errorf("task start --json printed %q (%v), want the started task", stdout, err)
	}
}

func TestATaskIsStartedAndItsCardRunDownThePack(t *testing.T) {
	confirmedShop(t)
	fakeClaude(t, "actions:\n"+roleHandsOff("coder", "cleaner")+roleHandsOff("cleaner", "coder"))
	ok(t, "task", "add", "--project", "shop", "Show the total")
	if got := refused(t, "card", "turns", "1"); got != "alamino: task 1 was not started, so no role ran for it\n" {
		t.Errorf("the turns of a task not started: %q", got)
	}

	// The notice is printed before the task starts, since the app, when it
	// is open, runs its first role at once.
	same(t, "task start", ok(t, "task", "start", "1"),
		strings.Join(core.StartNotice, "\n")+"\n\n"+
			"Started task 1 of shop with the two-pack pack: Show the total\n"+
			"Its roles run while the app is open, or while alamino card run runs.\n")
	if got := refused(t, "task", "start", "1"); got != "alamino: Start is not possible for task 1. This task was started with the two-pack pack.\n" {
		t.Errorf("starting a task again: %q", got)
	}
	if got := refused(t, "task", "done", "1"); !strings.Contains(got, "A started task is done when its pull request is merged") {
		t.Errorf("closing a started task: %q", got)
	}
	shown := squeezed(ok(t, "task", "show", "1"))
	for _, line := range []string{
		" where the worktree is made ready next\n",
		" roles run nowhere: open the app, or run alamino card run\n",
		" Retry No step of this task failed.\n",
	} {
		if !strings.Contains(shown, line) {
			t.Errorf("task show of a started task lacks %q:\n%s", line, shown)
		}
	}

	same(t, "card run", squeezed(ok(t, "card", "run")),
		"ID PROJECT CARD TASK\n1 shop went down the whole two-pack pack Show the total\n")
	if shown := squeezed(ok(t, "task", "show", "1")); !strings.Contains(shown, " preparation passed, ") {
		t.Errorf("task show after the run:\n%s", shown)
	}
	turns := squeezed(ok(t, "card", "turns", "1"))
	for _, want := range []string{"1 coder work claude ended", "2 coder audit claude ended", "3 cleaner work claude ended", "4 cleaner audit claude ended", "By role, in the order of the two-pack pack"} {
		if !strings.Contains(turns, want) {
			t.Errorf("card turns lacks %q:\n%s", want, turns)
		}
	}
	var listed core.CardTurns
	if err := json.Unmarshal([]byte(ok(t, "card", "turns", "1", "--json")), &listed); err != nil || len(listed.Turns) != 4 || len(listed.Roles) != 2 {
		t.Errorf("card turns --json: %+v (err %v)", listed, err)
	}
	if got := refused(t, "card", "retry", "1"); got != "alamino: Retry is not possible for task 1. No step of this task failed.\n" {
		t.Errorf("retrying a card nothing failed on: %q", got)
	}
	if got := refused(t, "card", "answer", "1", "Yes."); got != "alamino: Answer is not possible for task 1. No role of this task waits for an answer.\n" {
		t.Errorf("answering a card no role asks on: %q", got)
	}
}

// What a role asks is text from outside, and the command prints it as text.
func TestTheQuestionOfARoleIsPrintedAsTextAndAnswered(t *testing.T) {
	confirmedShop(t)
	question := "How many? \x1b[2J\x1b]0;title\x07"
	fakeClaude(t, fmt.Sprintf(`actions:
  - env: {SWARMFORGE_ROLE: coder}
    missing: [tmp/asked]
    edits:
      - {path: tmp/question.txt, new: %q}
      - {path: tmp/asked, new: "yes\n"}
    run:
      - [pack_dashboard_request.sh, clarify, tmp/question.txt]
`, question)+roleHandsOff("coder", "cleaner")+roleHandsOff("cleaner", "coder"))
	ok(t, "task", "add", "--project", "shop", "Count")
	ok(t, "task", "start", "1")
	same(t, "card run", squeezed(ok(t, "card", "run")),
		"ID PROJECT CARD TASK\n1 shop coder asks a question: alamino card answer 1 \"<answer>\" Count\n")
	shown := squeezed(ok(t, "task", "show", "1"))
	if !strings.Contains(shown, "\n Question: coder asks a question.\n How many? \\x1b[2J\\x1b]0;title\\a\n") || !strings.Contains(shown, ` Answer alamino card answer 1 "<answer>"`) {
		t.Errorf("task show of a card that asks:\n%s", shown)
	}
	same(t, "card answer", ok(t, "card", "answer", "1", "Three."),
		"Answered the question of task 1: Count\nIts roles run while the app is open, or while alamino card run runs.\n")
	same(t, "card run after the answer", squeezed(ok(t, "card", "run")),
		"ID PROJECT CARD TASK\n1 shop went down the whole two-pack pack Count\n")
	turns := squeezed(ok(t, "card", "turns", "1"))
	if !strings.Contains(turns, "2 coder answer claude ended") {
		t.Errorf("the answer did not resume the role:\n%s", turns)
	}
}

// A program killed in the middle of a turn cannot stop the agent it ran, nor
// what that agent started, and they work on in the card's worktree. The
// program that runs the cards next stops them before the turn is run again,
// so two agents never work in one worktree at once.
func TestATurnAKilledProgramLeftRunsAgainOnlyOnceWhatItStartedIsStopped(t *testing.T) {
	confirmedShop(t)
	beat := filepath.Join(t.TempDir(), "beat")
	t.Setenv("ALAMINO_TEST_BEAT", beat)
	// The first call of the coder never ends by itself, and leaves a process
	// that writes the beat. The marker the test leaves once the program was
	// killed lets the coder do its work.
	fakeClaude(t, `actions:
  - env: {SWARMFORGE_ROLE: coder}
    missing: [tmp/restarted]
    background: ALAMINO_TEST_BEAT
    delay_ms: 120000
`+roleHandsOff("coder", "cleaner")+roleHandsOff("cleaner", "coder"))
	ok(t, "task", "add", "--project", "shop", "Show the total")
	ok(t, "task", "start", "1")

	// alamino card run, in a program of its own, as a person runs it.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	killed := exec.Command(self, "card", "run")
	if err := killed.Start(); err != nil {
		t.Fatal(err)
	}
	worktree := filepath.Join(os.Getenv("ALAMINO_HOME"), "cards", "1")
	// A test that fails before the end leaves neither the program nor what
	// its agent started running.
	t.Cleanup(func() {
		_ = killed.Process.Kill()
		_ = killed.Wait()
		if _, err := procreap.SweepRunWorktree("", "cards", "1", worktree); err != nil {
			t.Errorf("the processes left in the worktree could not be stopped: %v", err)
		}
	})
	for deadline := time.Now().Add(time.Minute); !fileThere(beat); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			_ = killed.Process.Kill()
			t.Fatal("the coder's turn never started")
		}
	}
	if err := killed.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = killed.Wait()

	if err := os.MkdirAll(filepath.Join(worktree, "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "tmp", "restarted"), []byte("yes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ok(t, "card", "run")

	var listed core.CardTurns
	if err := json.Unmarshal([]byte(ok(t, "card", "turns", "1", "--json")), &listed); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, turn := range listed.Turns {
		got = append(got, turn.Role+" "+turn.Step+" "+turn.Kind)
	}
	if want := []string{"coder work stopped", "coder resume ended", "coder audit ended", "cleaner work ended", "cleaner audit ended"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the turns are %v, want %v", got, want)
	}
	// What the killed program left wrote its beat last before the coder's
	// turn was asked for again, and never once it was.
	info, err := os.Stat(beat)
	if err != nil {
		t.Fatal(err)
	}
	if resumed := listed.Turns[1].QueuedAt; !info.ModTime().Before(resumed) {
		t.Errorf("a process the killed program left still ran in the worktree at %s, after the coder's turn was asked for again at %s", info.ModTime().Format(time.RFC3339Nano), resumed.Format(time.RFC3339Nano))
	}
}

func fileThere(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// What the program that runs the cards knows of them shows in alamino status
// as another program prints it: the turn that runs, the turn that waits for a
// slot, and a turn that failed, whose step holds its Retry.
func TestTheTurnsThatRunWaitAndFailShowInTheStatus(t *testing.T) {
	confirmedShop(t)
	fakeClaude(t, "actions:\n  - env: {SWARMFORGE_ROLE: coder}\n    delay_ms: 120000\n")
	for _, title := range []string{"First", "Second"} {
		ok(t, "task", "add", "--project", "shop", title)
	}
	ok(t, "task", "start", "1")
	ok(t, "task", "start", "2")

	ran := make(chan string, 1)
	go func() {
		code, stdout, stderr := run(t, "card", "run", "--max-running", "1", "--max-wall-time", "4s")
		ran <- fmt.Sprintf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}()
	running := " coder: A turn of coder is running in another alamino program.\n"
	queued := " coder: 1 turn of a role runs at one time, and one is running.\n"
	var printed string
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(100 * time.Millisecond) {
		printed = squeezed(ok(t, "status"))
		if strings.Contains(printed, running) && strings.Contains(printed, queued) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the status never showed one turn running and one queued:\n%s", printed)
		}
	}
	for _, row := range []string{" coder (two-pack) Working - ", " coder (two-pack) Queued - "} {
		if !strings.Contains(printed, row) {
			t.Errorf("the status lacks the row %q:\n%s", row, printed)
		}
	}
	t.Log(<-ran)

	printed = squeezed(ok(t, "status"))
	failed := " coder: The last turn of coder failed: the run passed its maximum wall time of 4s and was stopped\n"
	if strings.Count(printed, failed) != 2 || strings.Count(printed, " coder (two-pack) Failed card retry, drop ") != 2 {
		t.Errorf("the status of two turns that ran past their wall time:\n%s", printed)
	}
	if !strings.Contains(printed, "Waiting on you\n shop task 1 First\n Failed: The last turn of coder failed.\n the run passed its maximum wall time of 4s and was stopped\n") {
		t.Errorf("what waits on you lacks the failed turn:\n%s", printed)
	}
	shown := squeezed(ok(t, "task", "show", "1"))
	for _, line := range []string{
		" [!] coder Failed The last turn of coder failed: the run passed its maximum wall time of 4s and was stopped\n",
		"You can\n Retry alamino card retry 1\n",
	} {
		if !strings.Contains(shown, line) {
			t.Errorf("task show of a failed turn lacks %q:\n%s", line, shown)
		}
	}
	var board core.Board
	if err := json.Unmarshal([]byte(ok(t, "status", "--json")), &board); err != nil {
		t.Fatal(err)
	}
	for _, card := range board.Projects[0].Cards {
		if step := card.Status.Steps[0]; !stepEnables(step, status.Retry) {
			t.Errorf("the failed step of task %d holds %+v, want an enabled Retry", card.ID, step.Controls)
		}
	}
}

// A worktree that could not be prepared shows in alamino status with why,
// and its Retry runs the preparation again.
func TestAFailedPreparationShowsInTheStatusWithItsRetry(t *testing.T) {
	registered(t)
	ok(t, "recipe", "set", "--project", "shop", "--folder", "api", "--install", "exit 3", "--drop-folder", "web")
	found := fingerprint.FindStringSubmatch(ok(t, "recipe", "confirm", "--project", "shop"))
	if found == nil {
		t.Fatal("recipe confirm printed no fingerprint")
	}
	ok(t, "recipe", "confirm", "--project", "shop", found[1])
	fakeClaude(t, "actions:\n"+roleHandsOff("coder", "cleaner"))
	ok(t, "task", "add", "--project", "shop", "Show the total")
	ok(t, "task", "start", "1")
	ok(t, "card", "run")

	printed := squeezed(ok(t, "status"))
	for _, line := range []string{
		" coder: The worktree of the card could not be prepared: 1 of the 1 installs of the recipe did not pass. The log of the setup holds what they printed.\n",
		" 1 coder (two-pack) Failed card retry, drop Show the total\n",
	} {
		if !strings.Contains(printed, line) {
			t.Errorf("the status of a failed preparation lacks %q:\n%s", line, printed)
		}
	}
	if shown := squeezed(ok(t, "task", "show", "1")); !strings.Contains(shown, " where The worktree of the card could not be prepared: alamino card retry 1\n") {
		t.Errorf("task show of a failed preparation:\n%s", shown)
	}
	same(t, "card retry", ok(t, "card", "retry", "1"),
		"Task 1 will run again what failed: Show the total\nIts roles run while the app is open, or while alamino card run runs.\n")
	if printed := squeezed(ok(t, "status")); !strings.Contains(printed, " coder: No turn of coder is running.\n") {
		t.Errorf("the status of a preparation to run again:\n%s", printed)
	}
}

// stepEnables says a step holds the control of an action, enabled.
func stepEnables(step status.Step, action status.Action) bool {
	for _, control := range step.Controls {
		if control.Action == action {
			return control.Enabled
		}
	}
	return false
}

// squeezed writes every run of spaces as one, so a test reads what a table
// says and not how wide its columns are.
func squeezed(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lead := line[:len(line)-len(strings.TrimLeft(line, " "))]
		if lead != "" {
			lead = " "
		}
		lines[i] = lead + strings.Join(strings.Fields(line), " ")
	}
	return strings.Join(lines, "\n")
}
