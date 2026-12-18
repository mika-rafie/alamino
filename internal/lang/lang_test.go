package lang

import (
	"path"
	"slices"
	"strings"
	"testing"
)

func TestTheLanguageOfAFileIsReadFromItsExtension(t *testing.T) {
	for file, want := range map[string]string{
		"api/main.py":            "python",
		"web/src/App.jsx":        "javascript",
		"web/vite.config.mjs":    "javascript",
		"web/src/App.TSX":        "typescript",
		"web/src/types.d.ts":     "typescript",
		"cmd/tool/main.go":       "go",
		"README.md":              "",
		"Makefile":               "",
		"web/src/index.css":      "",
		".gitignore":             "",
		"folder.py/notes":        "",
		"web/src/weird.js.map":   "",
		"scripts/deploy.sh":      "",
		"web/package.json":       "",
		"web/src/legacy/old.cjs": "javascript",
	} {
		l, ok := OfFile(file)
		if l.ID != want || ok != (want != "") {
			t.Errorf("OfFile(%q) = %q, %v, want %q", file, l.ID, ok, want)
		}
	}
}

func TestATestFileIsToldFromItsPath(t *testing.T) {
	for file, want := range map[string]bool{
		"api/tests/test_orders.py":         true,
		"api/tests/helpers.py":             true,
		"api/orders_test.py":               true,
		"api/conftest.py":                  true,
		"api/orders.py":                    false,
		"api/contest.py":                   false,
		"api/latest/orders.py":             false,
		"web/src/App.test.jsx":             true,
		"web/src/App.spec.ts":              true,
		"web/src/__tests__/App.jsx":        true,
		"web/src/App.jsx":                  false,
		"web/src/test/setup.ts":            false,
		"web/src/contest.js":               false,
		"internal/db/db_test.go":           true,
		"internal/db/db.go":                false,
		"internal/testing/helper.go":       false,
		"web/src/attest.tsx":               false,
		"web/src/some.testing.ts":          false,
		"web/src/__tests__/deep/thing.tsx": true,
	} {
		l, ok := OfFile(file)
		if !ok {
			t.Fatalf("%s has no language", file)
		}
		if got := l.IsTest(file); got != want {
			t.Errorf("IsTest(%q) = %v, want %v", file, got, want)
		}
	}
}

func TestAnInterfaceFileIsToldFromItsExtension(t *testing.T) {
	for file, want := range map[string]bool{
		"web/src/App.jsx": true, "web/src/App.tsx": true, "web/src/api.js": false, "web/src/api.ts": false,
		"api/main.py": false, "cmd/main.go": false,
	} {
		l, _ := OfFile(file)
		if got := l.IsInterface(file); got != want {
			t.Errorf("IsInterface(%q) = %v, want %v", file, got, want)
		}
	}
}

