package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Scenario is a list of canned responses matched against the prompt text.
// The first entry whose Match substring appears in the prompt wins. The
// final unconditional response is the default (matches everything).
type Scenario struct {
	Actions []Action `yaml:"actions"`
}

// Action describes a single canned response. Match is a substring tested
// against the prompt; an empty Match always matches and is treated as a
// catch-all when listed last. Edits are applied to the working directory
// before the response is emitted, which is how a fake agent run changes
// files in the worktree.
type Action struct {
	Match string `yaml:"match"`

	// Env, Exists and Missing narrow when the action matches, beyond the
	// prompt: every variable of Env has the value given, every path of
	// Exists is there under CWD, and no path of Missing is. A role of a
	// pack is told who it is by a variable and what it did by what is in
	// its worktree, so a scenario can answer each call of a card without
	// reading the words of a prompt.
	Env     map[string]string `yaml:"env,omitempty"`
	Exists  []string          `yaml:"exists,omitempty"`
	Missing []string          `yaml:"missing,omitempty"`

	// RunFirst and Run are commands the action runs in CWD as an agent
	// would, each the name of a program on PATH and its arguments: RunFirst
	// before the edits, Run after the git calls. A role runs its helper
	// commands so. What a command prints and the code it ends with are
	// appended to the file FAKEAGENT_RUNS names, and a command that fails
	// does not stop the action: an agent reads the failure and goes on.
	RunFirst [][]string `yaml:"run_first,omitempty"`
	Run      [][]string `yaml:"run,omitempty"`

	// Structured is the JSON body returned in the structured-output slot
	// (claude/grok result.structured_output, opencode.info.structured, or the
	// agent_message.text payload for codex). Encoded back to JSON when
	// emitted, so YAML authors can write it inline without escaping.
	Structured map[string]any `yaml:"structured,omitempty"`

	// StructuredRaw is emitted as the structured-output slot verbatim.
	// It is useful for testing parser fallback paths with non-object JSON.
	StructuredRaw string `yaml:"structured_raw,omitempty"`

	// Text is the human-readable response shown alongside structured
	// output. Defaults to a generic acknowledgement.
	Text string `yaml:"text,omitempty"`

	// Edits are file modifications applied in CWD before responding.
	Edits []Edit `yaml:"edits,omitempty"`

	// Stage lists paths to git-add after edits are applied.
	Stage []string `yaml:"stage,omitempty"`

	// Git runs git invocations in CWD after edits and staging, each entry the
	// argument list for one `git` call. File edits alone cannot express what
	// an agent did to history: committing its work, concluding a merge with
	// `git commit --no-edit`, abandoning it with `git merge --abort`, or
	// replacing it with a rebase are different histories from the same
	// files. A scenario needs to be able to produce each one.
	Git [][]string `yaml:"git,omitempty"`

	// DelayMS pauses before responding, for tests that need an observable
	// active run.
	DelayMS int `yaml:"delay_ms,omitempty"`

	// DelayAfterMS pauses once the commands of Run ran, before the agent
	// ends, for tests that look at what a run did while it still runs.
	DelayAfterMS int `yaml:"delay_after_ms,omitempty"`

	// Background names an environment variable that gives a file. Before
	// anything else the action starts a process that outlives the agent and
	// keeps writing to that file, as a tool an agent leaves running would,
	// so a test can tell whether whatever ran the agent stopped it.
	Background string `yaml:"background,omitempty"`

	// EnvFiles maps the name of an environment variable to a text. Once the
	// edits and git calls are done, the text is written to the file the
	// variable names, as a helper command the agent called would write it.
	EnvFiles map[string]string `yaml:"env_files,omitempty"`
}

// Edit performs a Replace of Old with New in Path. If Old is empty the
// whole file is overwritten with New. If the file does not exist it is
// created.
type Edit struct {
	Path string `yaml:"path"`
	Old  string `yaml:"old,omitempty"`
	New  string `yaml:"new,omitempty"`
}

