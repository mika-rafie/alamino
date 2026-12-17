package bridge

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/plan"
	"github.com/mika-rafie/alamino/internal/title"
)

// shopCheckout makes a checkout of a repository acme/shop on a stand-in for
// GitHub, and returns its folder.
func shopCheckout(t *testing.T) string {
	t.Helper()
	repo := gittest.NewRepo(t)
	repo.Write("README.md", "# shop\n")
	repo.Write("go.mod", "module example.com/shop\n\ngo 1.24\n")
	repo.Write("main.go", "package main\n\nfunc main() {}\n")
	repo.Commit("start the shop")
	return gittest.NewGitHub(t).Checkout("acme/shop", repo).Dir
}

// The window shows a project as the command does, and each change it makes
// to one is the change the command makes, because both call the same
// functions.
func TestTheWindowGetsAndChangesTheProjectTheCommandShows(t *testing.T) {
	useHome(t)
	shop(t)
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()

	shown, err := service.Project(ctx, "shop")
	if err != nil {
		t.Fatalf("Project: %v", err)
	}
	sameAsPrinted(t, "the project", shown, command(t, "project", "show", "shop", "--json"))
	if shown.Survey == nil {
		t.Fatal("the project the window gets has no survey")
	}

	mission := `<b>Sell</b> things $(rm -rf ~)`
	changed, err := service.SetProjectMission(ctx, "shop", mission)
	if err != nil || changed.Mission != mission {
		t.Fatalf("SetProjectMission = %q, %v", changed.Mission, err)
	}
	sameAsPrinted(t, "the project with a mission", changed, command(t, "project", "show", "shop", "--json"))

	changed, err = service.SetProjectTitle(ctx, "shop", title.Convention{Kind: title.Prefix, Prefixes: []string{"web", "api", "web"}})
	if err != nil || !reflect.DeepEqual(changed.Title, title.Convention{Kind: title.Prefix, Prefixes: []string{"web", "api"}}) {
		t.Fatalf("SetProjectTitle = %+v, %v", changed.Title, err)
	}
	sameAsPrinted(t, "the project with prefix titles", changed, command(t, "project", "show", "shop", "--json"))

	changed, err = service.SetProjectPlanPatterns(ctx, "shop", []string{"docs/plans/*.md"})
	if err != nil || !reflect.DeepEqual(changed.PlanPatterns, []string{"docs/plans/*.md"}) {
		t.Fatalf("SetProjectPlanPatterns = %v, %v", changed.PlanPatterns, err)
	}
	sameAsPrinted(t, "the project with its own plan names", changed, command(t, "project", "show", "shop", "--json"))

	// No pattern is the default names, as --default-plans is.
	changed, err = service.SetProjectPlanPatterns(ctx, "shop", nil)
	if err != nil || !reflect.DeepEqual(changed.PlanPatterns, plan.DefaultPatterns()) {
		t.Fatalf("SetProjectPlanPatterns(nil) = %v, %v, want the default names", changed.PlanPatterns, err)
	}

	refreshed, err := service.RefreshProject(ctx, "shop")
	if err != nil {
		t.Fatalf("RefreshProject: %v", err)
	}
	sameAsPrinted(t, "the refreshed project", refreshed, command(t, "project", "show", "shop", "--json"))
}

// What the core does not take, the window is refused with the reason the
// command prints, and nothing is stored.
func TestTheWindowIsRefusedWhatTheCoreDoesNotTake(t *testing.T) {
	useHome(t)
	shop(t)
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()
	before := command(t, "project", "show", "shop", "--json")

	for name, change := range map[string]func() error{
		"a title kind that is not one": func() error {
			_, err := service.SetProjectTitle(ctx, "shop", title.Convention{Kind: "emoji"})
			return err
		},
		"a prefix title with no prefix": func() error {
			_, err := service.SetProjectTitle(ctx, "shop", title.Convention{Kind: title.Prefix})
			return err
		},
		"a prefix with markup": func() error {
			_, err := service.SetProjectTitle(ctx, "shop", title.Convention{Kind: title.Prefix, Prefixes: []string{"<b>"}})
			return err
		},
		"a pattern that is not one": func() error {
			_, err := service.SetProjectPlanPatterns(ctx, "shop", []string{"[bad"})
			return err
		},
		"a mission of many pages": func() error {
			_, err := service.SetProjectMission(ctx, "shop", strings.Repeat("a", 5000))
			return err
		},
	} {
		if err := change(); err == nil {
			t.Errorf("the window was not refused %s", name)
		}
	}
	if after := command(t, "project", "show", "shop", "--json"); after != before {
		t.Errorf("a refused change was stored:\n%s\nwas\n%s", after, before)
	}

	if _, err := service.Project(ctx, "blog"); !errors.Is(err, core.ErrNoSuchProject) {
		t.Errorf("Project of a project that does not exist returned %v", err)
	}
	if _, err := service.RefreshProject(ctx, "blog"); !errors.Is(err, core.ErrNoSuchProject) {
		t.Errorf("RefreshProject of a project that does not exist returned %v", err)
	}
}

