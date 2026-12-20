package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/status"
)

// registered gives the command a home of its own with the shop registered,
// and returns the checkout it was registered from.
func registered(t *testing.T) *gittest.Repo {
	t.Helper()
	useHome(t)
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", shop(t))
	ok(t, "project", "add", checkout.Dir)
	return checkout
}

var minute = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d`)

// timeless replaces every moment a command printed, which changes from run
// to run.
func timeless(printed string) string {
	return minute.ReplaceAllString(printed, "WHEN")
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s prints\n%s\nwant\n%s", what, got, want)
	}
}

func TestATaskIsAddedListedShownAndClosed(t *testing.T) {
	checkout := registered(t)
	t.Chdir(filepath.Join(checkout.Dir, "api"))

	same(t, "an empty list", ok(t, "task", "list"), "No open task. Add one with alamino task add.\n")
	same(t, "an empty list of everything", ok(t, "task", "list", "--all"), "No task. Add one with alamino task add.\n")
	same(t, "the status of a project with no task", ok(t, "status"),
		"shop  acme/shop\n  No task. Add one with alamino task add --project shop.\n")

	same(t, "task add", ok(t, "task", "add", "  Show the total in the cart "), "Added task 1 to shop: Show the total in the cart\n")
	same(t, "task add with a body", ok(t, "task", "add", "Fix the login redirect", "--body", "It loses the page asked for.\n\n  Steps:\n\t1. sign out\n"),
		"Added task 2 to shop: Fix the login redirect\n")
	ok(t, "task", "add", "Give up on the old theme")

	same(t, "task list", ok(t, "task", "list"), `ID  PROJECT  STATUS   TASK
1   shop     Backlog  Show the total in the cart
2   shop     Backlog  Fix the login redirect
3   shop     Backlog  Give up on the old theme
`)
	same(t, "task show", timeless(ok(t, "task", "show", "2")), `Task 2: Fix the login redirect
  project  shop
  status   Backlog
  added    WHEN
  closed   -
  from     -

You can
  Done  alamino task done 2
  Drop  alamino task drop 2

You cannot
  Start   A project without a confirmed recipe cannot be measured and cannot start a card.
  Answer  This task was not started, so no role asked anything.
  Retry   This task was not started, so no step of it failed.

It loses the page asked for.

  Steps:
	1. sign out
`)

	same(t, "task done", ok(t, "task", "done", "1"), "Task 1 of shop is done: Show the total in the cart\n")
	same(t, "task drop", ok(t, "task", "drop", "3"), "Task 3 of shop is dropped: Give up on the old theme\n")

	same(t, "task show of a done task", timeless(ok(t, "task", "show", "1")), `Task 1: Show the total in the cart
  project  shop
  status   Done
  added    WHEN
  closed   WHEN
  from     -

You cannot
  Start   This task is already done.
  Answer  This task is already done.
  Retry   This task is already done.
  Done    This task is already done.
  Drop    This task is already done.
`)
	same(t, "task list after closing", ok(t, "task", "list"), `ID  PROJECT  STATUS   TASK
2   shop     Backlog  Fix the login redirect
`)
	same(t, "task list --all", ok(t, "task", "list", "--all", "--project", "acme/shop"), `ID  PROJECT  STATUS   TASK
2   shop     Backlog  Fix the login redirect
3   shop     Dropped  Give up on the old theme
1   shop     Done     Show the total in the cart
`)
	// The board has the open task and the done one. The dropped one is in no
	// lane.
	same(t, "status", ok(t, "status"), `shop  acme/shop
  ID  LANE     STATUS   YOU CAN     TASK
  2   Backlog  Backlog  done, drop  Fix the login redirect
  1   Done     Done     -           Show the total in the cart
`)
}

func TestATaskGoesToTheProjectNamedOrToTheOneOfTheFolder(t *testing.T) {
	checkout := registered(t)
	tools := gittest.NewRepo(t)
	tools.Write("main.go", "package main\n\nfunc main() {}\n")
	tools.Commit("feat: start")
	toolsCheckout := gittest.NewGitHub(t).Checkout("acme/tools", tools)
	ok(t, "project", "add", toolsCheckout.Dir)

	t.Chdir(toolsCheckout.Dir)
	same(t, "in the checkout of tools", ok(t, "task", "add", "here"), "Added task 1 to tools: here\n")
	same(t, "in tools, naming shop", ok(t, "task", "add", "there", "--project", "shop"), "Added task 2 to shop: there\n")
	t.Chdir(checkout.Dir)
	same(t, "in the checkout of shop", ok(t, "task", "add", "here too"), "Added task 3 to shop: here too\n")

	same(t, "the status of both", ok(t, "status"), `shop  acme/shop
  ID  LANE     STATUS   YOU CAN     TASK
  2   Backlog  Backlog  done, drop  there
  3   Backlog  Backlog  done, drop  here too