func loadScenario(path string) (*Scenario, error) {
	if path == "" {
		return defaultScenario(), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read scenario %q: %w", path, err)
	}
	var s Scenario
	if err := yaml.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse scenario %q: %w", path, err)
	}
	return &s, nil
}

// defaultScenario is the scenario used when FAKEAGENT_SCENARIO is unset: one
// catch-all action that changes nothing and answers "done", with a structured
// output that carries only a summary.
func defaultScenario() *Scenario {
	return &Scenario{
		Actions: []Action{{
			Text:       "done",
			Structured: map[string]any{"summary": "done"},
		}},
	}
}

// Match returns the first action whose Match substring is contained in the
// prompt. An empty Match matches everything, so a single trailing entry
// can serve as the catch-all.
func (s *Scenario) Match(prompt string) Action {
	for _, a := range s.Actions {
		if (a.Match == "" || strings.Contains(prompt, a.Match)) && a.holds() {
			return a
		}
	}
	return Action{Text: "no matching scenario"}
}

// holds says the conditions of an action besides its prompt are met: its
// variables, and the paths that are or are not under CWD.
func (a Action) holds() bool {
	for name, value := range a.Env {
		if os.Getenv(name) != value {
			return false
		}
	}
	there := func(path string) bool {
		_, err := os.Stat(filepath.FromSlash(path))
		return err == nil
	}
	for _, path := range a.Exists {
		if !there(path) {
			return false
		}
	}
	for _, path := range a.Missing {
		if there(path) {
			return false
		}
	}
	return true
}

// applyEdits mutates files under CWD (which is the worktree alamino
// pointed the agent at). Each failed edit is logged to stderr, the remaining
// edits are still attempted, and the failures are returned joined.
func applyEdits(edits []Edit) error {
	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	return applyEditsInDir(wd, edits)
}

func applyAction(action Action) error {
	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	return applyActionInDir(wd, action)
}

func applyActionInDir(wd string, action Action) error {
	if action.Background != "" {
		if err := startBackground(action.Background); err != nil {
			fmt.Fprintf(os.Stderr, "fakeagent: %v\n", err)
			return err
		}
	}
	if action.DelayMS > 0 {
		time.Sleep(time.Duration(action.DelayMS) * time.Millisecond)
	}
	if err := runCommandsInDir(wd, action.RunFirst); err != nil {
		return err
	}
	if err := applyEditsInDir(wd, action.Edits); err != nil {
		return err
	}
	if err := stageFilesInDir(wd, action.Stage); err != nil {
		return err
	}
	if err := runGitInDir(wd, action.Git); err != nil {
		return err
	}
	if err := runCommandsInDir(wd, action.Run); err != nil {
		return err
	}
	if err := writeEnvFiles(action.EnvFiles); err != nil {
		return err
	}
	if action.DelayAfterMS > 0 {
		time.Sleep(time.Duration(action.DelayAfterMS) * time.Millisecond)
	}
	return nil
}

// writeEnvFiles writes each text to the file its environment variable names.
// A variable that names no file is an error, because the test that asked for
// the write would otherwise check a file nobody wrote.
func writeEnvFiles(files map[string]string) error {
	for name, text := range files {
		path := os.Getenv(name)
		if path == "" {
			err := fmt.Errorf("env file: %s names no file", name)
			fmt.Fprintf(os.Stderr, "fakeagent: %v\n", err)
			return err
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "fakeagent: env file: %v\n", err)
			return err
		}
	}
	return nil
}

// runGitInDir runs each scenario git invocation in wd. A failure is returned
// rather than logged: a scenario that says "conclude the merge" and silently
// did not would leave the test checking a history the scenario never made.
func runGitInDir(wd string, invocations [][]string) error {
	for _, args := range invocations {
		if len(args) == 0 {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = wd
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, out)
		}
	}
	return nil
}

