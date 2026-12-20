package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/status"
)

// project stores a project without fetching anything, for the tests that are
// about tasks. Its checkout is a folder that may not exist.
func project(t *testing.T, c *Core, name, checkout string) db.Project {
	t.Helper()
	row, err := c.db.CreateProject(ctx, db.NewProject{
		Name: name, Host: "github.com", Repo: "acme/" + name, Origin: "https://github.com/acme/" + name + ".git",
		Checkout: checkout, CreatedAt: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func add(t *testing.T, c *Core, project, title string) Task {
	t.Helper()
	task, err := c.AddTask(ctx, NewTask{Project: project, Title: title})
	if err != nil {
		t.Fatalf("AddTask(%q): %v", title, err)
	}
	return task
}

func taskTitles(tasks []Task) []string {
	names := []string{}
	for _, task := range tasks {
		names = append(names, task.Title)
	}
	return names
}

// later moves the core's clock forward, so two things do not happen at the
// same moment.
func later(c *Core, by time.Duration) {
	now := c.now().Add(by)
	c.now = func() time.Time { return now }
}

func TestATaskIsAddedToTheBacklogOfItsProject(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")

	task, err := c.AddTask(ctx, NewTask{Project: "shop", Title: "  Ship the cart  ", Body: "With a badge.\n\tAnd a total.\n"})
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	want := Task{
		ID: 1, Project: "shop", Title: "Ship the cart", Body: "With a badge.\n\tAnd a total.", CreatedAt: clock,
		Status: status.Of(status.Facts{}),
	}
	if !reflect.DeepEqual(task, want) {
		t.Errorf("added\n%+v\nwant\n%+v", task, want)
	}
	if task.Status.State != status.Backlog || len(task.Status.Enabled()) != 2 {
		t.Errorf("a new task has the status %+v, want the backlog with both controls", task.Status)
	}
	if read, err := c.Task(ctx, task.ID); err != nil || !reflect.DeepEqual(read, want) {
		t.Errorf("read back\n%+v (err %v)\nwant\n%+v", read, err, want)
	}
	// The owner/name of the repository names the project too.
	if second, err := c.AddTask(ctx, NewTask{Project: "Acme/Shop", Title: "Another"}); err != nil || second.Project != "shop" {
		t.Errorf("a task added by the repository's name: %+v, %v", second, err)
	}
}

// What a person types is kept as typed: it is text, whatever it looks like.
func TestTheTextOfATaskIsKeptAsTyped(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")
	title := "<img src=x onerror=alert(1)> $(touch /tmp/ran) `id`; rm -r ~ && echo 'done' | \"cat\" \u202e"
	body := "<script>alert(1)</script>\n    indented\n\n$(reboot)\t&& \x1b[2J"

	task, err := c.AddTask(ctx, NewTask{Project: "shop", Title: title, Body: body})
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if task.Title != title || task.Body != body {
		t.Errorf("kept as\n%q\n%q\nwant\n%q\n%q", task.Title, task.Body, title, body)
	}
}

func TestTheBodyKeepsItsLinesAndLosesWhatNobodySees(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")
	for typed, kept := range map[string]string{
		"":                             "",
		" \n\t\n":                      "",
		"one\r\ntwo\r\n":               "one\ntwo",
		"\n\n  indented first line\n":  "  indented first line",
		"a\n\n\nb   \n\n":              "a\n\n\nb",
		"a lone \r return":             "a lone \r return",
		"tab\tinside and trailing\t\t": "tab\tinside and trailing",
	} {
		task, err := c.AddTask(ctx, NewTask{Project: "shop", Title: "t", Body: typed})
		if err != nil || task.Body != kept {
			t.Errorf("the body %q is kept as %q (err %v), want %q", typed, task.Body, err, kept)
		}
	}
}

func TestATaskThatCannotBeKeptIsRefusedAndNothingIsStored(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")
	for name, tc := range map[string]struct {
		task NewTask
		want string
	}{
		"no title":                   {NewTask{Project: "shop", Title: " \t "}, "a task needs a title"},
		"a title of two lines":       {NewTask{Project: "shop", Title: "one\ntwo"}, "the title of a task is one line, and this one has a line break in it"},
		"a title with a return":      {NewTask{Project: "shop", Title: "one\rtwo"}, "one line"},
		"a title with a form feed":   {NewTask{Project: "shop", Title: "one\ftwo"}, "one line"},
		"a title with a line sign":   {NewTask{Project: "shop", Title: "one\u2028two"}, "one line"},
		"a title with a next line":   {NewTask{Project: "shop", Title: "one\u0085two"}, "one line"},
		"a title that is too long":   {NewTask{Project: "shop", Title: strings.Repeat("é", maxTitleLength+1)}, "the title of a task is 201 characters long, and 200 is the most"},
		"a title that is not text":   {NewTask{Project: "shop", Title: "caf\xe9"}, "the title of a task is not valid text"},
		"a title with a NUL":         {NewTask{Project: "shop", Title: "a\x00b"}, "the title of a task has a NUL character in it"},
		"a body that is too long":    {NewTask{Project: "shop", Title: "t", Body: strings.Repeat("x", maxBodyLength+1)}, "the body of a task is 20001 characters long, and 20000 is the most"},
		"a body that is not text":    {NewTask{Project: "shop", Title: "t", Body: "\xff"}, "the body of a task is not valid text"},
		"a body with a NUL":          {NewTask{Project: "shop", Title: "t", Body: "a\x00b"}, "the body of a task has a NUL character in it"},
		"a project nobody knows":     {NewTask{Project: "nope", Title: "t"}, `no such project named "nope"`},
		"no project":                 {NewTask{Title: "t"}, `no such project named ""`},
		"both wrong, the text first": {NewTask{Project: "nope", Title: ""}, "a task needs a title"},
	} {
		_, err := c.AddTask(ctx, tc.task)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an error that says %q", name, err, tc.want)
		}
	}
	if all, err := c.Tasks(ctx, TaskQuery{Closed: true}); err != nil || len(all) != 0 {
		t.Errorf("the refused tasks left %d tasks (err %v)", len(all), err)
	}
}

func TestATitleAndABodyOfTheLongestLengthAreKept(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")
	title, body := strings.Repeat("é", maxTitleLength), strings.Repeat("é", maxBodyLength)
	if task, err := c.AddTask(ctx, NewTask{Project: "shop", Title: title, Body: body}); err != nil || task.Title != title || task.Body != body {
		t.Errorf("a title of %d characters and a body of %d: %v", maxTitleLength, maxBodyLength, err)
	}
}

func TestATaskIsClosedAsDoneOrDropped(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")
	first, second := add(t, c, "shop", "first"), add(t, c, "shop", "second")
	later(c, time.Hour)
	closedAt := c.now()

	done, err := c.MarkTaskDone(ctx, first.ID)
	if err != nil {
		t.Fatalf("MarkTaskDone: %v", err)
	}
	if done.Status.State != status.Done || done.Status.Lane != status.DoneLane || done.ClosedAt == nil || !done.ClosedAt.Equal(closedAt) {
		t.Errorf("the task marked done: %+v", done)
	}
	if !done.CreatedAt.Equal(clock) || done.Title != "first" {
		t.Errorf("closing changed the rest of the task: %+v", done)
	}

	dropped, err := c.DropTask(ctx, second.ID)
	if err != nil {
		t.Fatalf("DropTask: %v", err)
	}
	if dropped.Status.State != status.Dropped || dropped.Status.Lane != status.NoLane || dropped.ClosedAt == nil || !dropped.ClosedAt.Equal(closedAt) {
		t.Errorf("the task dropped: %+v", dropped)
	}
}

// The disabled control is not the only guard: the core refuses the action
// itself, with the reason the control shows.
func TestAnActionWhoseControlIsDisabledIsRefused(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")
	done, dropped := add(t, c, "shop", "done"), add(t, c, "shop", "dropped")
	if _, err := c.MarkTaskDone(ctx, done.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DropTask(ctx, dropped.ID); err != nil {
		t.Fatal(err)
	}
	closedAt := c.now()
	later(c, time.Hour)

	for name, tc := range map[string]struct {
		act  func() (Task, error)
		id   int64
		want string
	}{
		"done again":          {func() (Task, error) { return c.MarkTaskDone(ctx, done.ID) }, done.ID, "Done is not possible for task 1. This task is already done."},
		"dropped after done":  {func() (Task, error) { return c.DropTask(ctx, done.ID) }, done.ID, "Drop is not possible for task 1. This task is already done."},
		"done after dropped":  {func() (Task, error) { return c.MarkTaskDone(ctx, dropped.ID) }, dropped.ID, "Done is not possible for task 2. This task was dropped."},
		"dropped a second go": {func() (Task, error) { return c.DropTask(ctx, dropped.ID) }, dropped.ID, "Drop is not possible for task 2. This task was dropped."},
	} {
		_, err := tc.act()
		var refusal *Refusal
		if !errors.As(err, &refusal) || err.Error() != tc.want {
			t.Errorf("%s: %v, want the refusal %q", name, err, tc.want)
			continue
		}
		// The reason is the one the status gives, word for word.
		task, _ := c.Task(ctx, tc.id)
		if control, _ := task.Status.Control(refusal.Control.Action); control != refusal.Control || refusal.Subject != fmt.Sprintf("task %d", tc.id) {
			t.Errorf("%s: refused with %+v, and the task shows %+v", name, refusal.Control, control)
		}
		if task.ClosedAt == nil || !task.ClosedAt.Equal(closedAt) {
			t.Errorf("%s: the refused action moved the closing to %v", name, task.ClosedAt)
		}
	}
}

// Whatever the status enables, the core does, and whatever it disables, the
// core refuses: the two are asked about every task and must agree.
func TestTheCoreDoesExactlyWhatTheStatusEnables(t *testing.T) {
	acts := map[status.Action]func(c *Core, id int64) (Task, error){
		status.Start:    func(c *Core, id int64) (Task, error) { return c.StartTask(ctx, id, "") },
		status.Answer:   func(c *Core, id int64) (Task, error) { return c.AnswerTask(ctx, id, "Three.") },
		status.Retry:    func(c *Core, id int64) (Task, error) { return c.RetryTask(ctx, id) },
		status.MarkDone: func(c *Core, id int64) (Task, error) { return c.MarkTaskDone(ctx, id) },
		status.Drop:     func(c *Core, id int64) (Task, error) { return c.DropTask(ctx, id) },
	}
	// One core holds every task: the shop is ready to start a card, and
	// the tools are a project nothing was read of.
	c, _ := newCore(t)
	confirmed(t, c, preparable("exit 0"))
	project(t, c, "tools", "/work/tools")
	reach := map[string]func(t *testing.T) int64{
		"not ready": func(t *testing.T) int64 { return add(t, c, "tools", "task").ID },
		"ready":     func(t *testing.T) int64 { return add(t, c, "shop", "task").ID },
		"started":   func(t *testing.T) int64 { return startedTask(t, c) },
		"its preparation failed": func(t *testing.T) int64 {
			id := startedTask(t, c)
			setUp(t, c, id, false)
			return id
		},
		"a turn failed": func(t *testing.T) int64 {
			id := startedTask(t, c)
			setUp(t, c, id, true)
			read, err := c.cardOfTask(ctx, id)
			if err != nil || !read.hasNext {
				t.Fatalf("the card of task %d has no role to run (err %v)", id, err)
			}
			turn, err := c.db.AddRoleTurn(ctx, db.NewRoleTurn{
				CardID: read.card.ID, Role: read.next.Role, ItemID: read.next.Item, Step: "work",
				Agent: "claude", Run: fmt.Sprintf("card-%d", read.card.ID), QueuedAt: c.now(),
			})
			if err == nil {
				err = c.db.EndRoleTurn(ctx, turn, db.TurnEnd{Kind: "failed", Reason: "The agent exited 1.", At: c.now()})
			}
			if err != nil {
				t.Fatal(err)
			}
			return id
		},
		"a role asks": func(t *testing.T) int64 {
			id := startedTask(t, c)
			setUp(t, c, id, true)
			asks(t, c, id, "How many?")
			return id
		},
		"done": func(t *testing.T) int64 {
			id := add(t, c, "shop", "task").ID
			c.MarkTaskDone(ctx, id)
			return id
		},
		"dropped": func(t *testing.T) int64 {
			id := add(t, c, "shop", "task").ID
			c.DropTask(ctx, id)
			return id
		},
	}
	enabled := map[status.Action]int{}
	for state, reach := range reach {
		for action, act := range acts {
			id := reach(t)
			task, err := c.Task(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			control, known := task.Status.Control(action)
			if !known {
				t.Fatalf("%s: the status has no control for %s", state, action)
			}
			_, err = act(c, id)
			var refusal *Refusal
			switch {
			case control.Enabled && err != nil:
				t.Errorf("%s: %s is enabled and the core refused it: %v", state, action, err)
			case !control.Enabled && !errors.As(err, &refusal):
				t.Errorf("%s: %s is disabled and the core answered %v", state, action, err)
			case !control.Enabled && refusal.Control != control:
				t.Errorf("%s: %s is refused with %+v, and the task shows %+v", state, action, refusal.Control, control)
			}
			if control.Enabled {
				enabled[action]++
			}
		}
	}
	// Every action the status knows has a function here, so a new one cannot
	// be added without this test asking about it, and each is done in one
	// state at least.
	for _, control := range status.Of(status.Facts{}).Controls {
		if _, tested := acts[control.Action]; !tested {
			t.Errorf("the action %s is not asked about here", control.Action)
		}
		if enabled[control.Action] == 0 {
			t.Errorf("the action %s is enabled in none of the states", control.Action)
		}
	}
	for action := range closings {
		if _, tested := acts[action]; !tested {
			t.Errorf("the closing action %s is not a control", action)
		}
	}
}

// startedTask adds a task to the shop and starts a card of it.
func startedTask(t *testing.T, c *Core) int64 {
	t.Helper()
	task := add(t, c, "shop", "task")
	if _, err := c.StartTask(ctx, task.ID, ""); err != nil {
		t.Fatalf("StartTask: %v", err)
	}
	return task.ID
}

// setUp records the preparation of the worktree of a task's card as ended,
// passed or failed, and makes the worktree when it passed, as the run of the
// cards would.
func setUp(t *testing.T, c *Core, id int64, passed bool) {
	t.Helper()
	card, err := c.db.CardOfTask(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if passed {
		e, err := c.Handoffs()
		if err != nil {
			t.Fatal(err)
		}
		if err := e.EnsureWorktree(ctx, card); err != nil {
			t.Fatal(err)
		}
	}
	setup := db.CardSetup{CardID: card.ID, StartedAt: c.now(), EndedAt: c.now(), Passed: passed}
	if !passed {
		setup.Reason = "1 of the 1 installs of the recipe did not pass."
	}
	if err := c.db.SetCardSetup(ctx, setup); err != nil {
		t.Fatal(err)
	}
}

// asks gives the role that runs next on a task's card its item, and asks the
// person a question for it, as the role would.
func asks(t *testing.T, c *Core, id int64, question string) {
	t.Helper()
	e, err := c.Handoffs()
	if err != nil {
		t.Fatal(err)
	}
	read, err := c.cardOfTask(ctx, id)
	if err != nil || !read.hasNext {
		t.Fatalf("the card of task %d has no role to run (err %v)", id, err)
	}
	dir := e.CardDir(read.card.ID)
	seat, err := e.SeatAt(ctx, dir, read.next.Role)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Receive(ctx, seat); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "tmp", "question.txt")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(question), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Ask(ctx, seat, file); err != nil {
		t.Fatal(err)
	}
}

// What the database accepts as a closing and what the status reads as one
// are written in two places, and must be the same words.
func TestEveryClosingIsStoredAndReadBackAsItself(t *testing.T) {
	c, _ := newCore(t)
	row := project(t, c, "shop", "/work/shop")
	for _, closing := range closings {
		task := add(t, c, "shop", string(closing))
		if err := c.db.CloseTask(ctx, task.ID, string(closing), c.now()); err != nil {
			t.Fatalf("the database refuses the closing %q: %v", closing, err)
		}
		read, err := c.Task(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if want := status.Of(status.Facts{Closed: closing}); !reflect.DeepEqual(read.Status, want) || read.Status.State == status.Backlog {
			t.Errorf("closed as %q, the task reads %+v", closing, read.Status)
		}
	}
	if counts, _ := c.db.CountTasks(ctx, row.ID); counts.Open != 0 || len(counts.Closed) != len(closings) {
		t.Errorf("counts after one task per closing: %+v", counts)
	}
}

func TestATaskNobodyAddedIsNotFound(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")
	for name, act := range map[string]func() (Task, error){
		"Task":         func() (Task, error) { return c.Task(ctx, 7) },
		"MarkTaskDone": func() (Task, error) { return c.MarkTaskDone(ctx, 7) },
		"DropTask":     func() (Task, error) { return c.DropTask(ctx, 7) },
		"Task(0)":      func() (Task, error) { return c.Task(ctx, 0) },
		"Task(-1)":     func() (Task, error) { return c.Task(ctx, -1) },
	} {
		if _, err := act(); !errors.Is(err, ErrNoSuchTask) {
			t.Errorf("%s = %v, want ErrNoSuchTask", name, err)
		}
	}
	if _, err := c.Task(ctx, 7); err == nil || err.Error() != "no such task with the number 7" {
		t.Errorf("the error reads %q", err)
	}
}

func TestTasksAreListedOpenFirstThenTheLastClosed(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")
	project(t, c, "tools", "/work/tools")
	a, b := add(t, c, "shop", "a"), add(t, c, "tools", "b")
	add(t, c, "shop", "c")
	d := add(t, c, "shop", "d")
	for _, close := range []func() (Task, error){
		func() (Task, error) { return c.MarkTaskDone(ctx, a.ID) },
		func() (Task, error) { return c.DropTask(ctx, d.ID) },
		func() (Task, error) { return c.MarkTaskDone(ctx, b.ID) },
	} {
		later(c, time.Minute)
		if _, err := close(); err != nil {
			t.Fatal(err)
		}
	}
	add(t, c, "tools", "e")

	for name, tc := range map[string]struct {
		query TaskQuery
		want  []string
	}{
		"open":                    {TaskQuery{}, []string{"c", "e"}},
		"open, one project":       {TaskQuery{Project: "tools"}, []string{"e"}},
		"all":                     {TaskQuery{Closed: true}, []string{"c", "e", "b", "d", "a"}},
		"all, one project":        {TaskQuery{Project: "shop", Closed: true}, []string{"c", "d", "a"}},
		"by the repository":       {TaskQuery{Project: "acme/tools"}, []string{"e"}},
		"a project with one task": {TaskQuery{Project: "tools", Closed: true}, []string{"e", "b"}},
	} {
		tasks, err := c.Tasks(ctx, tc.query)
		if err != nil || !reflect.DeepEqual(taskTitles(tasks), tc.want) {
			t.Errorf("%s: %q (err %v), want %q", name, taskTitles(tasks), err, tc.want)
		}
		for _, task := range tasks {
			if want := map[string]string{"a": "shop", "b": "tools", "c": "shop", "d": "shop", "e": "tools"}[task.Title]; task.Project != want {
				t.Errorf("%s: task %s is of project %q, want %q", name, task.Title, task.Project, want)
			}
		}
	}
	if _, err := c.Tasks(ctx, TaskQuery{Project: "nope"}); !errors.Is(err, ErrNoSuchProject) {
		t.Errorf("the tasks of a project nobody knows: %v", err)
	}
}

func TestTheBoardHasEveryProjectWithItsLanes(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "tools", "/work/tools")
	project(t, c, "shop", "/work/shop")
	project(t, c, "empty", "/work/empty")
	first, second := add(t, c, "shop", "first"), add(t, c, "shop", "second")
	add(t, c, "shop", "third")
	given := add(t, c, "shop", "given up")
	other := add(t, c, "tools", "other")
	for _, id := range []int64{first.ID, second.ID, other.ID} {
		later(c, time.Minute)
		if _, err := c.MarkTaskDone(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.DropTask(ctx, given.ID); err != nil {
		t.Fatal(err)
	}

	board, err := c.Board(ctx, "")
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	type lane struct {
		id, label string
		tasks     []string
		more      int
	}
	got := map[string][]lane{}
	var order []string
	for _, band := range board.Projects {
		order = append(order, band.Name+" "+band.Repo)
		for _, l := range band.Lanes {
			got[band.Name] = append(got[band.Name], lane{string(l.ID), l.Label, taskTitles(l.Tasks), l.More})
		}
	}
	if want := []string{"empty acme/empty", "shop acme/shop", "tools acme/tools"}; !reflect.DeepEqual(order, want) {
		t.Errorf("the bands are %q, want %q", order, want)
	}
	want := map[string][]lane{
		"empty": {{"backlog", "Backlog", []string{}, 0}, {"done", "Done", []string{}, 0}},
		// The task that was dropped is in no lane.
		"shop":  {{"backlog", "Backlog", []string{"third"}, 0}, {"done", "Done", []string{"second", "first"}, 0}},
		"tools": {{"backlog", "Backlog", []string{}, 0}, {"done", "Done", []string{"other"}, 0}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the board is\n%+v\nwant\n%+v", got, want)
	}

	one, err := c.Board(ctx, "acme/tools")
	if err != nil || len(one.Projects) != 1 || one.Projects[0].Name != "tools" {
		t.Errorf("the board of one project: %+v, %v", one, err)
	}
	if _, err := c.Board(ctx, "nope"); !errors.Is(err, ErrNoSuchProject) {
		t.Errorf("the board of a project nobody knows: %v", err)
	}
}

// Every task of the board is in the lane its own status names, so the board
// and a task shown alone can never disagree.
func TestATaskOfTheBoardIsInTheLaneItsStatusNames(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")
	for i := range 6 {
		task := add(t, c, "shop", fmt.Sprintf("task %d", i))
		switch i % 3 {
		case 1:
			c.MarkTaskDone(ctx, task.ID)
		case 2:
			c.DropTask(ctx, task.ID)
		}
	}
	board, err := c.Board(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, lane := range board.Projects[0].Lanes {
		for _, task := range lane.Tasks {
			seen++
			alone, err := c.Task(ctx, task.ID)
			if err != nil || !reflect.DeepEqual(alone, task) {
				t.Errorf("task %d on the board is %+v, and alone it is %+v (err %v)", task.ID, task, alone, err)
			}
			if task.Status.Lane != lane.ID {
				t.Errorf("task %d is in the lane %q and its status names %q", task.ID, lane.ID, task.Status.Lane)
			}
		}
	}
	if seen != 4 {
		t.Errorf("the board holds %d tasks, want the 2 open and the 2 done", seen)
	}
}

func TestTheDoneLaneListsTheLastOnesAndCountsTheRest(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")
	for i := range doneShown + 3 {
		task := add(t, c, "shop", fmt.Sprintf("task %d", i))
		later(c, time.Minute)
		if _, err := c.MarkTaskDone(ctx, task.ID); err != nil {
			t.Fatal(err)
		}
	}
	board, err := c.Board(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	done := board.Projects[0].Lanes[1]
	if done.ID != status.DoneLane || len(done.Tasks) != doneShown || done.More != 3 {
		t.Fatalf("the done lane lists %d tasks and counts %d more, want %d and 3", len(done.Tasks), done.More, doneShown)
	}
	if first, last := done.Tasks[0].Title, done.Tasks[doneShown-1].Title; first != fmt.Sprintf("task %d", doneShown+2) || last != "task 3" {
		t.Errorf("the lane runs from %q to %q, want the last closed first", first, last)
	}
}

// The window loops over what it is given, so a list is never null and a task
// that is open says so with a null, not with a moment in the year 1.
func TestTheBoardIsWrittenAsJSONTheWindowCanLoopOver(t *testing.T) {
	c, _ := newCore(t)
	empty, err := c.Board(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := jsonText(empty); text != `{"attention":[],"projects":[]}` {
		t.Errorf("an empty board is written as %s", text)
	}
	if tasks, err := c.Tasks(ctx, TaskQuery{}); err != nil || tasks == nil {
		t.Errorf("no task is listed as %v (err %v), want an empty list", tasks, err)
	}

	project(t, c, "shop", "/work/shop")
	add(t, c, "shop", "open")
	board, err := c.Board(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.MarshalIndent(board, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "attention": [],
  "projects": [
    {
      "name": "shop",
      "repo": "acme/shop",
      "cards": [],
      "lanes": [
        {
          "id": "backlog",
          "label": "Backlog",
          "pack": "",
          "tasks": [
            {
              "id": 1,
              "project": "shop",
              "title": "open",
              "body": "",
              "createdAt": "2026-05-06T07:08:09Z",
              "closedAt": null,
              "from": null,
              "status": {
                "state": "backlog",
                "label": "Backlog",
                "lane": "backlog",
                "controls": [
                  {
                    "action": "start",
                    "label": "Start",
                    "enabled": false,
                    "reason": "The structure of this project was not read: refresh the project first."
                  },
                  {
                    "action": "answer",
                    "label": "Answer",
                    "enabled": false,
                    "reason": "This task was not started, so no role asked anything."
                  },
                  {
                    "action": "retry",
                    "label": "Retry",
                    "enabled": false,
                    "reason": "This task was not started, so no step of it failed."
                  },
                  {
                    "action": "done",
                    "label": "Done",
                    "enabled": true,
                    "reason": ""
                  },
                  {
                    "action": "drop",
                    "label": "Drop",
                    "enabled": true,
                    "reason": ""
                  }
                ],
                "steps": [],
                "waits": []
              },
              "card": null
            }
          ],
          "more": 0
        },
        {
          "id": "done",
          "label": "Done",
          "pack": "",
          "tasks": [],
          "more": 0
        }
      ],
      "captured": [],
      "capturedMore": 0
    }
  ]
}`
	if string(text) != want {
		t.Errorf("the board is written as\n%s\nwant\n%s", text, want)
	}
}

func TestTheProjectOfAFolderIsTheOneWhoseCheckoutHoldsIt(t *testing.T) {
	c, _ := newCore(t)
	checkout := gittest.NewRepo(t)
	checkout.Write("api/app/main.py", "print('hello')\n")
	checkout.Commit("api: say hello")
	project(t, c, "shop", checkout.Dir)
	project(t, c, "gone", filepath.Join(t.TempDir(), "moved-away"))
	// A second working tree of the same checkout, as a person makes for a
	// branch.
	worktree := filepath.Join(t.TempDir(), "worktree")
	checkout.Git("worktree", "add", "--quiet", "-b", "side", worktree)
	before := snapshot(t, checkout.Dir)

	for name, folder := range map[string]string{
		"the top of the checkout": checkout.Dir,
		"a folder below the top":  filepath.Join(checkout.Dir, "api", "app"),
		"a worktree of it":        worktree,
		"a folder in a worktree":  filepath.Join(worktree, "api"),
	} {
		if p, err := c.ProjectAt(ctx, folder); err != nil || p.Name != "shop" {
			t.Errorf("%s: %q, %v, want shop", name, p.Name, err)
		}
	}
	t.Chdir(filepath.Join(checkout.Dir, "api"))
	if p, err := c.ProjectAt(ctx, "."); err != nil || p.Name != "shop" {
		t.Errorf("the folder the program runs in: %q, %v, want shop", p.Name, err)
	}
	sameSnapshot(t, "after asking which project a folder is of", before, snapshot(t, checkout.Dir))
}

func TestAFolderOutsideEveryRegisteredCheckoutHasNoProject(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", gittest.NewRepo(t).Dir)
	plain := t.TempDir()
	stranger := gittest.NewRepo(t)

	_, err := c.ProjectAt(ctx, plain)
	if !errors.Is(err, ErrNoProjectHere) || !strings.Contains(err.Error(), "is not inside a git repository") {
		t.Errorf("a folder that is no repository: %v", err)
	}
	_, err = c.ProjectAt(ctx, stranger.Dir)
	if !errors.Is(err, ErrNoProjectHere) || !strings.Contains(err.Error(), "is not a registered project") {
		t.Errorf("a repository nobody registered: %v", err)
	}
	if _, err := c.ProjectAt(ctx, filepath.Join(plain, "no-such-folder")); !errors.Is(err, ErrNoProjectHere) {
		t.Errorf("a folder that does not exist: %v", err)
	}
}

func TestAProjectWithOpenTasksIsRemovedOnlyWhenToldTo(t *testing.T) {
	c, home := newCore(t)
	row := project(t, c, "shop", "/work/shop")
	clone := home.CloneDir(fmt.Sprint(row.ID))
	if err := os.MkdirAll(clone, 0o700); err != nil {
		t.Fatal(err)
	}
	done := add(t, c, "shop", "done")
	if _, err := c.MarkTaskDone(ctx, done.ID); err != nil {
		t.Fatal(err)
	}
	add(t, c, "shop", "open")
	open := add(t, c, "shop", "open too")

	_, err := c.RemoveProject(ctx, "shop", Removal{})
	var refusal *OpenTasksError
	if !errors.As(err, &refusal) || refusal.Open != 2 || err.Error() != "shop has 2 open tasks, which would be deleted with it" {
		t.Fatalf("removing a project with open tasks: %v", err)
	}
	if _, err := os.Stat(clone); err != nil {
		t.Errorf("the refused removal deleted the clone: %v", err)
	}
	if tasks, _ := c.Tasks(ctx, TaskQuery{Closed: true}); len(tasks) != 3 {
		t.Errorf("the refused removal left %d tasks, want 3", len(tasks))
	}

	if _, err := c.DropTask(ctx, open.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RemoveProject(ctx, "shop", Removal{}); err == nil || err.Error() != "shop has 1 open task, which would be deleted with it" {
		t.Errorf("removing a project with one open task: %v", err)
	}

	removed, err := c.RemoveProject(ctx, "shop", Removal{WithOpenTasks: true})
	if err != nil || removed.Project.Name != "shop" || removed.Tasks != 3 {
		t.Fatalf("removing it with its tasks: %+v, %v", removed, err)
	}
	if _, err := os.Stat(clone); !os.IsNotExist(err) {
		t.Errorf("the clone is still there: %v", err)
	}
	if _, err := c.Task(ctx, done.ID); !errors.Is(err, ErrNoSuchTask) {
		t.Errorf("a task outlived its project: %v", err)
	}
}

func TestAProjectWhoseTasksAreAllClosedIsRemovedWithThem(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "shop", "/work/shop")
	for _, title := range []string{"a", "b"} {
		task := add(t, c, "shop", title)
		if _, err := c.MarkTaskDone(ctx, task.ID); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := c.RemoveProject(ctx, "shop", Removal{})
	if err != nil || removed.Tasks != 2 {
		t.Errorf("removed %+v, %v, want the project and its 2 closed tasks", removed, err)
	}
}

// A survey or a recipe a project stored that cannot be read keeps only the
// tasks of that project from starting, with why, and every list still reads.
func TestAStoredTextThatCannotBeReadDisablesStartForItsProjectOnly(t *testing.T) {
	c, _ := newCore(t)
	shop := project(t, c, "shop", t.TempDir())
	tools := project(t, c, "tools", t.TempDir())
	project(t, c, "mill", t.TempDir())
	if err := c.db.SetProjectSurvey(ctx, tools.ID, db.ProjectSurvey{DefaultBranch: "main", Survey: []byte("{"), At: clock}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.db.SetProjectSetup(ctx, shop.ID, []byte("{"), clock); err != nil {
		t.Fatal(err)
	}
	reasons := map[string]string{
		"shop":  "The recipe of this project as it was stored cannot be read",
		"tools": "The structure of this project as it was stored cannot be read",
		"mill":  "The structure of this project was not read",
	}
	ids := map[string]int64{}
	for name := range reasons {
		ids[name] = add(t, c, name, "Sharpen the "+name).ID
	}

	board, err := c.Board(ctx, "")
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	if len(board.Projects) != 3 {
		t.Errorf("the board has %d projects, want 3", len(board.Projects))
	}
	tasks, err := c.Tasks(ctx, TaskQuery{})
	if err != nil {
		t.Fatalf("Tasks: %v", err)
	}
	if len(tasks) != 3 {
		t.Errorf("%d tasks are listed, want 3", len(tasks))
	}
	for name, reason := range reasons {
		task, err := c.Task(ctx, ids[name])
		if err != nil {
			t.Fatalf("Task of %s: %v", name, err)
		}
		start, _ := task.Status.Control(status.Start)
		if start.Enabled || !strings.HasPrefix(start.Reason, reason) {
			t.Errorf("Start of the task of %s is %+v, want it disabled because %q", name, start, reason)
		}
		if _, err := c.StartTask(ctx, ids[name], ""); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("StartTask of %s: %v, want it refused because %q", name, err, reason)
		}
	}
}
