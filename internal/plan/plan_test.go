package plan

import (
	"context"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

var ctx = context.Background()

func file(text string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(text)}
}

func TestFindReturnsTheFilesNamedAsPlansAndNoOther(t *testing.T) {
	tree := fstest.MapFS{
		"shop_plan.md":                    file("# Shop"),
		"NEXT_STEPS.md":                   file("# Next"),
		"what_next_step_now.md":           file("# Next"),
		"README.md":                       file("# Readme"),
		"plan.md":                         file("# Not named as one"),
		"shop_plan.md.bak":                file("# A copy"),
		"docs/api_plan.md":                file("# API"),
		"docs/a/b/c/still_plan.md":        file("# Four folders down"),
		"docs/a/b/c/d/too_far_plan.md":    file("# Five folders down"),
		".github/hidden_plan.md":          file("# In a dot folder"),
		"node_modules/pkg/pkg_plan.md":    file("# Installed"),
		"web/node_modules/pkg/pk_plan.md": file("# Installed deeper"),
		"web/dist/built_plan.md":          file("# Built"),
		"web/Web_Plan.MD":                 file("# Another case"),
	}
	found, err := Find(ctx, tree, DefaultPatterns())
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	want := []string{"NEXT_STEPS.md", "docs/a/b/c/still_plan.md", "docs/api_plan.md", "shop_plan.md", "web/Web_Plan.MD", "what_next_step_now.md"}
	if !reflect.DeepEqual(found.Files, want) {
		t.Errorf("found %q, want %q", found.Files, want)
	}
	if len(found.Notes) != 0 {
		t.Errorf("notes %+v, want none", found.Notes)
	}
}

func TestAPatternWithASlashIsMatchedAgainstThePath(t *testing.T) {
	tree := fstest.MapFS{
		"notes/todo.md":       file("# Todo"),
		"notes/deep/todo.md":  file("# Deeper"),
		"todo.md":             file("# At the top"),
		"docs/plans/alpha.md": file("# Alpha"),
		"docs/plans/beta.txt": file("Beta"),
	}
	found, err := Find(ctx, tree, []string{"notes/*.md", "Docs/Plans/*.md"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"docs/plans/alpha.md", "notes/todo.md"}; !reflect.DeepEqual(found.Files, want) {
		t.Errorf("found %q, want %q", found.Files, want)
	}
}

func TestFindLeavesOutWhatIsNoPlanFileAndSaysSo(t *testing.T) {
	tree := fstest.MapFS{
		"small_plan.md": file("# Small"),
		"huge_plan.md":  file(strings.Repeat("x", MaxFileSize+1)),
		"edge_plan.md":  file(strings.Repeat("x", MaxFileSize)),
		"link_plan.md":  &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte("/etc/passwd")},
	}
	found, err := Find(ctx, tree, DefaultPatterns())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"edge_plan.md", "small_plan.md"}; !reflect.DeepEqual(found.Files, want) {
		t.Errorf("found %q, want %q", found.Files, want)
	}
	want := []Note{
		{Path: "huge_plan.md", Problem: "it is larger than 1024 KB, which no plan is"},
		{Path: "link_plan.md", Problem: "it is not a regular file"},
	}
	if !reflect.DeepEqual(found.Notes, want) {
		t.Errorf("notes %+v, want %+v", found.Notes, want)
	}
}

func TestFindOnAnEmptyFolderFindsNothingAndIsNeverNull(t *testing.T) {
	found, err := Find(ctx, fstest.MapFS{}, DefaultPatterns())
	if err != nil || found.Files == nil || found.Notes == nil || len(found.Files) != 0 {
		t.Errorf("an empty folder: %+v, %v", found, err)
	}
}

func TestFindStopsWhenItIsToldTo(t *testing.T) {
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := Find(stopped, fstest.MapFS{"a_plan.md": file("# A")}, DefaultPatterns()); err == nil {
		t.Error("a search that was stopped returned no error")
	}
}

func TestPatternsAreCheckedBeforeTheyAreStored(t *testing.T) {
	checked, err := CheckedPatterns([]string{" *_plan.md ", "docs/plans/*.md", "*_plan.md", "[a-z]*_todo.md"})
	if err != nil {
		t.Fatalf("CheckedPatterns: %v", err)
	}
	if want := []string{"*_plan.md", "docs/plans/*.md", "[a-z]*_todo.md"}; !reflect.DeepEqual(checked, want) {
		t.Errorf("checked %q, want %q", checked, want)
	}
	if none, err := CheckedPatterns(nil); err != nil || none == nil || len(none) != 0 {
		t.Errorf("no pattern: %v, %v, want an empty list", none, err)
	}
	for name, tc := range map[string]struct {
		patterns []string
		want     string
	}{
		"an empty one":        {[]string{"*_plan.md", "  "}, "a pattern is empty"},
		"an open bracket":     {[]string{"[a-z_plan.md"}, "is not a pattern: check its brackets"},
		"a path from nowhere": {[]string{"/etc/*.md"}, "leaves the project"},
		"a climb":             {[]string{"../*_plan.md"}, "leaves the project"},
		"a climb inside":      {[]string{"docs/../../*_plan.md"}, "leaves the project"},
		"a backslash":         {[]string{`docs\*.md`}, "has a backslash in it"},
		"a line break":        {[]string{"a\nb.md"}, "a pattern is not plain text"},
		"not text":            {[]string{"\xff.md"}, "a pattern is not plain text"},
		"too long":            {[]string{strings.Repeat("a", maxPatternLength+1)}, "is longer than 100 characters"},
		"too many":            {make([]string, maxPatterns+1), "21 patterns are given, and 20 is the most"},
	} {
		if _, err := CheckedPatterns(tc.patterns); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an error that says %q", name, err, tc.want)
		}
	}
}

