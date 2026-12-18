package lang

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func named(t *testing.T, id string) Tool {
	t.Helper()
	for _, tool := range Tools() {
		if tool.ID == id {
			return tool
		}
	}
	t.Fatalf("no tool is named %q", id)
	return Tool{}
}

func TestTheToolOfAUnitIsTheOneWhoseMarkerIsInItsFolder(t *testing.T) {
	for name, tc := range map[string]struct {
		ecosystem Ecosystem
		files     []string
		want      string
	}{
		"a pnpm lockfile":                     {NPM, []string{"package.json", "pnpm-lock.yaml"}, "pnpm"},
		"an npm lockfile":                     {NPM, []string{"package.json", "package-lock.json"}, "npm"},
		"a yarn lockfile":                     {NPM, []string{"package.json", "yarn.lock"}, "yarn"},
		"a bun lockfile":                      {NPM, []string{"package.json", "bun.lock"}, "bun"},
		"an older bun lockfile":               {NPM, []string{"package.json", "bun.lockb"}, "bun"},
		"two lockfiles, the first tool wins":  {NPM, []string{"package-lock.json", "pnpm-lock.yaml"}, "pnpm"},
		"a package with no lockfile":          {NPM, []string{"package.json"}, ""},
		"a uv lockfile":                       {PyPI, []string{"pyproject.toml", "uv.lock"}, "uv"},
		"a poetry lockfile":                   {PyPI, []string{"pyproject.toml", "poetry.lock"}, "poetry"},
		"requirements alone":                  {PyPI, []string{"requirements.txt"}, ""},
		"the lockfile of another ecosystem":   {PyPI, []string{"pyproject.toml", "pnpm-lock.yaml"}, ""},
		"a go module":                         {Go, []string{"go.mod"}, "go"},
		"a go module whose sums are not kept": {Go, []string{"go.mod", "main.go"}, "go"},
	} {
		tool, found := ToolOf(tc.ecosystem, func(file string) bool { return slices.Contains(tc.files, file) })
		if tool.ID != tc.want || found != (tc.want != "") {
			t.Errorf("%s: the tool is %q, %v, want %q", name, tool.ID, found, tc.want)
		}
	}
}

func TestAToolGivesAUnitItsCommands(t *testing.T) {
	for name, tc := range map[string]struct {
		tool                  string
		dependencies, scripts []string
		want                  map[Step][]string
	}{
		"uv with pytest and ruff": {
			tool: "uv", dependencies: []string{"fastapi", "pytest", "ruff"},
			want: map[Step][]string{StepInstall: {"uv sync --locked"}, StepTest: {"uv run pytest"}, StepLint: {"uv run ruff check ."}},
		},
		"uv with neither": {
			tool: "uv", dependencies: []string{"fastapi"},
			want: map[Step][]string{StepInstall: {"uv sync --locked"}},
		},
		"poetry with pytest": {
			tool: "poetry", dependencies: []string{"pytest"},
			want: map[Step][]string{StepInstall: {"poetry install"}, StepTest: {"poetry run pytest"}},
		},
		"pnpm with scripts": {
			tool: "pnpm", dependencies: []string{"react", "vitest"}, scripts: []string{"build", "lint", "test"},
			want: map[Step][]string{StepInstall: {"pnpm install --frozen-lockfile"}, StepTest: {"pnpm test"}, StepLint: {"pnpm lint"}},
		},
		"pnpm with no script": {
			tool: "pnpm", dependencies: []string{"react"},
			want: map[Step][]string{StepInstall: {"pnpm install --frozen-lockfile"}},
		},
		"npm": {
			tool: "npm", scripts: []string{"lint", "test"},
			want: map[Step][]string{StepInstall: {"npm ci"}, StepTest: {"npm run test"}, StepLint: {"npm run lint"}},
		},
		"yarn": {
			tool: "yarn", scripts: []string{"test"},
			want: map[Step][]string{StepInstall: {"yarn install --frozen-lockfile"}, StepTest: {"yarn test"}},
		},
		"bun": {
			tool: "bun", scripts: []string{"lint", "test"},
			want: map[Step][]string{StepInstall: {"bun install --frozen-lockfile"}, StepTest: {"bun run test"}, StepLint: {"bun run lint"}},
		},
		"go, whatever it depends on": {
			tool: "go", dependencies: []string{"github.com/spf13/cobra"},
			want: map[Step][]string{StepInstall: {"go mod download"}, StepTest: {"go test ./..."}, StepLint: {"go vet ./..."}},
		},
		// A package of another ecosystem with the name of a check is not it.
		"go with a module named pytest": {
			tool: "go", dependencies: []string{"pytest"},
			want: map[Step][]string{StepInstall: {"go mod download"}, StepTest: {"go test ./..."}, StepLint: {"go vet ./..."}},
		},
	} {
		if got := named(t, tc.tool).Commands(tc.dependencies, tc.scripts); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: the commands are %q, want %q", name, got, tc.want)
		}
	}
}