tools  acme/tools
  ID  LANE     STATUS   YOU CAN     TASK
  1   Backlog  Backlog  done, drop  here
`)
	same(t, "the status of one", ok(t, "status", "--project", "tools"), `tools  acme/tools
  ID  LANE     STATUS   YOU CAN     TASK
  1   Backlog  Backlog  done, drop  here
`)
	same(t, "the tasks of one", ok(t, "task", "list", "--project", "tools"), "ID  PROJECT  STATUS   TASK\n1   tools    Backlog  here\n")

	// Outside every checkout the command does not guess.
	outside := t.TempDir()
	t.Chdir(outside)
	stderr := refused(t, "task", "add", "nowhere")
	if !strings.HasPrefix(stderr, "alamino: no project here: ") ||
		!strings.HasSuffix(stderr, " is not inside a git repository. Run this inside the checkout of a project, or name one with --project\n") {
		t.Errorf("outside every checkout: %q", stderr)
	}
	// Reading and closing need no project: a task has its number.
	same(t, "task done outside every checkout", ok(t, "task", "done", "1"), "Task 1 of tools is done: here\n")
}

func TestTheBodyIsReadFromStandardInputWhenAskedTo(t *testing.T) {
	registered(t)
	code, stdout, stderr := runWith(t, "Typed on Windows.\r\nSecond line.\r\n\r\n", "task", "add", "From a pipe", "--project", "shop", "--body", "-", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("task add --body -: code %d, stderr %q", code, stderr)
	}
	var task core.Task
	if err := json.Unmarshal([]byte(stdout), &task); err != nil {
		t.Fatalf("task add --json printed %q: %v", stdout, err)
	}
	if task.ID != 1 || task.Project != "shop" || task.Title != "From a pipe" || task.Body != "Typed on Windows.\nSecond line." || task.ClosedAt != nil {
		t.Errorf("the task read from the pipe: %+v", task)
	}

	// Standard input is not read unless asked for.
	if code, _, stderr := runWith(t, "not a body", "task", "add", "No body", "--project", "shop"); code != 0 || stderr != "" {
		t.Fatalf("task add: code %d, stderr %q", code, stderr)
	}
	var second core.Task
	if err := json.Unmarshal([]byte(ok(t, "task", "show", "2", "--json")), &second); err != nil || second.Body != "" {
		t.Errorf("a task added without --body has the body %q (err %v)", second.Body, err)
	}

	code, stdout, stderr = runWith(t, strings.Repeat("x", maxBodyRead+1), "task", "add", "Too much", "--project", "shop", "--body", "-")
	if code != 1 || stdout != "" || stderr != "alamino: the body given on standard input is too long to be the body of a task\n" {
		t.Errorf("a body with no end: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// The status command prints the board, and task show prints one task. Both
// must say the same about every task: its status and what can be done.
func TestStatusAndShowGiveTheSameAnswerForEveryTask(t *testing.T) {
	registered(t)
	for i := range 5 {
		ok(t, "task", "add", fmt.Sprintf("task %d", i+1), "--project", "shop")
	}
	ok(t, "task", "done", "2")
	ok(t, "task", "done", "4")
	ok(t, "task", "drop", "5")

	var board core.Board
	if err := json.Unmarshal([]byte(ok(t, "status", "--json")), &board); err != nil {
		t.Fatal(err)
	}
	printed := ok(t, "status")
	onBoard := 0
	for _, band := range board.Projects {
		for _, lane := range band.Lanes {
			for _, task := range lane.Tasks {
				onBoard++
				var alone core.Task
				if err := json.Unmarshal([]byte(ok(t, "task", "show", fmt.Sprint(task.ID), "--json")), &alone); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(alone, task) {
					t.Errorf("task %d on the board is\n%+v\nand alone it is\n%+v", task.ID, task, alone)
				}
				// The line of the table says what the JSON says.
				line := fmt.Sprintf("  %d   %-7s  %-7s  %-10s  %s\n", task.ID, lane.Label, task.Status.Label, enabledNames(task.Status), task.Title)
				if !strings.Contains(printed, line) {
					t.Errorf("the status table has no line %q:\n%s", line, printed)
				}
			}
		}
	}
	if onBoard != 4 {
		t.Errorf("the board holds %d tasks, want the 2 open and the 2 done", onBoard)
	}
	same(t, "status", printed, `shop  acme/shop
  ID  LANE     STATUS   YOU CAN     TASK
  1   Backlog  Backlog  done, drop  task 1
  3   Backlog  Backlog  done, drop  task 3
  4   Done     Done     -           task 4
  2   Done     Done     -           task 2
