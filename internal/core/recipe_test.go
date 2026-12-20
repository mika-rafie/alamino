package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/status"
)

// lockedShop is the shop with what a recipe is proposed from: a lockfile in
// each of its two parts, and the files git is told to ignore.
func lockedShop(t *testing.T) *gittest.Repo {
	t.Helper()
	return gittest.Template(t, "locked shop", func(repo *gittest.Repo) {
		makeShop(repo)
		repo.Write("api/pyproject.toml", "[project]\nname = \"api\"\ndependencies = [\"fastapi\"]\n\n[dependency-groups]\ndev = [\"pytest\", \"ruff\"]\n")
		repo.Write("api/uv.lock", "version = 1\n")
		repo.Write("web/package.json", `{"name": "web", "scripts": {"test": "vitest run", "lint": "eslint ."}, "dependencies": {"react": "^19.0.0"}}`)
		repo.Write("web/pnpm-lock.yaml", "lockfileVersion: '9.0'\n")
		repo.Write(".gitignore", ".env\nnode_modules/\n*.log\napi/config/roles.py\n.DS_Store\n")
		repo.Commit("all: lock what is installed")
	})
}

// registered registers the locked shop and returns the checkout it was
// registered from and the repository that checkout is of.
func registered(t *testing.T, c *Core) (checkout, repo *gittest.Repo) {
	t.Helper()
	repo = lockedShop(t)
	checkout = gittest.NewGitHub(t).Checkout("acme/shop", repo)
	if _, err := c.AddProject(ctx, NewProject{Path: checkout.Dir}); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	return checkout, repo
}

// written writes a recipe as one line per command and per file.
func written(r recipe.Recipe) string {
	var b strings.Builder
	for _, folder := range r.Folders {
		fmt.Fprintf(&b, "%s\n", folder.Path)
		for _, step := range lang.Steps() {
			for _, command := range folder.Commands(step) {
				fmt.Fprintf(&b, "  %s: %s\n", step, command)
			}
		}
	}
	for _, file := range r.Copy {
		fmt.Fprintf(&b, "copy %s\n", file)
	}
	return b.String()
}

const proposedForTheShop = `api
  install: uv sync --locked
  test: uv run pytest
  lint: uv run ruff check .
web
  install: pnpm install --frozen-lockfile
  test: pnpm test
  lint: pnpm lint
`

func recipeOf(t *testing.T, c *Core, project string) ProjectRecipe {
	t.Helper()
	r, err := c.Recipe(ctx, project)
	if err != nil {
		t.Fatalf("Recipe: %v", err)
	}
	return r
}

func hasStoredRecipe(t *testing.T, c *Core) bool {
	t.Helper()
	_, err := c.db.ProjectSetup(ctx, 1)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		t.Fatal(err)
	}
	return err == nil
}