func TestACommandIsReadForWhatItDoes(t *testing.T) {
	for _, tc := range []struct {
		tool, command string
		want          Step
	}{
		{"uv", "uv sync --locked --all-extras", StepInstall},
		{"uv", "uv run pytest", StepTest},
		{"uv", "uv run --locked pytest -q", StepTest},
		{"uv", "uv run ruff check .", StepLint},
		{"uv", "uv run ruff format --check .", StepLint},
		{"uv", "uv run python manage.py migrate", ""},
		{"uv", "uv tool run safety check", ""},
		{"uv", "pytest", ""},
		{"uv", "uv", ""},
		{"uv", "uv run", ""},
		// An option with a value hides the program, so the command is not
		// taken for what it may not be.
		{"uv", "uv run --with coverage pytest", ""},
		{"poetry", "poetry install --no-interaction", StepInstall},
		{"poetry", "poetry run pytest", StepTest},
		{"pnpm", "pnpm install --frozen-lockfile", StepInstall},
		{"pnpm", "pnpm i", StepInstall},
		{"pnpm", "pnpm test", StepTest},
		{"pnpm", "pnpm run test", StepTest},
		{"pnpm", "pnpm --silent lint", StepLint},
		{"pnpm", "pnpm run lint", StepLint},
		{"pnpm", "pnpm build", ""},
		{"pnpm", "pnpm run", ""},
		{"pnpm", "pnpm exec eslint .", ""},
		// Another folder, named with an option.
		{"pnpm", "pnpm --dir ../web install --frozen-lockfile", ""},
		{"pnpm", "npm ci", ""},
		{"npm", "npm ci", StepInstall},
		{"npm", "npm install", StepInstall},
		{"npm", "npm test", StepTest},
		{"npm", "npm t", StepTest},
		{"npm", "npm run test", StepTest},
		{"npm", "npm run lint", StepLint},
		{"npm", "npm lint", ""},
		{"yarn", "yarn install --frozen-lockfile", StepInstall},
		{"yarn", "yarn test", StepTest},
		{"yarn", "yarn run lint", StepLint},
		{"bun", "bun install", StepInstall},
		{"bun", "bun run test", StepTest},
		// Bun's own test runner, which is not the script named test.
		{"bun", "bun test", ""},
		{"go", "go mod download", StepInstall},
		{"go", "go test -race ./...", StepTest},
		{"go", "go vet ./...", StepLint},
		{"go", "go build ./...", ""},
		{"go", "", ""},
	} {
		step, known := named(t, tc.tool).StepOf(strings.Fields(tc.command))
		if step != tc.want || known != (tc.want != "") {
			t.Errorf("%s reads %q as %q, %v, want %q", tc.tool, tc.command, step, known, tc.want)
		}
	}
}

// What a tool proposes is read back as what it was proposed for. Otherwise a
// command of the table would not be recognised in a workflow that runs it.
func TestEveryToolIsWellFormedAndReadsItsOwnCommands(t *testing.T) {
	everything := []string{"test", "lint"}
	for _, check := range checks {
		if check.pkg != "" {
			everything = append(everything, check.pkg)
		}
		if check.command == "" || !strings.HasPrefix(check.command, check.starts) || check.starts == "" {
			t.Errorf("the check %+v proposes a command that does not start with the words it is known by", check)
		}
	}
	seen := map[string]bool{}
	for _, tool := range Tools() {
		if tool.ID == "" || seen[tool.ID] {
			t.Errorf("the tool %q has no name, or one that is used twice", tool.ID)
		}
		seen[tool.ID] = true
		if len(tool.Markers) == 0 || tool.Install == "" || len(tool.installs) == 0 {
			t.Errorf("%s has no marker, or no command that installs a unit", tool.ID)
		}
		commands := tool.Commands(everything, everything)
		for _, step := range Steps() {
			if len(commands[step]) == 0 {
				t.Errorf("%s gives no command for %s, even to a unit that has everything", tool.ID, step)
			}
			for _, command := range commands[step] {
				if got, known := tool.StepOf(strings.Fields(command)); !known || got != step {
					t.Errorf("%s proposes %q for %s and reads it back as %q, %v", tool.ID, command, step, got, known)
				}
			}
		}
		if len(commands) != len(Steps()) {
			t.Errorf("%s gives commands for %d steps, want %d", tool.ID, len(commands), len(Steps()))
		}
	}
}

