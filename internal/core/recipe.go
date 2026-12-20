package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/git"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/status"
	"github.com/mika-rafie/alamino/internal/survey"
)

// ProjectRecipe is the setup recipe of a project, as the command prints it
// and the window draws it.
type ProjectRecipe struct {
	// Project is the name of the project.
	Project string        `json:"project"`
	Recipe  recipe.Recipe `json:"recipe"`
	// Proposed says nobody changed the recipe: it is the one the program
	// proposes from the repository as it was last read, and it follows the
	// repository.
	Proposed bool `json:"proposed"`
	// Commit is the commit of the default branch a proposed recipe was read
	// from. It is empty for a recipe a person changed.
	Commit string `json:"commit"`
	// UpdatedAt is when a person last changed the recipe, and nil for a
	// proposed one.
	UpdatedAt *time.Time `json:"updatedAt"`
	// NotInCheckout is the files to copy that are not files of the checkout
	// now.
	NotInCheckout []string `json:"notInCheckout"`
	// Fingerprint names the recipe exactly as it is given here. Confirming
	// takes it, so that a recipe that changed since it was shown is not
	// confirmed in the place of the one that was read.
	Fingerprint string `json:"fingerprint"`
	// ConfirmedAt is when a person confirmed the recipe as it is, and nil
	// for a recipe nobody confirmed since its last change.
	ConfirmedAt *time.Time `json:"confirmedAt"`
	// Status is where the recipe stands and what can be done with it, each
	// control enabled or disabled with its reason.
	Status status.RecipeStatus `json:"status"`
	// Check is the last check of the recipe as it is, and nil when it was
	// not checked since it was last changed.
	Check *RecipeCheck `json:"check"`
}

// RecipeNotice is what a person is told before they confirm a recipe. Both
// programs show it, word for word, where the confirmation is asked.
var RecipeNotice = []string{
	"Confirming lets alamino run the commands of this recipe with a shell, as you, in working trees of the project that it makes under its own folder.",
	"The files it copies there from your checkout can hold secrets, and whatever works in such a tree can read them.",
	"That is the commands of the recipe, when you ask for a check or a measurement or start a task, and the tests the quality tools run while they measure.",
	"It is also the agents of the roles of a started task, which run with their permission checks bypassed: the same exposure as an agent working in your own checkout.",
	"A change to the recipe asks for the confirmation again.",
}

// CopyCandidate is a file of a checkout that a recipe could copy.
type CopyCandidate struct {
	// Path is the slash path of the file from the top of the checkout.
	Path string `json:"path"`
	// InRecipe says the recipe of the project copies the file already.
	InRecipe bool `json:"inRecipe"`
}

// CopyCandidates is the files of a checkout that a recipe could copy: the
// ones git ignores there, which a fresh working tree therefore lacks.
type CopyCandidates struct {
	Project string          `json:"project"`
	Files   []CopyCandidate `json:"files"`
	// More is how many more there are than are listed.
	More int `json:"more"`
}

// candidatesListed is how many files a listing of candidates holds. A
// checkout with more of them than this ignores what it builds file by file,
// and the listing is then no help in finding the two or three that matter.
const candidatesListed = 200

// systemFiles is the files a system leaves in every folder it shows. Git is
// told to ignore them, and no working tree needs one.
var systemFiles = []string{".DS_Store", "Thumbs.db", "desktop.ini"}

// Recipe returns the setup recipe of a project: the one a person left, or,
// while nobody changed it, the one the program proposes.
func (c *Core) Recipe(ctx context.Context, project string) (ProjectRecipe, error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return ProjectRecipe{}, err
	}
	return c.recipeOf(ctx, row)
}

// ProposedRecipe returns the recipe the program proposes for a project from
// its repository as it was last read, whatever a person made of it since.
func (c *Core) ProposedRecipe(ctx context.Context, project string) (ProjectRecipe, error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return ProjectRecipe{}, err
	}
	return c.proposedRecipe(ctx, row)
}

