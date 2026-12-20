package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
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
  ID  LANE              STATUS  YOU CAN     TASK
  1   coder (two-pack)  Queued  done, drop  Holy Hand Grenade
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
  ID  LANE              STATUS          YOU CAN     TASK
  1   coder (two-pack)  Waiting on you  done, drop  Holy Hand Grenade
`)
	shown := ok(t, "task", "show", "1")
	same(t, "task show while a question waits", timeless(shown), `Task 1: Holy Hand Grenade
  project  shop
  status   Waiting on you
  added    WHEN
  closed   -
  from     -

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
  Done  alamino task done 1
  Drop  alamino task drop 1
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
  ID  LANE              STATUS  YOU CAN     TASK
  1   coder (two-pack)  Queued  done, drop  Holy Hand Grenade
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
  ID  LANE  STATUS     YOU CAN     TASK
  1   Done  Fully run  done, drop  Holy Hand Grenade
`)

	// A closed task has ended its card: it has no line.
	ok(t, "task", "done", "1")
	same(t, "the status once the task is closed", ok(t, "status"), `shop  acme/shop
  ID  LANE  STATUS  YOU CAN  TASK
  1   Done  Done    -        Holy Hand Grenade
`)
}

// A step in a state this program has no mark for is still printed, under
// the name of its state.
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