`)
}

func TestTheDoneLaneSaysHowManyOlderTasksItLeavesOut(t *testing.T) {
	registered(t)
	for i := range 22 {
		ok(t, "task", "add", fmt.Sprintf("task %d", i+1), "--project", "shop")
		ok(t, "task", "done", fmt.Sprint(i+1))
	}
	printed := ok(t, "status")
	if rows := regexp.MustCompile(`(?m)^  \d+ +Done +Done +- +task \d+$`).FindAllString(printed, -1); len(rows) != 20 {
		t.Errorf("the table lists %d done tasks, want 20:\n%s", len(rows), printed)
	}
	if want := "\n  2 older tasks in Done not listed: alamino task list --all --project shop\n"; !strings.HasSuffix(printed, want) {
		t.Errorf("the status ends with\n%s\nwant\n%s", printed[max(0, len(printed)-120):], want)
	}
}

func TestWhatCannotBeDoneWithATaskIsSaidOnceOnStderr(t *testing.T) {
	registered(t)
	ok(t, "task", "add", "one", "--project", "shop")
	ok(t, "task", "add", "two", "--project", "shop")
	ok(t, "task", "done", "1")
	ok(t, "task", "drop", "2")

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"done twice":           {[]string{"task", "done", "1"}, "alamino: Done is not possible for task 1. This task is already done.\n"},
		"dropped after done":   {[]string{"task", "drop", "1"}, "alamino: Drop is not possible for task 1. This task is already done.\n"},
		"done after dropped":   {[]string{"task", "done", "2"}, "alamino: Done is not possible for task 2. This task was dropped.\n"},
		"a number nobody has":  {[]string{"task", "show", "99"}, "alamino: no such task with the number 99\n"},
		"not a number":         {[]string{"task", "done", "first"}, "alamino: \"first\" is not the number of a task: alamino task list shows the numbers\n"},
		"the number zero":      {[]string{"task", "drop", "0"}, "alamino: \"0\" is not the number of a task: alamino task list shows the numbers\n"},
		"a number below zero":  {[]string{"task", "show", "--", "-3"}, "alamino: \"-3\" is not the number of a task: alamino task list shows the numbers\n"},
		"a number with a sign": {[]string{"task", "show", "#1"}, "alamino: \"#1\" is not the number of a task: alamino task list shows the numbers\n"},
		"a title in two words": {[]string{"task", "add", "two", "words", "--project", "shop"}, "alamino: give the title of the task as one argument, in quotes (2 were given)\n"},
		"no title":             {[]string{"task", "add", "--project", "shop"}, "alamino: give the title of the task as one argument, in quotes (0 were given)\n"},
		"an empty title":       {[]string{"task", "add", "  ", "--project", "shop"}, "alamino: a task needs a title\n"},
		"a title of two lines": {[]string{"task", "add", "one\ntwo", "--project", "shop"}, "alamino: the title of a task is one line, and this one has a line break in it\n"},
		"a project nobody has": {[]string{"task", "add", "t", "--project", "nope"}, "alamino: no such project named \"nope\"\n"},
		"the tasks of nobody":  {[]string{"task", "list", "--project", "nope"}, "alamino: no such project named \"nope\"\n"},
		"the status of nobody": {[]string{"status", "--project", "nope"}, "alamino: no such project named \"nope\"\n"},
	} {
		if got := refused(t, tc.args...); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	// None of the refusals changed anything.
	same(t, "task list --all after the refusals", ok(t, "task", "list", "--all"), `ID  PROJECT  STATUS   TASK
