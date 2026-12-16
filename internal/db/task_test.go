package db

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

var typed = time.Date(2026, 3, 5, 9, 0, 0, 0, time.UTC)

// withProject opens a database that holds one project.
func withProject(t *testing.T) (*DB, Project) {
	t.Helper()
	d := openTemp(t)
	p, err := d.CreateProject(context.Background(), widgets())
	if err != nil {
		t.Fatal(err)
	}
	return d, p
}

func addTask(t *testing.T, d *DB, projectID int64, title string) Task {
	t.Helper()
	task, err := d.CreateTask(context.Background(), NewTask{ProjectID: projectID, Title: title, CreatedAt: typed})
	if err != nil {
		t.Fatalf("CreateTask(%q): %v", title, err)
	}
	return task
}

func titles(tasks []Task) []string {
	names := []string{}
	for _, task := range tasks {
		names = append(names, task.Title)
	}
	return names
}

func sameTitles(t *testing.T, what string, tasks []Task, want ...string) {
	t.Helper()
	got := titles(tasks)
	if len(got) != len(want) {
		t.Errorf("%s: %q, want %q", what, got, want)
		return
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s: %q, want %q", what, got, want)
			return
		}
	}
}

func TestATaskIsStoredOpenAndReadBack(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()

	created, err := d.CreateTask(ctx, NewTask{ProjectID: p.ID, Title: "Ship the cart", Body: "With a badge.\nAnd a total.", CreatedAt: typed})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	want := Task{ID: created.ID, ProjectID: p.ID, Title: "Ship the cart", Body: "With a badge.\nAnd a total.", CreatedAt: typed}
	if created.ID == 0 || !sameTask(created, want) {
		t.Errorf("created\n%+v\nwant\n%+v", created, want)
	}
	if read, err := d.Task(ctx, created.ID); err != nil || !sameTask(read, want) {
		t.Errorf("read back\n%+v (err %v)\nwant\n%+v", read, err, want)
	}
}

func sameTask(a, b Task) bool {
	return a.ID == b.ID && a.ProjectID == b.ProjectID && a.Title == b.Title && a.Body == b.Body &&
		a.CreatedAt.Equal(b.CreatedAt) && a.ClosedAt.Equal(b.ClosedAt) && a.ClosedAs == b.ClosedAs
}

func TestATaskThatDoesNotExistIsNotFound(t *testing.T) {
	d, ctx := openTemp(t), context.Background()
	if _, err := d.Task(ctx, 7); !errors.Is(err, ErrNotFound) {
		t.Errorf("Task(7) = %v, want ErrNotFound", err)
	}
	if err := d.CloseTask(ctx, 7, "done", typed); !errors.Is(err, ErrNotFound) {
		t.Errorf("CloseTask(7) = %v, want ErrNotFound", err)
	}
}

func TestATaskBelongsToAProjectThatExists(t *testing.T) {
	d, ctx := openTemp(t), context.Background()
	if _, err := d.CreateTask(ctx, NewTask{ProjectID: 7, Title: "Nobody's", CreatedAt: typed}); err == nil {
		t.Error("a task was stored for a project that does not exist")
	}
}

func TestTaskTextIsStoredAsTyped(t *testing.T) {
	d, p := withProject(t)
	text := "<script>alert(1)</script> '; DROP TABLE task; -- $(rm -r ~) `id` \u202e"
	created, err := d.CreateTask(context.Background(), NewTask{ProjectID: p.ID, Title: text, Body: text + "\n" + text, CreatedAt: typed})
	if err != nil {
		t.Fatal(err)
	}
	if created.Title != text || created.Body != text+"\n"+text {
		t.Errorf("read back as %q and %q", created.Title, created.Body)
	}
	if open, err := d.OpenTasks(context.Background(), p.ID); err != nil || len(open) != 1 {
		t.Errorf("the table holds %d tasks (err %v), want 1", len(open), err)
	}
}

