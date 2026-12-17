// Package recipe is the setup recipe of a project: how a fresh working tree
// of it is made ready, tested and linted, folder by folder, and which files
// git does not track are copied into it from the person's checkout.
//
// A recipe is proposed from the lockfiles and the CI workflows of a project,
// and it is the person's from then on: they change it as they see fit. The
// package reads files and runs nothing.
package recipe

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mika-rafie/alamino/internal/lang"
)

// Version is the shape of a stored recipe. A stored recipe with another
// number was written by another reading of what a recipe is, and is not
// taken for one.
const Version = 1

// The most a recipe holds. A recipe is written by a person or proposed from
// a handful of files, and one far beyond these is not a recipe.
const (
	MaxFolders       = 64
	MaxCommands      = 32
	MaxCommandLength = 2000
	MaxCopies        = 64
	maxPathLength    = 1024
)

// Recipe is how a fresh working tree of a project is made ready.
type Recipe struct {
	Version int `json:"version"`
	// Folders are the parts of the project that are installed and tested by
	// themselves, in the order of their paths.
	Folders []Folder `json:"folders"`
	// Copy is the files that are copied from the person's checkout into a
	// working tree. Each is an exact path from the top of the repository,
	// and never a pattern.
	Copy []string `json:"copy"`
}

// Folder is the commands of one folder. Each command is one line for a
// shell, run in the folder.
type Folder struct {
	// Path is the folder from the top of the repository, with slashes, and
	// "." for the top.
	Path    string   `json:"path"`
	Install []string `json:"install"`
	Test    []string `json:"test"`
	Lint    []string `json:"lint"`
}

// Commands returns the commands of a step.
func (f Folder) Commands(step lang.Step) []string {
	switch step {
	case lang.StepInstall:
		return f.Install
	case lang.StepTest:
		return f.Test
	case lang.StepLint:
		return f.Lint
	}
	return nil
}

func (f *Folder) list(step lang.Step) *[]string {
	switch step {
	case lang.StepInstall:
		return &f.Install
	case lang.StepTest:
		return &f.Test
	default:
		return &f.Lint
	}
}

// Empty reports whether the recipe says nothing: no command and no file.
func (r Recipe) Empty() bool {
	if len(r.Copy) > 0 {
		return false
	}
	for _, folder := range r.Folders {
		if len(folder.Install)+len(folder.Test)+len(folder.Lint) > 0 {
			return false
		}
	}
	return true
}

// Checked returns the recipe as it is stored: its folders in the order of
// their paths, each path written one way, each command trimmed, its files in
// order and each once. It refuses what cannot be a recipe, in a sentence a
// person can act on.
func Checked(r Recipe) (Recipe, error) {
	checked := Recipe{Version: Version, Folders: []Folder{}, Copy: []string{}}
	if len(r.Folders) > MaxFolders {
		return Recipe{}, fmt.Errorf("the recipe has %d folders, and %d is the most", len(r.Folders), MaxFolders)
	}
	seen := map[string]bool{}
	for _, folder := range r.Folders {
		where, err := checkedPath(folder.Path)
		if err != nil {
			return Recipe{}, fmt.Errorf("the folder %q: %w", folder.Path, err)
		}
		if seen[where] {
			return Recipe{}, fmt.Errorf("the folder %s is in the recipe twice", where)
		}
		seen[where] = true
		kept := Folder{Path: where}
		for _, step := range lang.Steps() {
			commands, err := checkedCommands(folder.Commands(step))
			if err != nil {
				return Recipe{}, fmt.Errorf("the %s commands of %s: %w", step, where, err)
			}
			*kept.list(step) = commands
		}
		checked.Folders = append(checked.Folders, kept)
	}
	slices.SortFunc(checked.Folders, func(a, b Folder) int { return cmp.Compare(a.Path, b.Path) })

	for _, file := range r.Copy {
		where, err := CheckedCopy(file)
		if err != nil {
			return Recipe{}, fmt.Errorf("the file to copy %q: %w", file, err)
		}
		checked.Copy = append(checked.Copy, where)
	}
	slices.Sort(checked.Copy)
	checked.Copy = slices.Compact(checked.Copy)
	if len(checked.Copy) > MaxCopies {
		return Recipe{}, fmt.Errorf("the recipe copies %d files, and %d is the most", len(checked.Copy), MaxCopies)
	}
	return checked, nil
}

func checkedCommands(commands []string) ([]string, error) {
	checked := []string{}
	for _, command := range commands {
		command = strings.TrimSpace(command)
		switch {
		case command == "":
			continue
		case !utf8.ValidString(command):
			return nil, errors.New("a command is not valid text")
		case strings.ContainsFunc(command, unicode.IsControl):
			return nil, fmt.Errorf("the command %q holds a line break or another control character: a command is one line", command)
		case utf8.RuneCountInString(command) > MaxCommandLength:
			return nil, fmt.Errorf("a command is %d characters long, and %d is the most", utf8.RuneCountInString(command), MaxCommandLength)
		}
		checked = append(checked, command)
	}
	if len(checked) > MaxCommands {
		return nil, fmt.Errorf("there are %d of them, and %d is the most", len(checked), MaxCommands)
	}
	return checked, nil
}

