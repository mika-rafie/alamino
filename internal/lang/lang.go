// Package lang is the one table of the languages and frameworks alamino
// knows. The structure survey reads it today, and the generated project
// prompt and the measurement runner will read the same entries, so what is
// shown about a language and what is run for it cannot disagree.
//
// Adding a language is one entry in languages, and adding a framework is one
// entry in frameworks. Nothing else in the program names a language.
package lang

import (
	"path"
	"slices"
	"strings"
)

// Language is one programming language and how to recognise it in a tree.
type Language struct {
	// ID is the stable name stored with a survey. Name is the one shown.
	ID   string
	Name string
	// Ecosystem is where its packages come from. Languages that share a
	// manifest share an ecosystem, as JavaScript and TypeScript do.
	Ecosystem Ecosystem
	// Extensions are the lower-case extensions of its source files.
	Extensions []string
	// InterfaceExtensions are those of its extensions that hold parts of a
	// user interface.
	InterfaceExtensions []string
	// isTest reports whether a source file of this language is a test, from
	// its slash-separated path.
	isTest func(file string) bool
	// Grammars are the tree-sitter grammars the quality tools parse its
	// files with, by the names tree-sitter-language-pack gives them. A setup
	// of the tools fetches them.
	Grammars []string
}

// Ecosystem names a package registry and the manifests written for it.
type Ecosystem string

const (
	NPM  Ecosystem = "npm"
	PyPI Ecosystem = "pypi"
	Go   Ecosystem = "go"
)

// Kind is what the presence of a framework says about a project.
type Kind string

const (
	// Interface: the project draws something a person looks at and uses.
	Interface Kind = "interface"
	// Service: the project answers requests from other programs.
	Service Kind = "service"
	// Data: the project keeps records in a database.
	Data Kind = "data"
	// CommandLine: the project is run from a terminal.
	CommandLine Kind = "command-line"
	// Test: the project's tests are written with it.
	Test Kind = "test"
)

// Framework is one library whose presence says something about a project.
type Framework struct {
	ID        string
	Name      string
	Kind      Kind
	Ecosystem Ecosystem
	// Packages are the names it is installed under, as Dependencies returns
	// them.
	Packages []string
}

var languages = []Language{
	{
		ID: "python", Name: "Python", Ecosystem: PyPI,
		Extensions: []string{".py"},
		Grammars:   []string{"python"},
		isTest: func(file string) bool {
			base := path.Base(file)
			return strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py") || base == "conftest.py" ||
				underFolder(file, "tests", "test")
		},
	},
	{
		ID: "javascript", Name: "JavaScript", Ecosystem: NPM,
		Extensions:          []string{".js", ".jsx", ".mjs", ".cjs"},
		InterfaceExtensions: []string{".jsx"},
		Grammars:            []string{"javascript"},
		isTest:              isScriptTest,
	},
	{
		ID: "typescript", Name: "TypeScript", Ecosystem: NPM,
		Extensions:          []string{".ts", ".tsx", ".mts", ".cts"},
		InterfaceExtensions: []string{".tsx"},
		Grammars:            []string{"typescript", "tsx"},
		isTest:              isScriptTest,
	},
	{
		ID: "go", Name: "Go", Ecosystem: Go,
		Extensions: []string{".go"},
		Grammars:   []string{"go"},
		isTest:     func(file string) bool { return strings.HasSuffix(file, "_test.go") },
	},
}

// isScriptTest is the test rule JavaScript and TypeScript share: a name such
// as thing.test.js or thing.spec.tsx, or a place under __tests__.
func isScriptTest(file string) bool {
	stem := strings.TrimSuffix(path.Base(file), path.Ext(file))
	return strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") || underFolder(file, "__tests__")
}

// underFolder reports whether one of the folders above a file has one of the
// names.
func underFolder(file string, names ...string) bool {
	folders := strings.Split(path.Dir(file), "/")
	return slices.ContainsFunc(folders, func(folder string) bool { return slices.Contains(names, folder) })
}

