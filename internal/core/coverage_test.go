package core

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mika-rafie/alamino/internal/quality"
)

// writeTree writes files, by their path from the top, into a new folder.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	tree := t.TempDir()
	for name, content := range files {
		file := filepath.Join(tree, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return tree
}

// lcovOf is an LCOV record of a file that covers lines of four.
func lcovOf(name string, covered int) string {
	text := "SF:" + name + "\n"
	for line := 1; line <= 4; line++ {
		hits := "0"
		if line <= covered {
			hits = "1"
		}
		text += "DA:" + string(rune('0'+line)) + "," + hits + "\n"
	}
	return text + "end_of_record\n"
}

// Two units can each have a file of one name. A relative path in a report
// crapper wrote for one unit names the file of that unit, and no other.
func TestARelativePathInAReportIsReadFromItsUnit(t *testing.T) {
	tree := writeTree(t, map[string]string{
		"apps/admin/package.json":                          "{}",
		"apps/admin/src/App.jsx":                           "1\n2\n3\n4\n",
		"apps/shop/package.json":                           "{}",
		"apps/shop/src/App.jsx":                            "1\n2\n3\n4\n",
		"target/coverage/javascript/apps__shop/lcov.info":  lcovOf("src/App.jsx", 3),
		"target/coverage/javascript/apps__admin/lcov.info": lcovOf("src/App.jsx", 1),
		"target/coverage/javascript/apps__gone/lcov.info":  lcovOf("src/Gone.jsx", 4),
	})
	measured := []string{"apps/admin/src/App.jsx", "apps/shop/src/App.jsx"}
	got, err := coverageOf(tree, measured)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]quality.Count{
		"apps/shop/src/App.jsx":  {Covered: 3, Total: 4},
		"apps/admin/src/App.jsx": {Covered: 1, Total: 4},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the coverage is %v, want %v", got, want)
	}
}

// alamino reads coverage from the places crapper reads it, so a sample has
// a report exactly when crapper scored with one: the reports a project's
// own tests write at the top, and the cover profiles at the top too.
func TestCoverageIsReadFromThePlacesCrapperReads(t *testing.T) {
	tree := writeTree(t, map[string]string{
		"go.mod":             "module example.com/shop\n",
		"store/store.go":     "package store\n",
		"svc/go.mod":         "module example.com/shop/svc\n",
		"svc/api/api.go":     "package api\n",
		"web/src/App.jsx":    "1\n2\n3\n4\n",
		"web/src/Cart.jsx":   "1\n2\n3\n4\n",
		"tools/gen/go.mod":   "module example.com/gen\n",
		"tools/gen/gen.go":   "package gen\n",
		"coverage/lcov.info": lcovOf("web/src/App.jsx", 2),
		"target/coverage/coverage.out": "mode: set\n" +
			"example.com/shop/store/store.go:1.1,2.2 3 1\n" +
			"example.com/shop/svc/api/api.go:1.1,2.2 2 1\n",
		"tools/gen/target/coverage/go/coverage.out": "mode: set\nexample.com/gen/gen.go:1.1,2.2 4 1\n",
		// Places crapper does not read are not read.
		"web/coverage/lcov.info":                        lcovOf("src/Cart.jsx", 4),
		"web/target/coverage/javascript/lcov.info":      lcovOf("src/Cart.jsx", 4),
		"deep/er/still/target/coverage/go/coverage.out": "mode: set\nexample.com/shop/store/store.go:1.1,2.2 9 1\n",
	})
	measured := []string{"store/store.go", "svc/api/api.go", "tools/gen/gen.go", "web/src/App.jsx", "web/src/Cart.jsx"}
	got, err := coverageOf(tree, measured)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]quality.Count{
		"store/store.go":   {Covered: 3, Total: 3},
		"svc/api/api.go":   {Covered: 2, Total: 2},
		"tools/gen/gen.go": {Covered: 4, Total: 4},
		"web/src/App.jsx":  {Covered: 2, Total: 4},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the coverage is %v, want %v", got, want)
	}
}