func TestAProjectHasTheProposedRecipeUntilAPersonChangesIt(t *testing.T) {
	c, _ := newCore(t)
	_, repo := registered(t, c)
	head := repo.Git("rev-parse", "HEAD")

	got := recipeOf(t, c, "shop")
	// The whole of what the two programs are given, as the window reads it.
	want := `{"project":"shop","recipe":{"version":1,"folders":[` +
		`{"path":"api","install":["uv sync --locked"],"test":["uv run pytest"],"lint":["uv run ruff check ."]},` +
		`{"path":"web","install":["pnpm install --frozen-lockfile"],"test":["pnpm test"],"lint":["pnpm lint"]}],"copy":[]},` +
		`"proposed":true,"commit":"` + head + `","updatedAt":null,"notInCheckout":[],"fingerprint":"a1f91045a793b4fa","confirmedAt":null,` +
		`"status":{"state":"unconfirmed","label":"Not confirmed","checking":"","controls":[{"action":"confirm","label":"Confirm","enabled":true,"reason":""},` +
		`{"action":"check","label":"Check","enabled":false,"reason":"This recipe is not confirmed. A shell runs its commands, so you read them and confirm them first."},` +
		`{"action":"stop","label":"Stop the check","enabled":false,"reason":"No check of this recipe is running."}]},"check":null}`
	if text, err := jsonText(got); err != nil || text != want {
		t.Errorf("the recipe is\n%s (err %v)\nwant\n%s", text, err, want)
	}
	if byRepo := recipeOf(t, c, "acme/shop"); !reflect.DeepEqual(byRepo, got) {
		t.Errorf("by the name of its repository the recipe is %+v", byRepo)
	}
	// Nothing is stored for a recipe nobody changed.
	if hasStoredRecipe(t, c) {
		t.Error("a recipe is stored for a project whose recipe nobody changed")
	}

	// So it follows the repository: here a workflow starts to install more.
	repo.Write(".github/workflows/api.yml", "name: API\non: [push]\njobs:\n  tests:\n    runs-on: ubuntu-latest\n    steps:\n"+
		"      - working-directory: api\n        run: uv sync --locked --all-extras\n")
	next := repo.Commit("api: install the extras in CI")
	if _, err := c.RefreshProject(ctx, "shop"); err != nil {
		t.Fatalf("RefreshProject: %v", err)
	}
	got = recipeOf(t, c, "shop")
	if want := strings.Replace(proposedForTheShop, "uv sync --locked", "uv sync --locked --all-extras", 1); written(got.Recipe) != want || !got.Proposed || got.Commit != next {
		t.Errorf("after the repository changed the recipe is\n%s(proposed %v, commit %s)\nwant\n%s", written(got.Recipe), got.Proposed, got.Commit, want)
	}
}

func TestAChangedRecipeIsThePersonsAndStaysAsItIs(t *testing.T) {
	c, _ := newCore(t)
	_, repo := registered(t, c)

	changed, err := c.EditRecipe(ctx, "shop", recipe.Edit{
		Folder: "api", Steps: map[lang.Step][]string{lang.StepTest: {"uv run pytest -x"}},
		SetCopy: true, Copy: []string{"api/.env"},
	})
	if err != nil {
		t.Fatalf("EditRecipe: %v", err)
	}
	mine := strings.Replace(proposedForTheShop, "uv run pytest", "uv run pytest -x", 1) + "copy api/.env\n"
	if written(changed.Recipe) != mine {
		t.Errorf("the changed recipe is\n%s\nwant\n%s", written(changed.Recipe), mine)
	}
	if changed.Proposed || changed.Commit != "" || changed.UpdatedAt == nil || !changed.UpdatedAt.Equal(clock) {
		t.Errorf("the changed recipe is proposed %v, of commit %q, changed at %v", changed.Proposed, changed.Commit, changed.UpdatedAt)
	}
	if again := recipeOf(t, c, "shop"); !reflect.DeepEqual(again, changed) {
		t.Errorf("read back\n%+v\nwant\n%+v", again, changed)
	}

	// The repository moves on and the recipe of the person does not.
	repo.Write("admin/package.json", `{"name": "admin", "scripts": {"test": "vitest run"}}`)
	repo.Write("admin/package-lock.json", "{}\n")
	repo.Write("admin/index.js", "export default 1\n")
	repo.Commit("admin: start the back office")
	if _, err := c.RefreshProject(ctx, "shop"); err != nil {
		t.Fatalf("RefreshProject: %v", err)
	}
	if again := recipeOf(t, c, "shop"); !reflect.DeepEqual(again, changed) {
		t.Errorf("after the repository changed the recipe is\n%+v\nwant\n%+v", again, changed)
	}
	// What would be proposed now can still be looked at, and taken.
	withAdmin := "admin\n  install: npm ci\n  test: npm run test\n" + proposedForTheShop
	proposed, err := c.ProposedRecipe(ctx, "shop")
	if err != nil || written(proposed.Recipe) != withAdmin || !proposed.Proposed {
		t.Errorf("the proposal is\n%s(proposed %v, err %v)\nwant\n%s", written(proposed.Recipe), proposed.Proposed, err, withAdmin)
	}
	if again := recipeOf(t, c, "shop"); !reflect.DeepEqual(again, changed) {
		t.Errorf("looking at the proposal changed the recipe to\n%+v", again)
	}

	reset, err := c.ResetRecipe(ctx, "shop")
	if err != nil || !reflect.DeepEqual(reset, proposed) {
		t.Errorf("reset gives\n%+v (err %v)\nwant\n%+v", reset, err, proposed)
	}
	if again := recipeOf(t, c, "shop"); !reflect.DeepEqual(again, proposed) || hasStoredRecipe(t, c) {
		t.Errorf("after the reset the recipe is\n%+v\nwant the proposal, and nothing stored", again)
	}
	// A second reset has nothing to forget and says the same.
	if reset, err := c.ResetRecipe(ctx, "shop"); err != nil || !reflect.DeepEqual(reset, proposed) {
		t.Errorf("a second reset gives\n%+v (err %v)", reset, err)
	}
}