// SetRecipe stores a recipe as the one of a project, in place of what it had.
// The recipe is the person's from then on and no longer follows the
// repository. Nothing of it is run.
func (c *Core) SetRecipe(ctx context.Context, project string, r recipe.Recipe) (ProjectRecipe, error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return ProjectRecipe{}, err
	}
	return c.storeRecipe(ctx, row, r)
}

// EditRecipe changes a part of the recipe of a project and leaves the rest
// as it was. A change to a proposed recipe makes the whole of it the
// person's.
func (c *Core) EditRecipe(ctx context.Context, project string, edit recipe.Edit) (ProjectRecipe, error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return ProjectRecipe{}, err
	}
	current, err := c.recipeOf(ctx, row)
	if err != nil {
		return ProjectRecipe{}, err
	}
	changed, err := current.Recipe.With(edit)
	if err != nil {
		return ProjectRecipe{}, err
	}
	return c.storeRecipe(ctx, row, changed)
}

// ResetRecipe forgets the recipe a person left for a project, so that the
// project has the proposed one again.
func (c *Core) ResetRecipe(ctx context.Context, project string) (ProjectRecipe, error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return ProjectRecipe{}, err
	}
	// The proposal is made first: a project that can be given none keeps the
	// recipe it has.
	proposed, err := c.proposedRecipe(ctx, row)
	if err != nil {
		return ProjectRecipe{}, err
	}
	if _, err := c.db.DeleteProjectSetup(ctx, row.ID); err != nil {
		return ProjectRecipe{}, err
	}
	return proposed, nil
}

// ConfirmRecipe records that a person read the recipe of a project and lets
// it be run as it is. shown is the fingerprint of the recipe they were
// shown: a recipe that changed since is not confirmed, and they are sent
// back to read it.
//
// A proposed recipe that is confirmed becomes the person's, as it was shown,
// and no longer follows the repository: what was confirmed is what is run.
func (c *Core) ConfirmRecipe(ctx context.Context, project, shown string) (ProjectRecipe, error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return ProjectRecipe{}, err
	}
	current, err := c.recipeOf(ctx, row)
	if err != nil {
		return ProjectRecipe{}, err
	}
	if err := recipeAllows(current, status.ConfirmRecipe); err != nil {
		return ProjectRecipe{}, err
	}
	if shown != current.Fingerprint {
		return ProjectRecipe{}, fmt.Errorf("the recipe of %s is not the one that was shown: it changed since, or the fingerprint was mistyped. Read it again before you confirm it", row.Name)
	}
	text, err := json.Marshal(current.Recipe)
	if err != nil {
		return ProjectRecipe{}, fmt.Errorf("confirm the recipe: %w", err)
	}
	confirmed, err := c.db.ConfirmProjectSetup(ctx, row.ID, text, c.now())
	if err != nil {
		return ProjectRecipe{}, err
	}
	if !confirmed {
		return ProjectRecipe{}, fmt.Errorf("the recipe of %s changed while it was being confirmed: read it again before you confirm it", row.Name)
	}
	return c.recipeOf(ctx, row)
}

// recipeStatus is the status of a recipe from what is recorded of it and
// whether a check of it runs now.
func recipeStatus(r recipe.Recipe, confirmed bool, checking status.Checking) status.RecipeStatus {
	return status.OfRecipe(status.RecipeFacts{Confirmed: confirmed, Empty: r.Empty(), Checking: checking})
}

// recipeAllows returns the refusal of an action on a recipe whose control is
// disabled, and nil for one that can be done.
func recipeAllows(r ProjectRecipe, action status.Action) error {
	control, known := r.Status.Control(action)
	if !known {
		return fmt.Errorf("a recipe has no action %q", action)
	}
	if !control.Enabled {
		return &Refusal{Subject: "the recipe of " + r.Project, Control: control}
	}
	return nil
}

