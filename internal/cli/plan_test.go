package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/status"
)

const shopPlan = "# Shop revamp\n\nWhy we do this.\n\n" +
	"## Context\n\nThe cart is slow, see `web/src/App.jsx` and `web/src/Old.jsx`.\n\n" +
	"## Delivery\n\n" +
	"### Phase 1: the cart\n\nShow the total.\nLeave `api/app/main.py` alone.\n\n" +
	"### Phase 2: the checkout\n\nLater.\n"

func TestThePlanFilesAreListedAndAnItemBecomesATask(t *testing.T) {
	checkout := registered(t)
	same(t, "plan list with no plan file", ok(t, "plan", "list"),
		"shop\n  No plan file. alamino looks for *_plan.md, *next_step*.md: alamino project set shop --plans changes that.\n")

	// A plan file is a file of the checkout, committed or not.
	checkout.Write("shop_plan.md", shopPlan)
	checkout.Write("docs/next_steps.md", "Only a note, with no heading.\n")
	listed := `shop
  docs/next_steps.md
    ID  TASKS  MISSING PATHS  ITEM
    1   -      -              next_steps.md
  shop_plan.md: Shop revamp
    ID  TASKS  MISSING PATHS  ITEM
    2   -      1              Context
    3   -      -              Delivery
    4   -      -                Phase 1: the cart
    5   -      -                Phase 2: the checkout
`
	same(t, "plan list", ok(t, "plan", "list"), listed)
	same(t, "plan list of the project named", ok(t, "plan", "list", "--project", "shop"), listed)
	same(t, "plan list a second time", ok(t, "plan", "list"), listed)

	same(t, "plan show of an item that can become a task", timeless(ok(t, "plan", "show", "2")), `Item 2 of shop_plan.md: Context
  project  shop
  plan     Shop revamp
  line     5
  read     WHEN
  tasks    -

You can
  Add to backlog  alamino task add --plan-item 2

Not in the checkout
  web/src/Old.jsx

The cart is slow, see `+"`web/src/App.jsx` and `web/src/Old.jsx`"+`.
`)

	same(t, "task add --plan-item", ok(t, "task", "add", "--plan-item", "4"),
		"Added task 1 to shop from item 4 of shop_plan.md: Phase 1: the cart\n")
	same(t, "task show of a task made from an item", timeless(ok(t, "task", "show", "1")), `Task 1: Phase 1: the cart
  project  shop
  status   Backlog
  added    WHEN
  closed   -
  from     item 4 of shop_plan.md: Phase 1: the cart

You can
  Done  alamino task done 1
  Drop  alamino task drop 1

You cannot
  Start   A project without a confirmed recipe cannot be measured and cannot start a card.
  Answer  This task was not started, so no role asked anything.
  Retry   This task was not started, so no step of it failed.

Show the total.
Leave `+"`api/app/main.py`"+` alone.
`)
	same(t, "plan show of an item with an open task", timeless(ok(t, "plan", "show", "4")), `Item 4 of shop_plan.md: Phase 1: the cart
  project  shop
  plan     Shop revamp
  line     11
  read     WHEN
  tasks    1 Backlog

You cannot
  Add to backlog  Task 1 was made from this item and is still open.

Show the total.
Leave `+"`api/app/main.py`"+` alone.
`)
	if got, want := refused(t, "task", "add", "--plan-item", "4"),
		"alamino: Add to backlog is not possible for item 4 of shop_plan.md. Task 1 was made from this item and is still open.\n"; got != want {
		t.Errorf("a second task from the item: %q, want %q", got, want)
	}

	// Once the task is closed the item can become a task again, and the list
	// shows both.
	ok(t, "task", "done", "1")
	same(t, "task add --plan-item again", ok(t, "task", "add", "--plan-item", "4"),
		"Added task 2 to shop from item 4 of shop_plan.md: Phase 1: the cart\n")
	same(t, "plan list with tasks", ok(t, "plan", "list"), `shop
  docs/next_steps.md
    ID  TASKS  MISSING PATHS  ITEM
    1   -      -              next_steps.md
  shop_plan.md: Shop revamp
    ID  TASKS              MISSING PATHS  ITEM
    2   -                  1              Context
    3   -                  -              Delivery
    4   1 Done, 2 Backlog  -                Phase 1: the cart
    5   -                  -                Phase 2: the checkout
`)
}

