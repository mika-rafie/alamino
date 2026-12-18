package lang

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Step is what a command of a setup recipe is for.
type Step string

const (
	// StepInstall brings what a unit depends on into a fresh working tree.
	StepInstall Step = "install"
	// StepTest runs the tests of a unit.
	StepTest Step = "test"
	// StepLint checks the source of a unit without running it.
	StepLint Step = "lint"
)

// Steps returns the steps of a recipe, in the order they run.
func Steps() []Step {
	return []Step{StepInstall, StepTest, StepLint}
}

// Tool is a program that installs what a unit depends on and starts what the
// unit defines, such as uv or pnpm. A unit says which tool it uses by a file
// the tool leaves in its folder.
type Tool struct {
	ID        string
	Ecosystem Ecosystem
	// Markers are the files that say a unit uses this tool: its lockfile, or
	// for a tool with none the manifest itself.
	Markers []string
	// Install is the command that installs a unit exactly as its lockfile
	// says.
	Install string
	// installs are the words a command that installs a unit starts with.
	installs []string
	// run is put before a program the unit installed, such as "uv run"
	// before "pytest". It is empty when a program is started by its own
	// name.
	run string
	// script is put before the name of a script the manifest defines. A
	// tool whose ecosystem has no scripts has none.
	script string
	// scriptStarts are the words a command that runs a script starts with,
	// the name of the script coming next. The longer ones come first, so
	// that "pnpm run test" is not read as a script named run.
	scriptStarts []string
	// scriptAliases are whole commands that run a script, by the name of
	// the script.
	scriptAliases map[string]string
}

// tools is in order of preference: when a folder holds the markers of two
// tools of one ecosystem, the earlier tool is the one of the unit.
var tools = []Tool{
	{
		ID: "pnpm", Ecosystem: NPM, Markers: []string{"pnpm-lock.yaml"},
		Install: "pnpm install --frozen-lockfile", installs: []string{"pnpm install", "pnpm i"},
		script: "pnpm", scriptStarts: []string{"pnpm run", "pnpm"},
	},
	{
		ID: "yarn", Ecosystem: NPM, Markers: []string{"yarn.lock"},
		Install: "yarn install --frozen-lockfile", installs: []string{"yarn install"},
		script: "yarn", scriptStarts: []string{"yarn run", "yarn"},
	},
	{
		// bun test is Bun's own test runner and not the script named test.
		ID: "bun", Ecosystem: NPM, Markers: []string{"bun.lock", "bun.lockb"},
		Install: "bun install --frozen-lockfile", installs: []string{"bun install", "bun i"},
		script: "bun run", scriptStarts: []string{"bun run"},
	},
	{
		// npm runs test by that name alone, and no other script.
		ID: "npm", Ecosystem: NPM, Markers: []string{"package-lock.json", "npm-shrinkwrap.json"},
		Install: "npm ci", installs: []string{"npm ci", "npm install", "npm i"},
		script: "npm run", scriptStarts: []string{"npm run"},
		scriptAliases: map[string]string{"npm test": "test", "npm t": "test"},
	},
	{
		ID: "uv", Ecosystem: PyPI, Markers: []string{"uv.lock"},
		Install: "uv sync --locked", installs: []string{"uv sync"},
		run: "uv run",
	},
	{
		ID: "poetry", Ecosystem: PyPI, Markers: []string{"poetry.lock"},
		Install: "poetry install", installs: []string{"poetry install"},
		run: "poetry run",
	},
	{
		ID: "go", Ecosystem: Go, Markers: []string{"go.mod"},
		Install: "go mod download", installs: []string{"go mod download"},
	},
}

// check is a program that tests or lints a unit.
type check struct {
	ecosystem Ecosystem
	// pkg is the package the program is installed from, as Dependencies
	// returns it. A check with none comes with the tool of its ecosystem.
	pkg  string
	step Step
	// command is what is proposed, and starts the words a command that runs
	// the program starts with.
	command string
	starts  string
}

var checks = []check{
	{ecosystem: PyPI, pkg: "pytest", step: StepTest, command: "pytest", starts: "pytest"},
	{ecosystem: PyPI, pkg: "ruff", step: StepLint, command: "ruff check .", starts: "ruff"},
	{ecosystem: Go, step: StepTest, command: "go test ./...", starts: "go test"},
	{ecosystem: Go, step: StepLint, command: "go vet ./...", starts: "go vet"},
}

// scriptSteps says what a script of a manifest is for, by its name.
var scriptSteps = map[string]Step{"test": StepTest, "lint": StepLint}

// Tools returns the table of tools, in order of preference.
func Tools() []Tool {
	return slices.Clone(tools)
}

// ToolOf returns the tool a unit of an ecosystem uses. has reports whether
// the folder of the unit holds a file of that name.
func ToolOf(ecosystem Ecosystem, has func(file string) bool) (Tool, bool) {
	for _, tool := range tools {
		if tool.Ecosystem == ecosystem && slices.ContainsFunc(tool.Markers, has) {
			return tool, true
		}
	}
	return Tool{}, false
}

