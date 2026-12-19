package result

import (
	"cmp"
	"slices"
	"sort"
	"strings"

	"github.com/mika-rafie/alamino/internal/scm"
)

// part is a piece of the body that can be shortened to fit the budget: a
// run of size pieces of which the first keep are shown, and show writes it
// with a word on what was left out. Everything else in the body is fixed.
type part struct {
	// rank is the order in which parts are shortened, the lowest first, so
	// what matters least for a review goes first.
	rank int
	size int
	keep int
	show func(keep int) string
}

// The ranks of the parts, from the first shortened to the last.
const (
	rankSummary = iota
	rankChangedFiles
	rankCommands
	rankReasons
	rankIntent
	rankAreas
	rankSurvivors
	rankFailed
	rankUnowned
	rankRoles
	rankAfterAuthor
)

// list is a part made of the lines of a list, each with its line break, and
// a last line that says how many were left out.
func list(rank int, items []string, left func(n int) string) *part {
	return &part{rank: rank, size: len(items), show: func(keep int) string {
		text := strings.Join(items[:keep], "")
		if keep < len(items) {
			text += left(len(items) - keep)
		}
		return text
	}}
}

// body is the text of a pull request, as fixed text and parts.
type body []any

func (b body) text() string {
	var out strings.Builder
	for _, piece := range b {
		switch piece := piece.(type) {
		case string:
			out.WriteString(piece)
		case *part:
			out.WriteString(piece.show(piece.keep))
		}
	}
	return strings.TrimRight(out.String(), "\n") + "\n"
}

// fit returns the text of the body within limit, in PRBodyLen units.
//
// Every part starts whole. While the body is too long, the part of the
// lowest rank is shortened to the most of it that fits, or to nothing when
// none of it does, and then the next. A part is cut between its pieces and
// never inside a code span or a fence, so the body keeps its structure.
// The fixed text is bounded, since every value from outside in it is one
// short line, so only a limit far below GitHub's leaves the clamp of
// internal/scm to cut it.
func (b body) fit(limit int) string {
	var parts []*part
	for _, piece := range b {
		if p, ok := piece.(*part); ok {
			p.keep = p.size
			parts = append(parts, p)
		}
	}
	slices.SortStableFunc(parts, func(x, y *part) int { return cmp.Compare(x.rank, y.rank) })
	fits := func() bool { return scm.PRBodyLen(b.text()) <= limit }
	for _, p := range parts {
		if fits() {
			break
		}
		// The most of the part that fits, when the rest is as it is now.
		p.keep = sort.Search(p.size+1, func(keep int) bool {
			p.keep = keep
			return !fits()
		}) - 1
		p.keep = max(p.keep, 0)
	}
	return scm.ClampPRBody(b.text(), limit)
}