func TestAnItemThatLeftItsFileIsListedForItsTask(t *testing.T) {
	checkout := registered(t)
	checkout.Write("shop_plan.md", shopPlan)
	ok(t, "plan", "list")
	ok(t, "task", "add", "--plan-item", "4")

	checkout.Write("shop_plan.md", shopPlan[:strings.Index(shopPlan, "### Phase 2")])
	same(t, "plan list after an item left", ok(t, "plan", "list"), `shop
  shop_plan.md: Shop revamp
    ID  TASKS      MISSING PATHS  ITEM
    1   -          1              Context
    2   -          -              Delivery
    3   -          -                Phase 1: the cart
    4   1 Backlog  -                Phase 2: the checkout (no longer in the file)
`)
	if got, want := refused(t, "task", "add", "--plan-item", "4"),
		"alamino: Add to backlog is not possible for item 4 of shop_plan.md. This item is no longer in the plan file.\n"; got != want {
		t.Errorf("a task from an item that left: %q, want %q", got, want)
	}
	if shown := ok(t, "task", "show", "1"); !strings.Contains(shown, "  from     item 4 of shop_plan.md: Phase 2: the checkout (no longer in the file)\n") {
		t.Errorf("the task does not say that its item left the file:\n%s", shown)
	}

	// The file goes too: it is listed as long as the task holds on to it.
	if err := os.Remove(checkout.Dir + "/shop_plan.md"); err != nil {
		t.Fatal(err)
	}
	same(t, "plan list after the file left", ok(t, "plan", "list"), `shop
  shop_plan.md: Shop revamp (no longer in the checkout)
    ID  TASKS      MISSING PATHS  ITEM
    4   1 Backlog  -              Phase 2: the checkout (no longer in the file)
`)
}

func TestThePlansArePrintedAsJSON(t *testing.T) {
	checkout := registered(t)
	checkout.Write("shop_plan.md", shopPlan)

	var readings []core.PlanReading
	if err := json.Unmarshal([]byte(ok(t, "plan", "list", "--json")), &readings); err != nil {
		t.Fatalf("plan list --json is not JSON: %v", err)
	}
	if len(readings) != 1 || readings[0].Project != "shop" || len(readings[0].Plans) != 1 || len(readings[0].Plans[0].Items) != 4 {
		t.Fatalf("plan list --json holds %+v", readings)
	}
	item := readings[0].Plans[0].Items[0]
	if item.Title != "Context" || len(item.Missing) != 1 || len(item.Controls) != 1 || !item.Controls[0].Enabled {
		t.Errorf("the first item is %+v", item)
	}

	var shown core.Plan
	if err := json.Unmarshal([]byte(ok(t, "plan", "show", "1", "--json")), &shown); err != nil {
		t.Fatalf("plan show --json is not JSON: %v", err)
	}
	if shown.Path != "shop_plan.md" || len(shown.Items) != 1 || shown.Items[0].Anchor != "context" {
		t.Errorf("plan show --json holds %+v", shown)
	}

	var task core.Task
	if err := json.Unmarshal([]byte(ok(t, "task", "add", "--plan-item", "1", "--json")), &task); err != nil {
		t.Fatalf("task add --plan-item --json is not JSON: %v", err)
	}
	if task.From == nil || task.From.Plan != "shop_plan.md" || task.From.ItemID != 1 || task.Title != "Context" {
		t.Errorf("the task made from the item is %+v", task)
	}
}

