package qualitytools_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/qualitytools/toolstest"
)

func TestMain(m *testing.M) {
	gittest.Main(m)
}

var ctx = context.Background()

func TestEachToolIsVendoredAtItsPinWithItsLicence(t *testing.T) {
	commit := regexp.MustCompile(`^[0-9a-f]{40}$`)
	for _, tool := range qualitytools.Tools {
		if !commit.MatchString(tool.Commit) {
			t.Errorf("%s is pinned to %q, which is not a whole commit", tool.Name, tool.Commit)
		}
		if !strings.HasPrefix(tool.Repository, "https://github.com/") {
			t.Errorf("%s comes from %q, which is not a repository on GitHub", tool.Name, tool.Repository)
		}
		root := filepath.Join("vendored", tool.Name)
		licence, err := os.ReadFile(filepath.Join(root, "LICENSE"))
		if err != nil || !bytes.Contains(licence, []byte("BSD Zero Clause License")) {
			t.Errorf("%s: its 0BSD licence is not kept with it: %v", tool.Name, err)
		}
		for _, file := range []string{"README.md", "pyproject.toml", "src/" + tool.Name + "/__init__.py", "src/" + tool.Name + "/__main__.py"} {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(file))); err != nil {
				t.Errorf("%s: %s is not vendored: %v", tool.Name, file, err)
			}
		}
		// Only what VendoredFiles names is kept.
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if !slices.Contains(qualitytools.VendoredFiles, entry.Name()) {
				t.Errorf("%s: %s is vendored, and VendoredFiles does not name it", tool.Name, entry.Name())
			}
		}
	}
}

// A patch is applied when it reverses cleanly and does not apply again.
func TestEachPatchIsAppliedToItsVendoredTool(t *testing.T) {
	patches := 0
	for _, tool := range qualitytools.Tools {
		for _, patch := range tool.Patches {
			patches++
			patchFile, err := filepath.Abs(filepath.Join("patches", patch))
			if err != nil {
				t.Fatal(err)
			}
			// A copy outside this repository, so git reads the paths of the
			// patch from the top of the tool.
			copied := t.TempDir()
			copyDir(t, filepath.Join("vendored", tool.Name), copied)
			if out, err := gitApply(copied, "--check", "--reverse", patchFile); err != nil {
				t.Errorf("%s: %s does not reverse, so it is not what the vendored files hold: %v\n%s", tool.Name, patch, err, out)
			}
			if _, err := gitApply(copied, "--check", patchFile); err == nil {
				t.Errorf("%s: %s applies again, so the vendored files do not have it", tool.Name, patch)
			}
		}
	}
	if patches == 0 {
		t.Fatal("no patch is recorded, and dryer needs one to read JavaScript")
	}
}

// The one patch that is recorded makes dryer read JavaScript with the
// grammar crapper and mutator use for it.
func TestDryerReadsJavaScript(t *testing.T) {
	discover, err := os.ReadFile(filepath.Join("vendored", "dryer", "src", "dryer", "discover.py"))
	if err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{".js", ".jsx", ".mjs", ".cjs"} {
		if !bytes.Contains(discover, []byte(`"`+ext+`": "typescript"`)) {
			t.Errorf("dryer does not read %s files", ext)
		}
	}
	extract, err := os.ReadFile(filepath.Join("vendored", "dryer", "src", "dryer", "extract.py"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(extract, []byte(`return "javascript"`)) {
		t.Error("dryer does not parse JavaScript with the javascript grammar")
	}
}

func gitApply(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"apply"}, args...)...)
	cmd.Dir = dir
	return cmd.CombinedOutput()
}

func copyDir(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, name)
		if entry.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		content, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), content, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheRequirementsPinEachPackageByTheHashOfEachOfItsFiles(t *testing.T) {
	pinned := map[string]int{}
	var current string
	scanner := bufio.NewScanner(bytes.NewReader(qualitytools.Requirements()))
	requirement := regexp.MustCompile(`^([a-z-]+)==([0-9.]+) \\$`)
	hash := regexp.MustCompile(`^    --hash=sha256:[0-9a-f]{64}( \\)?$`)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case requirement.MatchString(line):
			m := requirement.FindStringSubmatch(line)
			current = m[1] + "==" + m[2]
			pinned[current] = 0
		case hash.MatchString(line) && current != "":
			pinned[current]++
		default:
			t.Errorf("a line of the requirements is neither a pin nor a hash: %q", line)
		}
	}
	want := []string{"tree-sitter-language-pack==1.29.0", "tree-sitter==0.27.0"}
	var got []string
	for name, hashes := range pinned {
		got = append(got, name)
		if hashes == 0 {
			t.Errorf("%s is pinned with no hash", name)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the requirements pin %q, want %q", got, want)
	}
}