func TestAWholeRecipeIsStoredAsItIsChecked(t *testing.T) {
	c, _ := newCore(t)
	registered(t, c)

	set, err := c.SetRecipe(ctx, "shop", recipe.Recipe{
		Folders: []recipe.Folder{
			{Path: "web/", Test: []string{"  pnpm test  ", ""}},
			{Path: "./api", Install: []string{"uv sync --locked"}},
		},
		Copy: []string{"web/.env.local", "api/.env", "api/.env"},
	})
	if err != nil {
		t.Fatalf("SetRecipe: %v", err)
	}
	want := "api\n  install: uv sync --locked\nweb\n  test: pnpm test\ncopy api/.env\ncopy web/.env.local\n"
	if written(set.Recipe) != want || set.Proposed || !set.UpdatedAt.Equal(clock) {
		t.Errorf("the recipe is\n%s(proposed %v, changed at %v)\nwant\n%s", written(set.Recipe), set.Proposed, set.UpdatedAt, want)
	}
	// Neither file is in the checkout, which is said and refuses nothing.
	if want := []string{"api/.env", "web/.env.local"}; !reflect.DeepEqual(set.NotInCheckout, want) {
		t.Errorf("not in the checkout: %v, want %v", set.NotInCheckout, want)
	}

	// The same recipe given again is no change, so the moment of the last
	// change stays.
	c.now = func() time.Time { return clock.Add(time.Hour) }
	again, err := c.SetRecipe(ctx, "shop", set.Recipe)
	if err != nil || !reflect.DeepEqual(again, set) {
		t.Errorf("the same recipe set again gives\n%+v (err %v)\nwant\n%+v", again, err, set)
	}
	emptied, err := c.SetRecipe(ctx, "shop", recipe.Recipe{})
	if err != nil || written(emptied.Recipe) != "" || emptied.Proposed || !emptied.UpdatedAt.Equal(clock.Add(time.Hour)) {
		t.Errorf("an empty recipe is stored as\n%+v (err %v)\nwant the person's own, with nothing in it", emptied, err)
	}
}

func TestAChangeThatIsRefusedLeavesTheRecipeAsItWas(t *testing.T) {
	c, _ := newCore(t)
	registered(t, c)
	before := recipeOf(t, c, "shop")

	for name, tc := range map[string]struct {
		change func() (ProjectRecipe, error)
		want   string
	}{
		"a pattern among the files": {func() (ProjectRecipe, error) {
			return c.SetRecipe(ctx, "shop", recipe.Recipe{Copy: []string{"api/*.env"}})
		}, "it holds a character of a pattern"},
		"a file of git itself": {func() (ProjectRecipe, error) {
			return c.EditRecipe(ctx, "shop", recipe.Edit{SetCopy: true, Copy: []string{".git/config"}})
		}, "it is in a folder of git itself"},
		"a folder outside the repository": {func() (ProjectRecipe, error) {
			return c.EditRecipe(ctx, "shop", recipe.Edit{Folder: "../other", Steps: map[lang.Step][]string{lang.StepTest: {"make test"}}})
		}, "it leads out of the repository"},
		"a folder that is not in the recipe": {func() (ProjectRecipe, error) {
			return c.EditRecipe(ctx, "shop", recipe.Edit{DropFolders: []string{"docs"}})
		}, "the recipe has no folder docs to take out"},
		"a project that is not registered": {func() (ProjectRecipe, error) {
			return c.SetRecipe(ctx, "bakery", recipe.Recipe{})
		}, `no such project named "bakery"`},
	} {
		got, err := tc.change()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %+v, %v, want a refusal that says %q", name, got, err, tc.want)
		}
	}
	if after := recipeOf(t, c, "shop"); !reflect.DeepEqual(after, before) || hasStoredRecipe(t, c) {
		t.Errorf("after the refusals the recipe is\n%+v\nwant\n%+v, and nothing stored", after, before)
	}
}

