package result

import (
	"strings"
	"unicode/utf8"
)

// replacement stands in for a character of outside text that could change
// how the text is shown: a control character, a direction override, or a
// byte that is not UTF-8.
const replacement = '\uFFFD'

// maxInline is the longest a value from outside may be on one line, in
// runes, so a name or a path cannot make the fixed lines of the body grow
// without bound.
const maxInline = 300

// chunk is the longest piece fenced text is cut into, in runes, so a text
// with one very long line can still be cut close to the budget.
const chunk = 200

// clean makes outside text safe to place in the body. Line endings become
// "\n", and every other control character, every character that changes the
// direction of the text after it, and every byte that is not UTF-8 becomes
// U+FFFD. A tab is kept.
func clean(s string) string {
	s = strings.ToValidUTF8(s, string(replacement))
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\r':
			return '\n'
		case r == '\n', r == '\t':
			return r
		case r < 0x20, r >= 0x7f && r <= 0x9f, isDirection(r):
			return replacement
		}
		return r
	}, s)
}

// isDirection reports whether r changes the direction of the text around
// it, which can make text read in another order than it is.
func isDirection(r rune) bool {
	return r == 0x200e || r == 0x200f || r == 0x061c ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

// line is outside text made one line: cleaned, with each run of white space
// one space, and at most maxInline runes long.
func line(s string) string {
	return cut(strings.Join(strings.Fields(clean(s)), " "), maxInline)
}

// cut keeps the first n runes of s, and marks a cut with an ellipsis.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n-1]) + "…"
}

// code puts one line of outside text in a code span, the one inline form
// in which GitHub renders no markup, no link, no mention and no reference.
// The span is delimited by one backtick more than the longest run in the
// text, so nothing in it can close it.
func code(s string) string {
	s = line(s)
	if s == "" {
		return "(empty)"
	}
	ticks := strings.Repeat("`", longestRun(s, '`')+1)
	if s[0] == '`' || s[0] == ' ' || s[len(s)-1] == '`' || s[len(s)-1] == ' ' {
		s = " " + s + " "
	}
	return ticks + s + ticks
}

// codes puts each value in a code span, joined by commas.
func codes(values []string) string {
	spans := make([]string, len(values))
	for i, v := range values {
		spans[i] = code(v)
	}
	return strings.Join(spans, ", ")
}

// longestRun is the length of the longest run of c in s.
func longestRun(s string, c byte) int {
	longest, run := 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return longest
}

// fenced is outside text that may hold many lines, shown as a fenced code
// block in which GitHub renders it as it is written. It is a part, so the
// text can be cut to fit the budget: what was left out is said after the
// block.
func fenced(text, what string, rank int) *part {
	text = strings.Trim(clean(text), "\n")
	char := "`"
	if longestRun(text, '~') < longestRun(text, '`') {
		char = "~"
	}
	fence := strings.Repeat(char, max(3, longestRun(text, char[0])+1))
	pieces := chunks(text)
	return &part{rank: rank, size: len(pieces), show: func(keep int) string {
		if keep == 0 {
			if len(pieces) == 0 {
				return ""
			}
			return "All of " + what + " is left out to keep this description within GitHub's limit.\n\n"
		}
		shown := strings.TrimSuffix(strings.Join(pieces[:keep], ""), "\n")
		block := fence + "text\n" + shown + "\n" + fence + "\n\n"
		if keep == len(pieces) {
			return block
		}
		n := 0
		for _, piece := range pieces[keep:] {
			n += utf8.RuneCountInString(piece)
		}
		return block + "The rest of " + what + ", " + count(n, "character") + ", is left out to keep this description within GitHub's limit.\n\n"
	}}
}

// chunks cuts text into its lines, each with its line break, and a line
// longer than chunk into pieces of chunk runes, so that joined again they
// are the text.
func chunks(text string) []string {
	var pieces []string
	for text != "" {
		end := strings.IndexByte(text, '\n') + 1
		if end == 0 {
			end = len(text)
		}
		piece := text[:end]
		if utf8.RuneCountInString(piece) > chunk {
			runes := []rune(piece)
			piece = string(runes[:chunk])
		}
		pieces = append(pieces, piece)
		text = text[len(piece):]
	}
	return pieces
}
