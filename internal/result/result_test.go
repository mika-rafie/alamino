package result

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/pack/packtest"
	"github.com/mika-rafie/alamino/internal/quality"
	"github.com/mika-rafie/alamino/internal/scm"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/title"
)

// mark is in every hostile value, so a test can tell where each one ended
// up.
const mark = "INJECTED"

// hostile are values that would render as markup, a link, a mention, a
// reference or a structure of their own if they were put in Markdown as
// they are.
var hostile = []string{
	"<script>alert('" + mark + "')</script>",
	"<img src=x onerror=" + mark + ">",
	"<!-- " + mark + " -->",
	"# " + mark + " heading",
	"## Pipeline " + mark,
	"---\n" + mark + "\n===",
	"| " + mark + " | cell |\n| --- | --- |",
	"[" + mark + "](javascript:alert(1))",
	"![" + mark + "](https://example.com/x.png)",
	"@" + mark + " and #12, Closes #1",
	"```\n" + mark + "\n```",
	"~~~\n" + mark + "\n~~~~",
	"````` " + mark + " `` ``` `",
	"`" + mark,
	mark + "`",
	"*" + mark + "* _" + mark + "_ **" + mark + "** ~~" + mark + "~~",
	"&lt;" + mark + "&gt; &amp; &#60;",
	mark + "\r\n## Testing\r",
	mark + "\x1b[31m\x00\x07\u009b",
	"\u202e" + mark + "\u202c\u2066",
	"https://example.com/" + mark + " www.example.com",
	"    " + mark + " indented",
	"> " + mark + " quote",
	"- [ ] " + mark,
	"\\`" + mark + "\\`",
	strings.Repeat("`", 40) + mark,
}

// hostileFacts are the facts of a card in which every value from outside
// is hostile.
func hostileFacts(t *testing.T) Facts {
	t.Helper()
	all := strings.Join(hostile, "\n")
	f := cardOf(t, packtest.Pack(t, "relay"), "maker")
	f.Task = Task{Title: all, Text: all}
	f.WhatChanged = all
	f.Pack = Pack{Name: hostile[0], Recommended: hostile[3], Reasons: all, FromSurvey: true}
	for i := range f.Roles {
		f.Roles[i].Agent = hostile[(i+5)%len(hostile)]
	}
	f.Roles = append(f.Roles, Role{Name: hostile[6], Agent: hostile[7]})
	for i, value := range hostile {
		f.Changes = append(f.Changes, Change{Path: value + fmt.Sprint(i), Added: i, Roles: []string{"warden", hostile[i]}})
		f.Changes = append(f.Changes, Change{Path: "area" + fmt.Sprint(i) + "/" + value})
		f.After.Survivors = append(f.After.Survivors, quality.Form{Source: value, ID: value, Line: i, Survived: 1})
		f.After.Commands = append(f.After.Commands, setup.Command{Folder: value, Step: "test", Command: value, Outcome: setup.Failed, ExitCode: 2})
		f.After.Runs = append(f.After.Runs, ToolRun{Tool: value, Outcome: setup.Outcome(value)})
	}
	f.After.Commit = hostile[1]
	f.Before.Commit = hostile[2]
	return f
}

func TestTextFromOutsideIsShownAsText(t *testing.T) {
	f := hostileFacts(t)
	pr, err := Compose(f)
	if err != nil {
		t.Fatal(err)
	}
	r := checkStructure(t, pr.Body)
	if strings.Contains(r.prose, mark) {
		t.Errorf("text from outside is outside code:\n%s", pr.Body)
	}
	if n := strings.Count(r.code, mark); n < 10*len(hostile) {
		t.Errorf("the code of the body holds %d of the hostile values, want them all, several times over", n)
	}
	if !strings.Contains(r.code, "<script>alert('"+mark+"')</script>") {
		t.Error("a value from outside is not shown as it was written")
	}
	for _, r := range pr.Body {
		if r < 0x20 && r != '\n' && r != '\t' || r >= 0x7f && r <= 0x9f || isDirection(r) {
			t.Errorf("the body holds the control character %U", r)
		}
	}
	if strings.Contains(pr.Body, "\r") {
		t.Error("the body holds a carriage return")
	}
	if scm.PRBodyLen(pr.Body) > scm.MaxPRBodyChars {
		t.Errorf("the body is %d long", scm.PRBodyLen(pr.Body))
	}

	if strings.ContainsAny(pr.Title, "\n\r\x00\x1b\u202e") || scm.PRBodyLen(pr.Title) > MaxTitleChars {
		t.Errorf("the title is not one clean line within %d: %q", MaxTitleChars, pr.Title)
	}
}

