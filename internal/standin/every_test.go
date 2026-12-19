package standin

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// notStandIns are the programs a test writes for the code under test never to
// run, so no window can measure their first run. Each is named by its file and
// the function that writes it.
var notStandIns = map[string]string{
	"internal/core/project_test.go TestRegisteringLeavesTheCheckoutAsItWas":             "a hook of the checkout that registering must not run",
	"internal/core/recipe_test.go TestListingWhatCouldBeCopiedRunsNothingOfTheCheckout": "a program of the checkout that listing must not run",
}

// Every program a test writes goes through Write, so none is timed on its
// first run. A test that wrote one with os.WriteFile, os.OpenFile or os.Chmod
// and an executable mode would bring back the flake Write exists to prevent.
func TestEveryStandInIsWrittenByWrite(t *testing.T) {
	root := moduleRoot(t)
	seen := map[string]bool{}
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendored", "testdata", "frontend", ".claude", ".agents":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		for _, site := range programWrites(t, path) {
			key := filepath.ToSlash(rel) + " " + site.function
			if _, ok := notStandIns[key]; ok {
				seen[key] = true
				continue
			}
			found = append(found, fmt.Sprintf("%s:%d in %s", filepath.ToSlash(rel), site.line, site.function))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(found)
	if len(found) > 0 {
		t.Errorf("these tests write a program without standin.Write, so its first run can be timed:\n%s", strings.Join(found, "\n"))
	}
	for key := range notStandIns {
		if !seen[key] {
			t.Errorf("notStandIns names %q, which writes no program any more", key)
		}
	}
}

type programWrite struct {
	line     int
	function string
}

// programWrites finds the calls in a file that give a file an executable
// mode: os.WriteFile, os.OpenFile and os.Chmod with a constant mode that has
// an execute bit. A helper that takes the mode as a parameter, such as one
// that writes the files of an archive, is not seen.
func programWrites(t *testing.T, path string) []programWrite {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var sites []programWrite
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "os" {
				return true
			}
			switch sel.Sel.Name {
			case "WriteFile", "OpenFile", "Chmod":
			default:
				return true
			}
			if mode, ok := constantMode(call.Args[len(call.Args)-1]); ok && mode&0o111 != 0 {
				sites = append(sites, programWrite{line: fset.Position(call.Pos()).Line, function: fn.Name.Name})
			}
			return true
		})
	}
	return sites
}

// constantMode reads a mode written as a number, or as a number converted to
// a mode, such as os.FileMode(0o755).
func constantMode(expr ast.Expr) (int64, bool) {
	if call, ok := expr.(*ast.CallExpr); ok && len(call.Args) == 1 {
		expr = call.Args[0]
	}
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return 0, false
	}
	mode, err := strconv.ParseInt(lit.Value, 0, 64)
	return mode, err == nil
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test")
		}
		dir = parent
	}
}
