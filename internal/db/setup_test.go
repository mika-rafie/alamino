package db

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

var edited = time.Date(2026, 3, 7, 10, 0, 0, 0, time.UTC)

const recipeText = `{"version":1,"folders":[{"path":"api","install":["uv sync --locked"],"test":[],"lint":[]}],"copy":["api/.env"]}`

func TestTheRecipeOfAProjectIsStoredAndReadBack(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	if _, err := d.ProjectSetup(ctx, p.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a project whose recipe nobody changed: %v, want ErrNotFound", err)
	}

	changed, err := d.SetProjectSetup(ctx, p.ID, []byte(recipeText), edited)
	if err != nil || !changed {
		t.Fatalf("SetProjectSetup: %v, %v, want a change", changed, err)
	}
	got, err := d.ProjectSetup(ctx, p.ID)
	if err != nil || got.ProjectID != p.ID || string(got.Recipe) != recipeText || !got.UpdatedAt.Equal(edited) {
		t.Errorf("the recipe reads %+v, %v", got, err)
	}
}

// The same recipe stored again is no change, so the moment of the last
// change stays what it was.
func TestStoringTheRecipeThatIsStoredChangesNothing(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	if _, err := d.SetProjectSetup(ctx, p.ID, []byte(recipeText), edited); err != nil {
		t.Fatal(err)
	}
	changed, err := d.SetProjectSetup(ctx, p.ID, []byte(recipeText), edited.Add(time.Hour))
	if err != nil || changed {
		t.Errorf("the same recipe again: %v, %v, want no change", changed, err)
	}
	if got, _ := d.ProjectSetup(ctx, p.ID); !got.UpdatedAt.Equal(edited) {
		t.Errorf("the recipe was last changed at %s, want %s", got.UpdatedAt, edited)
	}

	other := `{"version":1,"folders":[],"copy":[]}`
	changed, err = d.SetProjectSetup(ctx, p.ID, []byte(other), edited.Add(2*time.Hour))
	if err != nil || !changed {
		t.Errorf("another recipe: %v, %v, want a change", changed, err)
	}
	if got, _ := d.ProjectSetup(ctx, p.ID); string(got.Recipe) != other || !got.UpdatedAt.Equal(edited.Add(2*time.Hour)) {
		t.Errorf("the recipe reads %+v", got)
	}
}

func TestAForgottenRecipeIsGone(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	if deleted, err := d.DeleteProjectSetup(ctx, p.ID); err != nil || deleted {
		t.Errorf("forgetting a recipe that is not stored: %v, %v, want nothing deleted", deleted, err)
	}
	if _, err := d.SetProjectSetup(ctx, p.ID, []byte(recipeText), edited); err != nil {
		t.Fatal(err)
	}
	if deleted, err := d.DeleteProjectSetup(ctx, p.ID); err != nil || !deleted {
		t.Errorf("forgetting a stored recipe: %v, %v, want it deleted", deleted, err)
	}
	if _, err := d.ProjectSetup(ctx, p.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("after forgetting: %v, want ErrNotFound", err)
	}
}

func TestTheRecipeOfARemovedProjectGoesWithIt(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	if _, err := d.SetProjectSetup(ctx, p.ID, []byte(recipeText), edited); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ProjectSetup(ctx, p.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the recipe of a removed project: %v, want ErrNotFound", err)
	}
	// A recipe belongs to a project that exists.
	if _, err := d.SetProjectSetup(ctx, p.ID+7, []byte(recipeText), edited); err == nil {
		t.Error("a recipe was stored for a project that does not exist")
	}
}

func TestADatabaseFromBeforeRecipesKeepsItsRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")
	ctx := context.Background()
	old, err := open(path, migrations[:4])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.CreateProject(ctx, widgets()); err != nil {
		t.Fatal(err)
	}
	if _, err := old.StoreSessions(ctx, []SeenSession{seen(1, "a", "cart", worked)}, worked); err != nil {
		t.Fatal(err)
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	if version, err := d.SchemaVersion(); err != nil || version != len(migrations) {
		t.Errorf("the schema is at step %d, %v, want %d", version, err, len(migrations))
	}
	if left := sessionsOf(t, d, 1, 0); len(left) != 1 {
		t.Errorf("%d sessions are left after the update, want 1", len(left))
	}
	if _, err := d.ProjectSetup(ctx, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("the recipe of a project from before recipes: %v, want ErrNotFound", err)
	}
	if changed, err := d.SetProjectSetup(ctx, 1, []byte(recipeText), edited); err != nil || !changed {
		t.Errorf("storing a recipe in the updated database: %v, %v", changed, err)
	}
}