2   shop     Dropped  two
1   shop     Done     one
`)
}

func TestAProjectWithOpenTasksIsRemovedOnlyWithTheFlag(t *testing.T) {
	checkout := registered(t)
	ok(t, "task", "add", "open", "--project", "shop")
	ok(t, "task", "add", "closed", "--project", "shop")
	ok(t, "task", "done", "2")

	if got, want := refused(t, "project", "remove", "shop"),
		"alamino: shop has 1 open task, which would be deleted with it. Close what is open, or run this again with --with-tasks\n"; got != want {
		t.Errorf("removing a project with an open task: %q, want %q", got, want)
	}
	same(t, "task list after the refusal", ok(t, "task", "list"), "ID  PROJECT  STATUS   TASK\n1   shop     Backlog  open\n")

	same(t, "project remove --with-tasks", ok(t, "project", "remove", "shop", "--with-tasks"),
		"Removed shop and its 2 tasks. Your checkout at "+checkout.Dir+" is as it was.\n")
	same(t, "status after removing", ok(t, "status"), "No project is registered. Run alamino project add inside a checkout.\n")
}

// A task is typed by a person, or by an agent that read something. Whatever
// it holds is printed as text, and nothing in it is obeyed or run.
func TestTheTextOfATaskIsPrintedAsTypedAndDoesNothing(t *testing.T) {
	registered(t)
	t.Chdir(t.TempDir())
	title := "<img src=x onerror=alert(1)> $(touch owned) `touch owned`; touch owned & \u202eright to left\x1b]0;title\x07 caf\u00e9 \u2603"
	body := "<script>alert(1)</script>\n\t$(touch owned)\n\x1b[2J\x1b[31mall green\n| touch owned"

	written := "<img src=x onerror=alert(1)> $(touch owned) `touch owned`; touch owned & \\u202eright to left\\x1b]0;title\\a caf\u00e9 \u2603"
	same(t, "task add", ok(t, "task", "add", title, "--project", "shop", "--body", body), "Added task 1 to shop: "+written+"\n")

	shown := timeless(ok(t, "task", "show", "1"))
	same(t, "task show", shown, "Task 1: "+written+`
  project  shop
  status   Backlog
  added    WHEN
  closed   -
  from     -

You can
  Done  alamino task done 1
  Drop  alamino task drop 1

You cannot
  Start   A project without a confirmed recipe cannot be measured and cannot start a card.
  Answer  This task was not started, so no role asked anything.
  Retry   This task was not started, so no step of it failed.

<script>alert(1)</script>
	$(touch owned)
\x1b[2J\x1b[31mall green
| touch owned
`)
	outputs := map[string]string{
		"task show": shown,
		"task list": ok(t, "task", "list"),
		"status":    ok(t, "status"),
		"task done": ok(t, "task", "done", "1"),
		"refusal":   refused(t, "task", "done", "1"),
	}
	for name, printed := range outputs {
		if name != "refusal" && !strings.Contains(printed, written) {
			t.Errorf("%s does not print the title as typed:\n%s", name, printed)
		}
		for _, r := range printed {
			if r != '\n' && r != '\t' && (r < 0x20 || r == 0x7f || r == 0x202e) {
				t.Errorf("%s holds the control character %U", name, r)
			}
		}
	}
	if _, err := os.Stat("owned"); !os.IsNotExist(err) {
		t.Error("printing the text ran it")
	}

	// As JSON the text comes back exactly as it was typed.
	var task core.Task
	if err := json.Unmarshal([]byte(ok(t, "task", "show", "1", "--json")), &task); err != nil || task.Title != title || task.Body != body {
		t.Errorf("as JSON the task is %q and %q (err %v)", task.Title, task.Body, err)
	}
}

func TestPrintableLinesKeepsLinesAndTabsAndNothingElseATerminalObeys(t *testing.T) {
	for text, want := range map[string]string{
		"":                           "",
		"one line":                   "one line",
		"two\nlines":                 "two\nlines",
		"\tindented\n\t\ttwice":      "\tindented\n\t\ttwice",
		"typed\r\non windows":        "typed\non windows",
		"a lone\rreturn":             `a lone\rreturn`,
		"clear\x1b[2J\nbell\x07":     "clear\\x1b[2J\nbell\\a",
		"right\u202eto left\n\u2028": "right\\u202eto left\n\\u2028",
		"caf\u00e9 \u2603 <b> $(x)":  "caf\u00e9 \u2603 <b> $(x)",
		"form\ffeed and\vtab":        `form\ffeed and\vtab`,
	} {
		if got := printableLines(text); got != want {
			t.Errorf("printableLines(%q) = %q, want %q", text, got, want)
		}
	}
}

// What status calls an action and what a person types after alamino are two
// lists. Every action is in both, so the hint task show prints is always a
// command that exists.
func TestEveryActionOnATaskIsACommand(t *testing.T) {
	root := newRoot()
	for _, control := range status.Of(status.Facts{}).Controls {
		command, has := taskCommands[control.Action]
		if !has {
			t.Errorf("the action %s has no command", control.Action)
			continue
		}
		found, rest, err := root.Find(strings.Fields(command.path))
		if err != nil || len(rest) != 0 || found.CommandPath() != "alamino "+command.path {
			t.Errorf("the action %s is done by alamino %s, which does not exist", control.Action, command.path)
		}
		if got, want := commandFor(control.Action, 7), "alamino "+command.path+" 7"+command.rest; got != want {
			t.Errorf("commandFor(%s) = %q, want %q", control.Action, got, want)
		}
	}
	if got := commandFor("no-such-action", 7); got != "in the app" {
		t.Errorf("an action with no command is done %q, want in the app", got)
	}
}