// The page never sends the folder of a project: the dialog gives it, and a
// dialog closed without a choice registers nothing.
func TestAProjectIsAddedFromTheFolderChosenInTheDialog(t *testing.T) {
	useHome(t)
	checkout := shopCheckout(t)
	chosen := ""
	service := New(Options{Core: openCore(t), ChooseFolder: func() (string, error) { return chosen, nil }})
	ctx := context.Background()

	added, err := service.AddProject(ctx, "", "")
	if err != nil || added != nil {
		t.Fatalf("AddProject with the dialog closed = %v, %v, want nothing and no error", added, err)
	}
	if listed := command(t, "project", "list", "--json"); strings.TrimSpace(listed) != "[]" {
		t.Fatalf("a closed dialog registered %s", listed)
	}

	chosen = checkout
	added, err = service.AddProject(ctx, "store", "Sell things")
	if err != nil || added == nil {
		t.Fatalf("AddProject = %v, %v", added, err)
	}
	if added.Name != "store" || added.Repo != "acme/shop" || added.Mission != "Sell things" || added.Survey == nil {
		t.Errorf("AddProject registered %s for %s with the mission %q", added.Name, added.Repo, added.Mission)
	}
	sameAsPrinted(t, "the added project", added, command(t, "project", "show", "store", "--json"))

	if _, err := service.AddProject(ctx, "", ""); err == nil || !strings.Contains(err.Error(), "already registered") {
		t.Errorf("registering acme/shop twice returned %v", err)
	}
}

func TestAProjectIsNotAddedWithoutTheDialog(t *testing.T) {
	useHome(t)
	ctx := context.Background()

	if _, err := New(Options{Core: openCore(t)}).AddProject(ctx, "", ""); err == nil {
		t.Error("AddProject registered a project with no folder dialog")
	}

	broken := errors.New("no display")
	service := New(Options{Core: openCore(t), ChooseFolder: func() (string, error) { return "", broken }})
	if _, err := service.AddProject(ctx, "", ""); !errors.Is(err, broken) {
		t.Errorf("AddProject with a dialog that failed returned %v", err)
	}
}

// One folder dialog is open at a time, so a page that asks twice gets the
// second call refused while the first dialog is open.
func TestOneFolderDialogIsOpenAtATime(t *testing.T) {
	useHome(t)
	opened, release := make(chan struct{}), make(chan struct{})
	service := New(Options{Core: openCore(t), ChooseFolder: func() (string, error) {
		close(opened)
		<-release
		return "", nil
	}})
	ctx := context.Background()

	first := make(chan error, 1)
	go func() {
		_, err := service.AddProject(ctx, "", "")
		first <- err
	}()
	<-opened
	if _, err := service.AddProject(ctx, "", ""); err == nil || !strings.Contains(err.Error(), "already open") {
		t.Errorf("a second dialog was asked for while one was open: %v", err)
	}
	close(release)
	if err := <-first; err != nil {
		t.Errorf("the first dialog ended with %v", err)
	}
}

// A project with open tasks is removed by the window only when the person
// said that the tasks go too, as with --with-tasks.
func TestTheWindowRemovesAProjectAsTheCommandDoes(t *testing.T) {
	useHome(t)
	shop(t)
	command(t, "task", "add", "--project", "shop", "Show the total in the cart")
	command(t, "task", "add", "--project", "shop", "Give up on the old theme")
	command(t, "task", "done", "2")
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()

	_, err := service.RemoveProject(ctx, "shop", false)
	var open *core.OpenTasksError
	if !errors.As(err, &open) || open.Open != 1 {
		t.Fatalf("RemoveProject of a project with an open task returned %v", err)
	}
	if listed := command(t, "project", "list", "--json"); strings.TrimSpace(listed) == "[]" {
		t.Fatal("a refused removal removed the project")
	}

	removed, err := service.RemoveProject(ctx, "shop", true)
	if err != nil {
		t.Fatalf("RemoveProject with its tasks: %v", err)
	}
	if removed.Project.Name != "shop" || removed.Tasks != 2 {
		t.Errorf("RemoveProject removed %s and %d tasks, want shop and 2", removed.Project.Name, removed.Tasks)
	}
	if listed := command(t, "project", "list", "--json"); strings.TrimSpace(listed) != "[]" {
		t.Errorf("after the removal the command lists %s", listed)
	}
}
