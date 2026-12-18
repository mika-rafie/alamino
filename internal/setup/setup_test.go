package setup

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/recipe"
)

// write makes a file under a folder, with the folders it is in.
func write(t *testing.T, dir, file, text string, mode os.FileMode) string {
	t.Helper()
	at := filepath.Join(dir, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	return at
}

func read(t *testing.T, file string) string {
	t.Helper()
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// symlink makes a link, and skips the test where links cannot be made.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}
}

func TestCopiedFilesAreTheCheckoutsReadableByTheirOwnerOnly(t *testing.T) {
	checkout, tree, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, checkout, "api/.env", "KEY=one\n", 0o644)
	write(t, checkout, "bin/tool", "#!/bin/sh\n", 0o755)

	if err := Copy(checkout, tree, []string{"api/.env", "bin/tool"}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(tree, "api", ".env")); got != "KEY=one\n" {
		t.Errorf("the copy holds %q, want what the checkout holds", got)
	}
	if runtime.GOOS != "windows" {
		for file, want := range map[string]os.FileMode{"api/.env": 0o600, "bin/tool": 0o700} {
			info, err := os.Stat(filepath.Join(tree, filepath.FromSlash(file)))
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != want {
				t.Errorf("the copy of %s has the mode %v, want %v", file, got, want)
			}
		}
	}

	// A link in the checkout is copied as the file it points to, wherever
	// that is.
	target := write(t, elsewhere, "roles.py", "ROLES = []\n", 0o644)
	symlink(t, target, filepath.Join(checkout, "roles.py"))
	if err := Copy(checkout, tree, []string{"roles.py"}); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(tree, "roles.py")
	if info, err := os.Lstat(copied); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("the link was not copied as a file: %v %v", info, err)
	}
	if got := read(t, copied); got != "ROLES = []\n" {
		t.Errorf("the copy of the link holds %q, want what its file holds", got)
	}
}

func TestACopyInThePlaceOfAFileOfTheTreeIsRefused(t *testing.T) {
	checkout, tree := t.TempDir(), t.TempDir()
	write(t, checkout, "settings.toml", "copied", 0o644)
	kept := write(t, tree, "settings.toml", "tracked", 0o644)

	err := Copy(checkout, tree, []string{"settings.toml"})
	if err == nil || !strings.Contains(err.Error(), "git tracks it") {
		t.Fatalf("copying over a file of the tree gave %v, want a refusal", err)
	}
	if got := read(t, kept); got != "tracked" {
		t.Errorf("the file of the tree holds %q after the refusal, want it as it was", got)
	}
}

func TestACopyThatLeadsOutOfTheTreeIsRefused(t *testing.T) {
	checkout, tree, outside := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, checkout, "out/.env", "KEY=one", 0o644)
	symlink(t, outside, filepath.Join(tree, "out"))

	if err := Copy(checkout, tree, []string{"out/.env"}); err == nil {
		t.Fatal("a copy through a link of the tree to a folder outside it was made")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("the folder outside the tree holds %v, want nothing", entries)
	}
}

func TestWhatIsNotAFileOfTheCheckoutIsNotCopied(t *testing.T) {
	checkout, tree := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(checkout, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{
		"missing.env": "no such file",
		"folder":      "not a file",
	} {
		if err := Copy(checkout, tree, []string{file}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("copying %s gave %v, want an error that says %q", file, err, want)
		}
	}
	if entries, _ := os.ReadDir(tree); len(entries) != 0 {
		t.Errorf("the tree holds %v after the refusals, want nothing", entries)
	}
}

// outcomes gives each command as "folder step command: outcome code".
func outcomes(ran []Command) []string {
	var lines []string
	for _, c := range ran {
		line := c.Folder + " " + string(c.Step) + " " + c.Command + ": " + string(c.Outcome)
		if c.ExitCode != 0 {
			line += " " + strconv.Itoa(c.ExitCode)
		}
		lines = append(lines, line)
	}
	return lines
}

func logTo(t *testing.T) (*os.File, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "check.log")
	log, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	return log, file
}

func TestTheInstallsRunFirstThenTheTestsAndLintsOfEachFolder(t *testing.T) {
	tree := t.TempDir()
	write(t, tree, "api/main.go", "package main", 0o644)
	r := recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{
		{Path: ".", Install: []string{"echo top> installed.txt"}, Test: []string{"exit 0"}, Lint: []string{"exit 3"}},
		{Path: "api", Install: []string{"echo api> installed.txt"}, Test: []string{`echo "said in a test" && exit 5`}},
	}}
	log, logFile := logTo(t)

	ran, err := Run(context.Background(), tree, r, Options{Log: log})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		". install echo top> installed.txt: passed",
		"api install echo api> installed.txt: passed",
		". test exit 0: passed",
		". lint exit 3: failed 3",
		`api test echo "said in a test" && exit 5: failed 5`,
	}
	if got := outcomes(ran); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the commands ran as\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Each command ran in its own folder.
	for file, want := range map[string]string{"installed.txt": "top", "api/installed.txt": "api"} {
		if got := strings.TrimSpace(read(t, filepath.Join(tree, filepath.FromSlash(file)))); got != want {
			t.Errorf("%s holds %q, want %q", file, got, want)
		}
	}
	// What a command printed is in the log, after the line that names it,
	// and nowhere in what is returned.
	written := read(t, logFile)
	if !strings.Contains(written, "== api: test: ") || !strings.Contains(written, "said in a test") {
		t.Errorf("the log does not hold what the test printed:\n%s", written)
	}
	for _, c := range ran {
		if strings.Contains(c.Note, "said in a test") {
			t.Errorf("what a command printed is in what is returned: %+v", c)
		}
	}
}

