package result

import (
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/scm"
	"github.com/mika-rafie/alamino/internal/title"
)

func TestTheTitleFollowsTheConventionOfTheProject(t *testing.T) {
	prefixes := title.Convention{Kind: title.Prefix, Prefixes: []string{"web", "api", "docs"}}
	changes := []Change{{Path: "api/a.go"}, {Path: "web/x.ts"}, {Path: "docs/d.md"}, {Path: "web/y.ts"}}
	for name, tc := range map[string]struct {
		task       string
		convention title.Convention
		changes    []Change
		want       string
		unprefixed bool
	}{
		"a conventional title is kept":                {"fix(cart): keep the total", title.Default(), nil, "fix(cart): keep the total", false},
		"a type is inferred":                          {"Add a cart", title.Default(), nil, "feat: Add a cart", false},
		"the prefix of the most changed files":        {"keep the total", prefixes, changes, "web: keep the total", false},
		"a tie goes to the most used prefix":          {"keep the total", prefixes, changes[:3], "web: keep the total", false},
		"a prefix of the project is kept":             {"api: keep the total", prefixes, changes, "api: keep the total", false},
		"a conventional type gives way to the prefix": {"fix: keep the total", prefixes, changes, "web: keep the total", false},
		"no area, no prefix":                          {"keep the total", prefixes, []Change{{Path: "webby/x"}, {Path: "README.md"}}, "keep the total", true},
		"a prefix names a file too":                   {"keep the total", prefixes, []Change{{Path: "docs"}}, "docs: keep the total", false},
		"one clean line":                              {"  keep\r\nthe\x1b[1m \u202etotal\t", title.Default(), nil, "chore: keep the [1m total", false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := composeTitle(tc.task, tc.convention, tc.changes)
			if err != nil {
				t.Fatal(err)
			}
			if got.text != tc.want || (len(got.unprefixed) > 0) != tc.unprefixed {
				t.Errorf("the title is %q (unprefixed %v), want %q (%v)", got.text, got.unprefixed, tc.want, tc.unprefixed)
			}
		})
	}

	long, err := composeTitle(strings.Repeat("ab ", 200), title.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := scm.PRBodyLen(long.text); n > MaxTitleChars || !strings.HasSuffix(long.text, "…") {
		t.Errorf("a long title is %d long: %q", n, long.text)
	}
	for _, refused := range []struct {
		task       string
		convention title.Convention
	}{{" \n\x00 ", title.Default()}, {"x", title.Convention{}}, {"x", title.Convention{Kind: title.Prefix}}} {
		if _, err := composeTitle(refused.task, refused.convention, nil); err == nil {
			t.Errorf("the title %q in %v is not refused", refused.task, refused.convention)
		}
	}
}
