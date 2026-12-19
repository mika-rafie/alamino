package github

import (
	"fmt"
	"strings"
)

// checkBranch refuses a name git would not take for a branch, and one gh
// would read as an option or as owner:branch, which names a branch of
// another repository.
func checkBranch(name string) error {
	bad := name == "" || name == "@" || len(name) > 255 ||
		strings.HasPrefix(name, "-") || strings.HasPrefix(name, "/") ||
		strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".") ||
		strings.Contains(name, "..") || strings.Contains(name, "//") || strings.Contains(name, "@{") ||
		strings.ContainsAny(name, " ~^:?*[\\")
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			bad = true
		}
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			bad = true
		}
	}
	if bad {
		return fmt.Errorf("%q is not the name of a branch", name)
	}
	return nil
}

// isCommit reports whether text is a full commit id, as GitHub gives one.
func isCommit(text string) bool {
	if len(text) != 40 && len(text) != 64 {
		return false
	}
	for _, c := range text {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func checkCommit(commit string) error {
	if !isCommit(commit) {
		return fmt.Errorf("%q is not a full commit id", commit)
	}
	return nil
}

func checkNumber(number int) error {
	if number < 1 {
		return fmt.Errorf("%d is not the number of a pull request", number)
	}
	return nil
}

// checkLine refuses an empty text and one with a line break or another
// control character, for a title.
func checkLine(what, text string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("the %s is empty", what)
	}
	for _, r := range text {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("the %s holds a line break or another control character", what)
		}
	}
	return nil
}
