package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The README tells a person which file to download for their system. The
// names come from the targets, so a renamed or added archive must be
// renamed or added there too.
func TestTheReadmeNamesEveryArchive(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		if name := target.archiveName("<version>"); !strings.Contains(string(readme), "`"+name+"`") {
			t.Errorf("README.md does not name the archive %s", name)
		}
	}
}

// The README installs the Linux desktop entry by rewriting its Exec and Icon
// lines to where the archive was unpacked, so the entry must have both, each
// once, and name the app the archive holds.
func TestTheLinuxDesktopEntryIsWhatTheReadmeInstalls(t *testing.T) {
	desktopEntry, err := os.ReadFile(filepath.Join("linux", "alamino.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(desktopEntry)), "\n")
	if lines[0] != "[Desktop Entry]" {
		t.Errorf("the entry starts with %q, want [Desktop Entry]", lines[0])
	}
	values := map[string]string{}
	for _, line := range lines[1:] {
		key, value, found := strings.Cut(line, "=")
		if !found {
			t.Errorf("the line %q is not a key and a value", line)
			continue
		}
		if _, twice := values[key]; twice {
			t.Errorf("the entry has the key %s twice", key)
		}
		values[key] = value
	}
	for key, want := range map[string]string{
		"Type":     "Application",
		"Name":     "alamino",
		"Exec":     "alamino-app",
		"Icon":     "alamino",
		"Terminal": "false",
	} {
		if values[key] != want {
			t.Errorf("the entry has %s=%s, want %s", key, values[key], want)
		}
	}

	readme, err := os.ReadFile(filepath.Join("..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, rewrite := range []string{
		`s|^Exec=.*|Exec=$HOME/.local/opt/alamino/alamino-app|`,
		`s|^Icon=.*|Icon=$HOME/.local/opt/alamino/alamino.png|`,
	} {
		if !strings.Contains(string(readme), rewrite) {
			t.Errorf("README.md no longer rewrites the entry with %s", rewrite)
		}
	}
	linux := mustTarget(t, "linux-amd64")
	for _, file := range []string{"alamino-app", "alamino", "alamino.desktop", "alamino.png"} {
		if !slices.ContainsFunc(linux.entries, func(e entry) bool { return e.path == file }) {
			t.Errorf("the README installs %s, which the Linux archive does not hold", file)
		}
	}
}