func TestClosingATaskRecordsWhenAndHow(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	task := addTask(t, d, p.ID, "Ship the cart")
	at := typed.Add(time.Hour)

	if err := d.CloseTask(ctx, task.ID, "done", at); err != nil {
		t.Fatalf("CloseTask: %v", err)
	}
	read, err := d.Task(ctx, task.ID)
	if err != nil || read.ClosedAs != "done" || !read.ClosedAt.Equal(at) {
		t.Errorf("after closing: %+v (err %v), want done at %s", read, err, at)
	}
}

func TestAClosedTaskIsNotClosedAgain(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	task := addTask(t, d, p.ID, "Ship the cart")
	at := typed.Add(time.Hour)
	if err := d.CloseTask(ctx, task.ID, "done", at); err != nil {
		t.Fatal(err)
	}

	if err := d.CloseTask(ctx, task.ID, "dropped", at.Add(time.Hour)); !errors.Is(err, ErrNotOpen) {
		t.Errorf("closing a closed task = %v, want ErrNotOpen", err)
	}
	if read, _ := d.Task(ctx, task.ID); read.ClosedAs != "done" || !read.ClosedAt.Equal(at) {
		t.Errorf("the refused closing changed the task: %+v", read)
	}
}

func TestATaskIsClosedAsDoneOrDroppedAndNothingElse(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	task := addTask(t, d, p.ID, "Ship the cart")
	for _, closedAs := range []string{"", "merged", "Done"} {
		if err := d.CloseTask(ctx, task.ID, closedAs, typed); err == nil {
			t.Errorf("a task was closed as %q", closedAs)
		}
	}
	// A closing without its moment is no closing either.
	if err := d.CloseTask(ctx, task.ID, "done", time.Time{}); err == nil {
		t.Error("a task was closed at no moment")
	}
	if read, _ := d.Task(ctx, task.ID); read.ClosedAs != "" || !read.ClosedAt.IsZero() {
		t.Errorf("a refused closing changed the task: %+v", read)
	}
}

// The window and the command are two programs on one database. When both
// close the same task at the same moment, one of them must be told it was too
// late.
func TestOfTwoProgramsClosingATaskOneSucceeds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")
	ctx := context.Background()
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	p, err := first.CreateProject(ctx, widgets())
	if err != nil {
		t.Fatal(err)
	}
	for round := range 20 {
		task := addTask(t, first, p.ID, "Ship the cart")
		var (
			wait    sync.WaitGroup
			results [2]error
		)
		for i, program := range []*DB{first, second} {
			wait.Add(1)
			go func() {
				defer wait.Done()
				results[i] = program.CloseTask(ctx, task.ID, []string{"done", "dropped"}[i], typed)
			}()
		}
		wait.Wait()
		succeeded, late := 0, 0
		for _, err := range results {
			switch {
			case err == nil:
				succeeded++
			case errors.Is(err, ErrNotOpen):
				late++
			}
		}
		if succeeded != 1 || late != 1 {
			t.Fatalf("round %d: the two closings gave %v and %v, want one success and one ErrNotOpen", round, results[0], results[1])
		}
	}
}

