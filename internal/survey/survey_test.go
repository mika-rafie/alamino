package survey

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mika-rafie/alamino/internal/lang"
)

func file(content string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(content)}
}

func read(t *testing.T, files fstest.MapFS) Survey {
	t.Helper()
	s, err := Read(context.Background(), "c0ffee", files)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return s
}

// A web application in two parts: a Python service and a React interface,
// with documents that carry a template of each.
func twoServices() fstest.MapFS {
	return fstest.MapFS{
		"README.md":  file("# shop\n"),
		".gitignore": file("node_modules\n"),
		"api/pyproject.toml": file(`[project]
name = "api"
dependencies = ["fastapi>=0.115", "sqlalchemy>=2"]

[dependency-groups]
dev = ["pytest>=8"]
`),
		"api/requirements.txt":                file("uvicorn\nclick\n"),
		"api/requirements-dev.txt":            file("hypothesis\n"),
		"api/uv.lock":                         file("version = 1\n"),
		"api/app/main.py":                     file("from fastapi import FastAPI\napp = FastAPI()\n"),
		"api/app/orders.py":                   file("def total(lines):\n    return sum(lines)\n"),
		"api/tests/conftest.py":               file("import pytest\n"),
		"api/tests/test_orders.py":            file("def test_total():\n    assert True\n"),
		"web/package.json":                    file(`{"name": "web", "dependencies": {"react": "^19.0.0"}, "devDependencies": {"vitest": "^3.0.0"}}`),
		"web/pnpm-lock.yaml":                  file("lockfileVersion: '9.0'\n"),
		"web/vite.config.js":                  file("export default {}\n"),
		"web/src/App.jsx":                     file("export default function App() { return <main>shop</main> }\n"),
		"web/src/Cart.jsx":                    file("export default function Cart() { return <ul></ul> }\n"),
		"web/src/api.js":                      file("export const get = (path) => fetch(path)\n"),
		"web/src/App.test.jsx":                file("import { test } from 'vitest'\n"),
		"web/src/vendor.min.js":               file(strings.Repeat("x", 5000)),
		"web/node_modules/react/index.js":     file(strings.Repeat("y", 9000)),
		"docs/templates/feature/package.json": file(`{"name": "feature-template", "dependencies": {"vue": "^3.0.0"}}`),
		"docs/templates/feature/Feature.jsx":  file("export default function Feature() { return null }\n"),
		"docs/guide.md":                       file("# guide\n"),
		".github/workflows/tests.yml":         file("name: Unit tests\non: [push]\njobs: {}\n"),
		".github/workflows/deploy.yaml":       file("on: [push]\njobs: {}\n"),
		".github/workflows/README.md":         file("# workflows\n"),
		".github/pull_request_template.md":    file("## What\n"),
	}
}

func TestATwoServiceProjectIsRead(t *testing.T) {
	s := read(t, twoServices())

	if s.Version != Version || s.Commit != "c0ffee" {
		t.Errorf("version %d, commit %q", s.Version, s.Commit)
	}
	// 26 files in the tree, less the minified one and the one under node_modules.
	if s.Files != 24 {
		t.Errorf("read %d files, want 24", s.Files)
	}

	var languages []string
	for _, l := range s.Languages {
		languages = append(languages, l.Name)
	}
	if want := []string{"JavaScript", "Python"}; !reflect.DeepEqual(languages, want) {
		t.Errorf("languages %v, want %v (most bytes first, and nothing vendored or minified)", languages, want)
	}
	for _, l := range s.Languages {
		switch l.ID {
		case "javascript":
			if l.Files != 6 || l.Tests != 1 {
				t.Errorf("JavaScript: %d files, %d tests, want 6 and 1", l.Files, l.Tests)
			}
		case "python":
			if l.Files != 4 || l.Tests != 2 {
				t.Errorf("Python: %d files, %d tests, want 4 and 2", l.Files, l.Tests)
			}
		}
	}

	wantFolders := []Folder{
		{Name: ".github", Files: 4, Language: ""},
		{Name: "api", Files: 8, Language: "python"},
		{Name: "docs", Files: 3, Language: "javascript"},
		{Name: "web", Files: 7, Language: "javascript"},
	}
	if !reflect.DeepEqual(s.Folders, wantFolders) {
		t.Errorf("folders\n%+v\nwant\n%+v", s.Folders, wantFolders)
	}

	wantUnits := []Unit{
		{
			Path: "api", Language: "python", Manifest: "api/pyproject.toml",
			// From pyproject.toml alone: the requirements files next to it
			// are not read once it names dependencies.
			Frameworks: []Framework{
				{ID: "fastapi", Name: "FastAPI", Kind: lang.Service},
				{ID: "sqlalchemy", Name: "SQLAlchemy", Kind: lang.Data},
				{ID: "pytest", Name: "pytest", Kind: lang.Test},
			},
			Sources: 2, Tests: 2, Interface: 0,
		},
		{
			Path: "web", Language: "javascript", Manifest: "web/package.json",
			Frameworks: []Framework{
				{ID: "react", Name: "React", Kind: lang.Interface},
				{ID: "vitest", Name: "Vitest", Kind: lang.Test},
			},
			Sources: 4, Tests: 1, Interface: 2,
		},
	}
	if !reflect.DeepEqual(s.Units, wantUnits) {
		t.Errorf("units\n%+v\nwant\n%+v", s.Units, wantUnits)
	}

	wantWorkflows := []Workflow{
		{Path: ".github/workflows/deploy.yaml", Name: ""},
		{Path: ".github/workflows/tests.yml", Name: "Unit tests"},
	}
	if !reflect.DeepEqual(s.Workflows, wantWorkflows) {
		t.Errorf("workflows %+v, want %+v", s.Workflows, wantWorkflows)
	}
	if len(s.Notes) != 0 {
		t.Errorf("notes: %+v", s.Notes)
	}
}

