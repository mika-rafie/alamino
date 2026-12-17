package recipe

import (
	"cmp"
	"io/fs"
	"path"
	"slices"
	"unicode/utf8"

	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/survey"
)

// maxManifestSize bounds a manifest that is read for a proposal.
const maxManifestSize = 1 << 20

// Propose returns the recipe a project is given before a person has said
// anything: a folder for each unit of its survey, with the commands of the
// tool whose lockfile is in the folder.
//
// Where a CI workflow of the project runs a plain command of that tool in
// that folder, the command of the workflow is proposed in place of the one
// the tool would be given, because it is what the project is known to pass.
//
// No file to copy is proposed: which of them a test needs is the person's to
// say. The files are those of one commit, and the proposal is the same each
// time for the same commit.
func Propose(files fs.FS, s survey.Survey) Recipe {
	ran := runLines(files, s.Workflows)
	folders := map[string]*Folder{}
	for _, unit := range s.Units {
		language, known := lang.ByID(unit.Language)
		if !known {
			continue
		}
		where := path.Clean(unit.Path)
		if _, err := checkedPath(where); err != nil {
			continue
		}
		folder := folders[where]
		if folder == nil {
			if len(folders) == MaxFolders {
				continue
			}
			folder = &Folder{Path: where, Install: []string{}, Test: []string{}, Lint: []string{}}
			folders[where] = folder
		}
		tool, found := lang.ToolOf(language.Ecosystem, func(file string) bool { return isFile(files, path.Join(where, file)) })
		if !found {
			// The folder is listed with nothing, for the person to fill.
			continue
		}
		commands := tool.Commands(manifestOf(files, unit))
		for step, taken := range fromWorkflows(ran, where, tool) {
			commands[step] = taken
		}
		for _, step := range lang.Steps() {
			list := folder.list(step)
			for _, command := range commands[step] {
				if !slices.Contains(*list, command) && len(*list) < MaxCommands {
					*list = append(*list, command)
				}
			}
		}
	}

	proposed := Recipe{Version: Version, Folders: []Folder{}, Copy: []string{}}
	for _, folder := range folders {
		proposed.Folders = append(proposed.Folders, *folder)
	}
	slices.SortFunc(proposed.Folders, func(a, b Folder) int { return cmp.Compare(a.Path, b.Path) })
	return proposed
}

// fromWorkflows returns, step by step, the commands of a tool that the
// workflows run in a folder, each once and in the order they are run.
func fromWorkflows(ran []line, folder string, tool lang.Tool) map[lang.Step][]string {
	taken := map[lang.Step][]string{}
	for _, l := range ran {
		if l.folder != folder {
			continue
		}
		step, known := tool.StepOf(l.words)
		text := l.text()
		if !known || utf8.RuneCountInString(text) > MaxCommandLength || slices.Contains(taken[step], text) {
			continue
		}
		taken[step] = append(taken[step], text)
	}
	return taken
}

// manifestOf returns the packages a unit depends on and the scripts its
// manifest defines. A manifest that cannot be read gives none, and the
// survey has said so already.
func manifestOf(files fs.FS, unit survey.Unit) (dependencies, scripts []string) {
	manifest, known := lang.ManifestNamed(path.Base(unit.Manifest))
	if !known {
		return nil, nil
	}
	info, err := fs.Stat(files, unit.Manifest)
	if err != nil || info.IsDir() || info.Size() > maxManifestSize {
		return nil, nil
	}
	content, err := fs.ReadFile(files, unit.Manifest)
	if err != nil {
		return nil, nil
	}
	dependencies, _ = manifest.Dependencies(content)
	scripts, _ = manifest.Scripts(content)
	return dependencies, scripts
}

func isFile(files fs.FS, name string) bool {
	info, err := fs.Stat(files, name)
	return err == nil && info.Mode().IsRegular()
}
