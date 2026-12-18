package lang

import (
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

// CoverageFormat is the form a coverage report is written in.
type CoverageFormat string

const (
	// LCOV names each file by its path, whole or from the folder the tests
	// ran in, and counts its lines.
	LCOV CoverageFormat = "lcov"
	// CoverProfile is what go test -coverprofile writes. It names each file
	// by its import path, and counts its statements.
	CoverProfile CoverageFormat = "cover-profile"
)

// coveragePlaces are the places crapper reads coverage reports from, from
// the top of the tree it measures, as its coverage.py globs them: "**" is
// any number of folders, none among them. alamino reads the same ones, so
// that a sample says it had a report exactly when crapper scored with one.
var coveragePlaces = []struct {
	pattern string
	format  CoverageFormat
}{
	{"target/coverage/**/lcov.info", LCOV},
	{"coverage/**/lcov.info", LCOV},
	{"target/coverage/coverage.out", CoverProfile},
	{"target/coverage/go/coverage.out", CoverProfile},
	{"coverage.out", CoverProfile},
	{"*/target/coverage/go/coverage.out", CoverProfile},
	{"*/*/target/coverage/go/coverage.out", CoverProfile},
}

// CoverageReport is a coverage report in a tree, at a place crapper reads
// one.
type CoverageReport struct {
	// File is where the report is, from the top of the tree.
	File   string
	Format CoverageFormat
	// Folder is where a relative path in an LCOV report is from: the unit
	// whose tests crapper ran, which the place it writes the report names
	// (target/coverage/<language>/<unit>/lcov.info, with each slash of the
	// unit written "__"), and the top of the tree otherwise.
	Folder string
	// modules are the modules of a cover profile, by their import path, and
	// the folder each is in.
	modules map[string]string
}

// CoverageReports lists the coverage reports of a tree, in the places
// crapper reads them, each once. files are the files measured: the modules
// they are in name the files of a cover profile.
func CoverageReports(tree fs.FS, files []string) ([]CoverageReport, error) {
	var modules map[string]string
	var reports []CoverageReport
	for _, place := range coveragePlaces {
		found, err := globAll(tree, place.pattern)
		if err != nil {
			return nil, err
		}
		for _, file := range found {
			if slices.ContainsFunc(reports, func(r CoverageReport) bool { return r.File == file }) {
				continue
			}
			report := CoverageReport{File: file, Format: place.format, Folder: "."}
			switch place.format {
			case LCOV:
				report.Folder = unitOfReport(tree, file)
			case CoverProfile:
				if modules == nil {
					modules = modulesOf(tree, files)
				}
				report.modules = modules
			}
			reports = append(reports, report)
		}
	}
	return reports, nil
}

// globAll is fs.Glob, with "**" read as any number of folders.
func globAll(tree fs.FS, pattern string) ([]string, error) {
	before, name, deep := strings.Cut(pattern, "/**/")
	if !deep {
		return fs.Glob(tree, pattern)
	}
	var found []string
	err := fs.WalkDir(tree, before, func(file string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && file == before {
			return fs.SkipAll
		}
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			if ok, _ := path.Match(name, entry.Name()); ok {
				found = append(found, file)
			}
		}
		return nil
	})
	return found, err
}

// unitOfReport is the folder of the unit an LCOV report names in its place,
// or the top of the tree when it names none that is there.
func unitOfReport(tree fs.FS, file string) string {
	parts := strings.Split(file, "/")
	if len(parts) != 5 || parts[0] != "target" || parts[1] != "coverage" {
		return "."
	}
	unit := strings.ReplaceAll(parts[3], "__", "/")
	if !fs.ValidPath(unit) {
		return "."
	}
	if info, err := fs.Stat(tree, unit); err != nil || !info.IsDir() {
		return "."
	}
	return unit
}

// modulesOf finds the modules files are in, for the languages whose
// coverage names a file by its import path: the nearest folder above each
// file that holds a manifest which names a module.
func modulesOf(tree fs.FS, files []string) map[string]string {
	modules := map[string]string{}
	seen := map[string]bool{}
	for _, file := range files {
		l, ok := OfFile(file)
		if !ok {
			continue
		}
		i := slices.IndexFunc(manifests, func(m Manifest) bool { return m.Ecosystem == l.Ecosystem && m.modulePath != nil })
		if i < 0 {
			continue
		}
		manifest := manifests[i]
		for folder := path.Dir(file); ; folder = path.Dir(folder) {
			if seen[folder] {
				break
			}
			seen[folder] = true
			if content, err := fs.ReadFile(tree, path.Join(folder, manifest.File)); err == nil {
				if module, ok := manifest.modulePath(content); ok {
					modules[module] = folder
				}
				break
			}
			if folder == "." {
				break
			}
		}
	}
	return modules
}

// goModulePath reads the path of a Go module from its go.mod.
func goModulePath(content []byte) (string, bool) {
	module := modfile.ModulePath(content)
	return module, module != ""
}

// Named turns the name the report gives a file into the path of the file
// from the top of the tree, and says whether it is in the tree. top are the
// places the top of the tree is on the disk, by which a whole path in an
// LCOV report is read.
//
// A relative path in an LCOV report is from Folder, and never matched by its
// end against every file: two units can each have a src/App.jsx. An import
// path is read from the longest module path it starts with.
func (r CoverageReport) Named(name string, top ...string) (string, bool) {
	switch r.Format {
	case LCOV:
		return r.lcovFile(name, top)
	case CoverProfile:
		return r.importedFile(name)
	}
	return "", false
}

func (r CoverageReport) lcovFile(name string, top []string) (string, bool) {
	if filepath.IsAbs(name) || filepath.IsAbs(filepath.FromSlash(name)) {
		for _, at := range top {
			if rel, err := filepath.Rel(at, filepath.FromSlash(name)); err == nil && fs.ValidPath(filepath.ToSlash(rel)) {
				return filepath.ToSlash(rel), true
			}
		}
		return "", false
	}
	name = filepath.ToSlash(name)
	if file := path.Join(r.Folder, name); fs.ValidPath(file) {
		return file, true
	}
	return "", false
}

func (r CoverageReport) importedFile(name string) (string, bool) {
	best := ""
	for module := range r.modules {
		if (name == module || strings.HasPrefix(name, module+"/")) && len(module) > len(best) {
			best = module
		}
	}
	if best == "" {
		return "", false
	}
	file := path.Join(r.modules[best], strings.TrimPrefix(strings.TrimPrefix(name, best), "/"))
	return file, fs.ValidPath(file)
}