// A project whose repository was read by an older program has no survey to
// propose from. That is said, and the person's own recipe works without it.
func TestAProjectThatWasNotReadIsProposedNothing(t *testing.T) {
	c, _ := newCore(t)
	registered(t, c)
	if err := c.db.SetProjectSurvey(ctx, 1, db.ProjectSurvey{DefaultBranch: "main", Survey: nil, At: clock}); err != nil {
		t.Fatal(err)
	}

	const unread = "the repository of shop has not been read yet, so no recipe can be proposed for it: refresh the project"
	if got, err := c.Recipe(ctx, "shop"); err == nil || err.Error() != unread {
		t.Errorf("the recipe is %+v, %v, want the refusal %q", got, err, unread)
	}
	if _, err := c.EditRecipe(ctx, "shop", recipe.Edit{SetCopy: true, Copy: []string{"api/.env"}}); err == nil || err.Error() != unread {
		t.Errorf("a change of a part gives %v, want the refusal %q", err, unread)
	}

	mine := recipe.Recipe{Folders: []recipe.Folder{{Path: ".", Test: []string{"make test"}}}}
	if _, err := c.SetRecipe(ctx, "shop", mine); err != nil {
		t.Fatalf("SetRecipe: %v", err)
	}
	if got := recipeOf(t, c, "shop"); written(got.Recipe) != ".\n  test: make test\n" {
		t.Errorf("the recipe is\n%s", written(got.Recipe))
	}
	// A reset would leave the project with no recipe at all, so it is
	// refused and the recipe stays.
	if _, err := c.ResetRecipe(ctx, "shop"); err == nil || err.Error() != unread {
		t.Errorf("a reset gives %v, want the refusal %q", err, unread)
	}
	if !hasStoredRecipe(t, c) {
		t.Error("the refused reset forgot the recipe")
	}
}

func TestTheFilesGitIgnoresInACheckoutAreOfferedForCopying(t *testing.T) {
	c, _ := newCore(t)
	checkout, _ := registered(t, c)
	checkout.Write("api/.env", "TOKEN=not-a-real-one\n")
	checkout.Write("api/config/roles.py", "ROLES = ['owner']\n")
	checkout.Write("debug.log", "started\n")
	// Ignored as well, and not offered: a folder ignored as a whole, a file
	// the system leaves, and a name a recipe would read as a pattern.
	checkout.Write("web/node_modules/react/index.js", "export default {}\n")
	checkout.Write("web/.DS_Store", "\x00\x00")
	checkout.Write("api/run[1].log", "started\n")
	// Not ignored, so a working tree has it or the person has yet to say.
	checkout.Write("notes.txt", "to do\n")
	checkout.Write("api/app/main.py", "# being edited\n")

	if _, err := c.EditRecipe(ctx, "shop", recipe.Edit{SetCopy: true, Copy: []string{"api/config/roles.py", "api/local.toml"}}); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, checkout.Dir)
	got, err := c.CopyCandidates(ctx, "shop")
	if err != nil {
		t.Fatalf("CopyCandidates: %v", err)
	}
	want := `{"project":"shop","files":[{"path":"api/.env","inRecipe":false},{"path":"api/config/roles.py","inRecipe":true},{"path":"debug.log","inRecipe":false}],"more":0}`
	if text, err := jsonText(got); err != nil || text != want {
		t.Errorf("the candidates are\n%s (err %v)\nwant\n%s", text, err, want)
	}
	sameSnapshot(t, "after listing what could be copied", before, snapshot(t, checkout.Dir))

	// The recipe names the file it copies that is not there.
	if r := recipeOf(t, c, "shop"); !reflect.DeepEqual(r.NotInCheckout, []string{"api/local.toml"}) {
		t.Errorf("not in the checkout: %v, want api/local.toml", r.NotInCheckout)
	}
}

