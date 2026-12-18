package lang

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"golang.org/x/mod/modfile"
)

// Manifest is a file that makes the folder it is in a unit of an ecosystem: a
// part of the project with its own packages.
type Manifest struct {
	File      string
	Ecosystem Ecosystem
	// Beside are patterns (as path.Match reads them) of files in the same
	// folder that are read the same way and add to the unit's dependencies,
	// such as requirements-dev.txt. They do not make a folder a unit.
	Beside []string
	// dependencies reads the names of the packages the file asks for.
	dependencies func(content []byte) ([]string, error)
	// modulePath, when it is set, reads the import path the files of the
	// unit are named by, which a coverage report of them names them by.
	modulePath func(content []byte) (string, bool)
}

// manifests is in order of preference: when a folder holds two manifests of
// one ecosystem, the earlier one names the unit.
var manifests = []Manifest{
	{File: "package.json", Ecosystem: NPM, dependencies: packageJSON},
	{File: "pyproject.toml", Ecosystem: PyPI, dependencies: pyproject},
	{File: "requirements.txt", Ecosystem: PyPI, Beside: []string{"requirements?*.txt"}, dependencies: requirements},
	// A setup.py is a program, so its dependencies are not read: it only
	// says that the folder is a Python unit.
	{File: "setup.py", Ecosystem: PyPI, dependencies: func([]byte) ([]string, error) { return nil, nil }},
	{File: "go.mod", Ecosystem: Go, dependencies: goMod, modulePath: goModulePath},
}

// Manifests returns the table of manifests, in order of preference.
func Manifests() []Manifest {
	return slices.Clone(manifests)
}

// ManifestNamed returns the manifest with this file name.
func ManifestNamed(file string) (Manifest, bool) {
	i := slices.IndexFunc(manifests, func(m Manifest) bool { return m.File == file })
	if i < 0 {
		return Manifest{}, false
	}
	return manifests[i], true
}

// Dependencies returns the names of the packages a manifest asks for, each
// once and sorted, in the form the frameworks table uses: lower case for npm
// and PyPI, and a Go module path without its major version.
func (m Manifest) Dependencies(content []byte) ([]string, error) {
	names, err := m.dependencies(content)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", m.File, err)
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

func packageJSON(content []byte) ([]string, error) {
	var file struct {
		Dependencies         map[string]json.RawMessage `json:"dependencies"`
		DevDependencies      map[string]json.RawMessage `json:"devDependencies"`
		PeerDependencies     map[string]json.RawMessage `json:"peerDependencies"`
		OptionalDependencies map[string]json.RawMessage `json:"optionalDependencies"`
	}
	if err := json.Unmarshal(content, &file); err != nil {
		return nil, fmt.Errorf("not the JSON of a package: %w", err)
	}
	var names []string
	for _, group := range []map[string]json.RawMessage{file.Dependencies, file.DevDependencies, file.PeerDependencies, file.OptionalDependencies} {
		for name := range group {
			names = append(names, strings.ToLower(name))
		}
	}
	return names, nil
}

// pyproject reads the dependencies PEP 621 and PEP 735 define, and those of
// Poetry, which keeps its own table.
func pyproject(content []byte) ([]string, error) {
	var file struct {
		Project struct {
			Dependencies         []string            `toml:"dependencies"`
			OptionalDependencies map[string][]string `toml:"optional-dependencies"`
		} `toml:"project"`
		// A group can include another group with a table, so an entry is read
		// as any value and only the texts are kept.
		DependencyGroups map[string][]any `toml:"dependency-groups"`
		Tool             struct {
			Poetry struct {
				Dependencies    map[string]any `toml:"dependencies"`
				DevDependencies map[string]any `toml:"dev-dependencies"`
				Group           map[string]struct {
					Dependencies map[string]any `toml:"dependencies"`
				} `toml:"group"`
			} `toml:"poetry"`
			UV struct {
				DevDependencies []string `toml:"dev-dependencies"`
			} `toml:"uv"`
		} `toml:"tool"`
	}
	if err := toml.Unmarshal(content, &file); err != nil {
		return nil, fmt.Errorf("not the TOML of a Python project: %w", err)
	}

	var names []string
	requirement := func(text string) {
		if name := requirementName(text); name != "" {
			names = append(names, name)
		}
	}
	for _, text := range file.Project.Dependencies {
		requirement(text)
	}
	for _, group := range file.Project.OptionalDependencies {
		for _, text := range group {
			requirement(text)
		}
	}
	for _, group := range file.DependencyGroups {
		for _, entry := range group {
			if text, ok := entry.(string); ok {
				requirement(text)
			}
		}
	}
	for _, text := range file.Tool.UV.DevDependencies {
		requirement(text)
	}
	poetry := func(group map[string]any) {
		for name := range group {
			if name = pypiName(name); name != "python" {
				names = append(names, name)
			}
		}
	}
	poetry(file.Tool.Poetry.Dependencies)
	poetry(file.Tool.Poetry.DevDependencies)
	for _, group := range file.Tool.Poetry.Group {
		poetry(group.Dependencies)
	}
	return names, nil
}

func requirements(content []byte) ([]string, error) {
	var names []string
	for _, line := range strings.Split(string(content), "\n") {
		if name := requirementName(line); name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// requirementStart is the name a requirement begins with (PEP 508).
var requirementStart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*`)

// requirementName returns the package a requirement line asks for, or an
// empty text for a comment, an option such as -r other.txt, or an address.
func requirementName(line string) string {
	line, _, _ = strings.Cut(line, "#")
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "-") || strings.Contains(line, "://") {
		return ""
	}
	return pypiName(requirementStart.FindString(line))
}

var pypiSeparators = regexp.MustCompile(`[-_.]+`)

// pypiName is the normalised form of a package name (PEP 503), under which
// Flask_SQLAlchemy and flask-sqlalchemy are the same package.
func pypiName(name string) string {
	return pypiSeparators.ReplaceAllString(strings.ToLower(name), "-")
}

var majorVersion = regexp.MustCompile(`/v[0-9]+$`)

func goMod(content []byte) ([]string, error) {
	file, err := modfile.ParseLax("go.mod", content, nil)
	if err != nil {
		return nil, fmt.Errorf("not a go.mod file: %w", err)
	}
	var names []string
	for _, require := range file.Require {
		if !require.Indirect {
			names = append(names, majorVersion.ReplaceAllString(require.Mod.Path, ""))
		}
	}
	return names, nil
}