// The table is read by id and by extension, so neither may be claimed twice,
// and every entry must be complete enough to be shown and matched.
func TestTheTableIsWellFormed(t *testing.T) {
	ids, extensions := map[string]bool{}, map[string]string{}
	for _, l := range Languages() {
		if l.ID == "" || l.Name == "" || l.Ecosystem == "" || len(l.Extensions) == 0 || l.isTest == nil || len(l.Grammars) == 0 {
			t.Errorf("the language %q is incomplete: %+v", l.ID, l)
		}
		if ids[l.ID] {
			t.Errorf("two languages have the id %q", l.ID)
		}
		ids[l.ID] = true
		for _, ext := range l.Extensions {
			if ext != strings.ToLower(ext) || !strings.HasPrefix(ext, ".") {
				t.Errorf("%s: the extension %q must be lower case and start with a dot", l.ID, ext)
			}
			if other, taken := extensions[ext]; taken {
				t.Errorf("%s and %s both claim %s", other, l.ID, ext)
			}
			extensions[ext] = l.ID
		}
		for _, ext := range l.InterfaceExtensions {
			if !slices.Contains(l.Extensions, ext) {
				t.Errorf("%s: the interface extension %s is not one of its extensions", l.ID, ext)
			}
		}
		if got, ok := ByID(l.ID); !ok || got.Name != l.Name {
			t.Errorf("ByID(%q) = %q, %v", l.ID, got.Name, ok)
		}
		if !slices.ContainsFunc(Manifests(), func(m Manifest) bool { return m.Ecosystem == l.Ecosystem }) {
			t.Errorf("%s: no manifest is known for its ecosystem %s, so no unit of it would ever be found", l.ID, l.Ecosystem)
		}
	}
	if _, ok := ByID("cobol"); ok {
		t.Error("ByID found a language that is not in the table")
	}
	// Every language is measured, so a setup of the tools fetches a grammar
	// for each, and each grammar once.
	if got, want := Grammars(), []string{"python", "javascript", "typescript", "tsx", "go"}; !slices.Equal(got, want) {
		t.Errorf("Grammars() = %q, want %q", got, want)
	}

	frameworkIDs, packages := map[string]bool{}, map[string]string{}
	for _, f := range frameworks {
		if f.ID == "" || f.Name == "" || f.Kind == "" || f.Ecosystem == "" || len(f.Packages) == 0 {
			t.Errorf("the framework %q is incomplete: %+v", f.ID, f)
		}
		if frameworkIDs[f.ID] {
			t.Errorf("two frameworks have the id %q", f.ID)
		}
		frameworkIDs[f.ID] = true
		for _, name := range f.Packages {
			key := string(f.Ecosystem) + " " + name
			if other, taken := packages[key]; taken {
				t.Errorf("%s and %s both claim the package %s", other, f.ID, name)
			}
			packages[key] = f.ID
			if name != strings.ToLower(name) {
				t.Errorf("%s: the package %q must be written the way Dependencies returns it, in lower case", f.ID, name)
			}
		}
	}

	files := map[string]bool{}
	for _, m := range Manifests() {
		if m.File == "" || m.Ecosystem == "" || m.dependencies == nil {
			t.Errorf("the manifest %q is incomplete", m.File)
		}
		if files[m.File] {
			t.Errorf("two manifests have the file name %q", m.File)
		}
		files[m.File] = true
		for _, pattern := range m.Beside {
			if matched, err := path.Match(pattern, m.File); err != nil || matched {
				t.Errorf("%s: the pattern %q must be valid and must not match the manifest itself (err %v)", m.File, pattern, err)
			}
		}
		if got, ok := ManifestNamed(m.File); !ok || got.Ecosystem != m.Ecosystem {
			t.Errorf("ManifestNamed(%q) = %v, %v", m.File, got.Ecosystem, ok)
		}
	}
	for name, want := range map[string]bool{"requirements-dev.txt": true, "requirements_test.txt": true, "requirements.txt": false, "requirements.in": false, "notes.txt": false} {
		m, _ := ManifestNamed("requirements.txt")
		if got := slices.ContainsFunc(m.Beside, func(pattern string) bool { ok, _ := path.Match(pattern, name); return ok }); got != want {
			t.Errorf("%s is read beside requirements.txt: %v, want %v", name, got, want)
		}
	}
	if _, ok := ManifestNamed("Cargo.toml"); ok {
		t.Error("ManifestNamed found a manifest that is not in the table")
	}
}

func dependencies(t *testing.T, file, content string) []string {
	t.Helper()
	m, ok := ManifestNamed(file)
	if !ok {
		t.Fatalf("no manifest named %s", file)
	}
	names, err := m.Dependencies([]byte(content))
	if err != nil {
		t.Fatalf("Dependencies(%s): %v", file, err)
	}
	return names
}

