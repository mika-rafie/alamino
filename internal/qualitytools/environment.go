package qualitytools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/shellenv"
)

// Sources is where a setup fetches from. The zero value is the real places:
// PyPI and the grammar host of tree-sitter-language-pack. Tests stand a
// folder of wheels and a local grammar in for them, as gittest stands a
// folder in for GitHub.
type Sources struct {
	// Wheels, when it is set, is a folder of wheels pip installs from in
	// the place of an index, with no index at all.
	Wheels string
	// Grammars, when it is set, is the manifest given to the language pack in
	// the place of GrammarManifest.
	Grammars string
	// Requirements, when it is set, is installed in the place of the pinned
	// requirements of the program.
	Requirements []byte
	// Tools, when it is set, is written out in the place of the tools the
	// program carries: a package for each tool, at its top.
	Tools fs.FS
}

// Environment is the tools and their Python environment under the app's
// home.
type Environment struct {
	home    *paths.Paths
	sources Sources
}

// At returns the environment of the tools under a home, set up from the
// real places.
func At(home *paths.Paths) Environment {
	return Environment{home: home}
}

// From returns the environment of the tools under a home, set up from the
// sources given.
func From(home *paths.Paths, sources Sources) Environment {
	return Environment{home: home, sources: sources}
}

// stateVersion is the shape of the record of a setup. A record of another
// shape counts as no setup.
const stateVersion = 1

// state is what the setups made: it is written again as each step ends, and
// SetUpAt is set once every step ended well.
type state struct {
	Version int `json:"version"`
	// Python is the interpreter the environment was made from.
	Python Python `json:"python"`
	// Requirements names the packages that were installed, by the digest of
	// the requirements.
	Requirements string `json:"requirements"`
	// Tools names the tools that were written out, by Digest.
	Tools string `json:"tools"`
	// Grammars are the grammars the grammar folder held at the end.
	Grammars []string `json:"grammars"`
	// SetUpAt is when the last setup ended well, and nil while one runs or
	// after one that stopped.
	SetUpAt *time.Time `json:"setUpAt,omitempty"`
}

// Facts is what is on the machine and under the home about the tools. The
// status package decides from it whether a measurement can run.
type Facts struct {
	// Python is the interpreter the environment was made from, or the one
	// found on the machine when there is no environment. Its Path is empty
	// when none was found, and PythonProblem then says what was.
	Python        Python
	PythonProblem string
	// Environment says the Python environment is there, with the pinned
	// packages installed.
	Environment bool
	// Tools says the tools written out are the ones this program carries.
	Tools bool
	// Grammars are the grammars that are there, and MissingGrammars the
	// ones the languages alamino knows need and that are not.
	Grammars        []string
	MissingGrammars []string
	// SetUpAt is when the last setup ended well, and nil when none did.
	SetUpAt *time.Time
}

// Ready says everything a measurement needs is there.
func (f Facts) Ready() bool {
	return f.Python.Path != "" && f.Environment && f.Tools && len(f.MissingGrammars) == 0
}

// Inspect says what is there. It runs no program when the environment is
// there, and otherwise looks for an interpreter on the machine.
func (e Environment) Inspect(ctx context.Context) (Facts, error) {
	s, _ := e.readState()
	facts := Facts{Grammars: []string{}, MissingGrammars: []string{}}
	if s != nil {
		facts.Python = s.Python
		facts.SetUpAt = s.SetUpAt
		facts.Environment = s.Requirements == digestOf(e.requirements()) && isFile(e.python())
		facts.Tools = s.Tools == e.Digest() && isFile(filepath.Join(e.home.ToolsSource(), "run.py"))
		if isDir(e.home.ToolsGrammars()) && s.Grammars != nil {
			facts.Grammars = s.Grammars
		}
	}
	for _, g := range lang.Grammars() {
		if !slices.Contains(facts.Grammars, g) {
			facts.MissingGrammars = append(facts.MissingGrammars, g)
		}
	}
	if !facts.Environment {
		py, err := FindPython(ctx)
		switch {
		case errors.Is(err, ErrNoPython):
			facts.Python, facts.PythonProblem = Python{}, strings.TrimPrefix(err.Error(), ErrNoPython.Error()+": ")
		case err != nil:
			return Facts{}, err
		default:
			facts.Python = py
		}
	}
	return facts, nil
}

// Step is one part of a setup, as it is told to the person.
type Step struct {
	// Name says what the step does, such as "install the pinned packages".
	Name string `json:"name"`
	// Done says it ran, and is false for a step that had nothing to do.
	Done bool `json:"done"`
	// Millis is how long it ran.
	Millis int64 `json:"millis"`
}

