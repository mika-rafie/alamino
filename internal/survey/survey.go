// Package survey reads the structure of a project from the files of one
// commit: its languages, its top-level folders, its units (the folders with a
// manifest of their own), the frameworks each unit is built on, its tests and
// its CI workflows.
//
// It reads names, sizes and a handful of small files. It runs nothing, calls
// nothing outside, and gives the same answer for the same commit. What it
// knows about a language comes from the table in internal/lang.
package survey

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/mika-rafie/alamino/internal/lang"
)

// Version is the shape of a stored survey. A stored survey with a lower
// number was made by an older reading and is made again.
const Version = 1

// Survey is the structure of a project at one commit.
type Survey struct {
	Version int    `json:"version"`
	Commit  string `json:"commit"`
	// Files is the number of files read, which leaves out vendored code and
	// minified files.
	Files     int        `json:"files"`
	Languages []Language `json:"languages"`
	Folders   []Folder   `json:"folders"`
	Units     []Unit     `json:"units"`
	Workflows []Workflow `json:"workflows"`
	// Notes are the files the survey could not read as what they claim to
	// be. A survey with notes is still a survey.
	Notes []Note `json:"notes"`
}

// Language is how much of a project is written in one language.
type Language struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
	// Tests is how many of the files are tests.
	Tests int `json:"tests"`
}

// Folder is one folder at the top of the repository.
type Folder struct {
	Name  string `json:"name"`
	Files int    `json:"files"`
	// Language is the id of the language most of its source is written in,
	// and empty when it holds no source.
	Language string `json:"language"`
}

// Unit is a folder with a manifest of its own and source next to it: a part
// of the project that is installed, built and tested by itself.
type Unit struct {
	// Path is the folder, "." for the top of the repository.
	Path     string `json:"path"`
	Language string `json:"language"`
	// Manifest is the path of the file that makes the folder a unit.
	Manifest   string      `json:"manifest"`
	Frameworks []Framework `json:"frameworks"`
	// Sources counts the unit's source files that are not tests, Tests those
	// that are, and Interface the sources that hold parts of a user
	// interface.
	Sources   int `json:"sources"`
	Tests     int `json:"tests"`
	Interface int `json:"interface"`
}

// Framework is a framework a unit depends on, and what that says about it.
type Framework struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	Kind lang.Kind `json:"kind"`
}

// Workflow is one CI workflow of the repository.
type Workflow struct {
	Path string `json:"path"`
	// Name is the name the file gives itself, and empty when it gives none.
	Name string `json:"name"`
}

// Note is a file the survey could not read as what it claims to be.
type Note struct {
	Path    string `json:"path"`
	Problem string `json:"problem"`
}

// vendoredFolders hold code the project did not write. Nothing under them is
// counted.
var vendoredFolders = []string{"node_modules", "vendor", "third_party", ".venv", "venv", "__pycache__"}

// asideFolders hold examples and documents. A manifest under one of them
// describes a sample and not a part of the project, so it makes no unit.
var asideFolders = []string{"docs", "doc", "examples", "example", "samples", "sample", "templates", "template", "fixtures", "testdata"}

// workflowFolder is where GitHub reads the CI workflows of a repository.
const workflowFolder = ".github/workflows"

// maxReadSize bounds a file the survey reads. A manifest or a workflow is a
// few kilobytes, and a file far beyond that is not one.
const maxReadSize = 1 << 20

// Read surveys the files of one commit.
func Read(ctx context.Context, commit string, files fs.FS) (Survey, error) {
	r := reader{files: files, languages: map[string]*Language{}, folders: map[string]*folder{}}
	err := fs.WalkDir(files, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if slices.Contains(vendoredFolders, entry.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || isMinified(file) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		r.add(file, info.Size())
		return nil
	})
	if err != nil {
		return Survey{}, fmt.Errorf("survey the files: %w", err)
	}

	s := Survey{Version: Version, Commit: commit, Files: r.count}
	s.Languages = r.languageList()
	s.Folders = r.folderList()
	s.Units = r.units()
	s.Workflows = r.workflowList()
	s.Notes = r.notes
	if s.Notes == nil {
		s.Notes = []Note{}
	}
	slices.SortFunc(s.Notes, func(a, b Note) int { return cmp.Compare(a.Path, b.Path) })
	return s, nil
}

func isMinified(file string) bool {
	return strings.HasSuffix(file, ".min.js") || strings.HasSuffix(file, ".min.css")
}

// source is one file written in a language of the table.
type source struct {
	file     string
	size     int64
	language lang.Language
}

type folder struct {
	files int
	bytes map[string]int64 // by language id
}