func TestAPlanIsCutIntoItsSections(t *testing.T) {
	plan := Parse([]byte(`# Shop revamp

Why we do this.

## Context

The cart is slow.
See ` + "`web/src/Cart.jsx`" + `.

## Delivery

### Phase 1: the cart

- Show the total.
- Keep ` + "`api/app/main.py`" + ` as it is.

### Phase 2: the checkout ###

Later.

## Verification
`))
	want := Plan{
		Title: "Shop revamp",
		Items: []Item{
			{Anchor: "context", Level: 2, Title: "Context", Line: 5, Text: "The cart is slow.\nSee `web/src/Cart.jsx`.", Paths: []string{"web/src/Cart.jsx"}},
			{Anchor: "delivery", Level: 2, Title: "Delivery", Line: 10, Text: "", Paths: []string{}},
			{Anchor: "delivery/phase-1-the-cart", Level: 3, Title: "Phase 1: the cart", Line: 12, Text: "- Show the total.\n- Keep `api/app/main.py` as it is.", Paths: []string{"api/app/main.py"}},
			{Anchor: "delivery/phase-2-the-checkout", Level: 3, Title: "Phase 2: the checkout", Line: 17, Text: "Later.", Paths: []string{}},
			{Anchor: "verification", Level: 2, Title: "Verification", Line: 21, Text: "", Paths: []string{}},
		},
	}
	if !reflect.DeepEqual(plan, want) {
		t.Errorf("parsed\n%+v\nwant\n%+v", plan, want)
	}
}

func TestAFileWithNoSectionIsOneItem(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		want    Plan
	}{
		"no heading at all": {
			"Do the thing in `web/src`.\n\nThen rest.\n",
			Plan{Items: []Item{{Anchor: "plan", Line: 1, Text: "Do the thing in `web/src`.\n\nThen rest.", Paths: []string{"web/src"}}}},
		},
		"a title and nothing below": {
			"# Only a title\n\nJust this text.\n",
			Plan{Title: "Only a title", Items: []Item{{Anchor: "plan", Title: "Only a title", Line: 1, Text: "Just this text.", Paths: []string{}}}},
		},
		"an empty file": {
			"",
			Plan{Items: []Item{{Anchor: "plan", Line: 1, Paths: []string{}}}},
		},
	} {
		if got := Parse([]byte(tc.content)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: parsed\n%+v\nwant\n%+v", name, got, tc.want)
		}
	}
}

func TestWhatLooksLikeAHeadingInsideAFenceIsNot(t *testing.T) {
	plan := Parse([]byte("## Run it\n\n```sh\n# install\nmake `web/src/x`\n```\n\n~~~~\n## not a section\n~~~\nstill fenced `api/y`\n~~~~\n\n## After\n"))
	if len(plan.Items) != 2 || plan.Items[0].Title != "Run it" || plan.Items[1].Title != "After" {
		t.Fatalf("the sections are %+v, want Run it and After", plan.Items)
	}
	if !strings.Contains(plan.Items[0].Text, "# install") || !strings.Contains(plan.Items[0].Text, "## not a section") {
		t.Errorf("the fenced lines are not in the text of their section:\n%s", plan.Items[0].Text)
	}
	// What a fence holds is a command or a sample, and no reference.
	if len(plan.Items[0].Paths) != 0 {
		t.Errorf("paths were read inside a fence: %q", plan.Items[0].Paths)
	}
}

func TestHeadingsAreReadAsMarkdownWritesThem(t *testing.T) {
	plan := Parse([]byte(strings.Join([]string{
		"# Title",
		"   ### Indented by three",
		"    ## Indented by four is code",
		"#No space is no heading",
		"##",
		"## ",
		"####### Seven is no heading",
		"## Trailing hashes ##   ",
		"##\tA tab after the hashes",
		"# A second first-level heading",
		"## Caf\u00e9 & Cr\u00e8me: 100% `code`!",
	}, "\r\n")))
	var got []string
	for _, item := range plan.Items {
		got = append(got, item.Anchor)
	}
	want := []string{
		"indented-by-three",
		"trailing-hashes",
		"a-tab-after-the-hashes",
		"a-second-first-level-heading",
		"a-second-first-level-heading/caf\u00e9--cr\u00e8me-100-code",
	}
	if plan.Title != "Title" || !reflect.DeepEqual(got, want) {
		t.Errorf("title %q, anchors %q, want Title and %q", plan.Title, got, want)
	}
	if plan.Items[0].Line != 2 || plan.Items[0].Level != 3 {
		t.Errorf("the first section is at line %d, level %d", plan.Items[0].Line, plan.Items[0].Level)
	}
	if strings.Contains(plan.Items[0].Text, "\r") {
		t.Errorf("the text kept a carriage return: %q", plan.Items[0].Text)
	}
}

