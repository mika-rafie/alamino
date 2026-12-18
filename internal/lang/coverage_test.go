package lang

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// The places coverage is read from are the ones the vendored crapper reads,
// so a new pin of crapper that reads others fails here until the list
// follows it.
func TestCoverageIsReadFromThePlacesTheVendoredCrapperReads(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "qualitytools", "vendored", "crapper", "src", "crapper", "coverage.py"))
	if err != nil {
		t.Fatal(err)
	}
	globbed := regexp.MustCompile(`glob\("([^"]+)"\)`)
	joined := regexp.MustCompile(`root((?: / "[^"]+")+)`)
	read := map[CoverageFormat][]string{}
	for format, function := range map[CoverageFormat]string{LCOV: "_lcov_paths", CoverProfile: "_go_report_paths"} {
		_, body, found := strings.Cut(string(source), "def "+function+"(")
		if !found {
			t.Fatalf("crapper has no %s", function)
		}
		body, _, _ = strings.Cut(body, "\ndef ")
		for _, m := range globbed.FindAllStringSubmatch(body, -1) {
			read[format] = append(read[format], m[1])
		}
		for _, m := range joined.FindAllStringSubmatch(body, -1) {
			parts := strings.Split(strings.TrimPrefix(m[1], ` / "`), `" / "`)
			read[format] = append(read[format], strings.TrimSuffix(strings.Join(parts, "/"), `"`))
		}
	}
	ours := map[CoverageFormat][]string{}
	for _, place := range coveragePlaces {
		ours[place.format] = append(ours[place.format], place.pattern)
	}
	for _, format := range []CoverageFormat{LCOV, CoverProfile} {
		slices.Sort(read[format])
		slices.Sort(ours[format])
		if !slices.Equal(read[format], ours[format]) {
			t.Errorf("crapper reads %s reports from %q, and alamino from %q", format, read[format], ours[format])
		}
	}
}

func TestACoverageReportNamesTheFilesOfItsUnit(t *testing.T) {
	tree := fstest.MapFS{
		"apps/web/package.json":                           {},
		"apps/web/src/App.jsx":                            {},
		"api/go.mod":                                      {Data: []byte("module example.com/api\n")},
		"api/handlers/orders.go":                          {},
		"target/coverage/javascript/apps__web/lcov.info":  {},
		"target/coverage/python/lcov.info":                {},
		"target/coverage/javascript/apps__gone/lcov.info": {},
		"api/target/coverage/go/coverage.out":             {},
	}
	reports, err := CoverageReports(tree, []string{"apps/web/src/App.jsx", "api/handlers/orders.go"})
	if err != nil {
		t.Fatal(err)
	}
	folders := map[string]string{}
	for _, r := range reports {
		folders[r.File] = r.Folder
	}
	want := map[string]string{
		"target/coverage/javascript/apps__web/lcov.info":  "apps/web",
		"target/coverage/python/lcov.info":                ".",
		"target/coverage/javascript/apps__gone/lcov.info": ".",
		"api/target/coverage/go/coverage.out":             ".",
	}
	if !maps.Equal(folders, want) {
		t.Errorf("the reports and their folders are %v, want %v", folders, want)
	}
	for _, r := range reports {
		switch r.File {
		case "target/coverage/javascript/apps__web/lcov.info":
			top := t.TempDir()
			for name, want := range map[string]string{
				"src/App.jsx":                   "apps/web/src/App.jsx",
				"../../api/x.js":                "api/x.js",
				filepath.Join(top, "api/x.js"):  "api/x.js",
				"../../../elsewhere/x.js":       "",
				filepath.Join(t.TempDir(), "x"): "",
			} {
				if got, ok := r.Named(name, top); got != want || ok != (want != "") {
					t.Errorf("the LCOV report names %q as %q, %v, want %q", name, got, ok, want)
				}
			}
		case "api/target/coverage/go/coverage.out":
			for name, want := range map[string]string{
				"example.com/api/handlers/orders.go": "api/handlers/orders.go",
				"example.com/apiary/x.go":            "",
				"example.com/other/x.go":             "",
			} {
				if got, ok := r.Named(name); got != want || ok != (want != "") {
					t.Errorf("the cover profile names %q as %q, %v, want %q", name, got, ok, want)
				}
			}
		}
	}
}
