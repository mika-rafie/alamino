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
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/paths"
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