func applyEditsInDir(wd string, edits []Edit) error {
	wd, err := filepath.Abs(wd)
	if err != nil {
		return fmt.Errorf("resolve working directory: %w", err)
	}

	var errs []error
	for _, e := range edits {
		if e.Path == "" {
			continue
		}
		path, err := scenarioEditPath(wd, e.Path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "fakeagent: %v\n", err)
			errs = append(errs, err)
			continue
		}
		if e.Old == "" {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				err = fmt.Errorf("mkdir %s: %w", e.Path, err)
				fmt.Fprintf(os.Stderr, "fakeagent: %v\n", err)
				errs = append(errs, err)
				continue
			}
			if err := os.WriteFile(path, []byte(e.New), 0o644); err != nil {
				err = fmt.Errorf("write %s: %w", e.Path, err)
				fmt.Fprintf(os.Stderr, "fakeagent: %v\n", err)
				errs = append(errs, err)
			}
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			err = fmt.Errorf("read %s: %w", e.Path, err)
			fmt.Fprintf(os.Stderr, "fakeagent: %v\n", err)
			errs = append(errs, err)
			continue
		}
		if !strings.Contains(string(data), e.Old) {
			err = fmt.Errorf("replace %s: old text not found", e.Path)
			fmt.Fprintf(os.Stderr, "fakeagent: %v\n", err)
			errs = append(errs, err)
			continue
		}
		updated := strings.Replace(string(data), e.Old, e.New, 1)
		if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
			err = fmt.Errorf("write %s: %w", e.Path, err)
			fmt.Fprintf(os.Stderr, "fakeagent: %v\n", err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func stageFilesInDir(wd string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	relPaths := make([]string, 0, len(paths))
	for _, path := range paths {
		if path == "" {
			continue
		}
		full, err := scenarioEditPath(wd, path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(wd, full)
		if err != nil {
			return fmt.Errorf("stage %q: %w", path, err)
		}
		relPaths = append(relPaths, rel)
	}
	if len(relPaths) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	args := append([]string{"add", "--"}, relPaths...)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = wd
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git add staged files: %w: %s", err, out)
	}
	return nil
}

func scenarioEditPath(wd, path string) (string, error) {
	if filepath.IsAbs(path) {
		return "", fmt.Errorf("path %q must stay under working directory", path)
	}
	clean := filepath.Clean(path)
	full := filepath.Join(wd, clean)
	rel, err := filepath.Rel(wd, full)
	if err != nil {
		return "", fmt.Errorf("resolve %q: %w", path, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q must stay under working directory", path)
	}
	base, err := scenarioExistingBasePath(full)
	if err != nil {
		return "", fmt.Errorf("resolve %q: %w", path, err)
	}
	if err := scenarioPathWithinWorkingDirectory(wd, base); err != nil {
		return "", fmt.Errorf("path %q must stay under working directory", path)
	}
	return full, nil
}

func scenarioExistingBasePath(path string) (string, error) {
	current := path
	for {
		if _, err := os.Lstat(current); err == nil {
			return filepath.EvalSymlinks(current)
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		next := filepath.Dir(current)
		if next == current {
			return "", fmt.Errorf("no existing path for %q", path)
		}
		current = next
	}
}

func scenarioPathWithinWorkingDirectory(wd, path string) error {
	resolvedWD, err := filepath.EvalSymlinks(wd)
	if err != nil {
		resolvedWD = wd
	}
	rel, err := filepath.Rel(resolvedWD, path)
	if err != nil {
		return err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path escapes working directory")
	}
	return nil
}

// structuredJSON marshals an action's Structured map. Empty structured
// becomes an empty object so the parser sees something parseable.
func (a Action) structuredJSON() []byte {
	if a.StructuredRaw != "" {
		return []byte(a.StructuredRaw)
	}
	if a.Structured == nil {
		return []byte("{}")
	}
	data, err := json.Marshal(a.Structured)
	if err != nil {
		return []byte("{}")
	}
	return data
}

func (a Action) hasStructuredOutput() bool {
	return a.Structured != nil || a.StructuredRaw != ""
}

func (a Action) textOrDefault() string {
	if a.Text != "" {
		return a.Text
	}
	return "ok"
}
