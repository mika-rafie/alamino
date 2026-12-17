package scm

import "strings"

// prBodyTruncationMarker is appended by ClampPRBody when it has to cut a body,
// so a shortened description is visibly marked rather than ending mid-text.
const prBodyTruncationMarker = "\n\n…(description truncated)"

// PRBodyLen reports the length of s in UTF-16 code units, so a non-BMP rune
// (an emoji, some CJK) counts as two. It is the strictest common way a service
// measures a PR description, so a body that "fits" by this measure is
// genuinely safe to send.
func PRBodyLen(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// MaxPRBodyChars is the longest pull request description GitHub accepts, in
// PRBodyLen units. GitHub counts characters, so measuring in UTF-16 code units
// can only cut a body earlier than needed, never send one that is refused.
const MaxPRBodyChars = 65536

// ClampPRBody truncates body to at most max PRBodyLen units, cutting on a rune
// boundary and appending a truncation marker (kept inside the budget) when it
// cuts. max <= 0 means unlimited and returns body unchanged. This is the
// last-resort backstop: callers that can shed whole sections to fit a budget
// should do so before relying on a blind clamp.
func ClampPRBody(body string, max int) string {
	if max <= 0 || PRBodyLen(body) <= max {
		return body
	}
	budget := max - PRBodyLen(prBodyTruncationMarker)
	if budget < 0 {
		budget = 0
	}
	var b strings.Builder
	used := 0
	for _, r := range body {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if used+w > budget {
			break
		}
		b.WriteRune(r)
		used += w
	}
	b.WriteString(prBodyTruncationMarker)
	return b.String()
}
