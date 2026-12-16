package main

import (
	"bytes"
	"fmt"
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
	}, true)

	if passed {
		t.Fatal("report passed with a failed check")
	}
	for _, want := range []string{"ok    first", "FAIL  second", "      why", "the window does not hold"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the report lacks %q:\n%s", want, out.String())
		}
	}
}

func TestWithoutThePolicyTheChecksThatRestOnItMustFail(t *testing.T) {
	tests := []struct {
		name    string
		results []check
		holds   bool
		want    string
	}{
		{
			name: "the policy checks fail and the others pass",
			results: []check{
				{name: "drawn", passed: true},
				{name: "no inline script", passed: false, needsPolicy: true},
			},
			holds: true,
			want:  "ok    fails without the policy: no inline script",
		},
		{
			name: "a policy check passes all the same",
			results: []check{
				{name: "drawn", passed: true},
				{name: "no inline script", passed: true, needsPolicy: true},
			},
			holds: false,
			want:  "FAIL  passes without the policy too: no inline script",
		},
		{
			name: "a check that does not rest on the policy fails",
			results: []check{
				{name: "drawn", passed: false, detail: "why"},
				{name: "no inline script", passed: false, needsPolicy: true},
			},
			holds: false,
			want:  "FAIL  drawn",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer

			holds := report(&out, tt.results, false)

			if holds != tt.holds {
				t.Errorf("report() = %v, want %v\n%s", holds, tt.holds, out.String())
			}
			if !strings.Contains(out.String(), tt.want) {
				t.Errorf("the report lacks %q:\n%s", tt.want, out.String())
			}
		})
	}
}

// The checks that rest on the policy are named here on purpose. A new check is
// either added to this count or to the other names, so nobody adds one without
// deciding whether the build without the policy must see it fail.
func TestTheChecksThatRestOnThePolicy(t *testing.T) {
	var resting int
	var others []string
	for _, c := range checks(seenByProbe{}, &observations{}) {
		if c.needsPolicy {
			resting++
			continue
		}
		others = append(others, c.name)
	}

	if resting != 16 {
		t.Errorf("%d checks rest on the policy, want 16", resting)
	}
	want := []string{
		"the interface is drawn and shows the version read from the Go side",
		"the interface itself violates nothing",
		"an https link opens in the system browser, and no other link opens anything",
		"the window is still on the app at the end",
	}
	if !slices.Equal(others, want) {
		t.Errorf("the checks that do not rest on the policy are\n%q\nwant\n%q", others, want)
	}
}

func TestTheProbeTakesItsTwoValues(t *testing.T) {
	for _, enforced := range []bool{true, false} {
		probe, err := probeFor(`Version "2"`, enforced)
		if err != nil {
			t.Fatal(err)
		}

		for _, placeholder := range []string{expectedTextPlaceholder, policyEnforcedPlaceholder} {
			if strings.Contains(probe, placeholder) {
				t.Errorf("the probe still holds %s", placeholder)
			}
		}
		for _, want := range []string{
			`const expectedText = "Version \"2\"";`,
			fmt.Sprintf("const policyEnforced = %v;", enforced),
		} {
			if !strings.Contains(probe, want) {
				t.Errorf("the probe lacks %q", want)
			}
		}
	}
}

func TestTheProgramFailsUntilTheCheckHasJudgedTheWindow(t *testing.T) {
	var stderr bytes.Buffer
	end := &ending{}

	if got := end.status(&stderr); got != 1 {
		t.Errorf("before the check judged the window the status is %d, want 1", got)
	}
	if !strings.Contains(stderr.String(), "closed before the check ended") {
		t.Errorf("an early end is not explained: %q", stderr.String())
	}

	for _, code := range []int{0, 1} {
		stderr.Reset()
		end.judge(code)
		if got := end.status(&stderr); got != code {
			t.Errorf("after the check judged %d the status is %d", code, got)
		}
		if stderr.Len() != 0 {
			t.Errorf("a judged check printed %q", stderr.String())
		}
	}
}