type reader struct {
	files fs.FS

	count     int
	languages map[string]*Language
	folders   map[string]*folder
	sources   []source
	// manifests are the paths of the files that could make a unit, and
	// workflows the paths of the CI workflows.
	manifests []string
	workflows []string
	notes     []Note
	// names are every file read, for the files beside a manifest.
	names []string
}

func (r *reader) add(file string, size int64) {
	r.count++
	r.names = append(r.names, file)

	top, _, nested := strings.Cut(file, "/")
	var in *folder
	if nested {
		if in = r.folders[top]; in == nil {
			in = &folder{bytes: map[string]int64{}}
			r.folders[top] = in
		}
		in.files++
	}

	if l, ok := lang.OfFile(file); ok {
		r.sources = append(r.sources, source{file: file, size: size, language: l})
		total := r.languages[l.ID]
		if total == nil {
			total = &Language{ID: l.ID, Name: l.Name}
			r.languages[l.ID] = total
		}
		total.Files++
		total.Bytes += size
		if l.IsTest(file) {
			total.Tests++
		}
		if in != nil {
			in.bytes[l.ID] += size
		}
	}

	if _, ok := lang.ManifestNamed(path.Base(file)); ok && !underAside(file) {
		r.manifests = append(r.manifests, file)
	}
	if isWorkflow(file) {
		r.workflows = append(r.workflows, file)
	}
}

func underAside(file string) bool {
	folders := strings.Split(path.Dir(file), "/")
	return slices.ContainsFunc(folders, func(name string) bool { return slices.Contains(asideFolders, name) })
}

func isWorkflow(file string) bool {
	if path.Dir(file) != workflowFolder {
		return false
	}
	ext := path.Ext(file)
	return ext == ".yml" || ext == ".yaml"
}

func (r *reader) languageList() []Language {
	list := make([]Language, 0, len(r.languages))
	for _, l := range r.languages {
		list = append(list, *l)
	}
	slices.SortFunc(list, func(a, b Language) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.ID, b.ID))
	})
	return list
}

func (r *reader) folderList() []Folder {
	list := make([]Folder, 0, len(r.folders))
	for name, f := range r.folders {
		list = append(list, Folder{Name: name, Files: f.files, Language: largest(f.bytes)})
	}
	slices.SortFunc(list, func(a, b Folder) int { return cmp.Compare(a.Name, b.Name) })
	return list
}

// largest returns the language id with the most bytes, the first by name
// when two are equal, and an empty text when there is none.
func largest(bytes map[string]int64) string {
	var best string
	for id, n := range bytes {
		if best == "" || n > bytes[best] || (n == bytes[best] && id < best) {
			best = id
		}
	}
	return best
}

// unit is a folder with a manifest, while its sources are still being
// gathered.
type unit struct {
	folder    string
	ecosystem lang.Ecosystem
	manifest  string
	sources   []source
}

// units finds the folders with a manifest, gives every source file to the
// deepest unit of its own ecosystem that holds it, and keeps the units that
// were given at least one: a manifest with no source next to it configures a
// tool and is not a part of the project.
func (r *reader) units() []Unit {
	var found []*unit
	for _, m := range lang.Manifests() { // in order of preference
		for _, file := range r.manifests {
			if path.Base(file) != m.File {
				continue
			}
			folder := path.Dir(file)
			if !slices.ContainsFunc(found, func(u *unit) bool { return u.folder == folder && u.ecosystem == m.Ecosystem }) {
				found = append(found, &unit{folder: folder, ecosystem: m.Ecosystem, manifest: file})
			}
		}
	}

	for _, src := range r.sources {
		var deepest *unit
		for _, u := range found {
			if u.ecosystem == src.language.Ecosystem && within(src.file, u.folder) && (deepest == nil || len(u.folder) > len(deepest.folder)) {
				deepest = u
			}
		}
		if deepest != nil {
			deepest.sources = append(deepest.sources, src)
		}
	}

	list := []Unit{}
	for _, u := range found {
		if len(u.sources) == 0 {
			continue
		}
		list = append(list, r.describe(u))
	}
	slices.SortFunc(list, func(a, b Unit) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Language, b.Language))
	})
	return list
}

// within reports whether a file is in a folder or below it. The top of the
// repository, ".", holds every file.
func within(file, folder string) bool {
	return folder == "." || strings.HasPrefix(file, folder+"/")
}