// CopyCandidates lists the files of the checkout of a project that git
// ignores there. They are what a fresh working tree lacks, and among them
// are the ones a recipe copies: a settings file, a list of roles.
//
// Only the names are read. A folder that is ignored as a whole is not looked
// into, so what is installed or built there is not listed file by file.
func (c *Core) CopyCandidates(ctx context.Context, project string) (CopyCandidates, error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return CopyCandidates{}, err
	}
	copied, err := c.storedRecipe(ctx, row)
	if err != nil {
		return CopyCandidates{}, err
	}
	ignored, err := ignoredFiles(ctx, row)
	if err != nil {
		return CopyCandidates{}, err
	}

	candidates := CopyCandidates{Project: row.Name, Files: []CopyCandidate{}}
	for _, file := range ignored {
		if len(candidates.Files) == candidatesListed {
			candidates.More++
			continue
		}
		in := copied != nil && slices.Contains(copied.Recipe.Copy, file)
		candidates.Files = append(candidates.Files, CopyCandidate{Path: file, InRecipe: in})
	}
	return candidates, nil
}

// ignoredFiles asks git which files of a checkout it ignores. The command
// reads the index and the folders and takes no lock, and it is kept from
// starting the watcher of the file system, which would write into the git
// folder.
func ignoredFiles(ctx context.Context, row db.Project) ([]string, error) {
	// A checkout that was moved away leaves a folder that may sit inside
	// another repository, and git would answer for that one.
	root, err := git.FindMainRepoRoot(row.Checkout)
	if err != nil {
		return nil, fmt.Errorf("the checkout of %s at %s is no longer a git repository", row.Name, row.Checkout)
	}
	here, hereErr := os.Stat(root)
	there, thereErr := os.Stat(row.Checkout)
	if hereErr != nil || thereErr != nil || !os.SameFile(here, there) {
		return nil, fmt.Errorf("the checkout of %s at %s is no longer the top of a git repository", row.Name, row.Checkout)
	}

	listed, err := git.RunRaw(ctx, row.Checkout, "-c", "core.fsmonitor=false",
		"ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z")
	if err != nil {
		return nil, fmt.Errorf("the checkout of %s cannot be read: %w", row.Name, err)
	}
	var files []string
	for _, entry := range strings.Split(string(listed), "\x00") {
		// A folder ignored as a whole ends with a slash.
		if entry == "" || strings.HasSuffix(entry, "/") || slices.Contains(systemFiles, path.Base(entry)) {
			continue
		}
		// What a recipe could not name is not offered to it.
		file, err := recipe.CheckedCopy(entry)
		if err != nil || !isFile(row.Checkout, file) {
			continue
		}
		files = append(files, file)
	}
	slices.Sort(files)
	return files, nil
}

// isFile reports whether a path from the top of a checkout is a file there.
// A link to a file counts, because it is the file it points to that a recipe
// copies.
func isFile(checkout, file string) bool {
	info, err := os.Stat(filepath.Join(checkout, filepath.FromSlash(file)))
	return err == nil && info.Mode().IsRegular()
}

// ReadRecipe reads a recipe from the JSON a program prints a project's
// recipe as, so that a person can write one in a file, starting from the one
// that was shown.
func ReadRecipe(text []byte) (recipe.Recipe, error) {
	// The fields of a ProjectRecipe, with the recipe as something that can
	// be missing.
	var written struct {
		ProjectRecipe
		Recipe *recipe.Recipe `json:"recipe"`
	}
	decoder := json.NewDecoder(bytes.NewReader(text))
	// A name that is not one of a recipe is a slip of the hand, and what was
	// written under it would be lost without a word.
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&written); err != nil {
		return recipe.Recipe{}, fmt.Errorf("this is not a recipe as it is printed in JSON: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return recipe.Recipe{}, errors.New("this is not a recipe as it is printed in JSON: something follows it")
	}
	if written.Recipe == nil {
		return recipe.Recipe{}, errors.New(`this is not a recipe as it is printed in JSON: it has no "recipe"`)
	}
	if v := written.Recipe.Version; v != 0 && v != recipe.Version {
		return recipe.Recipe{}, fmt.Errorf("the recipe is written as version %d, and this program reads version %d", v, recipe.Version)
	}
	return recipe.Checked(*written.Recipe)
}