func TestThePlanFileNamesOfAProjectAreSet(t *testing.T) {
	checkout := registered(t)
	checkout.Write("shop_plan.md", shopPlan)
	checkout.Write("docs/plans/alpha.md", "# Alpha\n\n## First\n")
	checkout.Write("TODO.md", "# Todo\n")

	printed := ok(t, "project", "set", "shop", "--plans", "docs/plans/*.md", "--plans", "todo.md")
	if !strings.Contains(printed, "  plan files      docs/plans/*.md, todo.md\n") {
		t.Errorf("project set --plans printed\n%s", printed)
	}
	same(t, "plan list by the chosen names", ok(t, "plan", "list"), `shop
  TODO.md: Todo
    ID  TASKS  MISSING PATHS  ITEM
    1   -      -              Todo
  docs/plans/alpha.md: Alpha
    ID  TASKS  MISSING PATHS  ITEM
    2   -      -              First
`)

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"both flags":           {[]string{"project", "set", "shop", "--plans", "x.md", "--default-plans"}, "alamino: give --plans or --default-plans, not both\n"},
		"no pattern":           {[]string{"project", "set", "shop", "--plans", " "}, "alamino: a pattern is empty\n"},
		"a broken pattern":     {[]string{"project", "set", "shop", "--mission", "Changed", "--plans", "[bad"}, "alamino: the pattern \"[bad\" is not a pattern: check its brackets\n"},
		"a way out":            {[]string{"project", "set", "shop", "--plans", "../*.md"}, "alamino: the pattern \"../*.md\" leaves the project: a pattern is a name, or a path from the top of the project\n"},
		"nothing to change":    {[]string{"project", "set", "shop"}, "alamino: nothing to change: give --mission, --title with its --prefix, --plans or --default-plans\n"},
		"a project nobody has": {[]string{"project", "set", "nope", "--default-plans"}, "alamino: no such project named \"nope\"\n"},
	} {
		if got := refused(t, tc.args...); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	// A refused command changed nothing, not even the mission given with it.
	if shown := ok(t, "project", "show", "shop"); !strings.Contains(shown, "  plan files      docs/plans/*.md, todo.md\n") || strings.Contains(shown, "Changed") {
		t.Errorf("after the refusals the project reads\n%s", shown)
	}

	printed = ok(t, "project", "set", "shop", "--default-plans")
	if !strings.Contains(printed, "  plan files      *_plan.md, *next_step*.md\n") {
		t.Errorf("project set --default-plans printed\n%s", printed)
	}
	if listed := ok(t, "plan", "list"); !strings.HasPrefix(listed, "shop\n  shop_plan.md: Shop revamp\n") || strings.Contains(listed, "TODO.md") {
		t.Errorf("plan list by the default names again prints\n%s", listed)
	}
}

func TestACheckoutThatMovedIsSaidAndTheOtherProjectsAreStillRead(t *testing.T) {
	checkout := registered(t)
	checkout.Write("shop_plan.md", shopPlan)
	ok(t, "plan", "list")
	if err := os.Rename(checkout.Dir, checkout.Dir+"-moved"); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := run(t, "plan", "list")
	if code != 1 || stderr != "alamino: the plan files of shop were not read\n" {
		t.Errorf("plan list of a checkout that moved: code %d, stderr %q", code, stderr)
	}
	lines := strings.Split(stdout, "\n")
	if len(lines) < 4 || lines[0] != "shop" || !strings.HasPrefix(lines[1], "  Not read: the checkout of shop cannot be read: ") ||
		lines[2] != "  What follows is what was read the last time." || lines[3] != "  shop_plan.md: Shop revamp" {
		t.Errorf("plan list of a checkout that moved prints\n%s", stdout)
	}

	// The JSON says it too, and the command still fails.
	code, stdout, stderr = run(t, "plan", "list", "--json")
	var readings []core.PlanReading
	if err := json.Unmarshal([]byte(stdout), &readings); err != nil {
		t.Fatalf("plan list --json is not JSON: %v", err)
	}
	if code != 1 || stderr != "alamino: the plan files of shop were not read\n" || len(readings) != 1 || readings[0].Problem == "" || len(readings[0].Plans) != 1 {
		t.Errorf("plan list --json of a checkout that moved: code %d, stderr %q, readings %+v", code, stderr, readings)
	}
}