// Progress is told how a setup goes while it runs. Either of its parts can
// be nil.
type Progress struct {
	// Running is told each step that has something to do, just before it
	// starts.
	Running func(Step)
	// Ran is told each step once it ended, and a step that had nothing to
	// do once that is known.
	Ran func(Step)
}

// Setup timeouts: what one step may take on a slow network.
const (
	environmentTimeout = 5 * time.Minute
	installTimeout     = 15 * time.Minute
	grammarsTimeout    = 15 * time.Minute
)

// Setup makes what the tools need, and only what is not there already:
// the Python environment, made from the interpreter found on the machine,
// the pinned packages installed into it from the package index, the
// grammars of every language alamino knows, fetched into the home, and the
// tools written out of the program. What the programs it starts print goes
// to log, and progress is told each step as it starts and as it ends.
//
// The record of what is set up is written again before a step changes
// something, without it, and after the step, with it, so a setup that stops
// half way, however it stops, leaves a record of what it finished: that
// reads as not set up, and the next setup does only what is missing. Only
// a setup that ended well sets the time it did.
//
// It is the one time anything is fetched for the tools. Its caller holds
// the lock of the tools, so that no measurement runs while it changes them.
func (e Environment) Setup(ctx context.Context, log io.Writer, progress Progress) error {
	py, err := FindPython(ctx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(e.home.ToolsDir(), 0o700); err != nil {
		return err
	}
	next := state{Version: stateVersion, Python: py}
	previous, _ := e.readState()
	if previous != nil {
		next.Python, next.Requirements, next.Tools, next.Grammars = previous.Python, previous.Requirements, previous.Tools, previous.Grammars
	}
	save := func() error { return e.writeState(next) }

	step := func(name string, needed bool, do func(context.Context) error) error {
		if !needed {
			if progress.Ran != nil {
				progress.Ran(Step{Name: name})
			}
			return nil
		}
		if progress.Running != nil {
			progress.Running(Step{Name: name})
		}
		fmt.Fprintf(log, "\n== %s\n", name)
		start := time.Now()
		if err := do(ctx); err != nil {
			fmt.Fprintf(log, "== failed: %v\n", err)
			return fmt.Errorf("%s: %w", name, err)
		}
		done := Step{Name: name, Done: true, Millis: time.Since(start).Milliseconds()}
		fmt.Fprintf(log, "== done\n")
		if progress.Ran != nil {
			progress.Ran(done)
		}
		return nil
	}

	// A new interpreter, an environment that is gone, or one no record
	// says was made, makes a new environment, and the packages go into it
	// again.
	fresh := previous == nil || next.Python.Path != py.Path || next.Python.Version != py.Version || !isFile(e.python())
	if err := step("make the Python environment from "+py.Path+" (Python "+py.Version+")", fresh, func(ctx context.Context) error {
		next.Python, next.Requirements = py, ""
		if err := save(); err != nil {
			return err
		}
		if err := os.RemoveAll(e.home.ToolsEnvironment()); err != nil {
			return err
		}
		return e.runIn(ctx, environmentTimeout, log, nil, py.Path, "-I", "-m", "venv", e.home.ToolsEnvironment())
	}); err != nil {
		return err
	}

	requirements := e.requirements()
	if err := step("install the pinned packages", next.Requirements != digestOf(requirements), func(ctx context.Context) error {
		next.Requirements = ""
		if err := save(); err != nil {
			return err
		}
		file := filepath.Join(e.home.ToolsDir(), "requirements.txt")
		if err := os.WriteFile(file, requirements, 0o600); err != nil {
			return err
		}
		args := []string{"-I", "-m", "pip", "--isolated", "--disable-pip-version-check", "--no-input",
			"install", "--no-cache-dir", "--require-hashes", "--only-binary", ":all:", "--no-deps"}
		if e.sources.Wheels != "" {
			args = append(args, "--no-index", "--find-links", e.sources.Wheels)
		} else {
			args = append(args, "--index-url", PackageIndex)
		}
		if err := e.runIn(ctx, installTimeout, log, nil, e.python(), append(args, "-r", file)...); err != nil {
			return err
		}
		next.Requirements = digestOf(requirements)
		return save()
	}); err != nil {
		return err
	}

	// The tools are written out before the grammars are fetched, because
	// the script that fetches them is one of the files.
	if err := step("write out the tools", next.Tools != e.Digest() || !isDir(e.home.ToolsSource()), func(context.Context) error {
		next.Tools = ""
		if err := save(); err != nil {
			return err
		}
		if err := os.RemoveAll(e.home.ToolsSource()); err != nil {
			return err
		}
		files, err := e.toolFiles()
		if err != nil {
			return err
		}
		if err := writeSources(e.home.ToolsSource(), files); err != nil {
			return err
		}
		next.Tools = digestFiles(files)
		return save()
	}); err != nil {
		return err
	}

	// The grammars that are there are kept in the record even when some
	// could not be fetched, so the status names only the missing ones.
	missing := !isDir(e.home.ToolsGrammars()) || !containsAll(next.Grammars, lang.Grammars())
	if err := step("fetch the grammars of "+strings.Join(lang.Grammars(), ", "), missing, func(ctx context.Context) error {
		next.Grammars = nil
		if err := save(); err != nil {
			return err
		}
		if err := os.MkdirAll(e.home.ToolsGrammars(), 0o700); err != nil {
			return err
		}
		var out strings.Builder
		args := append([]string{"-I", filepath.Join(e.home.ToolsSource(), "grammars.py")}, lang.Grammars()...)
		if err := e.runIn(ctx, grammarsTimeout, io.MultiWriter(log, &out), e.grammarEnv(e.grammarManifest()), e.python(), args...); err != nil {
			return err
		}
		var present []string
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &present); err != nil {
			return fmt.Errorf("the grammars that are there could not be read: %w", err)
		}
		next.Grammars = present
		if !containsAll(present, lang.Grammars()) {
			return errors.Join(fmt.Errorf("the grammar folder holds %s, and not all of %s", strings.Join(present, ", "), strings.Join(lang.Grammars(), ", ")), save())
		}
		return nil
	}); err != nil {
		return err
	}

	// The last step is kept with the time, in one write, so a record that
	// names every step is one of a setup that ended well.
	at := time.Now().UTC()
	next.SetUpAt = &at
	return save()
}