func TestTheScriptsOfAPackageAreNamed(t *testing.T) {
	manifest, _ := ManifestNamed("package.json")
	got, err := manifest.Scripts([]byte(`{"name": "web", "scripts": {"test": "vitest run", "build": "vite build", "lint": "eslint ."}}`))
	if want := []string{"build", "lint", "test"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the scripts are %q, %v, want %q", got, err, want)
	}
	if got, err := manifest.Scripts([]byte(`{"name": "web"}`)); err != nil || len(got) != 0 {
		t.Errorf("a package with no script has %q, %v", got, err)
	}
	if _, err := manifest.Scripts([]byte(`not json`)); err == nil || !strings.Contains(err.Error(), "package.json") {
		t.Errorf("a package that cannot be read: %v, want an error that names the file", err)
	}
	// Only a package has scripts.
	for _, file := range []string{"pyproject.toml", "go.mod", "requirements.txt"} {
		manifest, _ := ManifestNamed(file)
		if got, err := manifest.Scripts([]byte(`[project.scripts]` + "\n" + `shop = "shop:main"`)); err != nil || got != nil {
			t.Errorf("%s has the scripts %q, %v, want none", file, got, err)
		}
	}
}

func TestEveryEcosystemIsToldToFetchNothing(t *testing.T) {
	told := map[Ecosystem]bool{}
	for _, of := range offline {
		told[of.ecosystem] = true
		for _, variable := range of.variables {
			if name, value, ok := strings.Cut(variable, "="); !ok || name == "" || value == "" {
				t.Errorf("%s: %q is not NAME=value", of.ecosystem, variable)
			}
		}
	}
	for _, m := range Manifests() {
		if !told[m.Ecosystem] {
			t.Errorf("the tools of %s are not told to fetch nothing", m.Ecosystem)
		}
	}
	if got := Offline(); !slices.Contains(got, "PIP_NO_INDEX=1") || !slices.Contains(got, "GOPROXY=off") {
		t.Errorf("Offline() = %q", got)
	}
}

// A person's GOPRIVATE, GONOPROXY or GONOSUMDB, from the environment or from
// the file go env -w writes, would have go fetch the modules they name
// straight from their repositories, and look their sums up, past GOPROXY=off.
// With the offline variables, go reads none of them and nothing is fetched.
func TestGoReachesNoNetworkWhateverThePersonSet(t *testing.T) {
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("this test runs go")
	}
	private := "example.com/private"
	settings := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(settings, []byte("GOPRIVATE="+private+"\nGONOPROXY="+private+"\nGOVCS=*:all\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(goTool, "env", "-json", "GOPROXY", "GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GOSUMDB", "GOVCS", "GOTOOLCHAIN")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "GOENV="+settings, "GOPRIVATE="+private, "GONOSUMDB="+private, "GOFLAGS=-mod=mod")
	cmd.Env = append(cmd.Env, Offline()...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go env: %v", err)
	}
	var got map[string]string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"GOPRIVATE", "GONOPROXY", "GONOSUMDB"} {
		if strings.Contains(got[name], private) {
			t.Errorf("go reads %s=%q, which has it fetch %s from its repository", name, got[name], private)
		}
	}
	for name, want := range map[string]string{"GOPROXY": "off", "GOSUMDB": "off", "GOVCS": "*:off", "GOTOOLCHAIN": "local"} {
		if got[name] != want {
			t.Errorf("go reads %s=%q, want %q", name, got[name], want)
		}
	}
}
