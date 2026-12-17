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
		where, err := checkedCopy(file)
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

func checkedCopy(written string) (string, error) {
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