func (r *reader) describe(u *unit) Unit {
	described := Unit{Path: u.folder, Manifest: u.manifest, Frameworks: []Framework{}}
	bytes := map[string]int64{}
	for _, src := range u.sources {
		bytes[src.language.ID] += src.size
		switch {
		case src.language.IsTest(src.file):
			described.Tests++
		default:
			described.Sources++
			if src.language.IsInterface(src.file) {
				described.Interface++
			}
		}
	}
	described.Language = largest(bytes)

	for _, f := range lang.FrameworksAmong(u.ecosystem, r.dependencies(u)) {
		described.Frameworks = append(described.Frameworks, Framework{ID: f.ID, Name: f.Name, Kind: f.Kind})
	}
	return described
}

// dependencies reads what the unit depends on from the manifests of its
// ecosystem in its folder, in the table's order of preference, and stops at
// the first one that names a dependency, together with the files the table
// names beside it.
//
// It stops there because the manifests of one folder are not equals. A
// pyproject.toml declares what the project asks for, and a requirements.txt
// next to it is then usually the full list of what got installed, where a
// library three levels down would be taken for a choice of the project. A
// pyproject.toml that only configures tools names nothing, and then the
// requirements.txt is the declaration.
func (r *reader) dependencies(u *unit) []string {
	for _, m := range lang.Manifests() {
		if m.Ecosystem != u.ecosystem {
			continue
		}
		var names []string
		for _, file := range r.names {
			if path.Dir(file) != u.folder || !reads(m, path.Base(file)) {
				continue
			}
			content, ok := r.read(file)
			if !ok {
				continue
			}
			found, err := m.Dependencies(content)
			if err != nil {
				// The table's error starts with the manifest's own name, which
				// the note already gives as its path.
				r.note(file, strings.TrimPrefix(err.Error(), m.File+": "))
				continue
			}
			names = append(names, found...)
		}
		if len(names) > 0 {
			return names
		}
	}
	return nil
}

// reads reports whether a manifest's reader applies to a file name: the
// manifest itself, or one of the files the table names beside it.
func reads(m lang.Manifest, name string) bool {
	if name == m.File {
		return true
	}
	return slices.ContainsFunc(m.Beside, func(pattern string) bool {
		matched, err := path.Match(pattern, name)
		return err == nil && matched
	})
}

func (r *reader) workflowList() []Workflow {
	list := []Workflow{}
	for _, file := range r.workflows {
		workflow := Workflow{Path: file}
		if content, ok := r.read(file); ok {
			var named struct {
				Name string `yaml:"name"`
			}
			if err := yaml.Unmarshal(content, &named); err != nil {
				r.note(file, "not the YAML of a workflow")
			}
			workflow.Name = strings.TrimSpace(named.Name)
		}
		list = append(list, workflow)
	}
	slices.SortFunc(list, func(a, b Workflow) int { return cmp.Compare(a.Path, b.Path) })
	return list
}

// read returns the content of a small file. A file that is too large or
// cannot be read becomes a note, and the survey goes on without it.
func (r *reader) read(file string) ([]byte, bool) {
	info, err := fs.Stat(r.files, file)
	if err != nil {
		r.note(file, "could not be read")
		return nil, false
	}
	if info.Size() > maxReadSize {
		r.note(file, "too large to be read")
		return nil, false
	}
	content, err := fs.ReadFile(r.files, file)
	if err != nil {
		r.note(file, "could not be read")
		return nil, false
	}
	return content, true
}

func (r *reader) note(file, problem string) {
	if !slices.ContainsFunc(r.notes, func(n Note) bool { return n.Path == file }) {
		r.notes = append(r.notes, Note{Path: file, Problem: problem})
	}
}

// Stored reads a survey back from the JSON it was stored as. It reports false
// when there is none yet, and when an older reading made it: such a survey
// lacks what this program shows, so it is made again and never shown.
func Stored(text []byte) (Survey, bool, error) {
	if len(text) == 0 {
		return Survey{}, false, nil
	}
	var s Survey
	if err := json.Unmarshal(text, &s); err != nil {
		return Survey{}, false, fmt.Errorf("the stored survey is not a survey: %w", err)
	}
	if s.Version != Version {
		return Survey{}, false, nil
	}
	s.listed()
	return s, true, nil
}

// listed makes each list of a survey a list, also where the stored text has
// null or nothing, because the window loops over them without a check.
func (s *Survey) listed() {
	s.Languages = listOf(s.Languages)
	s.Folders = listOf(s.Folders)
	s.Units = listOf(s.Units)
	for i := range s.Units {
		s.Units[i].Frameworks = listOf(s.Units[i].Frameworks)
	}
	s.Workflows = listOf(s.Workflows)
	s.Notes = listOf(s.Notes)
}

func listOf[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