// grammarManifest is the list the grammars are fetched by.
func (e Environment) grammarManifest() string {
	if e.sources.Grammars != "" {
		return e.sources.Grammars
	}
	return GrammarManifest
}

// grammarEnv is what the language pack is told: keep the grammars under the
// home, and read the list of grammars from manifest.
func (e Environment) grammarEnv(manifest string) []string {
	return []string{
		"TREE_SITTER_LANGUAGE_PACK_CACHE_DIR=" + e.home.ToolsGrammars(),
		"TREE_SITTER_LANGUAGE_PACK_MANIFEST_URL=" + manifest,
	}
}

// toolFiles are the files written out: the tools the program carries, or
// the ones the sources name.
func (e Environment) toolFiles() ([]sourceFile, error) {
	if e.sources.Tools != nil {
		return treeFiles(e.sources.Tools)
	}
	return carriedFiles(), nil
}

// Digest names the tools that are written out: the ones the program
// carries, or the ones the sources name.
func (e Environment) Digest() string {
	files, err := e.toolFiles()
	if err != nil {
		return ""
	}
	return digestFiles(files)
}

// requirements is what is installed.
func (e Environment) requirements() []byte {
	if e.sources.Requirements != nil {
		return e.sources.Requirements
	}
	return Requirements()
}

// python is the interpreter of the environment.
func (e Environment) python() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(e.home.ToolsEnvironment(), "Scripts", "python.exe")
	}
	return filepath.Join(e.home.ToolsEnvironment(), "bin", "python")
}

// runIn runs a program to its end, with what it prints going to log and
// nothing on its input, under a time limit.
func (e Environment) runIn(ctx context.Context, limit time.Duration, log io.Writer, env []string, name string, args ...string) error {
	limited, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(limited, name, args...)
	cmd.Dir = e.home.ToolsDir()
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = nil
	cmd.Stdout, cmd.Stderr = log, log
	shellenv.ConfigureShellCommand(cmd)
	fmt.Fprintf(log, "+ %s %s\n", name, strings.Join(args, " "))
	err := shellenv.RunShellCommand(cmd)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(limited.Err(), context.DeadlineExceeded):
		return fmt.Errorf("it ran longer than %s and was stopped", limit)
	case err != nil:
		return fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return nil
}

func (e Environment) readState() (*state, error) {
	text, err := os.ReadFile(e.home.ToolsState())
	if err != nil {
		return nil, err
	}
	var s state
	if err := json.Unmarshal(text, &s); err != nil || s.Version != stateVersion {
		return nil, errors.New("the record of the last setup is not one this program reads")
	}
	return &s, nil
}

// writeState writes the record whole next to its place and moves it there,
// so that it is never read half written.
func (e Environment) writeState(s state) error {
	text, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	next := e.home.ToolsState() + ".next"
	if err := os.WriteFile(next, append(text, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(next, e.home.ToolsState()); err != nil {
		os.Remove(next)
		return err
	}
	return nil
}

func digestOf(text []byte) string {
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])
}

func containsAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

func isFile(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular()
}

func isDir(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.IsDir()
}
