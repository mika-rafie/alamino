package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/agentsession"
	"github.com/mika-rafie/alamino/internal/db/dbtest"
	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/paths"
)

func TestMain(m *testing.M) {
	os.Exit(gittest.With(func() int {
		defer removePrograms()
		return fakegh.With(m.Run)
	}))
}

// clock is the time every test's core tells.
var clock = time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)

// newCore opens a core on a home of its own, and keeps the developer's own
// gh settings out of the question of which hosts are GitHub.
func newCore(t *testing.T) (*Core, *paths.Paths) {
	t.Helper()
	home := paths.WithRoot(filepath.Join(t.TempDir(), "home"))
	dbtest.Put(t, home.DB())
	return openCore(t, home)
}

// newFreshCore opens a core on a home with no database yet, so Open creates
// it and runs the whole migration chain, as on a person's first run.
func newFreshCore(t *testing.T) (*Core, *paths.Paths) {
	t.Helper()
	return openCore(t, paths.WithRoot(filepath.Join(t.TempDir(), "home")))
}

func openCore(t *testing.T, home *paths.Paths) (*Core, *paths.Paths) {
	t.Helper()
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	c, err := Open(home)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	c.now = func() time.Time { return clock }
	// The agents of a test keep their sessions in a home of its own, so no
	// test reads the sessions of whoever runs it.
	c.sessions = agentsession.Options{HomeDir: t.TempDir()}
	return c, home
}

// shop is a repository in two parts, a Python service and a React interface,
// whose history uses the project's own areas as title prefixes. It is made
// once for the tests and copied for each.
func shop(t *testing.T) *gittest.Repo {
	t.Helper()
	return gittest.Template(t, "shop", makeShop)
}

func makeShop(repo *gittest.Repo) {
	repo.Write("README.md", "# shop\n")
	repo.Commit("all: start the shop")
	repo.Write("api/pyproject.toml", "[project]\nname = \"api\"\ndependencies = [\"fastapi\"]\n")
	repo.Write("api/app/main.py", "from fastapi import FastAPI\napp = FastAPI()\n")
	repo.Commit("api: answer requests")
	repo.Write("api/tests/test_main.py", "def test_app():\n    assert True\n")
	repo.Commit("api: test the app")
	repo.Write("web/package.json", `{"name": "web", "dependencies": {"react": "^19.0.0"}}`)
	repo.Write("web/src/App.jsx", "export default function App() { return <main>shop</main> }\n")
	repo.Commit("web: draw the shop")
	repo.Write("web/src/Cart.jsx", "export default function Cart() { return <ul></ul> }\n")
	repo.Commit("web: draw the cart")
	repo.Write(".github/workflows/tests.yml", "name: Tests\non: [push]\njobs: {}\n")
	repo.Commit("all: run the tests on every push")
}

// snapshot describes every file and folder under a folder: its kind, size and
// the moment it was last written. Two equal snapshots mean nothing was
// created, changed, replaced or removed in between.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	seen := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Each file is asked itself, and the listing it came from is not
		// believed. On Windows a listing holds its own copy of a folder's
		// times, which NTFS brings up to date only when that folder is next
		// opened. A first walk would read the old copy and open the folder,
		// and a second walk would then read new times with nothing changed
		// in between.
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		seen[rel] = fmt.Sprintf("%s %d %d", info.Mode(), info.Size(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return seen
}

func sameSnapshot(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	for path, was := range before {
		switch now, still := after[path]; {
		case !still:
			t.Errorf("%s: %s was removed", what, path)
		case now != was:
			t.Errorf("%s: %s changed from %q to %q", what, path, was, now)
		}
	}
	for path := range after {
		if _, was := before[path]; !was {
			t.Errorf("%s: %s was created", what, path)
		}
	}
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range list {
		names = append(names, entry.Name())
	}
	return names
}

var ctx = context.Background()

func jsonText(v any) (string, error) {
	text, err := json.Marshal(v)
	return string(text), err
}