func TestWhatCannotBeDoneWithAPlanIsSaidOnceOnStderr(t *testing.T) {
	checkout := registered(t)
	checkout.Write("shop_plan.md", shopPlan)
	ok(t, "plan", "list")

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"an item nobody has":             {[]string{"plan", "show", "99"}, "alamino: no such plan item with the number 99\n"},
		"not a number":                   {[]string{"plan", "show", "context"}, "alamino: \"context\" is not the number of an item of a plan: alamino plan list shows the numbers\n"},
		"the plans of nobody":            {[]string{"plan", "list", "--project", "nope"}, "alamino: no such project named \"nope\"\n"},
		"a task from an item nobody has": {[]string{"task", "add", "--plan-item", "99"}, "alamino: no such plan item with the number 99\n"},
		"a task from the item zero":      {[]string{"task", "add", "--plan-item", "0"}, "alamino: 0 is not the number of an item of a plan: alamino plan list shows the numbers\n"},
		"an item and a title":            {[]string{"task", "add", "Mine", "--plan-item", "1"}, "alamino: --plan-item goes alone: the item gives the task its title, its body and its project\n"},
		"an item and a body":             {[]string{"task", "add", "--plan-item", "1", "--body", "more"}, "alamino: --plan-item goes alone: the item gives the task its title, its body and its project\n"},
		"an item and a project":          {[]string{"task", "add", "--plan-item", "1", "--project", "shop"}, "alamino: --plan-item goes alone: the item gives the task its title, its body and its project\n"},
	} {
		if got := refused(t, tc.args...); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	same(t, "task list after the refusals", ok(t, "task", "list"), "No open task. Add one with alamino task add.\n")
}

// A plan file is written by a person or by an agent, and its name comes from
// a repository. Whatever they hold is printed as text, and nothing in it is
// obeyed or run.
func TestTheTextOfAPlanIsPrintedAsTypedAndDoesNothing(t *testing.T) {
	checkout := registered(t)
	t.Chdir(checkout.Dir)
	heading := "<b onclick=x>$(touch owned)</b> \x1b]0;title\x07 `touch owned` \u202etxt.exe"
	text := "Body <script>alert(1)</script> \x1b[2J;\ttab\n$(touch owned)\n| touch owned"
	checkout.Write("odd_plan.md", "# Odd \x1b[31mred\n\n## "+heading+"\n\n"+text+"\n")

	written := "<b onclick=x>$(touch owned)</b> \\x1b]0;title\\a `touch owned` \\u202etxt.exe"
	same(t, "plan list of an odd file", ok(t, "plan", "list"), `shop
  odd_plan.md: Odd \x1b[31mred
    ID  TASKS  MISSING PATHS  ITEM
    1   -      -              `+written+`
`)
	shown := timeless(ok(t, "plan", "show", "1"))
	same(t, "plan show of an odd item", shown, "Item 1 of odd_plan.md: "+written+`
  project  shop
  plan     Odd \x1b[31mred
  line     3
  read     WHEN
  tasks    -

You can
  Add to backlog  alamino task add --plan-item 1

Body <script>alert(1)</script> \x1b[2J;	tab
$(touch owned)
| touch owned
`)
	outputs := map[string]string{
		"plan show":            shown,
		"task add --plan-item": ok(t, "task", "add", "--plan-item", "1"),
		"task show":            ok(t, "task", "show", "1"),
		"plan list":            ok(t, "plan", "list"),
		"status":               ok(t, "status"),
		"refusal":              refused(t, "task", "add", "--plan-item", "1"),
	}
	for name, printed := range outputs {
		if name != "refusal" && !strings.Contains(printed, written) {
			t.Errorf("%s does not print the heading as typed:\n%s", name, printed)
		}
		for _, r := range printed {
			if r != '\n' && r != '\t' && (r < 0x20 || r == 0x7f || r == 0x202e) {
				t.Errorf("%s holds the control character %U", name, r)
			}
		}
	}
	if _, err := os.Stat("owned"); !os.IsNotExist(err) {
		t.Error("reading or printing the plan ran it")
	}

	// As JSON the text comes back exactly as the file has it.
	var p core.Plan
	if err := json.Unmarshal([]byte(ok(t, "plan", "show", "1", "--json")), &p); err != nil || p.Items[0].Title != heading || p.Items[0].Text != text {
		t.Errorf("as JSON the item is %q and %q (err %v)", p.Items[0].Title, p.Items[0].Text, err)
	}
}

func TestEveryActionOnAnItemOfAPlanIsACommand(t *testing.T) {
	add, _, err := newRoot().Find([]string{"task", "add"})
	if err != nil {
		t.Fatal(err)
	}
	for _, control := range status.OfPlanItem(status.PlanItemFacts{}) {
		command, has := planItemCommands[control.Action]
		if !has {
			t.Errorf("the action %s has no command", control.Action)
			continue
		}
		if command != "alamino task add --plan-item %d" || add.Flags().Lookup("plan-item") == nil {
			t.Errorf("the action %s is done by %q, which alamino task add does not take", control.Action, command)
		}
	}
}
