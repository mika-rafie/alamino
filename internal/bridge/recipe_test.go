package bridge

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/recipe"
)

// shopWithSecrets registers a project acme/shop whose checkout holds a file
// git ignores, as a settings file is, and returns the repository that stands
// in for it on GitHub.
func shopWithSecrets(t *testing.T) *gittest.Repo {
	t.Helper()
	repo := gittest.NewRepo(t)
	repo.Write("go.mod", "module example.com/shop\n\ngo 1.24\n")
	repo.Write("main.go", "package main\n\nfunc main() {}\n")
	repo.Write(".gitignore", ".env\n")
	repo.Commit("start the shop")
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", repo)
	checkout.Write(".env", "TOKEN=not-a-real-one\n")
	command(t, "project", "add", checkout.Dir)
	return repo
}

// The window shows the recipe of a project as the command does, and each
// change it makes is the change alamino recipe set or reset makes, because
// both call the same functions.
func TestTheWindowGetsAndChangesTheRecipeTheCommandShows(t *testing.T) {
	useHome(t)
	shopWithSecrets(t)
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()
	show := func() string { return command(t, "recipe", "show", "--project", "shop", "--json") }

	shown, err := service.Recipe(ctx, "shop")
	if err != nil {
		t.Fatalf("Recipe: %v", err)
	}
	sameAsPrinted(t, "the recipe", shown, show())
	if !shown.Proposed || len(shown.Recipe.Folders) == 0 {
		t.Fatalf("the recipe of a project nobody changed is %+v, want the proposed one", shown)
	}

	// A command is text: it is stored as it was typed, and nothing of it runs.
	typed := `go test ./... && echo "<b>done</b>" $(rm -rf ~)`
	changed, err := service.SetRecipeFolder(ctx, "shop", "api", []string{"go mod download"}, []string{typed}, nil)
	if err != nil {
		t.Fatalf("SetRecipeFolder: %v", err)
	}
	sameAsPrinted(t, "the recipe with a folder", changed, show())
	if changed.Proposed {
		t.Error("a changed recipe is still the proposed one")
	}
	at := slices.IndexFunc(changed.Recipe.Folders, func(f recipe.Folder) bool { return f.Path == "api" })
	if at < 0 || !slices.Equal(changed.Recipe.Folders[at].Test, []string{typed}) || len(changed.Recipe.Folders[at].Lint) != 0 {
		t.Fatalf("the folder api is %+v, want the commands as they were given", changed.Recipe.Folders)
	}

	proposed, err := service.ProposedRecipe(ctx, "shop")
	if err != nil {
		t.Fatalf("ProposedRecipe: %v", err)
	}
	sameAsPrinted(t, "the proposal", proposed, command(t, "recipe", "show", "--project", "shop", "--proposed", "--json"))

	changed, err = service.SetRecipeCopy(ctx, "shop", []string{".env", "config/roles.py"})
	if err != nil {
		t.Fatalf("SetRecipeCopy: %v", err)
	}
	sameAsPrinted(t, "the recipe with files to copy", changed, show())
	if !slices.Equal(changed.NotInCheckout, []string{"config/roles.py"}) {
		t.Errorf("the files not in the checkout are %q, want the one that is not there", changed.NotInCheckout)
	}

	candidates, err := service.CopyCandidates(ctx, "shop")
	if err != nil {
		t.Fatalf("CopyCandidates: %v", err)
	}
	sameAsPrinted(t, "the files that could be copied", candidates, command(t, "recipe", "files", "--project", "shop", "--json"))
	if len(candidates.Files) != 1 || candidates.Files[0].Path != ".env" || !candidates.Files[0].InRecipe {
		t.Errorf("the files that could be copied are %+v, want .env, in the recipe", candidates.Files)
	}

	changed, err = service.DropRecipeFolder(ctx, "shop", "api")
	if err != nil {
		t.Fatalf("DropRecipeFolder: %v", err)
	}
	sameAsPrinted(t, "the recipe without the folder", changed, show())
	if slices.ContainsFunc(changed.Recipe.Folders, func(f recipe.Folder) bool { return f.Path == "api" }) {
		t.Error("the folder api is still in the recipe")
	}

	reset, err := service.ResetRecipe(ctx, "shop")
	if err != nil {
		t.Fatalf("ResetRecipe: %v", err)
	}
	sameAsPrinted(t, "the recipe after a reset", reset, show())
	if !reset.Proposed {
		t.Error("the recipe after a reset is not the proposed one")
	}
}