// The anchor is what ties a task to the section it was made from, so it must
// not move when the plan grows elsewhere.
func TestAnAnchorStaysWhenOtherSectionsChange(t *testing.T) {
	before := Parse([]byte("# Plan\n## Delivery\n### Tests\ntext\n## Later\n### Tests\nmore\n"))
	after := Parse([]byte("# Plan, renamed\n\nA new introduction.\n\n## Context\nnew\n## Delivery\n### Build\nnew\n### Tests\ntext, edited\n## Later\n### Tests\nmore\n### Tests\na second one\n"))
	anchors := func(p Plan) map[string]string {
		byAnchor := map[string]string{}
		for _, item := range p.Items {
			if _, twice := byAnchor[item.Anchor]; twice {
				t.Errorf("the anchor %q is used twice", item.Anchor)
			}
			byAnchor[item.Anchor] = item.Text
		}
		return byAnchor
	}
	was, is := anchors(before), anchors(after)
	for anchor := range was {
		if _, still := is[anchor]; !still {
			t.Errorf("the anchor %q is gone, and its section is still there", anchor)
		}
	}
	if is["delivery/tests"] != "text, edited" || is["later/tests"] != "more" || is["later/tests-2"] != "a second one" {
		t.Errorf("the anchors now name %+v", is)
	}
}

func TestBytesThatAreNotTextStillMakeAPlan(t *testing.T) {
	plan := Parse([]byte("\xef\xbb\xbf# With a mark\n## Sect\xffion\ntext \x00 \xfe\n"))
	if plan.Title != "With a mark" || len(plan.Items) != 1 || plan.Items[0].Title != "Sect\ufffdion" {
		t.Errorf("parsed %+v", plan)
	}
	if got, want := plan.Items[0].Text, "text \ufffd \ufffd"; got != want {
		t.Errorf("the text is %q, want %q", got, want)
	}
}

func TestALongTitleIsCut(t *testing.T) {
	plan := Parse([]byte("## " + strings.Repeat("\u00e9", 500) + "\n"))
	if got := []rune(plan.Items[0].Title); len(got) != maxTitleLength || got[len(got)-1] != '\u2026' {
		t.Errorf("the title is %d characters long and ends with %q", len(got), got[len(got)-1])
	}
}

func TestOnlyWhatReadsAsAPathIsTakenForOne(t *testing.T) {
	text := strings.Join([]string{
		"`web/src/Cart.jsx` and `web/src/Cart.jsx` again, `./api/app/`, `api/app/main.py:42`, `api/app/main.py#L10-L20`,",
		"`docs/plan.md.` at the end of a sentence, `a/b/c`",
		"not paths: `README.md` `make test` `https://example.com/a/b` `*.md` `src/**/*.ts` `/etc/passwd` `~/notes/x`",
		"`../up/one` `a/../b` `--flag/x` `@scope/pkg` `key=a/b` `$HOME/x` `fn(a/b)` `a/b c` `C:\\dir\\x` `a//b` ``",
	}, "\n")
	got := Parse([]byte(text)).Items[0].Paths
	want := []string{"web/src/Cart.jsx", "api/app", "api/app/main.py", "docs/plan.md", "a/b/c"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("paths %q, want %q", got, want)
	}
}

func TestMissingNamesOnlyThePathsUnderATopFolderThatIsThere(t *testing.T) {
	tree := fstest.MapFS{
		"web/src/App.jsx":  file("x"),
		"api/app/main.py":  file("x"),
		"docs/a_plan.md":   file("x"),
		"Makefile":         file("x"),
		"web/public/a.png": file("x"),
	}
	candidates := []string{
		"web/src/App.jsx",     // there
		"web/src",             // a folder that is there
		"web/src/Cart.jsx",    // gone: web is there
		"api/app/old/main.py", // gone: api is there
		"application/json",    // no path: nothing named application at the top
		"origin/main",         // no path
		"github.com/a/b",      // no path
		"Makefile/x",          // gone: Makefile is there, and is a file
		"../up",               // never asked
		"/abs/path",           // never asked
	}
	got := Missing(tree, candidates)
	want := []string{"web/src/Cart.jsx", "api/app/old/main.py", "Makefile/x"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("missing %q, want %q", got, want)
	}
	if none := Missing(tree, nil); none == nil || len(none) != 0 {
		t.Errorf("nothing asked gives %v, want an empty list", none)
	}
}