func TestOpenTasksAreListedOldestFirstAndClosedOnesLastClosedFirst(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	other := widgets()
	other.Name, other.Repo = "gears", "acme/gears"
	gears, err := d.CreateProject(ctx, other)
	if err != nil {
		t.Fatal(err)
	}

	first := addTask(t, d, p.ID, "first")
	second := addTask(t, d, p.ID, "second")
	third := addTask(t, d, p.ID, "third")
	addTask(t, d, p.ID, "fourth")
	elsewhere := addTask(t, d, gears.ID, "elsewhere")
	closedElsewhere := addTask(t, d, gears.ID, "closed elsewhere")
	for _, closing := range []struct {
		task     Task
		closedAs string
		after    time.Duration
	}{
		{second, "done", time.Hour},
		{first, "dropped", 2 * time.Hour},
		{third, "done", 3 * time.Hour},
		{closedElsewhere, "done", 4 * time.Hour},
	} {
		if err := d.CloseTask(ctx, closing.task.ID, closing.closedAs, typed.Add(closing.after)); err != nil {
			t.Fatal(err)
		}
	}

	list := func(tasks []Task, err error) []Task {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return tasks
	}
	sameTitles(t, "open, one project", list(d.OpenTasks(ctx, p.ID)), "fourth")
	sameTitles(t, "open, every project", list(d.OpenTasks(ctx, 0)), "fourth", "elsewhere")
	sameTitles(t, "closed, one project", list(d.ClosedTasks(ctx, p.ID, "", 0)), "third", "first", "second")
	sameTitles(t, "done, one project", list(d.ClosedTasks(ctx, p.ID, "done", 0)), "third", "second")
	sameTitles(t, "the last one done", list(d.ClosedTasks(ctx, p.ID, "done", 1)), "third")
	sameTitles(t, "dropped, one project", list(d.ClosedTasks(ctx, p.ID, "dropped", 0)), "first")
	sameTitles(t, "closed, every project", list(d.ClosedTasks(ctx, 0, "", 0)), "closed elsewhere", "third", "first", "second")
	sameTitles(t, "open, a project with none", list(d.OpenTasks(ctx, 99)))
	_ = elsewhere

	counts, err := d.CountTasks(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Open != 1 || counts.Closed["done"] != 2 || counts.Closed["dropped"] != 1 || len(counts.Closed) != 2 {
		t.Errorf("counts = %+v, want 1 open, 2 done, 1 dropped", counts)
	}
	if none, err := d.CountTasks(ctx, 99); err != nil || none.Open != 0 || len(none.Closed) != 0 {
		t.Errorf("the counts of a project with no task = %+v (err %v)", none, err)
	}
}

// Tasks closed in the same millisecond still come in one order every time.
func TestTasksClosedAtTheSameMomentKeepOneOrder(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	for _, title := range []string{"a", "b", "c"} {
		task := addTask(t, d, p.ID, title)
		if err := d.CloseTask(ctx, task.ID, "done", typed); err != nil {
			t.Fatal(err)
		}
	}
	closed, err := d.ClosedTasks(ctx, p.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	sameTitles(t, "closed together", closed, "c", "b", "a")
}

func TestTheTasksOfARemovedProjectGoWithIt(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	task := addTask(t, d, p.ID, "Ship the cart")

	if err := d.DeleteProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Task(ctx, task.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the task of a removed project is still read: %v", err)
	}
}

// A person types the id of a task to close it, so the id of a removed task
// must never reach a newer one.
func TestTheIDOfARemovedTaskIsNotUsedAgain(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	old := addTask(t, d, p.ID, "old")
	if err := d.DeleteProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	again, err := d.CreateProject(ctx, widgets())
	if err != nil {
		t.Fatal(err)
	}
	if fresh := addTask(t, d, again.ID, "new"); fresh.ID <= old.ID {
		t.Errorf("the new task got id %d after id %d was removed", fresh.ID, old.ID)
	}
}

func TestAProjectWithAnOpenTaskIsNotDeletedOnCondition(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	closed := addTask(t, d, p.ID, "closed")
	if err := d.CloseTask(ctx, closed.ID, "done", typed); err != nil {
		t.Fatal(err)
	}
	open := addTask(t, d, p.ID, "open")

	if err := d.DeleteProjectWithoutOpenTasks(ctx, p.ID); !errors.Is(err, ErrHasOpenTasks) {
		t.Fatalf("deleting a project with an open task = %v, want ErrHasOpenTasks", err)
	}
	if _, err := d.Project(ctx, p.ID); err != nil {
		t.Errorf("the refused deletion removed the project: %v", err)
	}
	if _, err := d.Task(ctx, closed.ID); err != nil {
		t.Errorf("the refused deletion removed a task: %v", err)
	}

	if err := d.CloseTask(ctx, open.ID, "dropped", typed); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteProjectWithoutOpenTasks(ctx, p.ID); err != nil {
		t.Fatalf("deleting a project whose tasks are closed: %v", err)
	}
	if _, err := d.Task(ctx, closed.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a closed task outlived its project: %v", err)
	}
	if err := d.DeleteProjectWithoutOpenTasks(ctx, p.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting a project that is gone = %v, want ErrNotFound", err)
	}
}
