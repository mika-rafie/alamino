package main

import (
	"os"
	"path"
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

// section returns the part of a Markdown text under a heading: from the line
// after it to the next heading of the same or a higher level.
func section(t *testing.T, text, heading string) string {
	t.Helper()
	_, after, found := strings.Cut("\n"+text, "\n"+heading+"\n")
	if !found {
		t.Fatalf("the text has no heading %q", heading)
	}
	level := strings.Index(heading, " ")
	lines := strings.Split(after, "\n")
	for i, line := range lines {
		marks, _, spaced := strings.Cut(line, " ")
		if spaced && marks != "" && strings.Trim(marks, "#") == "" && len(marks) <= level {
			return strings.Join(lines[:i], "\n")
		}
	}
	return after
}

// sudoLines returns the lines of a script that start with sudo, trimmed.
func sudoLines(script string) []string {
	var lines []string
	for _, line := range strings.Split(script, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "sudo ") {
			lines = append(lines, line)
		}
	}
	return lines
}

// The Linux archive is installed to one folder, and three files must agree on
// it: the desktop entry and the AppArmor profile inside the archive, and the
// README that unpacks the archive there.
func TestTheLinuxArchiveIsMadeForTheFolderTheReadmeInstallsItTo(t *testing.T) {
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
		"Exec":     linuxInstallFolder + "/alamino-app",
		"Icon":     linuxInstallFolder + "/alamino.png",
		"Terminal": "false",
	} {
		if values[key] != want {
			t.Errorf("the entry has %s=%s, want %s", key, values[key], want)
		}
	}

	profile, err := os.ReadFile(filepath.Join("linux", "alamino.apparmor"))
	if err != nil {
		t.Fatal(err)
	}
	// One program, by its full path, and the one thing it is allowed.
	for _, want := range []string{
		"\nprofile alamino-app " + linuxInstallFolder + "/alamino-app flags=(unconfined) {\n",
		"\n  userns,\n",
	} {
		if !strings.Contains(string(profile), want) {
			t.Errorf("alamino.apparmor lacks %q", want)
		}
	}
	if strings.ContainsAny(strings.SplitN(string(profile), "profile alamino-app ", 2)[1][:len(linuxInstallFolder)+len("/alamino-app")], "*?[{") {
		t.Error("alamino.apparmor names the app by a pattern: it must name one file")
	}

	linux := mustTarget(t, "linux-amd64")
	for _, file := range []string{"alamino-app", "alamino", "alamino.desktop", "alamino.png", "alamino.apparmor"} {
		if !slices.ContainsFunc(linux.entries, func(e entry) bool { return e.path == file }) {
			t.Errorf("the README installs %s, which the Linux archive does not hold", file)
		}
	}
	// A path on Linux, whatever system the test runs on: path, not filepath.
	if folder, parent := linux.folder, path.Dir(linuxInstallFolder); path.Join(parent, folder) != linuxInstallFolder {
		t.Errorf("the archive's folder %s unpacked in %s is not %s", folder, parent, linuxInstallFolder)
	}
}

// CI installs the Linux archive with the commands the README gives a person,
// and starts the app from where they put it. The two lists of commands are
// kept the same here, so the README never tells a person something CI did not
// run.
func TestCIInstallsOnLinuxWithTheReadmesCommands(t *testing.T) {
	var action compositeAction
	readYAML(t, filepath.Join("..", ".github", "actions", "install-linux", "action.yml"), &action)
	var ran []string
	for _, step := range action.Runs.Steps {
		for _, line := range sudoLines(step.Run) {
			ran = append(ran, strings.ReplaceAll(line, `"${archive[0]}"`, "alamino-*-linux-*.tar.gz"))
		}
	}

	readme, err := os.ReadFile(filepath.Join("..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	told := sudoLines(section(t, section(t, string(readme), "### Linux"), "#### From a release"))

	if len(ran) == 0 || !slices.Equal(ran, told) {
		t.Errorf("CI installs on Linux with\n  %s\nand the README tells a person\n  %s", strings.Join(ran, "\n  "), strings.Join(told, "\n  "))
	}
	for _, line := range told {
		if strings.Contains(line, " -C ") && !strings.Contains(line, " -C "+path.Dir(linuxInstallFolder)+" ") {
			t.Errorf("the README unpacks with %q, which does not end in %s", line, linuxInstallFolder)
		}
	}

	for _, name := range []string{"ci.yml", "release.yml"} {
		data, err := os.ReadFile(filepath.Join("..", ".github", "workflows", name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "uses: ./.github/actions/install-linux\n") {
			t.Errorf("%s does not install the Linux archive the way the README says", name)
		}
		if !strings.Contains(string(data), " try -installed "+linuxInstallFolder+"\n") {
			t.Errorf("%s does not run the app from %s", name, linuxInstallFolder)
		}
	}
}

// The development profile names the programs the build writes that open a
// window, each by its full path, and nothing wider.
func TestTheDevelopmentProfileNamesWhatTheBuildWrites(t *testing.T) {
	profile, err := devProfileFor("/home/dev/alamino")
	if err != nil {
		t.Fatal(err)
	}

	want := "profile alamino-dev /home/dev/alamino/{bin/alamino-app,bin/windowcheck,bin/windowcheck-open,tmp/try-*/unpacked/alamino/alamino-app} flags=(unconfined) {\n  userns,\n}\n"
	if !strings.Contains(profile, want) {
		t.Errorf("the profile is\n%s\nwant it to hold\n%s", profile, want)
	}

	for _, unsafe := range []string{"/home/dev/with space/alamino", "/home/dev/star*/alamino", "/home/dev/{a,b}/alamino"} {
		if _, err := devProfileFor(unsafe); err == nil {
			t.Errorf("a checkout in %q got a profile, and its path would be read as a pattern", unsafe)
		}
	}
}

func TestSectionEndsAtTheNextHeadingOfItsLevel(t *testing.T) {
	text := "# Title\n\n## One\n\nfirst\n\n### Inside\n\nnested\n\n## Two\n\nsecond\n"

	if got := section(t, text, "## One"); got != "\nfirst\n\n### Inside\n\nnested\n" {
		t.Errorf("section(## One) = %q", got)
	}
	if got := section(t, text, "### Inside"); got != "\nnested\n" {
		t.Errorf("section(### Inside) = %q", got)
	}
	if got := section(t, text, "## Two"); got != "\nsecond\n" {
		t.Errorf("section(## Two) = %q", got)
	}
}