func TestNoSignatureAndNoCoAuthor(t *testing.T) {
	pr, err := Compose(cardOf(t, packtest.Pack(t, "pair"), "maker"))
	if err != nil {
		t.Fatal(err)
	}
	lower := strings.ToLower(pr.Body)
	for _, word := range []string{"co-authored-by", "generated with", "signed-off-by", "alamino"} {
		if strings.Contains(lower, word) {
			t.Errorf("the body holds %q", word)
		}
	}
}

// long is a text of n lines of the given width.
func long(n, width int) string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("%05d ", i) + strings.Repeat("w", width)
	}
	return strings.Join(lines, "\n")
}

func TestALongBodyIsCutByItsPartsWithinTheLimit(t *testing.T) {
	huge := func() Facts {
		f := cardOf(t, packtest.Pack(t, "relay"), "maker")
		f.Task.Text = long(2000, 60)
		f.WhatChanged = long(5000, 60)
		f.Pack.Reasons = long(3000, 60)
		for i := range 20000 {
			f.Changes = append(f.Changes, Change{Path: fmt.Sprintf("area%d/file%05d.go", i%3000, i), Added: 1, Roles: []string{"warden"}})
		}
		for i := range 3000 {
			f.After.Commands = append(f.After.Commands, setup.Command{Folder: ".", Step: "test", Command: fmt.Sprintf("test %d", i), Outcome: setup.Failed, ExitCode: 1})
			f.After.Survivors = append(f.After.Survivors, quality.Form{Source: fmt.Sprintf("s%d.go", i), ID: "f", Survived: 1})
		}
		return f
	}
	for name, limit := range map[string]int{"GitHub's limit": scm.MaxPRBodyChars, "a quarter of it": scm.MaxPRBodyChars / 4, "very little": 4000} {
		t.Run(name, func(t *testing.T) {
			pr, err := compose(huge(), limit)
			if err != nil {
				t.Fatal(err)
			}
			if n := scm.PRBodyLen(pr.Body); n > limit {
				t.Fatalf("the body is %d long, over %d", n, limit)
			}
			if strings.Contains(pr.Body, "(description truncated)") {
				t.Error("the body was clamped instead of cut by its parts")
			}
			checkStructure(t, pr.Body)
			if !strings.Contains(pr.Body, "is left out to keep this description within GitHub's limit") {
				t.Error("the body does not say what it left out")
			}
		})
	}
}

// partsOf are the parts of the body of f, by rank, as fit left them.
func partsOf(t *testing.T, f Facts, limit int) (map[int]*part, string) {
	t.Helper()
	ct, err := composeTitle(f.Task.Title, f.Convention, f.Changes)
	if err != nil {
		t.Fatal(err)
	}
	b := sections(f, ct)
	text := b.fit(limit)
	parts := map[int]*part{}
	for _, piece := range b {
		if p, ok := piece.(*part); ok {
			parts[p.rank] = p
		}
	}
	return parts, text
}

func TestWhatMattersLeastIsCutFirst(t *testing.T) {
	f := cardOf(t, packtest.Pack(t, "relay"), "maker")
	f.WhatChanged = long(3000, 40)
	f.Task.Text = long(50, 40)
	for i := range 400 {
		f.Changes = append(f.Changes, Change{Path: fmt.Sprintf("swept/file%03d.go", i), Roles: []string{"Polisher"}})
	}
	parts, text := partsOf(t, f, scm.MaxPRBodyChars)
	summary, intent, swept := parts[rankSummary], parts[rankIntent], parts[rankAfterAuthor]
	if summary.keep == 0 || summary.keep == summary.size {
		t.Errorf("the summary keeps %d of %d pieces, want it cut", summary.keep, summary.size)
	}
	if intent.keep != intent.size || swept.keep != swept.size {
		t.Error("a part that matters more was cut before the summary was")
	}
	if !strings.Contains(text, "The rest of the summary, ") {
		t.Error("the cut of the summary is not said")
	}

	// With less room, the summary goes whole, then the task, and the files
	// changed only after the author are kept to the last.
	parts, text = partsOf(t, f, 6000)
	if parts[rankSummary].keep != 0 || parts[rankIntent].keep != 0 {
		t.Errorf("the summary keeps %d and the task %d, want both gone", parts[rankSummary].keep, parts[rankIntent].keep)
	}
	if swept := parts[rankAfterAuthor]; swept.keep == 0 || swept.keep == swept.size {
		t.Errorf("the files after the author keep %d of %d, want them cut last", swept.keep, swept.size)
	}
	for _, said := range []string{"All of the summary is left out", "All of the task is left out", "more, left out to keep this description within GitHub's limit"} {
		if !strings.Contains(text, said) {
			t.Errorf("the body does not say %q", said)
		}
	}
	checkStructure(t, text)
}

