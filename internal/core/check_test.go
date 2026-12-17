package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

// hasFile is a command that passes when a file is in the folder it runs in.
func hasFile(file string) string {
	if runtime.GOOS == "windows" {
		return "if exist " + file + " (exit 0) else (exit 7)"
	}
	return "test -f " + file
}

// printsEnv is a command that prints the file the recipe copies.
func printsEnv() string {
	if runtime.GOOS == "windows" {
		return "type .env"
	}
	return "cat .env"
}

// checkable is a recipe that runs on every system: it installs, finds the
// file it copies, and prints something.
func checkable(lint string) recipe.Recipe {
	return recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{{
		Path: "api", Install: []string{"echo installed> made.txt"}, Test: []string{hasFile(".env")}, Lint: []string{lint},
	}}, Copy: []string{"api/.env"}}
}

// confirmed registers the shop, gives it a recipe and confirms it.
func confirmed(t *testing.T, c *Core, r recipe.Recipe) (checkout, repo *gittest.Repo) {
	t.Helper()
	checkout, repo = registered(t, c)
	// The file the recipe copies is one git ignores in the checkout.
	checkout.Write("api/.env", "KEY=from-the-checkout\n")
	set, err := c.SetRecipe(ctx, "shop", r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ConfirmRecipe(ctx, "shop", set.Fingerprint); err != nil {
		t.Fatal(err)
	}
	return checkout, repo
}

// leftNothing fails when a check left its working tree, or the clone still
// knows of it.
func leftNothing(t *testing.T, home *paths.Paths) {
	t.Helper()
	if _, err := os.Stat(home.CheckDir("1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the working tree of the check is still there: %v", err)
	}
	if listed := gittest.Run(t, home.CloneDir("1"), "worktree", "list", "--porcelain"); strings.Count(listed, "worktree ") != 1 {
		t.Errorf("the clone still knows of the working tree of the check:\n%s", listed)
	}
}

func TestACheckTriesTheConfirmedRecipeInAFreshTreeAndLeavesNothing(t *testing.T) {
	c, home := newCore(t)
	checkout, repo := confirmed(t, c, checkable(printsEnv()))
	before := snapshot(t, checkout.Dir)

	var started []string
	var told []setup.Command
	got, err := c.CheckRecipe(ctx, "shop", CheckProgress{
		Started: func(commit, log string) { started = append(started, commit, log) },
		Ran:     func(command setup.Command) { told = append(told, command) },
	})
	if err != nil {
		t.Fatal(err)
	}

	check := got.Check
	if check == nil || !check.Passed {
		t.Fatalf("the check is %+v, want one that passed", check)
	}
	head := repo.Git("rev-parse", "HEAD")
	if check.Commit != head || check.Log != home.CheckLog("1") || check.CheckedAt == nil {
		t.Errorf("the check is of %s with the log %s at %v, want %s and %s", check.Commit, check.Log, check.CheckedAt, head, home.CheckLog("1"))
	}
	if want := []string{head, home.CheckLog("1")}; !reflect.DeepEqual(started, want) {
		t.Errorf("the check was said to start with %q, want %q", started, want)
	}
	var ran []string
	for _, command := range check.Commands {
		ran = append(ran, string(command.Step)+" "+string(command.Outcome))
	}
	if want := []string{"install passed", "test passed", "lint passed"}; !reflect.DeepEqual(ran, want) {
		t.Errorf("the commands ran as %q, want %q", ran, want)
	}
	if !reflect.DeepEqual(told, check.Commands) {
		t.Errorf("the commands were told as they ran as %+v, want %+v", told, check.Commands)
	}

	// What the commands printed is in the log, readable by its owner only,
	// and not in the database.
	written, err := os.ReadFile(home.CheckLog("1"))
	if err != nil || !strings.Contains(string(written), "KEY=from-the-checkout") {
		t.Errorf("the log holds %q (err %v), want what the lint printed", written, err)
	}
	if info, err := os.Stat(home.CheckLog("1")); runtime.GOOS != "windows" && (err != nil || info.Mode().Perm() != 0o600) {
		t.Errorf("the log has the mode %v (err %v), want 0600", info.Mode().Perm(), err)
	}
	row, err := c.db.ProjectSetup(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(row.Check), "from-the-checkout") {
		t.Errorf("the stored check holds what was printed or copied: %s", row.Check)
	}

	leftNothing(t, home)
	sameSnapshot(t, "the checkout", before, snapshot(t, checkout.Dir))
	if again := recipeOf(t, c, "shop"); !reflect.DeepEqual(again.Check, check) {
		t.Errorf("the recipe is read back with the check %+v, want %+v", again.Check, check)
	}
}

func TestAFailedCheckIsKeptUntilTheRecipeChanges(t *testing.T) {
	c, home := newCore(t)
	confirmed(t, c, checkable("exit 3"))

	got, err := c.CheckRecipe(ctx, "shop", CheckProgress{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Check == nil || got.Check.Passed {
		t.Fatalf("the check is %+v, want one that failed", got.Check)
	}
	if lint := got.Check.Commands[2]; lint.Outcome != setup.Failed || lint.ExitCode != 3 {
		t.Errorf("the lint ran as %+v, want failed with 3", lint)
	}
	leftNothing(t, home)

	changed, err := c.EditRecipe(ctx, "shop", recipe.Edit{Folder: "api", Steps: map[lang.Step][]string{lang.StepLint: {"exit 0"}}})
	if err != nil {
		t.Fatal(err)
	}
	if changed.Check != nil || changed.ConfirmedAt != nil {
		t.Errorf("a changed recipe keeps the check %+v and the confirmation %v", changed.Check, changed.ConfirmedAt)
	}
}

func TestARecipeThatIsNotConfirmedIsNotChecked(t *testing.T) {
	c, home := newCore(t)
	registered(t, c)
	if _, err := c.SetRecipe(ctx, "shop", checkable("exit 0")); err != nil {
		t.Fatal(err)
	}

	_, err := c.CheckRecipe(ctx, "shop", CheckProgress{})
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("checking a recipe nobody confirmed gave %v, want a refusal", err)
	}
	if _, err := os.Stat(home.CheckDir("1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused check made its working tree: %v", err)
	}
}

func TestOneCheckOfAProjectRunsAtATime(t *testing.T) {
	c, home := newCore(t)
	confirmed(t, c, checkable("exit 0"))
	if err := os.MkdirAll(home.ChecksDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	other, held, err := filelock.TryLock(home.CheckLock("1"))
	if err != nil || !held {
		t.Fatalf("TryLock: %v %v", held, err)
	}
	defer other.Unlock()

	if _, err := c.CheckRecipe(ctx, "shop", CheckProgress{}); err == nil || !strings.Contains(err.Error(), "running already") {
		t.Fatalf("a second check gave %v, want a refusal", err)
	}
	if recipeOf(t, c, "shop").Check != nil {
		t.Error("a refused check was kept")
	}
}

func TestACheckLeftBehindIsClearedByTheNext(t *testing.T) {
	c, home := newCore(t)
	confirmed(t, c, checkable("exit 0"))
	// A check cut short left its tree with a file in it.
	if err := os.MkdirAll(home.CheckDir("1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home.CheckDir("1"), "left.txt"), []byte("left"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := c.CheckRecipe(ctx, "shop", CheckProgress{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Check == nil || !got.Check.Passed {
		t.Errorf("the check after one left behind is %+v, want one that passed", got.Check)
	}
	leftNothing(t, home)
}

func TestACheckWhoseFilesCannotBeCopiedRunsNothing(t *testing.T) {
	c, home := newCore(t)
	r := checkable("exit 0")
	r.Copy = append(r.Copy, "api/missing.env")
	confirmed(t, c, r)

	_, err := c.CheckRecipe(ctx, "shop", CheckProgress{Ran: func(command setup.Command) {
		t.Errorf("%s ran though the files were not copied", command.Command)
	}})
	if err == nil || !strings.Contains(err.Error(), "api/missing.env") {
		t.Fatalf("the check gave %v, want an error that names the file", err)
	}
	leftNothing(t, home)
	if recipeOf(t, c, "shop").Check != nil {
		t.Error("a check that could not copy its files was kept")
	}
}

func TestAStoppedCheckKeepsNothingAndLeavesNothing(t *testing.T) {
	c, home := newCore(t)
	confirmed(t, c, checkable("exit 0"))
	stopping, stop := context.WithCancel(ctx)
	defer stop()

	_, err := c.CheckRecipe(stopping, "shop", CheckProgress{Started: func(string, string) { stop() }})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a stopped check gave %v, want the stop", err)
	}
	leftNothing(t, home)
	if recipeOf(t, c, "shop").Check != nil {
		t.Error("a stopped check was kept")
	}
}

func TestARecipeChangedDuringItsCheckKeepsNoCheck(t *testing.T) {
	c, _ := newCore(t)
	confirmed(t, c, checkable("exit 0"))

	_, err := c.CheckRecipe(ctx, "shop", CheckProgress{Ran: func(command setup.Command) {
		if command.Step != lang.StepInstall {
			return
		}
		if _, err := c.EditRecipe(ctx, "shop", recipe.Edit{Folder: "api", Steps: map[lang.Step][]string{lang.StepLint: {"echo changed"}}}); err != nil {
			t.Error(err)
		}
	}})
	if err == nil || !strings.Contains(err.Error(), "changed while it was being checked") {
		t.Fatalf("the check gave %v, want it refused for the change", err)
	}
	if recipeOf(t, c, "shop").Check != nil {
		t.Error("a check of a recipe that changed meanwhile was kept")
	}
}

func TestTheCoreDoesExactlyWhatTheRecipeStatusEnables(t *testing.T) {
	acts := map[status.Action]func(c *Core, shown ProjectRecipe) error{
		status.ConfirmRecipe: func(c *Core, shown ProjectRecipe) error {
			_, err := c.ConfirmRecipe(ctx, "shop", shown.Fingerprint)
			return err
		},
		status.CheckRecipe: func(c *Core, _ ProjectRecipe) error {
			_, err := c.CheckRecipe(ctx, "shop", CheckProgress{})
			return err
		},
	}
	nothing := recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{}, Copy: []string{}}
	prepare := map[string]func(t *testing.T, c *Core){
		"proposed": func(t *testing.T, c *Core) { registered(t, c) },
		"changed": func(t *testing.T, c *Core) {
			registered(t, c)
			if _, err := c.SetRecipe(ctx, "shop", checkable("exit 0")); err != nil {
				t.Fatal(err)
			}
		},
		"emptied": func(t *testing.T, c *Core) {
			registered(t, c)
			if _, err := c.SetRecipe(ctx, "shop", nothing); err != nil {
				t.Fatal(err)
			}
		},
		"confirmed":       func(t *testing.T, c *Core) { confirmed(t, c, checkable("exit 0")) },
		"confirmed empty": func(t *testing.T, c *Core) { confirmed(t, c, nothing) },
	}
	for state, reach := range prepare {
		for action, act := range acts {
			c, _ := newCore(t)
			reach(t, c)
			shown := recipeOf(t, c, "shop")
			control, known := shown.Status.Control(action)
			if !known {
				t.Fatalf("%s: the status has no control for %s", state, action)
			}
			err := act(c, shown)
			var refusal *Refusal
			switch {
			case control.Enabled && err != nil:
				t.Errorf("%s: %s is enabled and the core refused it: %v", state, action, err)
			case !control.Enabled && !errors.As(err, &refusal):
				t.Errorf("%s: %s is disabled and the core answered %v", state, action, err)
			}
		}
	}
}
