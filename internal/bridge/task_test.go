package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/status"
)

// shop registers a project named shop, as a person does with the command.
func shop(t *testing.T) {
	t.Helper()
	repo := gittest.NewRepo(t)
	repo.Write("README.md", "# shop\n")
	repo.Commit("start the shop")
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", repo)
	command(t, "project", "add", checkout.Dir)
}

// sameAsPrinted fails when what the window got is not what the command
// printed, as JSON values.
func sameAsPrinted(t *testing.T, what string, fromWindow any, fromCommand string) {
	t.Helper()
	text, err := json.Marshal(fromWindow)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := asData(t, text), asData(t, []byte(fromCommand)); !reflect.DeepEqual(got, want) {
		t.Fatalf("for %s the window gets\n%s\nwhere the command prints\n%s", what, text, fromCommand)
	}
}

// The window and the command list the same tasks, show the same task and
// know the same projects, because both ask the same functions.
func TestTheWindowGetsTheTasksTheCommandPrints(t *testing.T) {
	useHome(t)
	shop(t)
	command(t, "task", "add", "--project", "shop", "Show the total in the cart")
	command(t, "task", "add", "--project", "shop", `<img src=x onerror="alert(1)"> $(rm -rf ~)`, "--body", "a\n\tb")
	command(t, "task", "add", "--project", "shop", "Give up on the old theme")
	command(t, "task", "done", "1")
	command(t, "task", "drop", "3")
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()

	open, err := service.Tasks(ctx, "", false)
	if err != nil {
		t.Fatalf("Tasks: %v", err)
	}
	sameAsPrinted(t, "the open tasks", open, command(t, "task", "list", "--json"))
	if len(open) != 1 {
		t.Errorf("the window lists %d open tasks, want 1", len(open))
	}

	all, err := service.Tasks(ctx, "shop", true)
	if err != nil {
		t.Fatalf("Tasks: %v", err)
	}
	sameAsPrinted(t, "every task of shop", all, command(t, "task", "list", "--json", "--all", "--project", "shop"))
	if len(all) != 3 {
		t.Errorf("the window lists %d tasks of shop, want 3", len(all))
	}

	for id := range int64(3) {
		number := strconv.FormatInt(id+1, 10)
		task, err := service.Task(ctx, id+1)
		if err != nil {
			t.Fatalf("Task(%s): %v", number, err)
		}
		sameAsPrinted(t, "task "+number, task, command(t, "task", "show", number, "--json"))
	}

	projects, err := service.Projects(ctx)
	if err != nil {
		t.Fatalf("Projects: %v", err)
	}
	sameAsPrinted(t, "the projects", projects, command(t, "project", "list", "--json"))
}

// A task added in the window is stored as typed, and is the task the command
// then shows.
func TestATaskAddedInTheWindowIsTheOneTheCommandShows(t *testing.T) {
	useHome(t)
	shop(t)
	service := New(Options{Core: openCore(t)})

	title := `<script>alert(1)</script> $(touch /tmp/x) "quoted" 'too'`
	body := "first line\n\t<b>second</b> `id`\n"
	added, err := service.AddTask(context.Background(), "shop", title, body)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if added.Title != title || added.Body != strings.TrimRight(body, "\n") || added.Project != "shop" {
		t.Fatalf("AddTask stored %q, %q in %q", added.Title, added.Body, added.Project)
	}
	sameAsPrinted(t, "the added task", added, command(t, "task", "show", "1", "--json"))
}

// The window can ask for what its screen does not offer, when the other
// program changed the task a moment before. The core refuses it with the
// reason the status gives, so the window shows the reason the command prints.
func TestTheWindowIsRefusedWhatTheStatusDisables(t *testing.T) {
	useHome(t)
	shop(t)
	command(t, "task", "add", "--project", "shop", "Show the total in the cart")
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()

	done, err := service.MarkTaskDone(ctx, 1)
	if err != nil {
		t.Fatalf("MarkTaskDone: %v", err)
	}
	if done.Status.State != status.Done {
		t.Fatalf("the task is %q after MarkTaskDone, want done", done.Status.State)
	}

	for name, act := range map[string]func(context.Context, int64) (core.Task, error){
		"MarkTaskDone": service.MarkTaskDone,
		"DropTask":     service.DropTask,
	} {
		_, err := act(ctx, 1)
		var refusal *core.Refusal
		if !errors.As(err, &refusal) {
			t.Fatalf("%s of a done task returned %v, want a refusal", name, err)
		}
		if !strings.Contains(err.Error(), "This task is already done.") {
			t.Errorf("%s was refused with %q, which does not give the reason of the status", name, err)
		}
	}

	if _, err := service.DropTask(ctx, 99); !errors.Is(err, core.ErrNoSuchTask) {
		t.Errorf("DropTask of a task that does not exist returned %v", err)
	}
	if _, err := service.AddTask(ctx, "blog", "A title", ""); !errors.Is(err, core.ErrNoSuchProject) {
		t.Errorf("AddTask to a project that does not exist returned %v", err)
	}
	if _, err := service.AddTask(ctx, "shop", "two\nlines", ""); err == nil {
		t.Error("AddTask took a title of two lines")
	}
}