// checkedPath returns a path from the top of a repository, written one way,
// and refuses one that is no such path.
func checkedPath(written string) (string, error) {
	switch {
	case written == "":
		return "", errors.New("it is empty: the top of the repository is written as a dot")
	case !utf8.ValidString(written):
		return "", errors.New("it is not valid text")
	case strings.ContainsFunc(written, unicode.IsControl):
		return "", errors.New("it holds a control character")
	case len(written) > maxPathLength:
		return "", fmt.Errorf("it is %d bytes long, and %d is the most", len(written), maxPathLength)
	case strings.Contains(written, `\`):
		return "", errors.New("it holds a backslash: write the path with slashes, from the top of the repository")
	case strings.HasPrefix(written, "/") || (len(written) > 1 && written[1] == ':'):
		return "", errors.New("it starts at the top of a disk: write the path from the top of the repository")
	}
	cleaned := path.Clean(written)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", errors.New("it leads out of the repository")
	}
	for _, part := range strings.Split(cleaned, "/") {
		// The name of git's own folder, however a file system that ignores
		// case would spell it.
		if strings.EqualFold(part, ".git") {
			return "", errors.New("it is in a folder of git itself")
		}
	}
	return cleaned, nil
}

// CheckedCopy returns the path of a file to copy, written one way, and
// refuses what cannot be one: a pattern, a path out of the repository, a
// file of git itself.
func CheckedCopy(written string) (string, error) {
	if strings.ContainsAny(written, "*?[") {
		return "", errors.New("it holds a character of a pattern: a recipe names each file by its exact path")
	}
	cleaned, err := checkedPath(written)
	if err != nil {
		return "", err
	}
	if cleaned == "." {
		return "", errors.New("it is the repository itself, and a recipe copies files")
	}
	return cleaned, nil
}

// Stored reads a recipe back from the JSON it was stored as. It reports
// false when there is none, and when it was stored in another shape.
func Stored(text []byte) (Recipe, bool, error) {
	if len(text) == 0 {
		return Recipe{}, false, nil
	}
	var r Recipe
	if err := json.Unmarshal(text, &r); err != nil {
		return Recipe{}, false, fmt.Errorf("the stored recipe is not a recipe: %w", err)
	}
	if r.Version != Version {
		return Recipe{}, false, nil
	}
	checked, err := Checked(r)
	if err != nil {
		return Recipe{}, false, fmt.Errorf("the stored recipe is not a recipe: %w", err)
	}
	return checked, true, nil
}

// fingerprintLength is how many characters a fingerprint has: 64 bits,
// which is short enough to type and far too long to hit by trying.
const fingerprintLength = 16

// Fingerprint names a recipe by everything it holds: two recipes with one
// fingerprint are the same commands in the same folders and the same files.
// A person confirms a recipe by the fingerprint of the one they were shown,
// so that another recipe is never confirmed in its place.
//
// It is the fingerprint of the recipe as it is stored, so give it a recipe
// Checked returned.
func Fingerprint(r Recipe) string {
	text, err := json.Marshal(r)
	if err != nil {
		// A recipe is lists of texts, which always have a JSON form.
		panic(fmt.Sprintf("recipe: a recipe has no JSON form: %v", err))
	}
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])[:fingerprintLength]
}

// Edit is a change a person makes to a recipe, part by part.
type Edit struct {
	// Folder is the folder whose commands are changed, or empty for none. A
	// folder the recipe does not have yet is added.
	Folder string
	// Steps holds the new commands of each step that is changed. A step that
	// is not in it keeps its commands, and one with no command loses them.
	Steps map[lang.Step][]string
	// DropFolders are the folders that leave the recipe.
	DropFolders []string
	// Copy replaces the files to copy when SetCopy is true.
	Copy    []string
	SetCopy bool
}

// With returns the recipe with a change made to it, as it is stored.
func (r Recipe) With(edit Edit) (Recipe, error) {
	changed := Recipe{Version: Version, Copy: slices.Clone(r.Copy)}
	for _, folder := range r.Folders {
		changed.Folders = append(changed.Folders, Folder{
			Path: folder.Path, Install: slices.Clone(folder.Install), Test: slices.Clone(folder.Test), Lint: slices.Clone(folder.Lint),
		})
	}

	for _, dropped := range edit.DropFolders {
		where, err := checkedPath(dropped)
		if err != nil {
			return Recipe{}, fmt.Errorf("the folder %q: %w", dropped, err)
		}
		at := slices.IndexFunc(changed.Folders, func(f Folder) bool { return f.Path == where })
		if at < 0 {
			return Recipe{}, fmt.Errorf("the recipe has no folder %s to take out", where)
		}
		changed.Folders = slices.Delete(changed.Folders, at, at+1)
	}

	switch {
	case edit.Folder != "":
		where, err := checkedPath(edit.Folder)
		if err != nil {
			return Recipe{}, fmt.Errorf("the folder %q: %w", edit.Folder, err)
		}
		at := slices.IndexFunc(changed.Folders, func(f Folder) bool { return f.Path == where })
		if at < 0 {
			changed.Folders = append(changed.Folders, Folder{Path: where})
			at = len(changed.Folders) - 1
		}
		for step, commands := range edit.Steps {
			*changed.Folders[at].list(step) = slices.Clone(commands)
		}
	case len(edit.Steps) > 0:
		return Recipe{}, errors.New("commands were given with no folder to give them to")
	}

	if edit.SetCopy {
		// No file at all is said with an empty text, as no command is.
		changed.Copy = slices.DeleteFunc(slices.Clone(edit.Copy), func(file string) bool { return strings.TrimSpace(file) == "" })
	}
	return Checked(changed)
}