// Commands returns the commands the tool gives a unit for each step, from
// the packages the unit depends on and the scripts its manifest defines. A
// step the unit has nothing for has no entry.
func (t Tool) Commands(dependencies, scripts []string) map[Step][]string {
	commands := map[Step][]string{StepInstall: {t.Install}}
	for _, check := range checks {
		if check.ecosystem != t.Ecosystem || (check.pkg != "" && !slices.Contains(dependencies, check.pkg)) {
			continue
		}
		commands[check.step] = append(commands[check.step], joined(t.run, check.command))
	}
	if t.script != "" {
		// In the order of the steps, whatever order the manifest has.
		for _, step := range Steps() {
			for _, name := range scripts {
				if scriptSteps[name] == step {
					commands[step] = append(commands[step], joined(t.script, name))
				}
			}
		}
	}
	return commands
}

func joined(before, command string) string {
	if before == "" {
		return command
	}
	return before + " " + command
}

// StepOf says what a command does for a unit of this tool, from its words:
// install it, test it or lint it. It reports false for a command the table
// does not know.
func (t Tool) StepOf(words []string) (Step, bool) {
	if slices.ContainsFunc(t.installs, func(start string) bool { return startsWith(words, start) }) {
		return StepInstall, true
	}
	if name, runs := t.scriptOf(words); runs {
		step, known := scriptSteps[name]
		return step, known
	}
	// A program, after the words that start one.
	rest := words
	if t.run != "" {
		if !startsWith(words, t.run) {
			return "", false
		}
		rest = afterOptions(words[len(strings.Fields(t.run)):])
	}
	for _, check := range checks {
		if check.ecosystem == t.Ecosystem && startsWith(rest, check.starts) {
			return check.step, true
		}
	}
	return "", false
}

// scriptOf returns the name of the script a command runs, and false for a
// command that runs none.
func (t Tool) scriptOf(words []string) (string, bool) {
	for command, name := range t.scriptAliases {
		if startsWith(words, command) {
			return name, true
		}
	}
	for _, start := range t.scriptStarts {
		if !startsWith(words, start) {
			continue
		}
		rest := afterOptions(words[len(strings.Fields(start)):])
		if len(rest) == 0 {
			return "", false
		}
		return rest[0], true
	}
	return "", false
}

// startsWith reports whether a command starts with the words of a text.
func startsWith(words []string, start string) bool {
	first := strings.Fields(start)
	return len(first) > 0 && len(words) >= len(first) && slices.Equal(words[:len(first)], first)
}

// afterOptions leaves out the options at the start of the words. An option
// that takes a value is not known from one that does not, so the value of
// one is taken for the first word, and a command with such an option is
// read as one the table does not know.
func afterOptions(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") {
		words = words[1:]
	}
	return words
}

// Scripts returns the names of the scripts a manifest defines, sorted. Only
// the manifest of an ecosystem that has scripts defines any.
func (m Manifest) Scripts(content []byte) ([]string, error) {
	if m.File != "package.json" {
		return nil, nil
	}
	var file struct {
		Scripts map[string]json.RawMessage `json:"scripts"`
	}
	if err := json.Unmarshal(content, &file); err != nil {
		return nil, fmt.Errorf("%s: not the JSON of a package: %w", m.File, err)
	}
	names := make([]string, 0, len(file.Scripts))
	for name := range file.Scripts {
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

// offline are the variables that tell the tools of each ecosystem to fetch
// nothing: what they need must be installed already. The quality tools run
// the tests of a project with them, and may try to install what they miss.
//
// For Go, GOPROXY=off is not enough: a module GOPRIVATE or GONOPROXY names
// is fetched straight from its repository, past the proxy, and a sum is
// looked up in the checksum database. go reads an empty variable as unset
// and then takes the value of the file go env -w writes, so each of them is
// given a pattern that names no module, the checksum database and every
// version control system are turned off, and git is told not to ask for a
// password.
var offline = []struct {
	ecosystem Ecosystem
	variables []string
}{
	{PyPI, []string{"PIP_NO_INDEX=1", "UV_OFFLINE=1"}},
	{NPM, []string{"npm_config_offline=true", "YARN_ENABLE_NETWORK=0"}},
	{Go, []string{
		"GOPROXY=off", "GOTOOLCHAIN=local",
		"GOPRIVATE=" + noModule, "GONOPROXY=" + noModule, "GONOSUMDB=" + noModule,
		"GOSUMDB=off", "GOVCS=*:off", "GIT_TERMINAL_PROMPT=0",
	}},
}

// noModule is a pattern of module paths that names no module: .invalid is a
// name no host has.
const noModule = "alamino.invalid/no-module"

// Offline returns the variables that keep the tools of every ecosystem from
// fetching anything, as NAME=value.
func Offline() []string {
	var all []string
	for _, of := range offline {
		all = append(all, of.variables...)
	}
	return all
}