// recipeOf returns the recipe a project has: the stored one, or the proposed
// one when none is stored.
func (c *Core) recipeOf(ctx context.Context, row db.Project) (ProjectRecipe, error) {
	stored, err := c.storedRecipe(ctx, row)
	if err != nil {
		return ProjectRecipe{}, err
	}
	if stored != nil {
		return *stored, nil
	}
	return c.proposedRecipe(ctx, row)
}

// storedRecipe returns the recipe a person left for a project, or nil when
// nobody changed it. A recipe stored in a shape this program does not read
// counts as none.
func (c *Core) storedRecipe(ctx context.Context, row db.Project) (*ProjectRecipe, error) {
	setup, err := c.db.ProjectSetup(ctx, row.ID)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	read, ok, err := recipe.Stored(setup.Recipe)
	if err != nil {
		return nil, fmt.Errorf("project %s: %w", row.Name, &unreadableError{err})
	}
	if !ok {
		return nil, nil
	}
	view := c.recipeView(row, read, !setup.ConfirmedAt.IsZero())
	view.UpdatedAt = moment(setup.UpdatedAt)
	view.ConfirmedAt = moment(setup.ConfirmedAt)
	view.Check = c.checkOf(row.ID, setup.Check, setup.CheckedAt)
	return &view, nil
}

// unreadableError is a text a project stored that this program cannot
// read, such as a recipe that is not one, as against a failure to read the
// database.
type unreadableError struct{ err error }

func (e *unreadableError) Error() string { return e.err.Error() }
func (e *unreadableError) Unwrap() error { return e.err }

// proposedRecipe makes the recipe the program proposes for a project, from
// the stored survey and the files of the commit that was surveyed.
func (c *Core) proposedRecipe(ctx context.Context, row db.Project) (ProjectRecipe, error) {
	read, ok, err := survey.Stored(row.Survey)
	if err != nil {
		return ProjectRecipe{}, fmt.Errorf("project %s: %w", row.Name, err)
	}
	if !ok {
		return ProjectRecipe{}, fmt.Errorf("the repository of %s has not been read yet, so no recipe can be proposed for it: refresh the project", row.Name)
	}
	files, err := c.cloneOf(row.ID).Files(ctx, read.Commit)
	if err != nil {
		return ProjectRecipe{}, fmt.Errorf("the repository of %s cannot be read as it was surveyed, so no recipe can be proposed for it: refresh the project: %w", row.Name, err)
	}
	proposed, err := recipe.Checked(recipe.Propose(files, read))
	if err != nil {
		return ProjectRecipe{}, fmt.Errorf("the recipe proposed for %s: %w", row.Name, err)
	}
	view := c.recipeView(row, proposed, false)
	view.Proposed = true
	view.Commit = read.Commit
	return view, nil
}

// storeRecipe stores a recipe as the person's and returns it as it is
// stored.
func (c *Core) storeRecipe(ctx context.Context, row db.Project, r recipe.Recipe) (ProjectRecipe, error) {
	checked, err := recipe.Checked(r)
	if err != nil {
		return ProjectRecipe{}, err
	}
	text, err := json.Marshal(checked)
	if err != nil {
		return ProjectRecipe{}, fmt.Errorf("store the recipe: %w", err)
	}
	if _, err := c.db.SetProjectSetup(ctx, row.ID, text, c.now()); err != nil {
		return ProjectRecipe{}, err
	}
	stored, err := c.storedRecipe(ctx, row)
	if err != nil {
		return ProjectRecipe{}, err
	}
	if stored == nil {
		return ProjectRecipe{}, fmt.Errorf("the recipe of %s was reset while it was being changed", row.Name)
	}
	return *stored, nil
}

func (c *Core) recipeView(row db.Project, r recipe.Recipe, confirmed bool) ProjectRecipe {
	view := ProjectRecipe{
		Project: row.Name, Recipe: r, NotInCheckout: []string{}, Fingerprint: recipe.Fingerprint(r),
		Status: recipeStatus(r, confirmed, c.checkingOf(row.ID)),
	}
	for _, file := range r.Copy {
		if !isFile(row.Checkout, file) {
			view.NotInCheckout = append(view.NotInCheckout, file)
		}
	}
	return view
}