func TestTheDigestNamesTheToolsTheProgramCarries(t *testing.T) {
	first, second := qualitytools.Digest(), qualitytools.Digest()
	if first != second || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(first) {
		t.Errorf("Digest() = %q then %q, want one sha256 twice", first, second)
	}
}

func TestNoPythonIsSaidPlainly(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv(qualitytools.PythonVariable, "")
	_, err := qualitytools.FindPython(ctx)
	if !errors.Is(err, qualitytools.ErrNoPython) || !strings.Contains(err.Error(), "Python 3.11 or later was not found") {
		t.Errorf("FindPython with no Python = %v, want it to say Python 3.11 or later was not found", err)
	}
}

func TestAPythonTooOldIsNamedAndPassedOver(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in interpreter is a shell script")
	}
	bin := t.TempDir()
	fakePython(t, bin, "python3", "3.7.13")
	t.Setenv("PATH", bin)
	t.Setenv(qualitytools.PythonVariable, "")
	_, err := qualitytools.FindPython(ctx)
	if !errors.Is(err, qualitytools.ErrNoPython) || !strings.Contains(err.Error(), "python3 is Python 3.7.13") {
		t.Errorf("FindPython with only Python 3.7 = %v, want it to say python3 is Python 3.7.13", err)
	}

	fakePython(t, bin, "python3.12", "3.12.4")
	py, err := qualitytools.FindPython(ctx)
	if err != nil || py.Version != "3.12.4" || py.Path != filepath.Join(bin, "python3.12") {
		t.Errorf("FindPython with Python 3.12 next to 3.7 = %+v, %v, want 3.12.4", py, err)
	}
}

func TestThePythonAPersonNamesIsTheOneUsed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in interpreter is a shell script")
	}
	bin := t.TempDir()
	fakePython(t, bin, "python3.13", "3.13.1")
	named := fakePython(t, t.TempDir(), "my-python", "3.11.9")
	t.Setenv("PATH", bin)
	t.Setenv(qualitytools.PythonVariable, named)
	if py, err := qualitytools.FindPython(ctx); err != nil || py.Version != "3.11.9" {
		t.Errorf("FindPython with %s set = %+v, %v, want the one it names", qualitytools.PythonVariable, py, err)
	}
	t.Setenv(qualitytools.PythonVariable, filepath.Join(bin, "missing"))
	if _, err := qualitytools.FindPython(ctx); !errors.Is(err, qualitytools.ErrNoPython) || !strings.Contains(err.Error(), qualitytools.PythonVariable) {
		t.Errorf("FindPython with %s naming nothing = %v, want it to say so", qualitytools.PythonVariable, err)
	}
}