func TestAOneLineTextIsCutCloseToTheLimit(t *testing.T) {
	f := cardOf(t, packtest.Pack(t, "pair"), "maker")
	f.Task.Text = strings.Repeat("x", 3*scm.MaxPRBodyChars)
	pr, err := Compose(f)
	if err != nil {
		t.Fatal(err)
	}
	if n := scm.PRBodyLen(pr.Body); n > scm.MaxPRBodyChars || n < scm.MaxPRBodyChars-2*chunk {
		t.Errorf("the body is %d long, want it close to %d", n, scm.MaxPRBodyChars)
	}
	checkStructure(t, pr.Body)
}

func TestAMissingFactIsSaidPlainly(t *testing.T) {
	pr, err := Compose(Facts{Task: Task{Title: "fix: keep the total"}, Convention: title.Default()})
	if err != nil {
		t.Fatal(err)
	}
	checkStructure(t, pr.Body)
	for _, said := range []string{
		"The task has no text beyond its title.",
		"The final diff changes no file.",
		"- Size: the final diff changes no file.",
		"not known, because which role writes it is not recorded.",
		"- The final commit was not measured, so no score, mutant or check of it is recorded.",
		"The final commit was not measured, so the app's own test run and its scores are not recorded.",
		"The pack the card went down is not recorded.",
		"No run of a role is recorded.",
	} {
		if !strings.Contains(pr.Body, said) {
			t.Errorf("the body does not say %q:\n%s", said, pr.Body)
		}
	}
	for _, invented := range []string{"0 commits", "0.0%", "| Coverage"} {
		if strings.Contains(pr.Body, invented) {
			t.Errorf("the body states %q, which was not recorded", invented)
		}
	}
}

// A quality tool that did not run because the tools are not set up did not
// fail: it is said to be not measured, with why, and the checks that did not
// pass count only what ran.
func TestAToolThatWasNotSetUpIsNotMeasuredRatherThanFailed(t *testing.T) {
	f := cardOf(t, packtest.Pack(t, "pair"), "maker")
	f.After.Runs = []ToolRun{
		{Tool: "crapper", Outcome: setup.Skipped, Note: ToolsNotSetUp},
		{Tool: "dryer", Outcome: setup.Skipped, Note: ToolsNotSetUp},
		{Tool: "mutator", Outcome: setup.Skipped, Note: "it`s held"},
	}
	pr, err := Compose(f)
	if err != nil {
		t.Fatal(err)
	}
	checkStructure(t, pr.Body)
	for _, said := range []string{
		"- Checks that did not pass: 1.\n",
		"- Not measured: the quality tools `crapper` and `dryer`, because the quality tools are not set up.\n",
		"- Not measured: the quality tool `mutator`, because ``it`s held``.\n",
	} {
		if !strings.Contains(pr.Body, said) {
			t.Errorf("the body does not say %q:\n%s", said, pr.Body)
		}
	}
	if strings.Contains(pr.Body, ": skipped") {
		t.Errorf("a tool that did not run is said to be a check that did not pass:\n%s", pr.Body)
	}

	// With no command and no tool that ran, none ran.
	f.After.Commands = nil
	if pr, _ = Compose(f); !strings.Contains(pr.Body, "- Checks that did not pass: none ran on the final commit.\n") {
		t.Errorf("the body does not say no check ran:\n%s", pr.Body)
	}
	// With what ran passing, none failed.
	f.After.Runs = append(f.After.Runs, ToolRun{Tool: "crapper", Outcome: setup.Passed})
	if pr, _ = Compose(f); !strings.Contains(pr.Body, "- Checks that did not pass: none.\n") {
		t.Errorf("the body does not say no check failed:\n%s", pr.Body)
	}
}