func TestAFolderWhoseInstallDidNotPassIsNotTested(t *testing.T) {
	tree := t.TempDir()
	write(t, tree, "api/main.go", "package main", 0o644)
	write(t, tree, "web/index.ts", "", 0o644)
	r := recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{
		{Path: "api", Install: []string{"exit 4", "echo no> second.txt"}, Test: []string{"echo no> tested.txt"}, Lint: []string{"exit 0"}},
		{Path: "web", Install: []string{"exit 0"}, Test: []string{"echo yes> tested.txt"}},
	}}

	ran, err := Run(context.Background(), tree, r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"api install exit 4: failed 4",
		"api install echo no> second.txt: skipped",
		"web install exit 0: passed",
		"api test echo no> tested.txt: skipped",
		"api lint exit 0: skipped",
		"web test echo yes> tested.txt: passed",
	}
	if got := outcomes(ran); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the commands ran as\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, file := range []string{"api/second.txt", "api/tested.txt"} {
		if _, err := os.Stat(filepath.Join(tree, filepath.FromSlash(file))); err == nil {
			t.Errorf("%s was made by a command that should not have run", file)
		}
	}
}

// Each command that runs is told as it starts and again as it ends, so a
// window can show the one that runs now. A command that is not run is told
// once, as it is known that it will not.
func TestEachCommandIsToldAsItStartsAndAsItEnds(t *testing.T) {
	tree := t.TempDir()
	write(t, tree, "api/main.go", "package main", 0o644)
	r := recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{
		{Path: "api", Install: []string{"exit 4"}, Test: []string{"exit 0"}},
		{Path: "web", Install: []string{"exit 0"}},
	}}

	var told []string
	tell := func(command Command) {
		told = append(told, command.Folder+" "+string(command.Step)+": "+string(command.Outcome))
	}
	if _, err := Run(context.Background(), tree, r, Options{Running: tell, Ran: tell}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"api install: running",
		"api install: failed",
		"web install: failed",
		"api test: skipped",
	}
	if strings.Join(told, "\n") != strings.Join(want, "\n") {
		t.Errorf("the commands were told as\n%s\nwant\n%s", strings.Join(told, "\n"), strings.Join(want, "\n"))
	}
}

func TestAFolderThatIsNotOneOfTheTreeRunsNothing(t *testing.T) {
	tree, outside := t.TempDir(), t.TempDir()
	write(t, tree, "file.txt", "", 0o644)
	r := recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{
		{Path: "gone", Install: []string{"echo ran> ran.txt"}},
		{Path: "file.txt", Test: []string{"exit 0"}},
	}}
	if err := os.Symlink(outside, filepath.Join(tree, "out")); err == nil {
		r.Folders = append(r.Folders, recipe.Folder{Path: "out", Install: []string{"echo ran> ran.txt"}})
	}

	ran, err := Run(context.Background(), tree, r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ran {
		if c.Outcome != Failed || c.Note == "" {
			t.Errorf("%s %s ran as %s (%q), want failed with the reason", c.Folder, c.Command, c.Outcome, c.Note)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "ran.txt")); err == nil {
		t.Error("a command ran in a folder outside the tree")
	}
}

// sleeper is a command that runs for a minute unless it is stopped.
func sleeper() string {
	if runtime.GOOS == "windows" {
		return "ping -n 60 127.0.0.1 >NUL"
	}
	return "sleep 60"
}

func TestACommandThatRunsTooLongIsStopped(t *testing.T) {
	tree := t.TempDir()
	r := recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{
		{Path: ".", Install: []string{sleeper()}, Test: []string{"exit 0"}},
	}}

	start := time.Now()
	ran, err := Run(context.Background(), tree, r, Options{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("the run took %s, want the command stopped after a second", took)
	}
	if ran[0].Outcome != TimedOut || !strings.Contains(ran[0].Note, "1s") {
		t.Errorf("the long command ran as %s (%q), want timed out", ran[0].Outcome, ran[0].Note)
	}
	if ran[1].Outcome != Skipped {
		t.Errorf("the test after a timed out install ran as %s, want skipped", ran[1].Outcome)
	}
}

func TestAStoppedCheckRunsNothingMore(t *testing.T) {
	tree := t.TempDir()
	r := recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{
		{Path: ".", Install: []string{sleeper()}, Test: []string{"echo ran> ran.txt"}},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	ran, err := Run(ctx, tree, r, Options{})
	if err == nil {
		t.Fatal("a stopped check returned no error")
	}
	if ran[0].Outcome != Stopped || ran[1].Outcome != Skipped {
		t.Errorf("the commands ran as %s and %s, want stopped and skipped", ran[0].Outcome, ran[1].Outcome)
	}
	if _, err := os.Stat(filepath.Join(tree, "ran.txt")); err == nil {
		t.Error("a command ran after the check was stopped")
	}
}

func TestACommandThatCannotBeFoundFails(t *testing.T) {
	tree := t.TempDir()
	r := recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{
		{Path: ".", Lint: []string{"no-such-program-of-alamino --check"}},
	}}
	ran, err := Run(context.Background(), tree, r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if ran[0].Outcome != Failed || ran[0].ExitCode == 0 {
		t.Errorf("a missing program ran as %s with code %d, want failed with the shell's code", ran[0].Outcome, ran[0].ExitCode)
	}
	if ran[0].Step != lang.StepLint {
		t.Errorf("the step is %q, want lint", ran[0].Step)
	}
}