func TestTheDependenciesOfAPackageJSON(t *testing.T) {
	got := dependencies(t, "package.json", `{
		"name": "web",
		"dependencies": {"react": "^19.0.0", "React-DOM": "^19.0.0"},
		"devDependencies": {"vitest": "^3.0.0", "@playwright/test": "1.50.0"},
		"peerDependencies": {"react": ">=18"},
		"optionalDependencies": {"fsevents": "*"},
		"scripts": {"express": "echo not a dependency"}
	}`)
	want := []string{"@playwright/test", "fsevents", "react", "react-dom", "vitest"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := dependencies(t, "package.json", `{"name": "empty"}`); len(got) != 0 {
		t.Errorf("a package with no dependencies gave %v", got)
	}
}

func TestTheDependenciesOfAPyproject(t *testing.T) {
	got := dependencies(t, "pyproject.toml", `
[project]
name = "api"
dependencies = [
  "FastAPI[standard]>=0.115",
  "SQLAlchemy ~= 2.0",
  "uvicorn",
  "typing_extensions; python_version < '3.12'",
]

[project.optional-dependencies]
docs = ["mkdocs>=1.6"]

[dependency-groups]
dev = ["pytest>=8", {include-group = "lint"}]
lint = ["ruff"]

[tool.uv]
dev-dependencies = ["Hypothesis"]

[tool.poetry.dependencies]
python = "^3.12"
Flask_SQLAlchemy = "^3.1"

[tool.poetry.group.test.dependencies]
pytest-cov = {version = "^6.0"}
`)
	want := []string{"fastapi", "flask-sqlalchemy", "hypothesis", "mkdocs", "pytest", "pytest-cov", "ruff", "sqlalchemy", "typing-extensions", "uvicorn"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestTheDependenciesOfARequirementsFile(t *testing.T) {
	got := dependencies(t, "requirements.txt", `
# the service
fastapi==0.115.0   # pinned
Flask_SQLAlchemy>=3
uvicorn[standard]
-r base.txt
--index-url https://example.invalid/simple
git+https://example.invalid/some/package.git
https://example.invalid/files/package.whl

psycopg2-binary ; platform_system != "Windows"
`)
	want := []string{"fastapi", "flask-sqlalchemy", "psycopg2-binary", "uvicorn"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestTheDependenciesOfAGoMod(t *testing.T) {
	got := dependencies(t, "go.mod", `module example.invalid/tool

go 1.26

require (
	github.com/spf13/cobra v1.10.2
	github.com/wailsapp/wails/v3 v3.1.0
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
)

require gorm.io/gorm v1.30.0
`)
	want := []string{"github.com/spf13/cobra", "github.com/wailsapp/wails", "gorm.io/gorm"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAManifestThatCannotBeReadSaysWhichFile(t *testing.T) {
	for file, content := range map[string]string{
		"package.json":   `{"dependencies": [`,
		"pyproject.toml": `[project`,
		"go.mod":         `module`,
	} {
		m, _ := ManifestNamed(file)
		if _, err := m.Dependencies([]byte(content)); err == nil || !strings.Contains(err.Error(), file) {
			t.Errorf("%s: err = %v, want an error that names the file", file, err)
		}
	}
}

func TestFrameworksAreFoundAmongTheDependenciesOfTheirEcosystem(t *testing.T) {
	names := func(found []Framework) []string {
		var ids []string
		for _, f := range found {
			ids = append(ids, f.ID+":"+string(f.Kind))
		}
		return ids
	}

	web := FrameworksAmong(NPM, []string{"react", "react-dom", "vitest", "left-pad", "fastapi"})
	if want := []string{"react:interface", "vitest:test"}; !slices.Equal(names(web), want) {
		t.Errorf("npm: got %v, want %v", names(web), want)
	}
	api := FrameworksAmong(PyPI, []string{"fastapi", "sqlmodel", "pytest", "react"})
	if want := []string{"fastapi:service", "sqlalchemy:data", "pytest:test"}; !slices.Equal(names(api), want) {
		t.Errorf("pypi: got %v, want %v", names(api), want)
	}
	tool := FrameworksAmong(Go, []string{"github.com/spf13/cobra", "github.com/wailsapp/wails", "modernc.org/sqlite"})
	if want := []string{"wails:interface", "sqlite:data", "cobra:command-line"}; !slices.Equal(names(tool), want) {
		t.Errorf("go: got %v, want %v", names(tool), want)
	}
	if found := FrameworksAmong(Go, nil); len(found) != 0 {
		t.Errorf("no dependency gave %v", names(found))
	}
}
