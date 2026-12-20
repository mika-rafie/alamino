package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/cli"
	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/title"
)

func TestMain(m *testing.M) {
	os.Exit(gittest.With(func() int { return fakegh.With(m.Run) }))
}

// command runs the alamino command, which must succeed, and returns what it
// printed.
func command(t *testing.T, args ...string) string {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := cli.Run(context.Background(), args, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("alamino %s: code %d, stderr %q", strings.Join(args, " "), code, errOut.String())
	}
	return out.String()
}

// useHome gives the programs a home of their own for one test, and the agents
// one too, so that no test reads the sessions of whoever runs it.
func useHome(t *testing.T) (agents string) {
	t.Helper()
	t.Setenv("ALAMINO_HOME", filepath.Join(t.TempDir(), "home"))
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	agents = t.TempDir()
	for name, value := range map[string]string{"HOME": agents, "USERPROFILE": agents, "CLAUDE_CONFIG_DIR": "", "CODEX_HOME": ""} {
		t.Setenv(name, value)
	}
	return agents
}

// openCore opens the core of the home useHome gave, as the app does.
func openCore(t *testing.T) *core.Core {
	t.Helper()
	home, err := paths.New()
	if err != nil {
		t.Fatal(err)
	}
	c, err := core.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// claudeSession writes a session of Claude Code that worked in a folder on a
// branch an hour ago.
func claudeSession(t *testing.T, agents, folder, branch string) {
	t.Helper()
	claudeSessionNamed(t, agents, "0a1b", folder, branch, time.Hour)
}

// said is what a person said in a session, which never reaches the window.
const said = "said: the secret plan of the shop"

// claudeSessionNamed writes the session of Claude Code with a name, that
// worked in a folder on a branch some time ago, and returns its file. The
// session holds what was said in it, as a real one does.
func claudeSessionNamed(t *testing.T, agents, name, folder, branch string, ago time.Duration) string {
	t.Helper()
	at := time.Now().Add(-ago)
	line, err := json.Marshal(map[string]any{
		"type": "user", "cwd": folder, "gitBranch": branch, "timestamp": at.UTC().Format(time.RFC3339),
		"message": map[string]any{"role": "user", "content": said},
	})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(agents, ".claude", "projects", "-a-place", name+".jsonl")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	// A capture looks at the files changed since the moment it looks back to.
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}
	return file
}

// asData reads a JSON text into plain values, so two texts that differ only
// in their spacing compare equal.
func asData(t *testing.T, text []byte) any {
	t.Helper()
	var data any
	if err := json.Unmarshal(text, &data); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, text)
	}
	return data
}

// The window and the command show one board, because both ask the same
// function: every task with the same status and the same controls, and the
// same work of the agents.
func TestTheWindowGetsTheBoardTheCommandPrints(t *testing.T) {
	agents := useHome(t)
	repo := gittest.NewRepo(t)
	repo.Write("README.md", "# shop\n")
	repo.Commit("start the shop")
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", repo)
	command(t, "project", "add", checkout.Dir)

	command(t, "task", "add", "--project", "shop", "Show the total in the cart")
	command(t, "task", "add", "--project", "shop", `<img src=x onerror="alert(1)"> $(rm -rf ~)`, "--body", "a\n\tb")
	command(t, "task", "add", "--project", "shop", "Give up on the old theme")
	command(t, "task", "done", "1")
	command(t, "task", "drop", "3")
	claudeSession(t, agents, checkout.Dir, "cart")
	command(t, "session", "capture")

	board, err := New(Options{Core: openCore(t)}).Board(context.Background())
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	fromWindow, err := json.Marshal(board)
	if err != nil {
		t.Fatal(err)
	}
	fromCommand := command(t, "status", "--json")

	if got, want := asData(t, fromWindow), asData(t, []byte(fromCommand)); !reflect.DeepEqual(got, want) {
		t.Fatalf("the window gets\n%s\nwhere the command prints\n%s", fromWindow, fromCommand)
	}
	// The board above must hold what is worth comparing.
	for _, want := range []string{`"id":1`, `"id":2`, `"branch":"cart"`, `onerror`} {
		if !strings.Contains(string(fromWindow), want) {
			t.Errorf("the board compared holds no %s:\n%s", want, fromWindow)
		}
	}
}

func TestWithoutItsDataTheWindowIsToldWhy(t *testing.T) {
	why := errors.New("the database was written by a newer alamino")

	ctx := context.Background()

	for _, service := range []*Service{New(Options{Unavailable: why}), New(Options{})} {
		calls := map[string]func() error{
			"Board":        func() error { _, err := service.Board(ctx); return err },
			"Projects":     func() error { _, err := service.Projects(ctx); return err },
			"Tasks":        func() error { _, err := service.Tasks(ctx, "", true); return err },
			"Task":         func() error { _, err := service.Task(ctx, 1); return err },
			"AddTask":      func() error { _, err := service.AddTask(ctx, "shop", "A title", ""); return err },
			"MarkTaskDone": func() error { _, err := service.MarkTaskDone(ctx, 1); return err },
			"DropTask":     func() error { _, err := service.DropTask(ctx, 1); return err },
			"Project":      func() error { _, err := service.Project(ctx, "shop"); return err },
			"AddProject":   func() error { _, err := service.AddProject(ctx, "", ""); return err },
			"RefreshProject": func() error {
				_, err := service.RefreshProject(ctx, "shop")
				return err
			},
			"SetProjectMission": func() error {
				_, err := service.SetProjectMission(ctx, "shop", "")
				return err
			},
			"SetProjectTitle": func() error {
				_, err := service.SetProjectTitle(ctx, "shop", title.Convention{Kind: title.Conventional})
				return err
			},
			"SetProjectPlanPatterns": func() error {
				_, err := service.SetProjectPlanPatterns(ctx, "shop", nil)
				return err
			},
			"RemoveProject": func() error { _, err := service.RemoveProject(ctx, "shop", false); return err },
			"RefreshPlans":  func() error { _, err := service.RefreshPlans(ctx, ""); return err },
			"Plans":         func() error { _, err := service.Plans(ctx, ""); return err },
			"PlanItem":      func() error { _, err := service.PlanItem(ctx, 1); return err },
			"CaptureSessions": func() error {
				_, err := service.CaptureSessions(ctx)
				return err
			},
			"Sessions": func() error { _, err := service.Sessions(ctx, "", true); return err },
			"AddTaskFromPlanItem": func() error {
				_, err := service.AddTaskFromPlanItem(ctx, 1)
				return err
			},
		}
		for name, call := range calls {
			err := call()
			if err == nil {
				t.Errorf("%s answered without a core", name)
			} else if service.unavailable == why && !errors.Is(err, why) {
				t.Errorf("%s returned %v, want %v", name, err, why)
			}
		}
	}
}
