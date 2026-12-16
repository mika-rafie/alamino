package main

import (
	"bytes"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestOwnViolationsLeavesOutThePlantedScriptOnce(t *testing.T) {
	planted := loggedViolation{directive: "script-src-elem", blocked: "inline"}
	style := loggedViolation{directive: "style-src-elem", blocked: "inline"}

	tests := []struct {
		name   string
		logged []loggedViolation
		want   []string
	}{
		{"nothing logged", nil, nil},
		{"only the planted script", []loggedViolation{planted}, nil},
		{"an inline script of the interface as well", []loggedViolation{planted, planted}, []string{"script-src-elem inline"}},
		{"another violation", []loggedViolation{style}, []string{"style-src-elem inline"}},
		{"both", []loggedViolation{style, planted}, []string{"style-src-elem inline"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ownViolations(tt.logged); !slices.Equal(got, tt.want) {
				t.Fatalf("ownViolations() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWithInlineScriptChangesOnlyIndex(t *testing.T) {
	built := fstest.MapFS{
		"index.html":    {Data: []byte("<html><head><title>x</title></head><body></body></html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}

	changed, err := withInlineScript(built)
	if err != nil {
		t.Fatal(err)
	}

	index, err := fs.ReadFile(changed, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(index), inlineScript+"</head>") {
		t.Fatalf("index.html does not hold the inline script before </head>:\n%s", index)
	}
	script, err := fs.ReadFile(changed, "assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(script, built["assets/app.js"].Data) {
		t.Fatalf("assets/app.js was changed to %q", script)
	}
}

func TestWithInlineScriptNeedsAPageToChange(t *testing.T) {
	for name, built := range map[string]fstest.MapFS{
		"no index.html": {"assets/app.js": {Data: []byte("x")}},
		"no head":       {"index.html": {Data: []byte("<html><body></body></html>")}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := withInlineScript(built); err == nil {
				t.Fatal("withInlineScript accepted a frontend it cannot change")
			}
		})
	}
}

func TestReportFailsWhenACheckFails(t *testing.T) {
	var out bytes.Buffer

	passed := report(&out, []check{
		{name: "first", passed: true},
		{name: "second", passed: false, detail: "why"},
	})

	if passed {
		t.Fatal("report passed with a failed check")
	}
	for _, want := range []string{"ok    first", "FAIL  second", "      why"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the report lacks %q:\n%s", want, out.String())
		}
	}
}

func TestTheProbeHoldsItsPlaceholderOnce(t *testing.T) {
	if got := strings.Count(probeScript, expectedTextPlaceholder); got != 1 {
		t.Fatalf("probe.js holds the placeholder %d times, want 1", got)
	}
}
