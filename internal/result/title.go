package result

import (
	"errors"
	"strings"

	"github.com/mika-rafie/alamino/internal/conventional"
	"github.com/mika-rafie/alamino/internal/scm"
	"github.com/mika-rafie/alamino/internal/title"
)

// MaxTitleChars is the longest title GitHub accepts for a pull request, in
// scm.PRBodyLen units.
const MaxTitleChars = 256

// composedTitle is the title of a pull request, and for a project whose
// titles start with one of its areas, whether one was found.
type composedTitle struct {
	text string
	// unprefixed holds the prefixes of the project when the title has none,
	// because no changed file is in an area one of them names.
	unprefixed []string
}

// composeTitle writes the task's title in the convention of the project.
//
// A conventional title is kept, and any other takes the type
// internal/conventional infers from its words. A project with prefixes gets
// the prefix that names the area of the most changed files, the most used
// first on a tie. When no changed file is in such an area, the title is
// left without a prefix, since a wrong one could decide a deploy, and the
// Risk Assessment says so.
func composeTitle(task string, convention title.Convention, changes []Change) (composedTitle, error) {
	text := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r == replacement {
			return ' '
		}
		return r
	}, clean(task))), " ")
	if text == "" {
		return composedTitle{}, errors.New("the task has no title")
	}
	convention, err := convention.Checked()
	if err != nil {
		return composedTitle{}, err
	}
	var t composedTitle
	switch convention.Kind {
	case title.Conventional:
		t.text = conventional.TightenTitle(text)
	case title.Prefix:
		t = prefixed(text, convention.Prefixes, changes)
	}
	t.text = clampTitle(t.text)
	return t, nil
}

func prefixed(text string, prefixes []string, changes []Change) composedTitle {
	for _, prefix := range prefixes {
		if strings.HasPrefix(text, prefix+": ") || strings.HasPrefix(text, prefix+"(") {
			return composedTitle{text: text}
		}
	}
	if conventional.IsTitle(text) {
		_, text, _ = strings.Cut(text, ": ")
	}
	best, most := "", 0
	for _, prefix := range prefixes {
		n := 0
		for _, c := range changes {
			if c.Path == prefix || strings.HasPrefix(c.Path, prefix+"/") {
				n++
			}
		}
		if n > most {
			best, most = prefix, n
		}
	}
	if best == "" {
		return composedTitle{text: text, unprefixed: prefixes}
	}
	return composedTitle{text: best + ": " + text}
}

// clampTitle keeps a title within MaxTitleChars, marking a cut.
func clampTitle(text string) string {
	if scm.PRBodyLen(text) <= MaxTitleChars {
		return text
	}
	var b strings.Builder
	used := 0
	for _, r := range text {
		w := scm.PRBodyLen(string(r))
		if used+w > MaxTitleChars-1 {
			break
		}
		b.WriteRune(r)
		used += w
	}
	return strings.TrimRight(b.String(), " ") + "…"
}
