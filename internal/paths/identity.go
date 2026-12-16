package paths

import (
	"os"
	"path/filepath"
	"strings"
)

// Canonical resolves a path to the form used to compare two spellings of the
// same directory. macOS reports /private/var for a /var path, so one spelling
// is not enough to recognize the same directory in two records.
func Canonical(path string) string {
	cleaned := filepath.Clean(path)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	// EvalSymlinks fails outright on a path that does not exist yet. Resolve
	// the deepest existing ancestor and keep the remainder, so a directory
	// that is about to be created is still compared in the same spelling.
	current, rest := cleaned, ""
	for {
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Clean(filepath.Join(resolved, rest))
		}
		parent := filepath.Dir(current)
		if parent == current {
			return cleaned
		}
		rest = filepath.Join(filepath.Base(current), rest)
		current = parent
	}
}

// Contains reports whether path is dir itself or sits below it.
//
// Comparing spellings answers this for a path that does not exist yet. It is
// not the whole answer, because on a case-insensitive volume - the macOS and
// Windows default - <home>/logs and <HOME>/Logs are one directory that no
// spelling comparison equates. So a spelling that says "outside" is checked
// against the filesystem, which is the authority on whether two names are one
// directory.
func Contains(dir, path string) bool {
	return containsBySpelling(dir, path) || containsByIdentity(dir, path)
}

func containsBySpelling(dir, path string) bool {
	rel, err := filepath.Rel(Canonical(dir), Canonical(path))
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))
}

// containsByIdentity asks the filesystem whether any ancestor of path is dir,
// which settles case-insensitive volumes and any other aliasing a name cannot
// express. It walks upward because the leaf often does not exist yet.
//
// A dir that does not exist has nothing to be identical to, so the spelling
// answer stands alone for it.
func containsByIdentity(dir, path string) bool {
	dirInfo, err := os.Stat(dir)
	if err != nil {
		return false
	}
	current := Canonical(path)
	for {
		if info, err := os.Stat(current); err == nil && os.SameFile(dirInfo, info) {
			return true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return false
		}
		current = parent
	}
}
