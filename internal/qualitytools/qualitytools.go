// Package qualitytools holds the three tools a measurement of quality runs,
// crapper, dryer and mutator, and the Python environment they run in.
//
// The tools are Python programs, vendored at a pinned commit under vendored/
// and built into both programs, so what scores a project is the same on
// every machine and never fetched while it runs. They need two packages from
// PyPI, pinned with the hash of every file in requirements.txt, and the
// grammars they parse with. A setup of the tools, which a person asks for,
// is the one time these are fetched: it makes a Python environment under the
// app's home, installs the two packages into it, fetches the grammars of
// every language alamino knows into the home and not into the cache folder
// of the person, and writes the tools out next to it.
package qualitytools

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Tool is one of the quality tools, and where it was vendored from.
type Tool struct {
	// Name is the name of the tool, of its Python package and of its folder
	// under vendored/.
	Name string
	// Repository and Commit are what it was vendored from.
	Repository string
	Commit     string
	// Patches are the files of patches/ applied over the commit when it is
	// vendored, each a change upstream does not have yet.
	Patches []string
}

// The names of the tools.
const (
	// Crapper scores each function with CRAP, from its complexity and the
	// coverage of its lines by the tests.
	Crapper = "crapper"
	// Dryer finds functions whose structure is close to another's.
	Dryer = "dryer"
	// Mutator changes the code one site at a time and runs the tests, to
	// find the changes they do not notice.
	Mutator = "mutator"
)

// Tools is every tool, at the commit the tool spike of 2026-12-16 ran. They
// are 0BSD, and each keeps its licence file. `go run ./build vendortools`
// writes vendored/ from this list.
var Tools = []Tool{
	{Name: Crapper, Repository: "https://github.com/unclebob/crapper", Commit: "fdd0c01387e4211c74b23c2cdd11c06d90883838"},
	{Name: Dryer, Repository: "https://github.com/unclebob/dryer", Commit: "ad371d460854b937039410d2c3889a4da94a753a",
		Patches: []string{"dryer-javascript.patch"}},
	{Name: Mutator, Repository: "https://github.com/unclebob/mutator", Commit: "264dc965fa79b60942018143e7e323b517635a69"},
}

// VendoredFiles are the files of a tool's repository that are vendored. The
// tests, the examples and the script that makes a tool its own environment
// are left upstream: alamino makes one environment for the three.
var VendoredFiles = []string{"LICENSE", "README.md", "pyproject.toml", "src"}

// What both programs carry: the tools, the script that starts one, the
// script that fetches the grammars, and the pinned packages. The prefix all:
// keeps the files whose names start with an underscore, such as
// __init__.py.
//
//go:embed all:vendored run.py grammars.py requirements.txt
var carried embed.FS

// PackageIndex is the index a setup installs the two packages from.
const PackageIndex = "https://pypi.org/simple"

// GrammarManifest is the list of grammars of the pinned
// tree-sitter-language-pack: for each system, the address of the archive of
// its grammars on the same releases page, and the hash the archive is
// checked against. A setup names it, so that it is written here and nowhere
// else.
const GrammarManifest = "https://github.com/xberg-io/tree-sitter-language-pack/releases/download/v1.29.0/parsers.json"

// Requirements returns the packages the tools need, pinned with the hashes of
// their files, as pip reads them.
func Requirements() []byte {
	text, err := carried.ReadFile("requirements.txt")
	if err != nil {
		panic(err) // built into the program
	}
	return text
}

// Digest names the tools as this program carries them: the vendored
// sources and the two scripts. A setup made by a program that carried other
// tools wrote out other files.
func Digest() string {
	h := sha256.New()
	for _, file := range sourceList() {
		content, err := carried.ReadFile(file)
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(h, "%s\x00%d\x00", file, len(content))
		h.Write(content)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// sourceList is every file written out, in a fixed order: the scripts, then
// for each tool its package under src.
func sourceList() []string {
	files := []string{"run.py", "grammars.py"}
	err := fs.WalkDir(carried, "vendored", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir() && entry.Name() == "__pycache__":
			// What Python compiled in a checkout is not a source.
			return fs.SkipDir
		case entry.Type().IsRegular():
			files = append(files, name)
		}
		return nil
	})
	if err != nil {
		panic(err)
	}
	slices.Sort(files[2:])
	return files
}

// writeSources writes the tools out into a folder that does not exist yet:
// the two scripts at its top, and the package of each tool next to them, so
// that run.py finds them. Each tool's licence goes with it.
func writeSources(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	for _, file := range sourceList() {
		target, ok := sourceTarget(file)
		if !ok {
			continue
		}
		content, err := carried.ReadFile(file)
		if err != nil {
			return err
		}
		full := filepath.Join(dir, filepath.FromSlash(target))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(full, content, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// sourceTarget is where a carried file is written out, from the top of the
// folder of the sources: vendored/<tool>/src/<tool>/... goes to <tool>/...,
// and vendored/<tool>/LICENSE to <tool>/LICENSE. The other vendored files
// stay in the program.
func sourceTarget(file string) (string, bool) {
	if file == "run.py" || file == "grammars.py" {
		return file, true
	}
	for _, tool := range Tools {
		root := path.Join("vendored", tool.Name)
		if file == path.Join(root, "LICENSE") {
			return path.Join(tool.Name, "LICENSE"), true
		}
		if rest, ok := strings.CutPrefix(file, path.Join(root, "src")+"/"); ok && rest != "" {
			return rest, true
		}
	}
	return "", false
}
