package title

import (
	"reflect"
	"strings"
	"testing"
)

func TestTheConventionIsReadFromTheHistory(t *testing.T) {
	for name, tc := range map[string]struct {
		subjects []string
		want     Convention
	}{
		"conventional commits": {
			subjects: []string{"feat: add the cart", "fix(cart): keep the total", "docs: say how", "chore!: drop the old api", "feat(web): a button", "Initial commit"},
			want:     Default(),
		},
		"the project's own areas, one of which is also a conventional type": {
			subjects: []string{
				"web: the cart shows its total", "api: orders keep their lines", "web: a button", "docs: how the cart works",
				"all: rename the shop", "api: faster totals", "docs: the api", "all: bump the tools", "web: fix the header", "infra: once",
			},
			// The most used first, then by name. "infra" led one subject only.
			want: Convention{Kind: Prefix, Prefixes: []string{"web", "all", "api", "docs"}},
		},
		"free text": {
			subjects: []string{"Add the cart", "Fix the total", "Update README", "Bump version", "More work", "WIP"},
			want:     Default(),
		},
		"too short to tell": {
			subjects: []string{"web: one", "web: two", "api: three", "api: four"},
			want:     Default(),
		},
		"areas in less than half of the history": {
			subjects: []string{"web: one", "web: two", "Add things", "Fix things", "Change things", "Remove things", "Move things"},
			want:     Default(),
		},
		"as many conventional types as areas": {
			subjects: []string{"feat: one", "fix: two", "web: three", "web: four", "docs: five", "api: six"},
			want:     Default(),
		},
		"every area used once": {
			subjects: []string{"a: one", "b: two", "c: three", "d: four", "e: five"},
			want:     Default(),
		},
		"no history": {subjects: nil, want: Default()},
		"a colon that leads nothing": {
			subjects: []string{"Note: this is free text", "Note: so is this", "http://example.invalid: no", "web:no space", ": nothing", "Re: Re: x"},
			// "Note" and "Re" are words before a colon and a space, and they
			// lead three of the six subjects. A person can correct a reading
			// like this one; what matters is that the rest leads nothing.
			want: Convention{Kind: Prefix, Prefixes: []string{"Note"}},
		},
	} {
		if got := Detect(tc.subjects); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
	}
}

func TestTheSameHistoryGivesTheSameConvention(t *testing.T) {
	subjects := []string{"b: 1", "a: 2", "b: 3", "a: 4", "d: 5", "c: 6", "c: 7", "d: 8"}
	first := Detect(subjects)
	for range 50 {
		if again := Detect(subjects); !reflect.DeepEqual(again, first) {
			t.Fatalf("two readings differ: %+v and %+v", first, again)
		}
	}
	if want := []string{"a", "b", "c", "d"}; !reflect.DeepEqual(first.Prefixes, want) {
		t.Errorf("prefixes used equally often come by name: got %v, want %v", first.Prefixes, want)
	}
}

func TestAConventionIsCheckedBeforeItIsStored(t *testing.T) {
	for name, tc := range map[string]struct {
		given Convention
		want  Convention
		fails string
	}{
		"conventional":               {given: Convention{Kind: Conventional}, want: Default()},
		"prefix":                     {given: Convention{Kind: Prefix, Prefixes: []string{"web", "api", "web"}}, want: Convention{Kind: Prefix, Prefixes: []string{"web", "api"}}},
		"prefix with odd characters": {given: Convention{Kind: Prefix, Prefixes: []string{"services/api-v2", "web_app.next"}}, want: Convention{Kind: Prefix, Prefixes: []string{"services/api-v2", "web_app.next"}}},
		"conventional with a prefix": {given: Convention{Kind: Conventional, Prefixes: []string{"web"}}, fails: "takes no prefix"},
		"prefix without one":         {given: Convention{Kind: Prefix}, fails: "at least one"},
		"an unknown kind":            {given: Convention{Kind: "emoji"}, fails: "not a title convention"},
		"no kind":                    {given: Convention{}, fails: "not a title convention"},
		"a prefix with a space":      {given: Convention{Kind: Prefix, Prefixes: []string{"web app"}}, fails: "not a prefix"},
		"a prefix with a colon":      {given: Convention{Kind: Prefix, Prefixes: []string{"web:"}}, fails: "not a prefix"},
		"a prefix that is an option": {given: Convention{Kind: Prefix, Prefixes: []string{"--force"}}, fails: "not a prefix"},
		"a prefix with markup":       {given: Convention{Kind: Prefix, Prefixes: []string{"<b>"}}, fails: "not a prefix"},
		"an empty prefix":            {given: Convention{Kind: Prefix, Prefixes: []string{""}}, fails: "not a prefix"},
		"a prefix that is too long":  {given: Convention{Kind: Prefix, Prefixes: []string{strings.Repeat("a", maxPrefixLength+1)}}, fails: "not a prefix"},
		"too many prefixes":          {given: Convention{Kind: Prefix, Prefixes: make([]string, maxPrefixes+1)}, fails: "at most"},
	} {
		got, err := tc.given.Checked()
		switch {
		case tc.fails != "":
			if err == nil || !strings.Contains(err.Error(), tc.fails) {
				t.Errorf("%s: err = %v, want one that says %q", name, err, tc.fails)
			}
		case err != nil || !reflect.DeepEqual(got, tc.want):
			t.Errorf("%s: got %+v, %v, want %+v", name, got, err, tc.want)
		}
	}
}
