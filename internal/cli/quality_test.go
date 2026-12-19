package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/quality"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

func TestAProjectWithNoToolsIsNotMeasuredAndSaysWhy(t *testing.T) {
	useHome(t)
	t.Setenv(qualitytools.PythonVariable, filepath.Join(t.TempDir(), "no-python"))
	ok(t, "project", "add", gittest.NewGitHub(t).Checkout("acme/shop", shop(t)).Dir)

	code, stdout, stderr := run(t, "quality", "show", "--project", "shop")
	if code != 0 || stderr != "" {
		t.Fatalf("quality show: code %d, stderr %q", code, stderr)
	}
	for _, want := range []string{"shop has not been measured.", "You cannot\n  Measure               The quality tools are not set up: set them up first.\n" +
		"  Stop the measurement  No measurement of this project is running."} {
		if !strings.Contains(stdout, want) {
			t.Errorf("quality show does not say %q:\n%s", want, stdout)
		}
	}

	code, stdout, _ = run(t, "quality", "show", "--project", "shop", "--json")
	var q core.Quality
	if code != 0 || json.Unmarshal([]byte(stdout), &q) != nil || q.Samples == nil || len(q.Samples) != 0 || q.Project != "shop" {
		t.Fatalf("quality show --json: code %d\n%s", code, stdout)
	}
	if control, _ := q.Status.Control(status.Measure); control.Enabled {
		t.Errorf("Measure is enabled with no tools: %+v", control)
	}

	code, stdout, stderr = run(t, "quality", "measure", "--project", "shop")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "Measure is not possible for shop. The quality tools are not set up") {
		t.Errorf("quality measure with no tools: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if code, _, stderr := run(t, "quality", "measure", "--project", "shop", "--no-mutation", "--mutate", "a.py"); code == 0 || !strings.Contains(stderr, "none of the others can be") {
		t.Errorf("--mutate with --no-mutation: code %d, stderr %q", code, stderr)
	}
}

func TestASampleIsPrintedAsText(t *testing.T) {
	worst, coverage, crap := 30.0, 0.5, 30.0
	functions, above, alike := 4, 3, 1
	at := time.Date(2026, 5, 6, 7, 8, 0, 0, time.UTC)
	sample := core.Sample{
		Commit: "0123456789abcdef", MeasuredAt: &at,
		Scores: quality.Scores{Functions: &functions, CRAPWorst: &worst, CRAPAbove: &above, Duplicates: &alike, Coverage: &coverage,
			Mutation: &quality.Mutation{Killed: 2, Survived: 1, Uncovered: 1}, Covered: quality.Count{Covered: 6, Total: 12}},
		TestsPassed: 1,
		Detail: core.SampleDetail{
			Files: 3, Mutated: []string{"api/app/main.py"},
			Worst:      []quality.Function{{Namespace: "app.\x1b[2Jmain", Name: "f", Complexity: 12, CRAP: &crap}},
			Duplicates: []quality.Duplicate{{Score: 0.9, Left: quality.Span{File: "a.py", Start: 1, End: 4}, Right: quality.Span{File: "b.py", Start: 2, End: 5}}},
			Survivors:  []quality.Form{{Source: "api/app/main.py", ID: "defn/f", Line: 1, Killed: 2, Survived: 1}},
			Commands:   []setup.Command{{Folder: "api", Step: "test", Command: "pytest", Outcome: setup.Passed, Millis: 1200}},
			Tools:      []core.ToolRun{{Tool: "mutator", Outcome: setup.Passed, ExitCode: 3, Millis: 2500}},
		},
	}
	var out bytes.Buffer
	if err := printQuality(&out, core.Quality{Project: "shop", Samples: []core.Sample{sample, sample}}); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		"shop: commit 0123456789ab, measured 2026-05-06 07:08.",
		"CRAP        worst 30.0, 3 of 4 functions above 10",
		"Duplicates  1 pair",
		"Mutation    2 killed, 1 lived, 1 places no test runs, in 1 file",
		"Coverage    50.0% (6 of 12 statements and lines)",
		`30.0  complexity 12  coverage -  app.\x1b[2Jmain f`,
		"0.90  a.py:1-4  b.py:2-5",
		"api/app/main.py:1  defn/f  1 lived, 2 killed",
		"passed     api  test     pytest  1.2s",
		"passed          tool     mutator  exit 3  2.5s",
		"The measurements before",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the sample does not print %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "\x1b") {
		t.Errorf("a character a terminal obeys was printed:\n%q", text)
	}
}

// The scores of a tool that did not pass are said to be not taken, in the
// text and as null in the JSON, and never printed as zeros.
func TestAScoreNotTakenIsNotPrintedAsAZero(t *testing.T) {
	at := time.Date(2026, 5, 6, 7, 8, 0, 0, time.UTC)
	sample := core.Sample{
		Commit: "0123456789abcdef", MeasuredAt: &at,
		Detail: core.SampleDetail{
			Files: 3, Mutated: []string{"api/app/main.py"},
			Tools: []core.ToolRun{
				{Tool: "crapper", Outcome: setup.Failed, ExitCode: 1},
				{Tool: "dryer", Outcome: setup.Failed, ExitCode: 2},
				{Tool: "mutator", Outcome: setup.Failed, ExitCode: 1},
			},
		},
	}
	var out bytes.Buffer
	if err := printQuality(&out, core.Quality{Project: "shop", Samples: []core.Sample{sample, sample}}); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		"CRAP        not taken: crapper did not pass, and what it printed is in the log",
		"Duplicates  not taken: dryer did not pass, and what it printed is in the log",
		"Mutation    not taken: mutator did not pass on 1 file, and what it printed is in the log",
		"0123456789ab  2026-05-06 07:08  -           -         -           -              -",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the sample does not print %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "none ran") {
		t.Errorf("a mutation that did not pass is printed as none run:\n%s", text)
	}

	var shown bytes.Buffer
	if err := printJSON(&shown, sample); err != nil {
		t.Fatal(err)
	}
	var read struct {
		Scores map[string]any `json:"scores"`
	}
	if err := json.Unmarshal(shown.Bytes(), &read); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"functions", "crapAbove", "duplicates", "mutation"} {
		if value, ok := read.Scores[name]; !ok || value != nil {
			t.Errorf("the JSON gives %s as %v, want null", name, value)
		}
	}
}