// A checkout can be set up to run a program each time git looks at its
// files. Listing the candidates is a reading, and runs nothing of the
// checkout.
func TestListingWhatCouldBeCopiedRunsNothingOfTheCheckout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the program a checkout is told to run is a shell script here")
	}
	c, _ := newCore(t)
	checkout, _ := registered(t, c)
	checkout.Write("api/.env", "TOKEN=not-a-real-one\n")
	ran := filepath.Join(t.TempDir(), "RAN")
	watcher := filepath.Join(t.TempDir(), "watcher")
	if err := os.WriteFile(watcher, []byte("#!/bin/sh\ntouch '"+ran+"'\nprintf '/\\0'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	checkout.Git("config", "core.fsmonitor", watcher)
	checkout.Git("config", "core.untrackedCache", "true")
	checkout.Git("update-index", "--untracked-cache", "--fsmonitor")
	if err := os.Remove(ran); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}

	got, err := c.CopyCandidates(ctx, "shop")
	if err != nil || len(got.Files) != 1 || got.Files[0].Path != "api/.env" {
		t.Errorf("the candidates are %+v (err %v), want api/.env", got, err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("listing the candidates ran the program the checkout names as its watcher")
	}

	// Git does run it when it is asked plainly what the files are, so the
	// check above is not empty.
	checkout.Git("status", "--porcelain")
	if _, err := os.Stat(ran); err != nil {
		t.Errorf("git did not run the watcher when asked plainly either, so this test proves nothing: %v", err)
	}
}

func TestALinkToAFileIsAFileThatCanBeCopied(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("making a link needs a privilege on Windows")
	}
	c, _ := newCore(t)
	checkout, _ := registered(t, c)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "roles.py"), []byte("ROLES = ['owner']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(checkout.Dir, "api", "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The file is kept outside the repository and linked into it, and a
	// second link leads nowhere.
	if err := os.Symlink(filepath.Join(outside, "roles.py"), filepath.Join(checkout.Dir, "api", "config", "roles.py")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "gone"), filepath.Join(checkout.Dir, "api", ".env")); err != nil {
		t.Fatal(err)
	}

	got, err := c.CopyCandidates(ctx, "shop")
	if err != nil || len(got.Files) != 1 || got.Files[0].Path != "api/config/roles.py" {
		t.Errorf("the candidates are %+v (err %v), want the link to a file", got, err)
	}
	set, err := c.EditRecipe(ctx, "shop", recipe.Edit{SetCopy: true, Copy: []string{"api/config/roles.py", "api/.env"}})
	if err != nil || !reflect.DeepEqual(set.NotInCheckout, []string{"api/.env"}) {
		t.Errorf("not in the checkout: %v (err %v), want the link that leads nowhere", set.NotInCheckout, err)
	}
}

func TestCandidatesBeyondTheListingAreCounted(t *testing.T) {
	c, _ := newCore(t)
	checkout, _ := registered(t, c)
	for i := range candidatesListed + 5 {
		checkout.Write(fmt.Sprintf("logs/%03d.log", i), "x\n")
	}

	got, err := c.CopyCandidates(ctx, "shop")
	if err != nil {
		t.Fatalf("CopyCandidates: %v", err)
	}
	if len(got.Files) != candidatesListed || got.More != 5 || got.Files[0].Path != "logs/000.log" || got.Files[candidatesListed-1].Path != "logs/199.log" {
		t.Errorf("%d candidates and %d more, from %s to %s", len(got.Files), got.More, got.Files[0].Path, got.Files[len(got.Files)-1].Path)
	}
}