// A manifest under documents or examples describes a sample. It must not be
// taken for a part of the project, whatever it depends on.
func TestAManifestUnderDocumentsMakesNoUnit(t *testing.T) {
	for _, folder := range asideFolders {
		s := read(t, fstest.MapFS{
			folder + "/thing/package.json": file(`{"dependencies": {"react": "1"}}`),
			folder + "/thing/index.jsx":    file("export {}\n"),
		})
		if len(s.Units) != 0 {
			t.Errorf("a manifest under %s made the unit %+v", folder, s.Units)
		}
		if len(s.Languages) != 1 || s.Languages[0].ID != "javascript" {
			t.Errorf("the source under %s is still JavaScript, got %+v", folder, s.Languages)
		}
	}
}

func TestAManifestWithNoSourceNextToItMakesNoUnit(t *testing.T) {
	s := read(t, fstest.MapFS{
		// Only there to install a formatter for the documents.
		"package.json": file(`{"devDependencies": {"prettier": "3"}}`),
		"README.md":    file("# notes\n"),
		// A module for a tool, with no Go file of its own.
		"tools/go.mod": file("module example.invalid/tools\n"),
		"main.py":      file("print('hello')\n"),
	})
	if len(s.Units) != 0 {
		t.Errorf("units %+v, want none: a Python file is not the source of a package.json", s.Units)
	}
}

func TestTheRootAndANestedUnitShareTheFilesByDepth(t *testing.T) {
	s := read(t, fstest.MapFS{
		"go.mod":                     file("module example.invalid/app\n\nrequire github.com/spf13/cobra v1.10.2\n"),
		"main.go":                    file("package main\n"),
		"internal/core/core.go":      file("package core\n"),
		"internal/core/core_test.go": file("package core\n"),
		"frontend/package.json":      file(`{"dependencies": {"react": "19"}, "devDependencies": {"typescript": "6"}}`),
		"frontend/src/App.tsx":       file("export const App = () => null\n"),
		"frontend/src/core.ts":       file("export const core = 1\n"),
		"frontend/embed.go":          file("package frontend\n"),
		"frontend/eslint.config.js":  file("export default []\n"),
	})
	want := []Unit{
		{Path: ".", Language: "go", Manifest: "go.mod", Frameworks: []Framework{{ID: "cobra", Name: "Cobra", Kind: lang.CommandLine}}, Sources: 3, Tests: 1},
		{Path: "frontend", Language: "typescript", Manifest: "frontend/package.json", Frameworks: []Framework{{ID: "react", Name: "React", Kind: lang.Interface}}, Sources: 3, Interface: 1},
	}
	if !reflect.DeepEqual(s.Units, want) {
		t.Errorf("units\n%+v\nwant\n%+v", s.Units, want)
	}
}

func TestOneFolderCanHoldAUnitOfTwoEcosystems(t *testing.T) {
	s := read(t, fstest.MapFS{
		"package.json":     file(`{"dependencies": {"express": "5"}}`),
		"server.js":        file("import express from 'express'\n"),
		"requirements.txt": file("click\n"),
		"setup.py":         file("from setuptools import setup\nsetup()\n"),
		"tool.py":          file("import click\n"),
	})
	want := []Unit{
		{Path: ".", Language: "javascript", Manifest: "package.json", Frameworks: []Framework{{ID: "express", Name: "Express", Kind: lang.Service}}, Sources: 1},
		// requirements.txt comes before setup.py in the table, so it names the unit.
		{Path: ".", Language: "python", Manifest: "requirements.txt", Frameworks: []Framework{{ID: "click", Name: "Click", Kind: lang.CommandLine}}, Sources: 2},
	}
	if !reflect.DeepEqual(s.Units, want) {
		t.Errorf("units\n%+v\nwant\n%+v", s.Units, want)
	}
}

