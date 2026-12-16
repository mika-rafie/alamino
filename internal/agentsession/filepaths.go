package agentsession

import (
	"regexp"
	"strings"
)

// filePathTokens picks out tokens that plausibly look like a file path.
// We require at least one alphanumeric char and allow common path chars.
var filePathTokens = regexp.MustCompile(`[A-Za-z0-9_./\\\-]+\.[A-Za-z0-9]{1,8}`)

// scanFilePathsInText extracts plausible file paths from prose. The regex
// is intentionally permissive: a reader only records them as paths a session
// mentioned, never as ground truth.
func scanFilePathsInText(text string) []string {
	if text == "" {
		return nil
	}
	var out []string
	for _, tok := range filePathTokens.FindAllString(text, -1) {
		tok = strings.Trim(tok, "\"'`,;:()[]{}<>")
		if tok == "" {
			continue
		}
		// Require an extension or path separator to avoid matching prose words.
		if strings.ContainsAny(tok, "/\\") || strings.Contains(tok, ".") {
			out = append(out, tok)
		}
	}
	return out
}
