package paths

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContains(t *testing.T) {
	dir := t.TempDir()
	inside := filepath.Join(dir, "cards")
	if !Contains(dir, inside) {
		t.Errorf("Contains(%q, %q) = false, want true", dir, inside)
	}
	if !Contains(dir, dir) {
		t.Errorf("Contains(%q, %q) = false, want true for the directory itself", dir, dir)
	}
	sibling := filepath.Join(filepath.Dir(dir), filepath.Base(dir)+"-sibling")
	if Contains(dir, sibling) {
		t.Errorf("Contains(%q, %q) = true, want false", dir, sibling)
	}
}

// Contains has to agree with the filesystem, not with spelling: on a
// case-insensitive volume - the macOS and Windows default - a differently-cased
// ancestor names the same directory.
func TestContainsFollowsTheFilesystemAcrossCaseVariantSpellings(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "alamino-home")
	if err := os.MkdirAll(filepath.Join(home, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	variantHome := filepath.Join(base, strings.ToUpper("alamino-home"))
	variantChild := filepath.Join(variantHome, "logs")

	// Whether the two spellings are one directory is the volume's answer, not
	// ours, so the expectation comes from the volume.
	sameDirectory := false
	if a, err := os.Stat(home); err == nil {
		if b, err := os.Stat(variantHome); err == nil {
			sameDirectory = os.SameFile(a, b)
		}
	}

	if got := Contains(home, variantChild); got != sameDirectory {
		t.Errorf("Contains(%q, %q) = %v, want %v (the volume reports the two spellings as the same directory: %v)",
			home, variantChild, got, sameDirectory, sameDirectory)
	}
	// A genuinely different sibling stays outside on every volume.
	if Contains(home, filepath.Join(base, "alamino-home-elsewhere", "logs")) {
		t.Error("a sibling directory was reported as inside the home")
	}
}

func TestCanonicalResolvesSymlinksOfAnExistingAncestor(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks are not available here: %v", err)
	}
	// The leaf does not exist, and the two spellings must still agree.
	a := Canonical(filepath.Join(real, "not", "yet"))
	b := Canonical(filepath.Join(link, "not", "yet"))
	if a != b {
		t.Errorf("Canonical gave %q and %q for one directory", a, b)
	}
}