var frameworks = []Framework{
	// What a person looks at.
	{ID: "react", Name: "React", Kind: Interface, Ecosystem: NPM, Packages: []string{"react"}},
	{ID: "vue", Name: "Vue", Kind: Interface, Ecosystem: NPM, Packages: []string{"vue"}},
	{ID: "svelte", Name: "Svelte", Kind: Interface, Ecosystem: NPM, Packages: []string{"svelte"}},
	{ID: "angular", Name: "Angular", Kind: Interface, Ecosystem: NPM, Packages: []string{"@angular/core"}},
	{ID: "solid", Name: "Solid", Kind: Interface, Ecosystem: NPM, Packages: []string{"solid-js"}},
	{ID: "preact", Name: "Preact", Kind: Interface, Ecosystem: NPM, Packages: []string{"preact"}},
	{ID: "react-native", Name: "React Native", Kind: Interface, Ecosystem: NPM, Packages: []string{"react-native"}},
	{ID: "electron", Name: "Electron", Kind: Interface, Ecosystem: NPM, Packages: []string{"electron"}},
	{ID: "streamlit", Name: "Streamlit", Kind: Interface, Ecosystem: PyPI, Packages: []string{"streamlit"}},
	{ID: "qt", Name: "Qt", Kind: Interface, Ecosystem: PyPI, Packages: []string{"pyqt5", "pyqt6", "pyside2", "pyside6"}},
	{ID: "wails", Name: "Wails", Kind: Interface, Ecosystem: Go, Packages: []string{"github.com/wailsapp/wails"}},
	{ID: "fyne", Name: "Fyne", Kind: Interface, Ecosystem: Go, Packages: []string{"fyne.io/fyne"}},
	{ID: "bubbletea", Name: "Bubble Tea", Kind: Interface, Ecosystem: Go, Packages: []string{"github.com/charmbracelet/bubbletea"}},

	// What answers other programs.
	{ID: "express", Name: "Express", Kind: Service, Ecosystem: NPM, Packages: []string{"express"}},
	{ID: "fastify", Name: "Fastify", Kind: Service, Ecosystem: NPM, Packages: []string{"fastify"}},
	{ID: "koa", Name: "Koa", Kind: Service, Ecosystem: NPM, Packages: []string{"koa"}},
	{ID: "hono", Name: "Hono", Kind: Service, Ecosystem: NPM, Packages: []string{"hono"}},
	{ID: "nestjs", Name: "NestJS", Kind: Service, Ecosystem: NPM, Packages: []string{"@nestjs/core"}},
	{ID: "nextjs", Name: "Next.js", Kind: Service, Ecosystem: NPM, Packages: []string{"next"}},
	{ID: "fastapi", Name: "FastAPI", Kind: Service, Ecosystem: PyPI, Packages: []string{"fastapi"}},
	{ID: "flask", Name: "Flask", Kind: Service, Ecosystem: PyPI, Packages: []string{"flask"}},
	{ID: "django", Name: "Django", Kind: Service, Ecosystem: PyPI, Packages: []string{"django"}},
	{ID: "starlette", Name: "Starlette", Kind: Service, Ecosystem: PyPI, Packages: []string{"starlette"}},
	{ID: "aiohttp", Name: "aiohttp", Kind: Service, Ecosystem: PyPI, Packages: []string{"aiohttp"}},
	{ID: "gin", Name: "Gin", Kind: Service, Ecosystem: Go, Packages: []string{"github.com/gin-gonic/gin"}},
	{ID: "echo", Name: "Echo", Kind: Service, Ecosystem: Go, Packages: []string{"github.com/labstack/echo"}},
	{ID: "chi", Name: "chi", Kind: Service, Ecosystem: Go, Packages: []string{"github.com/go-chi/chi"}},
	{ID: "fiber", Name: "Fiber", Kind: Service, Ecosystem: Go, Packages: []string{"github.com/gofiber/fiber"}},
	{ID: "grpc", Name: "gRPC", Kind: Service, Ecosystem: Go, Packages: []string{"google.golang.org/grpc"}},

	// What keeps records.
	{ID: "prisma", Name: "Prisma", Kind: Data, Ecosystem: NPM, Packages: []string{"prisma", "@prisma/client"}},
	{ID: "typeorm", Name: "TypeORM", Kind: Data, Ecosystem: NPM, Packages: []string{"typeorm"}},
	{ID: "sequelize", Name: "Sequelize", Kind: Data, Ecosystem: NPM, Packages: []string{"sequelize"}},
	{ID: "drizzle", Name: "Drizzle", Kind: Data, Ecosystem: NPM, Packages: []string{"drizzle-orm"}},
	{ID: "mongoose", Name: "Mongoose", Kind: Data, Ecosystem: NPM, Packages: []string{"mongoose"}},
	{ID: "sqlalchemy", Name: "SQLAlchemy", Kind: Data, Ecosystem: PyPI, Packages: []string{"sqlalchemy", "sqlmodel"}},
	{ID: "pymongo", Name: "PyMongo", Kind: Data, Ecosystem: PyPI, Packages: []string{"pymongo", "motor"}},
	{ID: "psycopg", Name: "Psycopg", Kind: Data, Ecosystem: PyPI, Packages: []string{"psycopg", "psycopg2", "psycopg2-binary", "asyncpg"}},
	{ID: "gorm", Name: "GORM", Kind: Data, Ecosystem: Go, Packages: []string{"gorm.io/gorm"}},
	{ID: "pgx", Name: "pgx", Kind: Data, Ecosystem: Go, Packages: []string{"github.com/jackc/pgx"}},
	{ID: "sqlite", Name: "SQLite", Kind: Data, Ecosystem: Go, Packages: []string{"modernc.org/sqlite", "github.com/mattn/go-sqlite3"}},

	// What is run from a terminal.
	{ID: "commander", Name: "Commander", Kind: CommandLine, Ecosystem: NPM, Packages: []string{"commander"}},
	{ID: "yargs", Name: "yargs", Kind: CommandLine, Ecosystem: NPM, Packages: []string{"yargs"}},
	{ID: "click", Name: "Click", Kind: CommandLine, Ecosystem: PyPI, Packages: []string{"click"}},
	{ID: "typer", Name: "Typer", Kind: CommandLine, Ecosystem: PyPI, Packages: []string{"typer"}},
	{ID: "cobra", Name: "Cobra", Kind: CommandLine, Ecosystem: Go, Packages: []string{"github.com/spf13/cobra"}},
	{ID: "urfave-cli", Name: "urfave/cli", Kind: CommandLine, Ecosystem: Go, Packages: []string{"github.com/urfave/cli"}},

	// What the tests are written with.
	{ID: "vitest", Name: "Vitest", Kind: Test, Ecosystem: NPM, Packages: []string{"vitest"}},
	{ID: "jest", Name: "Jest", Kind: Test, Ecosystem: NPM, Packages: []string{"jest"}},
	{ID: "mocha", Name: "Mocha", Kind: Test, Ecosystem: NPM, Packages: []string{"mocha"}},
	{ID: "playwright", Name: "Playwright", Kind: Test, Ecosystem: NPM, Packages: []string{"@playwright/test", "playwright"}},
	{ID: "cypress", Name: "Cypress", Kind: Test, Ecosystem: NPM, Packages: []string{"cypress"}},
	{ID: "pytest", Name: "pytest", Kind: Test, Ecosystem: PyPI, Packages: []string{"pytest"}},
	{ID: "hypothesis", Name: "Hypothesis", Kind: Test, Ecosystem: PyPI, Packages: []string{"hypothesis"}},
	{ID: "testify", Name: "Testify", Kind: Test, Ecosystem: Go, Packages: []string{"github.com/stretchr/testify"}},
}