// A pyproject.toml that only configures tools names no dependency, so the
// requirements files are the declaration, the ones beside it included.
func TestTheNextManifestIsReadWhenTheFirstNamesNoDependency(t *testing.T) {
	s := read(t, fstest.MapFS{
		"pyproject.toml":       file("[tool.ruff]\nline-length = 100\n"),
		"requirements.txt":     file("flask\n"),
		"requirements-dev.txt": file("pytest\n"),
		"notes.txt":            file("django\n"),
		"app.py":               file("import flask\n"),
	})
	want := []Unit{{
		Path: ".", Language: "python", Manifest: "pyproject.toml",
		Frameworks: []Framework{{ID: "flask", Name: "Flask", Kind: lang.Service}, {ID: "pytest", Name: "pytest", Kind: lang.Test}},
		Sources:    1,
	}}
	if !reflect.DeepEqual(s.Units, want) {
		t.Errorf("units\n%+v\nwant\n%+v", s.Units, want)
	}
}

func TestAFileThatIsNotWhatItClaimsBecomesANote(t *testing.T) {
	s := read(t, fstest.MapFS{
		"web/package.json":          file(`{"dependencies": [`),
		"web/index.js":              file("export {}\n"),
		"api/pyproject.toml":        file(strings.Repeat("#", maxReadSize+1)),
		"api/main.py":               file("print(1)\n"),
		".github/workflows/bad.yml": file("name: [unclosed\n"),
	})
	want := []Note{
		{Path: ".github/workflows/bad.yml", Problem: "not the YAML of a workflow"},
		{Path: "api/pyproject.toml", Problem: "too large to be read"},
		{Path: "web/package.json"},
	}
	if len(s.Notes) != len(want) {
		t.Fatalf("notes %+v, want %d of them", s.Notes, len(want))
	}
	for i, note := range s.Notes {
		if note.Path != want[i].Path || (want[i].Problem != "" && note.Problem != want[i].Problem) {
			t.Errorf("note %d: %+v, want %+v", i, note, want[i])
		}
	}
	if problem := s.Notes[2].Problem; !strings.HasPrefix(problem, "not the JSON of a package") || strings.Contains(problem, "package.json: ") {
		t.Errorf("the note on package.json reads %q", problem)
	}
	// The units are still found, with no framework read from the bad files.
	if len(s.Units) != 2 || len(s.Units[0].Frameworks) != 0 || len(s.Units[1].Frameworks) != 0 {
		t.Errorf("units %+v, want the two units without frameworks", s.Units)
	}
	if len(s.Workflows) != 1 || s.Workflows[0].Name != "" {
		t.Errorf("workflows %+v, want the one file with no name", s.Workflows)
	}
}

func TestAnEmptyTreeGivesAnEmptySurvey(t *testing.T) {
	s := read(t, fstest.MapFS{})
	encoded, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	// Lists are empty and never null, so whatever reads the JSON needs no
	// second case.
	want := `{"version":1,"commit":"c0ffee","files":0,"languages":[],"folders":[],"units":[],"workflows":[],"notes":[]}`
	if string(encoded) != want {
		t.Errorf("got  %s\nwant %s", encoded, want)
	}
}

func TestTheSameTreeGivesTheSameSurvey(t *testing.T) {
	first, _ := json.Marshal(read(t, twoServices()))
	for range 20 {
		if again, _ := json.Marshal(read(t, twoServices())); string(again) != string(first) {
			t.Fatalf("two readings of one tree differ:\n%s\n%s", first, again)
		}
	}
}

func TestAStoppedReadingStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Read(ctx, "c0ffee", twoServices()); err == nil {
		t.Error("a cancelled reading returned a survey")
	}
}

func TestAStoredSurveyIsReadBack(t *testing.T) {
	made := read(t, twoServices())
	text, err := json.Marshal(made)
	if err != nil {
		t.Fatal(err)
	}
	back, ok, err := Stored(text)
	if err != nil || !ok || !reflect.DeepEqual(back, made) {
		t.Errorf("read back (ok %v, err %v)\n%+v\nwant\n%+v", ok, err, back, made)
	}

	if _, ok, err := Stored(nil); ok || err != nil {
		t.Errorf("no stored survey: ok %v, err %v, want neither", ok, err)
	}
	older := strings.Replace(string(text), `"version":1`, `"version":0`, 1)
	if _, ok, err := Stored([]byte(older)); ok || err != nil {
		t.Errorf("a survey of an older reading: ok %v, err %v, want it set aside without an error", ok, err)
	}
	if _, _, err := Stored([]byte("{")); err == nil {
		t.Error("a text that is not a survey was read as one")
	}
}

// The window loops over the lists of a survey, so one read back is written
// with lists, also when the stored text had null or nothing in their place.
func TestAStoredSurveyIsReadBackWithLists(t *testing.T) {
	stored := `{"version":1,"commit":"c0ffee","files":3,"languages":null,"units":[{"path":".","language":"go","frameworks":null}]}`
	back, ok, err := Stored([]byte(stored))
	if err != nil || !ok {
		t.Fatalf("read back: ok %v, err %v", ok, err)
	}
	text, err := json.Marshal(back)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "null") {
		t.Errorf("a survey read back is written as %s, with a null where a list goes", text)
	}
}
