package result

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/pack/packtest"
	"github.com/mika-rafie/alamino/internal/quality"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/title"
)

var update = flag.Bool("update", false, "write the golden bodies again")

func ptr[T any](v T) *T { return &v }

// measured is a measurement of commit by the same tools as every other in
// these tests.
func measured(commit string, crap float64, above, alike, killed, lived int, coverage float64) *Measurement {
	return &Measurement{
		Commit: commit,
		Tools:  "tools-digest",
		Scores: quality.Scores{
			Functions:  ptr(120),
			CRAPWorst:  ptr(crap),
			CRAPAbove:  ptr(above),
			Duplicates: ptr(alike),
			Mutation:   &quality.Mutation{Killed: killed, Survived: lived},
			Coverage:   ptr(coverage),
		},
		Runs: []ToolRun{{Tool: "crapper", Outcome: setup.Passed}, {Tool: "dryer", Outcome: setup.Passed}, {Tool: "mutator", Outcome: setup.Passed}},
	}
}

// cardOf is a card that went down p, written by its role author and swept
// by the role after it.
func cardOf(t *testing.T, p *pack.Pack, author string) Facts {
	t.Helper()
	names := p.RoleNames()
	at := -1
	for i, name := range names {
		if name == author {
			at = i
		}
	}
	if at < 0 || at+1 >= len(names) {
		t.Fatalf("the pack %s has no role after %s", p.Name(), author)
	}
	sweeper := names[at+1]
	roles := make([]Role, len(names))
	for i, name := range names {
		roles[i] = Role{
			Name: name, Agent: "claude", Commits: i + 1, Audits: i,
			Tokens: Tokens{Input: int64(1000 * (i + 1) * 117), Output: int64(900 * (i + 1)), Reported: true},
			Wall:   time.Duration(i+1)*4*time.Minute + 12*time.Second,
		}
	}
	roles[len(roles)-1].Tokens = Tokens{}
	after := measured("0123456789abcdef0123456789abcdef01234567", 8.5, 2, 4, 40, 3, 0.734)
	after.Survivors = []quality.Form{
		{Source: "src/cart.py", ID: "total", Line: 14, Killed: 5, Survived: 2},
		{Source: "src/cart.py", ID: "add", Line: 30, Killed: 4, Survived: 0},
		{Source: "web/Cart.jsx", ID: "Cart", Line: 7, Killed: 2, Survived: 1},
	}
	after.Commands = []setup.Command{
		{Folder: ".", Step: "install", Command: "pip install -r requirements.txt", Outcome: setup.Passed, Millis: 7700},
		{Folder: ".", Step: "test", Command: "pytest -q", Outcome: setup.Passed, Millis: 64200},
		{Folder: "web", Step: "lint", Command: "pnpm lint", Outcome: setup.Failed, ExitCode: 1, Millis: 3100},
	}
	return Facts{
		Task: Task{
			Title: "Keep the total of the cart when an item is removed",
			Text:  "The total of the cart goes back to zero when an item is removed.\nIt should keep the sum of the items left.",
		},
		Convention: title.Default(),
		Pack: Pack{
			Name: p.Name(), Recommended: p.Name(),
			Reasons: "A small utility: one Python package and one page.\nNo business rule needs an acceptance test.",
		},
		Roles:  roles,
		Author: author,
		Changes: []Change{
			{Path: "src/cart.py", Added: 12, Deleted: 3, Roles: []string{author, sweeper}},
			{Path: "tests/test_cart.py", Added: 30, Deleted: 0, Roles: []string{author}},
			{Path: "src/money.py", Added: 4, Deleted: 9, Roles: []string{sweeper}},
			{Path: "web/Cart.jsx", Added: 2, Deleted: 2, Roles: []string{sweeper}},
			{Path: "docs/cart.png", Binary: true, Roles: []string{author}},
			{Path: "README.md", Added: 1, Deleted: 1, Roles: []string{author}},
		},
		Before: measured("fedcba9876543210fedcba9876543210fedcba98", 9.0, 1, 4, 35, 2, 0.75),
		After:  after,
	}
}

func TestTheBodyOfACardOfTheTwoPack(t *testing.T) {
	lib, err := pack.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := lib.Pack("two-pack")
	if !ok {
		t.Fatal("no two-pack")
	}
	// The two-pack's first role writes the change.
	golden(t, "two-pack", cardOf(t, p, p.Entry().Name))
}

func TestTheBodyOfACardOfAPackWithOtherRoles(t *testing.T) {
	p := packtest.Pack(t, "relay")
	facts := cardOf(t, p, "maker")
	facts.Convention = title.Convention{Kind: title.Prefix, Prefixes: []string{"web", "src"}}
	facts.Pack.Recommended = "pair"
	facts.Pack.FromSurvey = true
	// A file only the role before the author changed is not a sweep.
	facts.Changes = append(facts.Changes, Change{Path: "features/cart.feature", Added: 9, Roles: []string{"scout"}})
	facts.WhatChanged = "- The cart keeps its total when an item goes.\n- The money helpers round once."
	golden(t, "relay", facts)
}

func golden(t *testing.T, name string, facts Facts) {
	t.Helper()
	pr, err := Compose(facts)
	if err != nil {
		t.Fatal(err)
	}
	checkStructure(t, pr.Body)
	got := "# " + pr.Title + "\n\n" + pr.Body
	file := filepath.Join("testdata", name+".md")
	if *update {
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("%v (run the test with -update to write it)", err)
	}
	if got != string(want) {
		t.Errorf("the pull request is not %s:\n%s", file, got)
	}
}
