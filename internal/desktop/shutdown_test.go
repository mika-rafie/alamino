package desktop

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/qualitytools/toolstest"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/setup"
)

func TestMain(m *testing.M) {
	gittest.Main(m)
}

// waits is a command that runs for half a minute unless it is stopped.
func waits() string {
	if runtime.GOOS == "windows" {
		return "ping -n 31 127.0.0.1 > NUL"
	}
	return "sleep 30"
}

// Quitting the app while the window checks a recipe stops the check and
// removes its working tree before the database closes, as stopping the
// command does, so nothing of the check is left under the home.
func TestQuittingDuringACheckLeavesNoWorkingTree(t *testing.T) {
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	ctx := context.Background()
	home := paths.WithRoot(filepath.Join(t.TempDir(), "home"))
	c, err := core.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	repo := gittest.NewRepo(t)
	repo.Write("go.mod", "module example.com/shop\n\ngo 1.24\n")
	repo.Commit("start the shop")
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", repo)
	if _, err := c.AddProject(ctx, core.NewProject{Path: checkout.Dir}); err != nil {
		t.Fatal(err)
	}
	set, err := c.SetRecipe(ctx, "shop", recipe.Recipe{
		Version: recipe.Version, Folders: []recipe.Folder{{Path: ".", Install: []string{waits()}}}, Copy: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ConfirmRecipe(ctx, "shop", set.Fingerprint); err != nil {
		t.Fatal(err)
	}

	running := make(chan struct{})
	ended := make(chan error, 1)
	go func() {
		_, err := c.CheckRecipe(ctx, "shop", core.CheckProgress{Running: func(setup.Command) { close(running) }})
		ended <- err
	}()
	select {
	case <-running:
	case err := <-ended:
		t.Fatalf("the check ended with %v before its command ran", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the command of the check did not start")
	}
	if _, err := os.Stat(home.CheckDir("1")); err != nil {
		t.Fatalf("the working tree of the running check is not there: %v", err)
	}

	app := &App{core: c, log: slog.New(slog.DiscardHandler)}
	app.shutDown()

	if _, err := os.Stat(home.CheckDir("1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the working tree of the check is still there after the app quit: %v", err)
	}
	if listed := gittest.Run(t, home.CloneDir("1"), "worktree", "list", "--porcelain"); strings.Count(listed, "worktree ") != 1 {
		t.Errorf("the clone still knows of the working tree of the check:\n%s", listed)
	}
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("the check ended with %v, want the stop", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the check did not end once the app quit")
	}
}

// Quitting the app while the window measures a project stops the
// measurement and removes its working tree before the database closes, so
// nothing of it is left under the home and nothing of it is kept.
func TestQuittingDuringAMeasurementLeavesNoWorkingTree(t *testing.T) {
	toolstest.Python(t)
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	t.Setenv(toolstest.RecordVariable, t.TempDir())
	ctx := context.Background()
	home := paths.WithRoot(filepath.Join(t.TempDir(), "home"))
	sources := toolstest.Sources(t)
	sources.Tools = toolstest.FakeTools()
	c, err := core.OpenWithSources(home, sources)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetUpTools(ctx, core.SetupProgress{}); err != nil {
		t.Fatal(err)
	}
	repo := gittest.NewRepo(t)
	repo.Write("go.mod", "module example.com/shop\n\ngo 1.24\n")
	repo.Write("main.go", "package main\n\nfunc main() {}\n")
	repo.Commit("start the shop")
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", repo)
	if _, err := c.AddProject(ctx, core.NewProject{Path: checkout.Dir}); err != nil {
		t.Fatal(err)
	}
	set, err := c.SetRecipe(ctx, "shop", recipe.Recipe{
		Version: recipe.Version, Folders: []recipe.Folder{{Path: ".", Install: []string{waits()}}}, Copy: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ConfirmRecipe(ctx, "shop", set.Fingerprint); err != nil {
		t.Fatal(err)
	}

	running := make(chan struct{})
	ended := make(chan error, 1)
	go func() {
		_, err := c.MeasureQuality(ctx, "shop", core.MeasureOptions{Running: func(setup.Command) { close(running) }})
		ended <- err
	}()
	select {
	case <-running:
	case err := <-ended:
		t.Fatalf("the measurement ended with %v before its install ran", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the install of the measurement did not start")
	}
	if _, err := os.Stat(home.MeasureDir("1")); err != nil {
		t.Fatalf("the working tree of the running measurement is not there: %v", err)
	}

	app := &App{core: c, log: slog.New(slog.DiscardHandler)}
	app.shutDown()

	if _, err := os.Stat(home.MeasureDir("1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the working tree of the measurement is still there after the app quit: %v", err)
	}
	if listed := gittest.Run(t, home.CloneDir("1"), "worktree", "list", "--porcelain"); strings.Count(listed, "worktree ") != 1 {
		t.Errorf("the clone still knows of the working tree of the measurement:\n%s", listed)
	}
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("the measurement ended with %v, want the stop", err)
		}
	default:
		t.Error("the app quit before the measurement ended")
	}
	if held, err := filelock.Held(home.ToolsRunning()); err != nil || held {
		t.Errorf("the lock of the tools is held after the app quit: %v %v", held, err)
	}
}

// Quitting the app while the window sets the tools up stops the setup, and
// the program the setup ran ends with it. What the setup finished is kept,
// and the next one does the rest.
func TestQuittingDuringASetupEndsIt(t *testing.T) {
	toolstest.Python(t)
	ctx := context.Background()
	home := paths.WithRoot(filepath.Join(t.TempDir(), "home"))
	c, err := core.OpenWithSources(home, toolstest.Waiting(t, toolstest.Sources(t)))
	if err != nil {
		t.Fatal(err)
	}
	fetching := make(chan struct{})
	ended := make(chan error, 1)
	go func() {
		_, err := c.SetUpTools(ctx, core.SetupProgress{Running: func(step qualitytools.Step) {
			if strings.HasPrefix(step.Name, "fetch the grammars") {
				close(fetching)
			}
		}})
		ended <- err
	}()
	select {
	case <-fetching:
	case err := <-ended:
		t.Fatalf("the setup ended with %v before it fetched the grammars", err)
	case <-time.After(60 * time.Second):
		t.Fatal("the setup did not start to fetch the grammars")
	}

	app := &App{core: c, log: slog.New(slog.DiscardHandler)}
	app.shutDown()

	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("the setup ended with %v, want the stop", err)
		}
	default:
		t.Error("the app quit before the setup ended")
	}
	if held, err := filelock.Held(home.ToolsRunning()); err != nil || held {
		t.Errorf("the lock of the tools is held after the app quit: %v %v", held, err)
	}
}
