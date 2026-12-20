package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mika-rafie/alamino/internal/buildinfo"
)

// The window can call every exported method of Service. This list is the whole
// surface, so a new binding is a deliberate change to this test.
func TestTheWindowCanCallOnlyTheListedMethods(t *testing.T) {
	want := []string{
		"About", "AddProject", "AddTask", "AddTaskFromPlanItem", "AnswerTask", "ApprovePullRequest", "Board",
		"CaptureSessions", "CheckRecipe", "ConfirmRecipe", "CopyCandidates", "DropRecipeFolder", "DropTask",
		"MarkTaskDone", "MeasureQuality", "OpenExternal", "OpenPullRequest", "PlanItem", "Plans", "Project",
		"Projects", "ProposedRecipe", "Quality", "Recipe", "RecipeNotice", "RefreshPlans", "RefreshProject",
		"RemoveProject", "ReportViolation", "ResetRecipe", "RetryTask", "SendBack", "Sessions", "SetProjectMission",
		"SetProjectPlanPatterns", "SetProjectTitle", "SetRecipeCopy", "SetRecipeFolder", "SetUpTools",
		"ShowPullRequest", "StartTask", "Starting", "StopCheck", "StopMeasurement", "StopOpening", "StopSetup",
		"Task", "Tasks", "Tools", "ToolsNotice", "UpdateFromBase",
	}

	serviceType := reflect.TypeFor[*Service]()
	var got []string
	for i := range serviceType.NumMethod() {
		got = append(got, serviceType.Method(i).Name)
	}
	slices.Sort(got)

	if !slices.Equal(got, want) {
		t.Fatalf("the window can call %v, want %v", got, want)
	}
}

func TestAboutReportsTheBuild(t *testing.T) {
	setBuild(t, "v2.0.0", "abc1234", "2026-12-16")

	got := New(Options{}).About()

	want := About{Version: "v2.0.0", Commit: "abc1234", Date: "2026-12-16"}
	if got != want {
		t.Fatalf("About() = %+v, want %+v", got, want)
	}
}

func TestAboutLeavesOutWhatTheBuildWasNotTold(t *testing.T) {
	setBuild(t, "dev", "unknown", "unknown")

	got := New(Options{}).About()

	if got.Commit != "" || got.Date != "" {
		t.Fatalf("About() = %+v, want an empty commit and date", got)
	}
	if got.Version == "" {
		t.Fatal("About() has no version at all")
	}
}

func setBuild(t *testing.T, version, commit, date string) {
	t.Helper()
	oldVersion, oldCommit, oldDate := buildinfo.Version, buildinfo.Commit, buildinfo.Date
	t.Cleanup(func() {
		buildinfo.Version, buildinfo.Commit, buildinfo.Date = oldVersion, oldCommit, oldDate
	})
	buildinfo.Version, buildinfo.Commit, buildinfo.Date = version, commit, date
}

func TestOpenExternalOpensAnHTTPSAddress(t *testing.T) {
	var opened []string
	service := New(Options{OpenURL: func(address string) error {
		opened = append(opened, address)
		return nil
	}})

	address := "https://github.com/mika-rafie/alamino/pull/1?diff=split#files"
	if err := service.OpenExternal(address); err != nil {
		t.Fatalf("OpenExternal(%q): %v", address, err)
	}
	if !slices.Equal(opened, []string{address}) {
		t.Fatalf("opened %q, want only %q", opened, address)
	}
}

func TestOpenExternalRefusesEverythingElse(t *testing.T) {
	refused := map[string]string{
		"a file":                  "file:///etc/hosts",
		"plain http":              "http://github.com/mika-rafie/alamino",
		"a script":                "javascript:alert(1)",
		"a program scheme":        "ms-msdt:/id",
		"an uppercase file":       "FILE:///etc/hosts",
		"no scheme":               "github.com/mika-rafie/alamino",
		"a relative path":         "/etc/hosts",
		"no host":                 "https:///pull/1",
		"a login in the address":  "https://github.com@example.org/",
		"a password":              "https://user:secret@example.org/",
		"a line break":            "https://example.org/\nfile:///etc/hosts",
		"a tab":                   "https://example.org/\tx",
		"empty":                   "",
		"spaces only":             "   ",
		"data":                    "data:text/html,<p>x</p>",
		"longer than any address": "https://example.org/" + strings.Repeat("a", maxAddressLength),
	}

	for name, address := range refused {
		t.Run(name, func(t *testing.T) {
			opened := false
			service := New(Options{OpenURL: func(string) error {
				opened = true
				return nil
			}})

			if err := service.OpenExternal(address); err == nil {
				t.Fatalf("OpenExternal(%q) was accepted", address)
			}
			if opened {
				t.Fatalf("OpenExternal(%q) reached the system browser", address)
			}
		})
	}
}

// The window draws a link as one it may open only when the address is one
// this side opens. testdata/addresses.json says, for each address, whether
// OpenExternal takes it and what the window would send for it, and
// frontend/src/Markdown.test.tsx reads the same file.
func TestTheWindowOpensOnlyWhatOpenExternalTakes(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "addresses.json"))
	if err != nil {
		t.Fatal(err)
	}
	var table []struct {
		Address string  `json:"address"`
		Bridge  bool    `json:"bridge"`
		Window  *string `json:"window"`
	}
	if err := json.Unmarshal(data, &table); err != nil {
		t.Fatal(err)
	}
	if len(table) == 0 {
		t.Fatal("the table holds no address")
	}
	for _, row := range table {
		if _, err := externalAddress(row.Address); (err == nil) != row.Bridge {
			t.Errorf("externalAddress(%q) error = %v, want taken = %v", row.Address, err, row.Bridge)
		}
		if row.Window == nil {
			continue
		}
		if _, err := externalAddress(*row.Window); err != nil {
			t.Errorf("the window would send %q for %q, and it is refused: %v", *row.Window, row.Address, err)
		}
	}
}

func TestOpenExternalReportsABrowserThatFails(t *testing.T) {
	failure := errors.New("no browser")
	service := New(Options{OpenURL: func(string) error { return failure }})

	err := service.OpenExternal("https://example.org/")
	if !errors.Is(err, failure) {
		t.Fatalf("OpenExternal error = %v, want it to wrap %v", err, failure)
	}
}

func TestOpenExternalWithoutABrowserFails(t *testing.T) {
	if err := New(Options{}).OpenExternal("https://example.org/"); err == nil {
		t.Fatal("OpenExternal succeeded with no way to open a browser")
	}
}

func TestReportViolationWritesOneBoundedLogLine(t *testing.T) {
	var out bytes.Buffer
	service := New(Options{Log: slog.New(slog.NewTextHandler(&out, nil))})

	service.ReportViolation(Violation{
		Directive:   "script-src-elem",
		BlockedURI:  "inline\nlevel=ERROR msg=forged",
		SourceFile:  strings.Repeat("é", 400),
		Line:        12,
		Disposition: "enforce",
	})

	logged := out.String()
	if got := strings.Count(logged, "\n"); got != 1 {
		t.Fatalf("the report took %d log lines, want 1:\n%s", got, logged)
	}
	for _, want := range []string{"content security policy violation", "directive=script-src-elem", "line=12", "disposition=enforce"} {
		if !strings.Contains(logged, want) {
			t.Errorf("the log line lacks %q:\n%s", want, logged)
		}
	}
	if len(logged) > 1200 {
		t.Fatalf("the log line has %d bytes, so a long field was not cut", len(logged))
	}
	if !utf8.ValidString(logged) {
		t.Fatal("a long field was cut in the middle of a character")
	}
}