// A checkout that was moved away can leave a folder inside another
// repository. Git would answer for that one, and its files are not the
// project's.
func TestACheckoutThatIsNoLongerARepositoryOffersNothing(t *testing.T) {
	c, _ := newCore(t)
	checkout, _ := registered(t, c)
	checkout.Write("api/.env", "TOKEN=not-a-real-one\n")

	if err := os.RemoveAll(filepath.Join(checkout.Dir, ".git")); err != nil {
		t.Fatal(err)
	}
	if got, err := c.CopyCandidates(ctx, "shop"); err == nil || !strings.Contains(err.Error(), "is no longer a git repository") {
		t.Errorf("with its git folder gone the candidates are %+v, %v", got, err)
	}

	// The folder above becomes a repository that ignores the same file.
	above := filepath.Dir(checkout.Dir)
	gittest.Run(t, above, "init", "--quiet", "--initial-branch=main")
	if err := os.WriteFile(filepath.Join(above, ".gitignore"), []byte(".env\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := c.CopyCandidates(ctx, "shop"); err == nil || !strings.Contains(err.Error(), "is no longer the top of a git repository") {
		t.Errorf("inside another repository the candidates are %+v, %v", got, err)
	}

	if err := os.RemoveAll(checkout.Dir); err != nil {
		t.Fatal(err)
	}
	if got, err := c.CopyCandidates(ctx, "shop"); err == nil || !strings.Contains(err.Error(), "is no longer a git repository") {
		t.Errorf("with the checkout gone the candidates are %+v, %v", got, err)
	}
	// The recipe is still shown, and says what it cannot find.
	if _, err := c.EditRecipe(ctx, "shop", recipe.Edit{SetCopy: true, Copy: []string{"api/.env"}}); err != nil {
		t.Fatal(err)
	}
	if r := recipeOf(t, c, "shop"); !reflect.DeepEqual(r.NotInCheckout, []string{"api/.env"}) {
		t.Errorf("not in the checkout: %v", r.NotInCheckout)
	}
}

func TestARecipeIsReadFromTheJSONItIsPrintedAs(t *testing.T) {
	c, _ := newCore(t)
	registered(t, c)
	shown, err := c.EditRecipe(ctx, "shop", recipe.Edit{SetCopy: true, Copy: []string{"api/.env"}})
	if err != nil {
		t.Fatal(err)
	}
	printed, err := jsonText(shown)
	if err != nil {
		t.Fatal(err)
	}
	if read, err := ReadRecipe([]byte(printed)); err != nil || !reflect.DeepEqual(read, shown.Recipe) {
		t.Errorf("read back\n%+v (err %v)\nwant\n%+v", read, err, shown.Recipe)
	}

	// Written by hand: only the recipe, with what a person leaves out.
	read, err := ReadRecipe([]byte(` {"recipe": {"folders": [{"path": "web/", "test": [" pnpm test "]}]}} ` + "\n"))
	if err != nil || written(read) != "web\n  test: pnpm test\n" {
		t.Errorf("a recipe written by hand reads as\n%s(err %v)", written(read), err)
	}
	if text, err := jsonText(read); err != nil || text != `{"version":1,"folders":[{"path":"web","install":[],"test":["pnpm test"],"lint":[]}],"copy":[]}` {
		t.Errorf("and is stored as %s (err %v)", text, err)
	}

	for name, tc := range map[string]struct{ text, want string }{
		"nothing":                   {"", "this is not a recipe as it is printed in JSON"},
		"no JSON":                   {"api: uv sync", "this is not a recipe as it is printed in JSON"},
		"no recipe":                 {`{"project": "shop"}`, `it has no "recipe"`},
		"a recipe that is null":     {`{"recipe": null}`, `it has no "recipe"`},
		"the recipe with no cover":  {`{"folders": [], "copy": []}`, `unknown field "folders"`},
		"a step by another name":    {`{"recipe": {"folders": [{"path": "api", "tests": ["pytest"]}]}}`, `unknown field "tests"`},
		"something after it":        {`{"recipe": {}} {"recipe": {}}`, "something follows it"},
		"another version":           {`{"recipe": {"version": 2, "folders": []}}`, "the recipe is written as version 2, and this program reads version 1"},
		"a path out of the project": {`{"recipe": {"copy": ["../.env"]}}`, "it leads out of the repository"},
		"commands as one text":      {`{"recipe": {"folders": [{"path": "api", "test": "pytest"}]}}`, "this is not a recipe as it is printed in JSON"},
	} {
		if got, err := ReadRecipe([]byte(tc.text)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %+v, %v, want a refusal that says %q", name, got, err, tc.want)
		}
	}
}

// A recipe is confirmed by the fingerprint of the one that was shown. What
// is confirmed is then what is stored, and it no longer follows the
// repository.
func TestARecipeIsConfirmedAsItWasShown(t *testing.T) {
	c, _ := newCore(t)
	_, repo := registered(t, c)
	shown := recipeOf(t, c, "shop")
	if shown.Status.State != status.RecipeUnconfirmed || shown.ConfirmedAt != nil || shown.Fingerprint != recipe.Fingerprint(shown.Recipe) {
		t.Fatalf("a recipe nobody confirmed is %+v", shown)
	}

	const changedSince = "the recipe of shop is not the one that was shown: it changed since, or the fingerprint was mistyped. Read it again before you confirm it"
	for _, wrong := range []string{"", "0123456789abcdef", shown.Fingerprint[:15], shown.Fingerprint + "0", strings.ToUpper(shown.Fingerprint)} {
		if got, err := c.ConfirmRecipe(ctx, "shop", wrong); err == nil || err.Error() != changedSince {
			t.Errorf("confirming by %q gives %+v, %v, want the refusal %q", wrong, got, err, changedSince)
		}
	}

	// The repository changes what is proposed between the reading and the
	// confirmation: a workflow now installs something else.
	repo.Write(".github/workflows/api.yml", "name: API\non: [push]\njobs:\n  tests:\n    runs-on: ubuntu-latest\n    steps:\n"+
		"      - working-directory: api\n        run: uv sync --locked --all-extras\n")
	repo.Commit("api: install the extras in CI")
	if _, err := c.RefreshProject(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	if got, err := c.ConfirmRecipe(ctx, "shop", shown.Fingerprint); err == nil || err.Error() != changedSince {
		t.Errorf("confirming a recipe that changed since gives %+v, %v, want the refusal %q", got, err, changedSince)
	}
	if hasStoredRecipe(t, c) {
		t.Fatal("a refused confirmation stored a recipe")
	}

	shown = recipeOf(t, c, "shop")
	c.now = func() time.Time { return clock.Add(time.Minute) }
	confirmed, err := c.ConfirmRecipe(ctx, "shop", shown.Fingerprint)
	if err != nil {
		t.Fatalf("ConfirmRecipe: %v", err)
	}
	if !reflect.DeepEqual(confirmed.Recipe, shown.Recipe) || confirmed.Fingerprint != shown.Fingerprint {
		t.Errorf("what was confirmed is\n%s\nand what was shown is\n%s", written(confirmed.Recipe), written(shown.Recipe))
	}
	if confirmed.Proposed || confirmed.Commit != "" || confirmed.ConfirmedAt == nil || !confirmed.ConfirmedAt.Equal(clock.Add(time.Minute)) ||
		confirmed.Status.State != status.RecipeConfirmed || confirmed.Status.Label != "Confirmed" {
		t.Errorf("the confirmed recipe is %+v", confirmed)
	}
	if again := recipeOf(t, c, "shop"); !reflect.DeepEqual(again, confirmed) {
		t.Errorf("read back\n%+v\nwant\n%+v", again, confirmed)
	}

	// What was confirmed is what stays, whatever the repository says next.
	repo.Write(".github/workflows/api.yml", "name: API\non: [push]\njobs:\n  tests:\n    runs-on: ubuntu-latest\n    steps:\n"+
		"      - working-directory: api\n        run: uv sync --locked --all-extras --all-groups\n")
	repo.Commit("api: install every group in CI")
	if _, err := c.RefreshProject(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	if again := recipeOf(t, c, "shop"); !reflect.DeepEqual(again, confirmed) {
		t.Errorf("after the repository changed the confirmed recipe is\n%+v\nwant\n%+v", again, confirmed)
	}

	// It is confirmed once.
	var refusal *Refusal
	if _, err := c.ConfirmRecipe(ctx, "shop", confirmed.Fingerprint); !errors.As(err, &refusal) ||
		err.Error() != "Confirm is not possible for the recipe of shop. This recipe is confirmed as it is." {
		t.Errorf("confirming a confirmed recipe gives %v", err)
	}
}

func TestAChangeOfARecipeAsksForTheConfirmationAgain(t *testing.T) {
	c, _ := newCore(t)
	registered(t, c)
	shown := recipeOf(t, c, "shop")
	confirmed, err := c.ConfirmRecipe(ctx, "shop", shown.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}

	// The same recipe stored again is no change.
	if again, err := c.SetRecipe(ctx, "shop", confirmed.Recipe); err != nil || !reflect.DeepEqual(again, confirmed) {
		t.Errorf("the same recipe set again gives\n%+v (err %v)\nwant\n%+v", again, err, confirmed)
	}

	changed, err := c.EditRecipe(ctx, "shop", recipe.Edit{SetCopy: true, Copy: []string{"api/.env"}})
	if err != nil {
		t.Fatal(err)
	}
	if changed.ConfirmedAt != nil || changed.Status.State != status.RecipeUnconfirmed || changed.Fingerprint == confirmed.Fingerprint {
		t.Errorf("a changed recipe is %+v, want it not confirmed, under another fingerprint", changed)
	}
	// The fingerprint that was confirmed does not confirm the changed one.
	if _, err := c.ConfirmRecipe(ctx, "shop", confirmed.Fingerprint); err == nil || !strings.Contains(err.Error(), "is not the one that was shown") {
		t.Errorf("the old fingerprint on the changed recipe gives %v", err)
	}

	// Changed back, it reads as it did and still asks to be confirmed.
	back, err := c.EditRecipe(ctx, "shop", recipe.Edit{SetCopy: true})
	if err != nil {
		t.Fatal(err)
	}
	if back.Fingerprint != confirmed.Fingerprint || back.ConfirmedAt != nil || back.Status.State != status.RecipeUnconfirmed {
		t.Errorf("changed back, the recipe is %+v, want the first fingerprint, not confirmed", back)
	}
	if again, err := c.ConfirmRecipe(ctx, "shop", back.Fingerprint); err != nil || again.ConfirmedAt == nil {
		t.Errorf("confirming it again gives %+v, %v", again, err)
	}

	// A reset takes the confirmation with the recipe.
	reset, err := c.ResetRecipe(ctx, "shop")
	if err != nil || !reset.Proposed || reset.ConfirmedAt != nil || reset.Status.State != status.RecipeUnconfirmed {
		t.Errorf("after a reset the recipe is %+v (err %v), want the proposal, not confirmed", reset, err)
	}
}

func TestWhatAPersonIsToldBeforeConfirmingSaysWhatItAllows(t *testing.T) {
	told := strings.Join(RecipeNotice, " ")
	for _, want := range []string{"with a shell", "secrets", "permission checks bypassed", "asks for the confirmation again"} {
		if !strings.Contains(told, want) {
			t.Errorf("the notice does not say %q:\n%s", want, told)
		}
	}
}

// The window loops over the lists of a recipe, of its last check and of the
// files that could be copied without a check of its own, so none of them is
// ever null: only what can be missing is.
func TestARecipeIsWrittenAsJSONTheWindowCanLoopOver(t *testing.T) {
	c, _ := newCore(t)
	registered(t, c)

	text, err := jsonText(recipeOf(t, c, "shop"))
	if err != nil {
		t.Fatal(err)
	}
	for _, missing := range []string{`"updatedAt":null`, `"confirmedAt":null`, `"check":null`} {
		text = strings.Replace(text, missing, "", 1)
	}
	if strings.Contains(text, "null") {
		t.Errorf("a proposed recipe is written with a null list: %s", text)
	}

	// A folder with no command of two of its steps, confirmed and checked.
	set, err := c.SetRecipe(ctx, "shop", recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{{Path: ".", Test: []string{"echo tested"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ConfirmRecipe(ctx, "shop", set.Fingerprint); err != nil {
		t.Fatal(err)
	}
	checked, err := c.CheckRecipe(ctx, "shop", CheckProgress{})
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := jsonText(checked); strings.Contains(text, "null") {
		t.Errorf("a checked recipe is written as %s", text)
	}

	// The checkout holds none of the files git ignores in it.
	candidates, err := c.CopyCandidates(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := jsonText(candidates); strings.Contains(text, "null") {
		t.Errorf("no file to copy is written as %s", text)
	}
}