// fakePython writes a script that answers the probe as an interpreter of a
// version would.
func fakePython(t *testing.T, dir, name, version string) string {
	t.Helper()
	file := filepath.Join(dir, name)
	script := "#!/bin/sh\necho " + version + "\necho " + file + "\n"
	if err := os.WriteFile(file, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestASetupMakesEverythingUnderTheHomeAndNothingElsewhere(t *testing.T) {
	toolstest.Python(t)
	home := paths.WithRoot(filepath.Join(t.TempDir(), "home"))
	// The home of the person is a folder of the test, where nothing of the
	// tools may be written: no cache, no configuration, no grammar.
	person := t.TempDir()
	t.Setenv("HOME", person)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(person, ".cache"))
	t.Setenv("LOCALAPPDATA", filepath.Join(person, "AppData", "Local"))
	env := qualitytools.From(home, toolstest.Sources(t))

	before, err := env.Inspect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before.Ready() || before.Environment || before.Tools || len(before.MissingGrammars) != len(lang.Grammars()) {
		t.Errorf("before a setup: %+v, want nothing there", before)
	}

	var log bytes.Buffer
	var steps []qualitytools.Step
	if err := env.Setup(ctx, &log, qualitytools.Progress{Ran: func(s qualitytools.Step) { steps = append(steps, s) }}); err != nil {
		t.Fatalf("Setup: %v\n%s", err, log.String())
	}
	if len(steps) != 4 || slices.ContainsFunc(steps, func(s qualitytools.Step) bool { return !s.Done }) {
		t.Errorf("the steps of a first setup: %+v, want four that ran", steps)
	}
	after, err := env.Inspect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !after.Ready() || after.SetUpAt == nil || !slices.Equal(after.Grammars, sorted(lang.Grammars())) {
		t.Errorf("after a setup: %+v, want everything there", after)
	}
	for _, g := range lang.Grammars() {
		content, err := os.ReadFile(filepath.Join(home.ToolsGrammars(), "libs", g))
		if err != nil || string(content) != toolstest.GrammarMark(g) {
			t.Errorf("the grammar %s is not in the home: %q, %v", g, content, err)
		}
	}
	if left := toolFilesUnder(t, person); len(left) > 0 {
		t.Errorf("a setup wrote in the home of the person: %q\n%s", left, log.String())
	}

	// The tools run from what was written out.
	out, err := runTool(home, "crapper", "--help")
	if err != nil || !strings.Contains(out, "Usage: crapper") {
		t.Errorf("crapper --help from the home: %v\n%s", err, out)
	}

	// A second setup finds everything there and does nothing.
	steps = nil
	if err := env.Setup(ctx, &log, qualitytools.Progress{Ran: func(s qualitytools.Step) { steps = append(steps, s) }}); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(steps, func(s qualitytools.Step) bool { return s.Done }) {
		t.Errorf("a second setup ran %+v, want nothing run", steps)
	}

	// A grammar folder that went is fetched again, and nothing else is.
	if err := os.RemoveAll(home.ToolsGrammars()); err != nil {
		t.Fatal(err)
	}
	if facts, _ := env.Inspect(ctx); facts.Ready() {
		t.Error("the tools are said to be ready with no grammar")
	}
	steps = nil
	if err := env.Setup(ctx, &log, qualitytools.Progress{Ran: func(s qualitytools.Step) { steps = append(steps, s) }}); err != nil {
		t.Fatal(err)
	}
	var ran []string
	for _, s := range steps {
		if s.Done {
			ran = append(ran, s.Name)
		}
	}
	if len(ran) != 1 || !strings.HasPrefix(ran[0], "fetch the grammars") {
		t.Errorf("a setup with the grammars gone ran %q, want only the fetch", ran)
	}
}

// A setup that stopped half way is not a setup, and the next one picks up
// where it was: it does only the steps that did not end.
func TestASetupThatStoppedIsPickedUpWhereItWas(t *testing.T) {
	toolstest.Python(t)
	home := paths.WithRoot(filepath.Join(t.TempDir(), "home"))
	sources := toolstest.Sources(t)
	broken := sources
	broken.Grammars = filepath.Join(t.TempDir(), "no-such-manifest.json")

	var log bytes.Buffer
	if err := qualitytools.From(home, broken).Setup(ctx, &log, qualitytools.Progress{}); err == nil || !strings.Contains(err.Error(), "fetch the grammars") {
		t.Fatalf("a setup whose grammars cannot be fetched: %v\n%s", err, log.String())
	}
	env := qualitytools.From(home, sources)
	facts, err := env.Inspect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if facts.Ready() || facts.SetUpAt != nil || len(facts.MissingGrammars) != len(lang.Grammars()) || !facts.Environment || !facts.Tools {
		t.Errorf("after a setup that stopped at the grammars: %+v, want the environment and the tools there and no grammar", facts)
	}

	// Only the step that has something to do is told as it starts, and
	// then as it ends.
	var told []string
	if err := env.Setup(ctx, &log, qualitytools.Progress{
		Running: func(s qualitytools.Step) { told = append(told, "running "+s.Name) },
		Ran: func(s qualitytools.Step) {
			if s.Done {
				told = append(told, "ran "+s.Name)
			}
		},
	}); err != nil {
		t.Fatalf("Setup: %v\n%s", err, log.String())
	}
	if len(told) != 2 || !strings.HasPrefix(told[0], "running fetch the grammars") || !strings.HasPrefix(told[1], "ran fetch the grammars") {
		t.Errorf("the setup after one that stopped told %q, want only the fetch of the grammars, as it started and as it ended", told)
	}
	if facts, _ := env.Inspect(ctx); !facts.Ready() || facts.SetUpAt == nil {
		t.Errorf("after the setup that picked up: %+v, want everything there", facts)
	}
}

// A file of the project whose name starts with a dash reaches a tool as a
// file, and not as an option it does not know.
func TestAFileNamedLikeAnOptionIsGivenAsAFile(t *testing.T) {
	toolstest.Python(t)
	home := paths.WithRoot(filepath.Join(t.TempDir(), "home"))
	sources := toolstest.Sources(t)
	sources.Tools = toolstest.FakeTools()
	env := qualitytools.From(home, sources)
	if err := env.Setup(ctx, &bytes.Buffer{}, qualitytools.Progress{}); err != nil {
		t.Fatal(err)
	}
	tree := t.TempDir()
	for _, name := range []string{"-x.py", "app/-y.py"} {
		file := filepath.Join(tree, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("X = 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list := filepath.Join(t.TempDir(), "files.txt")
	if err := os.WriteFile(list, []byte("-x.py\napp/-y.py\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	record := t.TempDir()
	t.Setenv(toolstest.RecordVariable, record)
	var log bytes.Buffer
	code, err := env.Run(ctx, qualitytools.Run{Tool: qualitytools.Dryer, Dir: tree, FilesFrom: list, Log: &log, Timeout: time.Minute})
	if err != nil || code != 0 {
		t.Fatalf("Run: %d, %v\n%s", code, err, log.String())
	}
	text, err := os.ReadFile(filepath.Join(record, "dryer.json"))
	if err != nil {
		t.Fatal(err)
	}
	var seen struct {
		Args []string `json:"args"`
	}
	if err := json.Unmarshal(text, &seen); err != nil {
		t.Fatal(err)
	}
	if want := []string{"./-x.py", "app/-y.py"}; !slices.Equal(seen.Args, want) {
		t.Errorf("dryer was given %q, want %q", seen.Args, want)
	}
}

func TestAPackageWhoseHashIsNotPinnedIsNotInstalled(t *testing.T) {
	toolstest.Python(t)
	home := paths.WithRoot(filepath.Join(t.TempDir(), "home"))
	sources := toolstest.Sources(t)
	sources.Requirements = regexp.MustCompile(`sha256:[0-9a-f]{64}`).ReplaceAll(sources.Requirements, []byte("sha256:"+strings.Repeat("0", 64)))
	env := qualitytools.From(home, sources)

	var log bytes.Buffer
	err := env.Setup(ctx, &log, qualitytools.Progress{})
	if err == nil || !strings.Contains(err.Error(), "install the pinned packages") {
		t.Fatalf("Setup with hashes the wheels do not have = %v, want the install refused", err)
	}
	if !strings.Contains(strings.ToLower(log.String()), "hash") {
		t.Errorf("the log does not say why pip refused:\n%s", log.String())
	}
	facts, _ := env.Inspect(ctx)
	if facts.Ready() || facts.Environment || facts.SetUpAt != nil {
		t.Errorf("after a refused install: %+v, want nothing set up", facts)
	}
}

func TestTheToolsAreWrittenOutReadableByTheirOwnerOnly(t *testing.T) {
	toolstest.Python(t)
	home := paths.WithRoot(filepath.Join(t.TempDir(), "home"))
	env := qualitytools.From(home, toolstest.Sources(t))
	if err := env.Setup(ctx, &bytes.Buffer{}, qualitytools.Progress{}); err != nil {
		t.Fatal(err)
	}
	var files []string
	err := filepath.WalkDir(home.ToolsSource(), func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(home.ToolsSource(), name)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is %v, want it readable by its owner only", rel, info.Mode().Perm())
		}
		if !entry.IsDir() {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"run.py", "grammars.py"} {
		if !slices.Contains(files, want) {
			t.Errorf("%s is not written out", want)
		}
	}
	for _, tool := range qualitytools.Tools {
		for _, want := range []string{"LICENSE", "__init__.py", "__main__.py", "cli.py"} {
			if !slices.Contains(files, path.Join(tool.Name, want)) {
				t.Errorf("%s/%s is not written out", tool.Name, want)
			}
		}
	}
}

// runTool runs a tool from the home as a measurement does.
func runTool(home *paths.Paths, tool string, args ...string) (string, error) {
	python := filepath.Join(home.ToolsEnvironment(), "bin", "python")
	if runtime.GOOS == "windows" {
		python = filepath.Join(home.ToolsEnvironment(), "Scripts", "python.exe")
	}
	cmd := exec.Command(python, append([]string{"-I", filepath.Join(home.ToolsSource(), "run.py"), tool}, args...)...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// personalPlaces are where a program keeps its caches and its settings in
// the home of a person, on each system.
var personalPlaces = []string{".cache", ".config", ".local", ".pip", "Library", "AppData"}

// toolFilesUnder lists what is under the places of a home where a cache or
// a setting of pip, Python or tree-sitter would go, and anywhere in it that
// names one of them. A CI runner can have programs of its own that write
// elsewhere under a home they are started in, such as the proxies of
// rustup, and those are not the tools'.
func toolFilesUnder(t *testing.T, home string) []string {
	t.Helper()
	var found []string
	for _, name := range filesUnder(t, home) {
		rel, _ := filepath.Rel(home, name)
		top, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
		lower := strings.ToLower(rel)
		if slices.Contains(personalPlaces, top) || strings.Contains(lower, "pip") || strings.Contains(lower, "python") ||
			strings.Contains(lower, "tree-sitter") || strings.Contains(lower, "tree_sitter") {
			found = append(found, name)
		}
	}
	return found
}

func filesUnder(t *testing.T, dir string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name != dir {
			found = append(found, name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func sorted(list []string) []string {
	list = slices.Clone(list)
	slices.Sort(list)
	return list
}
