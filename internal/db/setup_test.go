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

const (
	otherRecipe = `{"version":1,"folders":[],"copy":[]}`
	checkText   = `{"passed":true,"commands":[]}`
)

func setupOf(t *testing.T, d *DB, projectID int64) ProjectSetup {
	t.Helper()
	setup, err := d.ProjectSetup(context.Background(), projectID)
	if err != nil {
		t.Fatalf("ProjectSetup: %v", err)
	}
	return setup
}

func TestARecipeIsConfirmedOnlyAsItIsStored(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()

	// A project with no stored recipe is given the one that is confirmed.
	if confirmed, err := d.ConfirmProjectSetup(ctx, p.ID, []byte(recipeText), edited); err != nil || !confirmed {
		t.Fatalf("confirming the first recipe: %v, %v", confirmed, err)
	}
	if got := setupOf(t, d, p.ID); string(got.Recipe) != recipeText || !got.UpdatedAt.Equal(edited) || !got.ConfirmedAt.Equal(edited) || !got.CheckedAt.IsZero() || len(got.Check) != 0 {
		t.Errorf("the confirmed recipe reads %+v", got)
	}
	// Confirmed already: the moment it was confirmed stays.
	if confirmed, err := d.ConfirmProjectSetup(ctx, p.ID, []byte(recipeText), edited.Add(time.Hour)); err != nil || confirmed {
		t.Errorf("confirming it again: %v, %v, want nothing done", confirmed, err)
	}
	if got := setupOf(t, d, p.ID); !got.ConfirmedAt.Equal(edited) {
		t.Errorf("confirmed at %s, want %s", got.ConfirmedAt, edited)
	}

	// Another recipe than the stored one is not confirmed and not stored.
	if _, err := d.SetProjectSetup(ctx, p.ID, []byte(otherRecipe), edited.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if confirmed, err := d.ConfirmProjectSetup(ctx, p.ID, []byte(recipeText), edited.Add(3*time.Hour)); err != nil || confirmed {
		t.Errorf("confirming a recipe that is not the stored one: %v, %v, want nothing done", confirmed, err)
	}
	if got := setupOf(t, d, p.ID); string(got.Recipe) != otherRecipe || !got.ConfirmedAt.IsZero() {
		t.Errorf("after that the recipe reads %+v, want the stored one, not confirmed", got)
	}
	if confirmed, err := d.ConfirmProjectSetup(ctx, p.ID, []byte(otherRecipe), edited.Add(3*time.Hour)); err != nil || !confirmed {
		t.Errorf("confirming the stored recipe: %v, %v", confirmed, err)
	}
	if got := setupOf(t, d, p.ID); !got.UpdatedAt.Equal(edited.Add(2*time.Hour)) || !got.ConfirmedAt.Equal(edited.Add(3*time.Hour)) {
		t.Errorf("the recipe was changed at %s and confirmed at %s", got.UpdatedAt, got.ConfirmedAt)
	}
	if _, err := d.ConfirmProjectSetup(ctx, p.ID+7, []byte(recipeText), edited); err == nil {
		t.Error("a recipe was confirmed for a project that does not exist")
	}
}

func TestAChangeOfARecipeTakesItsConfirmationAndItsCheck(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	if _, err := d.ConfirmProjectSetup(ctx, p.ID, []byte(recipeText), edited); err != nil {
		t.Fatal(err)
	}
	if stored, err := d.SetProjectCheck(ctx, p.ID, []byte(recipeText), []byte(checkText), edited.Add(time.Minute)); err != nil || !stored {
		t.Fatalf("storing a check: %v, %v", stored, err)
	}
	if got := setupOf(t, d, p.ID); string(got.Check) != checkText || !got.CheckedAt.Equal(edited.Add(time.Minute)) {
		t.Errorf("the check reads %+v", got)
	}

	// The same recipe stored again is no change, and keeps both.
	if changed, err := d.SetProjectSetup(ctx, p.ID, []byte(recipeText), edited.Add(time.Hour)); err != nil || changed {
		t.Errorf("the same recipe again: %v, %v", changed, err)
	}
	if got := setupOf(t, d, p.ID); got.ConfirmedAt.IsZero() || got.CheckedAt.IsZero() {
		t.Errorf("storing the same recipe took the confirmation or the check: %+v", got)
	}

	if _, err := d.SetProjectSetup(ctx, p.ID, []byte(otherRecipe), edited.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := setupOf(t, d, p.ID); !got.ConfirmedAt.IsZero() || !got.CheckedAt.IsZero() || len(got.Check) != 0 {
		t.Errorf("a changed recipe is still confirmed or checked: %+v", got)
	}
}

func TestACheckIsStoredOnlyForTheConfirmedRecipeItRan(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	check := func() bool {
		t.Helper()
		stored, err := d.SetProjectCheck(ctx, p.ID, []byte(recipeText), []byte(checkText), edited)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	if check() {
		t.Error("a check was stored for a project with no stored recipe")
	}
	if _, err := d.SetProjectSetup(ctx, p.ID, []byte(recipeText), edited); err != nil {
		t.Fatal(err)
	}
	if check() {
		t.Error("a check was stored for a recipe nobody confirmed")
	}
	if _, err := d.ConfirmProjectSetup(ctx, p.ID, []byte(recipeText), edited); err != nil {
		t.Fatal(err)
	}
	// The recipe is changed and confirmed again while the check runs.
	if _, err := d.SetProjectSetup(ctx, p.ID, []byte(otherRecipe), edited); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ConfirmProjectSetup(ctx, p.ID, []byte(otherRecipe), edited); err != nil {
		t.Fatal(err)
	}
	if check() {
		t.Error("the check of a recipe was stored for the one that took its place")
	}
	if got := setupOf(t, d, p.ID); !got.CheckedAt.IsZero() || len(got.Check) != 0 {
		t.Errorf("the recipe reads %+v, want no check", got)
	}
}

func TestADatabaseFromBeforeConfirmationsKeepsItsRecipesUnconfirmed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")
	ctx := context.Background()
	old, err := open(path, migrations[:5])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.CreateProject(ctx, widgets()); err != nil {
		t.Fatal(err)
	}
	// The statement the step before this one stored a recipe with.
	if _, err := old.sql.ExecContext(ctx, `INSERT INTO project_setup (project_id, recipe, updated_at) VALUES (1, ?1, ?2)`, recipeText, timeText(edited)); err != nil {
		t.Fatal(err)
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	if got := setupOf(t, d, 1); string(got.Recipe) != recipeText || !got.UpdatedAt.Equal(edited) || !got.ConfirmedAt.IsZero() || !got.CheckedAt.IsZero() || len(got.Check) != 0 {
		t.Errorf("the recipe from before reads %+v, want it kept and not confirmed", got)
	}
	if confirmed, err := d.ConfirmProjectSetup(ctx, 1, []byte(recipeText), edited.Add(time.Hour)); err != nil || !confirmed {
		t.Errorf("confirming it in the updated database: %v, %v", confirmed, err)
	}
}