func TestScoresAreComparedOnlyWhenBothCommitsWereMeasuredByTheSameTools(t *testing.T) {
	f := cardOf(t, packtest.Pack(t, "pair"), "maker")
	f.After.Scores.Coverage = nil
	f.After.Scores.Mutation = nil
	pr, err := Compose(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, said := range []string{
		"  - Coverage: 75.0% before, not taken on the final commit\n",
		"  - Functions above CRAP 10: 1 before, 2 after\n",
		"| Coverage | 75.0% | not taken |",
		"- Surviving mutants: not known, because no mutation testing ran on the final commit, or it did not pass.",
	} {
		if !strings.Contains(pr.Body, said) {
			t.Errorf("the body does not say %q", said)
		}
	}
	if strings.Contains(pr.Body, "Worst CRAP score: ") {
		t.Error("a score that got better is said to be worse")
	}

	f.Before.Tools = "other tools"
	if pr, _ = Compose(f); !strings.Contains(pr.Body, "- Score changes: not compared, because the commit the card started from was measured by other tools.") ||
		!strings.Contains(pr.Body, "| Score | Final commit |") {
		t.Errorf("scores of other tools are compared:\n%s", pr.Body)
	}
	// A final commit measured without the tools has no score to blame the
	// card for.
	f.Before.Tools, f.After.Tools = f.After.Tools, ""
	if pr, _ = Compose(f); !strings.Contains(pr.Body, "- Score changes: not compared, because the quality tools did not run on the final commit.") ||
		!strings.Contains(pr.Body, "The quality tools did not run on the final commit, so these are its scores alone:") ||
		strings.Contains(pr.Body, "not taken on the final commit") {
		t.Errorf("the scores of a final commit the tools did not measure are compared:\n%s", pr.Body)
	}
	f.Before = nil
	if pr, _ = Compose(f); !strings.Contains(pr.Body, "- Score changes: not known, because the commit the card started from was not measured.") {
		t.Errorf("a score of a commit not measured is compared:\n%s", pr.Body)
	}
}

func TestTheFilesChangedOnlyAfterTheAuthorAreNamed(t *testing.T) {
	f := cardOf(t, packtest.Pack(t, "relay"), "maker")
	f.Changes = []Change{
		{Path: "a.go", Roles: []string{"scout"}},
		{Path: "b.go", Roles: []string{"maker", "warden"}},
		{Path: "c.go", Roles: []string{"closer", "Polisher", "closer"}},
		{Path: "d.go", Roles: []string{"scout", "warden"}},
		{Path: "e.go"},
	}
	pr, err := Compose(f)
	if err != nil {
		t.Fatal(err)
	}
	want := "- Files changed only by roles after `maker`: 1.\n  - `c.go`, by `Polisher`, `closer`\n- Files no recorded role changed: 1.\n  - `e.go`\n"
	if !strings.Contains(pr.Body, want) {
		t.Errorf("the body does not say\n%s\nit says\n%s", want, pr.Body)
	}

	f.Author = "closer"
	if pr, _ = Compose(f); !strings.Contains(pr.Body, "- Files changed only by roles after `closer`: none.\n") {
		t.Error("files are said to be changed after the last role")
	}
	f.Author = "nobody"
	if pr, _ = Compose(f); !strings.Contains(pr.Body, "- Files changed only by roles after `nobody`: not known, because no run of that role is recorded.\n") {
		t.Error("an author with no run is not said to be unknown")
	}
}

func TestATitleWithNoPrefixIsSaidInTheRisks(t *testing.T) {
	f := cardOf(t, packtest.Pack(t, "pair"), "maker")
	f.Convention = title.Convention{Kind: title.Prefix, Prefixes: []string{"backend", "frontend"}}
	pr, err := Compose(f)
	if err != nil {
		t.Fatal(err)
	}
	want := "- Title: no changed file is in an area the prefixes of the project name (`backend`, `frontend`), so the title has no prefix.\n"
	if !strings.Contains(pr.Body, want) || pr.Title != f.Task.Title {
		t.Errorf("the title %q has no prefix and the body does not say so:\n%s", pr.Title, pr.Body)
	}
}

// A card updated from its default branch counts its diff and its scores
// before from the commit of the default branch it last merged, and the text
// says so.
func TestACardUpdatedFromItsBaseIsComparedWithTheCommitItWasUpdatedFrom(t *testing.T) {
	f := cardOf(t, packtest.Pack(t, "pair"), "maker")
	f.Updated = true
	pr, err := Compose(f)
	if err != nil {
		t.Fatal(err)
	}
	checkStructure(t, pr.Body)
	if !strings.Contains(pr.Body, "The scores of the commit of the default branch the card was last updated from, `") || strings.Contains(pr.Body, "started from") {
		t.Errorf("the body of an updated card does not say what it is compared with:\n%s", pr.Body)
	}
	f.Before = nil
	if pr, _ = Compose(f); !strings.Contains(pr.Body, "- Score changes: not known, because the commit of the default branch the card was last updated from was not measured.") ||
		!strings.Contains(pr.Body, "The commit of the default branch the card was last updated from was not measured, so these are the scores of the final commit alone:") {
		t.Errorf("the body of an updated card with no measurement before:\n%s", pr.Body)
	}
}
