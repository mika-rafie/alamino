package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The CLI is built without cgo and runs where there is no display, so it must
// never pull in the window. This holds as long as nothing it imports reaches
// Wails or the built frontend.
func TestTheCLIDoesNotDependOnTheWindow(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps: %v\n%s", err, out)
	}

	for _, dependency := range strings.Fields(string(out)) {
		for _, windowOnly := range []string{
			"github.com/wailsapp/",
			"github.com/mika-rafie/alamino/internal/desktop",
			"github.com/mika-rafie/alamino/internal/bridge",
			"github.com/mika-rafie/alamino/frontend",
		} {
			if strings.HasPrefix(dependency, windowOnly) {
				t.Errorf("the CLI depends on %s", dependency)
			}
		}
	}
}

// The command-line program leaves the default logger on its standard error,
// so a package it reaches that logged there would put what it logs on the
// terminal as it is, a command line or an error that quotes text from
// outside among it, past printable. None of them uses the default logger:
// each says what it did through what it returns, or a logger it is given.
func TestNoPackageTheCLIReachesLogsToTheDefaultLogger(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}} {{.Dir}}{{end}}", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps: %v\n%s", err, out)
	}
	defaults := map[string]bool{
		"Debug": true, "DebugContext": true, "Info": true, "InfoContext": true, "Warn": true, "WarnContext": true,
		"Error": true, "ErrorContext": true, "Log": true, "LogAttrs": true, "Default": true,
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		path, dir, ok := strings.Cut(line, " ")
		if !ok || !strings.HasPrefix(path, "github.com/mika-rafie/alamino/") {
			continue
		}
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(parsed, func(n ast.Node) bool {
				sel, isSel := n.(*ast.SelectorExpr)
				if !isSel {
					return true
				}
				if pkg, isIdent := sel.X.(*ast.Ident); isIdent && pkg.Name == "slog" && defaults[sel.Sel.Name] {
					t.Errorf("%s calls slog.%s, the default logger", file, sel.Sel.Name)
				}
				return true
			})
		}
	}
}