// The page confirms the recipe it drew, by its fingerprint: a recipe that
// changed behind it is refused and stays unconfirmed, and a recipe confirmed
// as it is cannot be confirmed again.
func TestTheWindowConfirmsTheRecipeItDrew(t *testing.T) {
	useHome(t)
	shopWithSecrets(t)
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()

	drawn, err := service.Recipe(ctx, "shop")
	if err != nil {
		t.Fatalf("Recipe: %v", err)
	}
	command(t, "recipe", "set", "--project", "shop", "--folder", ".", "--lint", "go vet -tags integration ./...")

	if _, err := service.ConfirmRecipe(ctx, "shop", drawn.Fingerprint); err == nil || !strings.Contains(err.Error(), "not the one that was shown") {
		t.Fatalf("confirming a recipe that changed since it was drawn returned %v, want it refused", err)
	}
	if now, err := service.Recipe(ctx, "shop"); err != nil || now.ConfirmedAt != nil {
		t.Fatalf("after a refused confirmation the recipe is %+v, %v, want it unconfirmed", now, err)
	}

	redrawn, err := service.Recipe(ctx, "shop")
	if err != nil {
		t.Fatalf("Recipe: %v", err)
	}
	confirmed, err := service.ConfirmRecipe(ctx, "shop", redrawn.Fingerprint)
	if err != nil {
		t.Fatalf("ConfirmRecipe: %v", err)
	}
	sameAsPrinted(t, "the confirmed recipe", confirmed, command(t, "recipe", "show", "--project", "shop", "--json"))
	if confirmed.ConfirmedAt == nil || confirmed.Status.State != "confirmed" {
		t.Fatalf("the confirmed recipe is %+v", confirmed)
	}

	_, err = service.ConfirmRecipe(ctx, "shop", confirmed.Fingerprint)
	var refusal *core.Refusal
	if !errors.As(err, &refusal) || !strings.Contains(err.Error(), "This recipe is confirmed as it is.") {
		t.Errorf("confirming a confirmed recipe returned %v, want the refusal of its status", err)
	}
}

// What the core does not take as a recipe, the window is refused with the
// reason the command prints, and nothing is stored.
func TestTheWindowIsRefusedWhatCannotBeARecipe(t *testing.T) {
	useHome(t)
	shopWithSecrets(t)
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()
	before := command(t, "recipe", "show", "--project", "shop", "--json")

	for name, change := range map[string]func() error{
		"a command of two lines": func() error {
			_, err := service.SetRecipeFolder(ctx, "shop", ".", []string{"go build\nrm -rf ~"}, nil, nil)
			return err
		},
		"a folder out of the repository": func() error {
			_, err := service.SetRecipeFolder(ctx, "shop", "../elsewhere", nil, []string{"go test ./..."}, nil)
			return err
		},
		"a folder of git itself": func() error {
			_, err := service.SetRecipeFolder(ctx, "shop", ".git/hooks", nil, []string{"go test ./..."}, nil)
			return err
		},
		"a folder the recipe does not have": func() error {
			_, err := service.DropRecipeFolder(ctx, "shop", "nowhere")
			return err
		},
		"a pattern to copy": func() error {
			_, err := service.SetRecipeCopy(ctx, "shop", []string{"*.env"})
			return err
		},
		"a file of git to copy": func() error {
			_, err := service.SetRecipeCopy(ctx, "shop", []string{".GIT/config"})
			return err
		},
		"a file from the top of a disk": func() error {
			_, err := service.SetRecipeCopy(ctx, "shop", []string{"/etc/passwd"})
			return err
		},
	} {
		if err := change(); err == nil {
			t.Errorf("the window was not refused %s", name)
		}
	}
	if after := command(t, "recipe", "show", "--project", "shop", "--json"); after != before {
		t.Errorf("a refused change was stored:\n%s\nwas\n%s", after, before)
	}

	for name, read := range map[string]func() error{
		"Recipe":         func() error { _, err := service.Recipe(ctx, "blog"); return err },
		"ProposedRecipe": func() error { _, err := service.ProposedRecipe(ctx, "blog"); return err },
		"CopyCandidates": func() error { _, err := service.CopyCandidates(ctx, "blog"); return err },
		"ResetRecipe":    func() error { _, err := service.ResetRecipe(ctx, "blog"); return err },
		"ConfirmRecipe":  func() error { _, err := service.ConfirmRecipe(ctx, "blog", "0123456789abcdef"); return err },
	} {
		if err := read(); !errors.Is(err, core.ErrNoSuchProject) {
			t.Errorf("%s of a project that does not exist returned %v", name, err)
		}
	}
}

// The page is told, before it confirms, what the command tells: the same
// sentences, which it cannot change for the next page that asks.
func TestTheWindowIsToldWhatConfirmingAllows(t *testing.T) {
	service := New(Options{})

	notice := service.RecipeNotice()
	if !slices.Equal(notice, core.RecipeNotice) {
		t.Fatalf("RecipeNotice() = %q, want %q", notice, core.RecipeNotice)
	}
	notice[0] = "changed"
	if core.RecipeNotice[0] == "changed" {
		t.Error("changing what RecipeNotice returned changed the notice itself")
	}
}