// Languages returns the table, in the order languages are shown when nothing
// else orders them.
func Languages() []Language {
	return slices.Clone(languages)
}

// Grammars returns the grammars of every language of the table, each once,
// in the order of the table.
func Grammars() []string {
	var names []string
	for _, l := range languages {
		for _, g := range l.Grammars {
			if !slices.Contains(names, g) {
				names = append(names, g)
			}
		}
	}
	return names
}

// ByID returns the language with this id.
func ByID(id string) (Language, bool) {
	i := slices.IndexFunc(languages, func(l Language) bool { return l.ID == id })
	if i < 0 {
		return Language{}, false
	}
	return languages[i], true
}

// OfFile returns the language a file is written in, from its extension.
func OfFile(file string) (Language, bool) {
	ext := strings.ToLower(path.Ext(file))
	if ext == "" {
		return Language{}, false
	}
	i := slices.IndexFunc(languages, func(l Language) bool { return slices.Contains(l.Extensions, ext) })
	if i < 0 {
		return Language{}, false
	}
	return languages[i], true
}

// IsTest reports whether a source file of the language is a test.
func (l Language) IsTest(file string) bool {
	return l.isTest != nil && l.isTest(file)
}

// IsInterface reports whether a source file of the language holds part of a
// user interface.
func (l Language) IsInterface(file string) bool {
	return slices.Contains(l.InterfaceExtensions, strings.ToLower(path.Ext(file)))
}

// FrameworksAmong returns the frameworks of an ecosystem found among its
// package names, in the order of the table.
func FrameworksAmong(ecosystem Ecosystem, packages []string) []Framework {
	var found []Framework
	for _, f := range frameworks {
		if f.Ecosystem == ecosystem && slices.ContainsFunc(f.Packages, func(name string) bool { return slices.Contains(packages, name) }) {
			found = append(found, f)
		}
	}
	return found
}
