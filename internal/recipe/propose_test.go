package recipe

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mika-rafie/alamino/internal/survey"
)

func file(content string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(content)}
}

// shop is a project in two parts: a Python service installed with uv and a
// React interface installed with pnpm.
func shop() fstest.MapFS {
	return fstest.MapFS{
		"README.md":              file("# shop\n"),
		"api/pyproject.toml":     file("[project]\nname = \"api\"\ndependencies = [\"fastapi\"]\n\n[dependency-groups]\ndev = [\"pytest\", \"ruff\"]\n"),
		"api/uv.lock":            file("version = 1\n"),
		"api/app/main.py":        file("from fastapi import FastAPI\napp = FastAPI()\n"),
		"api/tests/test_main.py": file("def test_app():\n    assert True\n"),
		"web/package.json":       file(`{"name": "web", "scripts": {"test": "vitest run", "build": "vite build", "lint": "eslint ."}, "dependencies": {"react": "^19.0.0"}}`),
		"web/pnpm-lock.yaml":     file("lockfileVersion: '9.0'\n"),
		"web/src/App.jsx":        file("export default function App() { return <main>shop</main> }\n"),
	}
}

// with returns the files with more of them, or with other content.
func with(files fstest.MapFS, more map[string]string) fstest.MapFS {
	for name, content := range more {
		files[name] = file(content)
	}
	return files
}

func propose(t *testing.T, files fstest.MapFS) Recipe {
	t.Helper()
	read, err := survey.Read(context.Background(), "0123456789abcdef0123456789abcdef01234567", files)
	if err != nil {
		t.Fatalf("survey: %v", err)
	}
	proposed := Propose(files, read)
	// A proposal is a recipe as it is stored, with nothing left to put right.
	if checked, err := Checked(proposed); err != nil || !reflect.DeepEqual(checked, proposed) {
		t.Fatalf("the proposal is\n%+v\nand checked it is\n%+v, %v", proposed, checked, err)
	}
	return proposed
}

// described writes a recipe as one line per step that has a command.
func described(r Recipe) string {
	var b strings.Builder
	for _, folder := range r.Folders {
		fmt.Fprintf(&b, "%s\n", folder.Path)
		for _, step := range []struct {
			name     string
			commands []string
		}{{"install", folder.Install}, {"test", folder.Test}, {"lint", folder.Lint}} {
			for _, command := range step.commands {
				fmt.Fprintf(&b, "  %s: %s\n", step.name, command)
			}
		}
	}
	for _, copied := range r.Copy {
		fmt.Fprintf(&b, "copy %s\n", copied)
	}
	return b.String()
}

func same(t *testing.T, what string, got Recipe, want string) {
	t.Helper()
	if described(got) != want {
		t.Errorf("%s is\n%s\nwant\n%s", what, described(got), want)
	}
}

func TestARecipeIsProposedFromTheLockfilesOfEachUnit(t *testing.T) {
	same(t, "the proposal", propose(t, shop()), `api
  install: uv sync --locked
  test: uv run pytest
  lint: uv run ruff check .
web
  install: pnpm install --frozen-lockfile
  test: pnpm test
  lint: pnpm lint
`)
}

const apiWorkflow = `name: API
on: [push]
jobs:
  tests:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Install
        working-directory: api
        run: |
          python -m pip install --upgrade pip uv
          uv sync --locked --all-extras
      - name: Lint
        working-directory: ./api/
        run: |
          uv run ruff check .
          uv run ruff format --check .
      - name: Test
        working-directory: api
        run: |
          source .venv/bin/activate
          # Keep the exit code and print the output.
          STATUS=0
          uv run pytest --cov=tests > output.txt 2>&1 || STATUS=$?
          cat output.txt
          exit $STATUS
`

const webWorkflow = `name: Web
on: [push]
jobs:
  tests:
    runs-on: ubuntu-latest
    defaults:
      run:
        working-directory: web
    steps:
      - uses: actions/checkout@v4
      - run: pnpm install --frozen-lockfile
      - run: pnpm lint
      - run: pnpm test
      - run: pnpm --silent i18n check
`

// What a workflow of the project runs is what the project is known to pass,
// so it is proposed in place of what the tool would be given. A command that
// only means something inside the workflow is left there.
func TestTheCommandsOfTheWorkflowsAreProposedInPlaceOfTheGuess(t *testing.T) {
	files := with(shop(), map[string]string{
		".github/workflows/api.yml": apiWorkflow,
		".github/workflows/web.yml": webWorkflow,
	})
	same(t, "the proposal", propose(t, files), `api
  install: uv sync --locked --all-extras
  test: uv run pytest
  lint: uv run ruff check .
  lint: uv run ruff format --check .
web
  install: pnpm install --frozen-lockfile
  test: pnpm test
  lint: pnpm lint
`)
}

func TestAProposalIsTheSameEachTime(t *testing.T) {
	files := with(shop(), map[string]string{
		".github/workflows/api.yml": apiWorkflow,
		".github/workflows/web.yml": webWorkflow,
	})
	first := propose(t, files)
	for range 20 {
		if again := propose(t, files); !reflect.DeepEqual(again, first) {
			t.Fatalf("a second proposal is\n%s\nand the first was\n%s", described(again), described(first))
		}
	}
}

func TestAUnitWithNoLockfileIsListedWithNothing(t *testing.T) {
	files := shop()
	delete(files, "api/uv.lock")
	delete(files, "web/pnpm-lock.yaml")
	files["web/package-lock.json"] = file("{}")
	got := propose(t, files)
	same(t, "the proposal", got, `api
web
  install: npm ci
  test: npm run test
  lint: npm run lint
`)
	if api := got.Folders[0]; api.Install == nil || api.Test == nil || api.Lint == nil {
		t.Errorf("the folder with nothing has a list that is null: %+v", api)
	}
}

func TestAProjectAtTheTopOfItsRepositoryIsProposedThere(t *testing.T) {
	files := fstest.MapFS{
		"go.mod":                   file("module example.com/tool\n\ngo 1.26\n"),
		"main.go":                  file("package main\n\nfunc main() {}\n"),
		"main_test.go":             file("package main\n"),
		"frontend/package.json":    file(`{"name": "frontend", "scripts": {"test": "vitest run"}}`),
		"frontend/pnpm-lock.yaml":  file("lockfileVersion: '9.0'\n"),
		"frontend/src/main.ts":     file("export {}\n"),
		".github/workflows/ci.yml": file("name: CI\non: [push]\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: go test -race ./...\n      - run: cd frontend\n      - run: |\n          cd frontend\n          pnpm install --frozen-lockfile\n          pnpm test\n"),
	}
	same(t, "the proposal", propose(t, files), `.
  install: go mod download
  test: go test -race ./...
  lint: go vet ./...
frontend
  install: pnpm install --frozen-lockfile
  test: pnpm test
`)
}

// Two manifests of two ecosystems in one folder are two units of the survey
// and one folder of the recipe.
func TestTwoUnitsInOneFolderAreOneFolderOfTheRecipe(t *testing.T) {
	files := fstest.MapFS{
		"pyproject.toml": file("[project]\nname = \"site\"\ndependencies = [\"pytest\"]\n"),
		"uv.lock":        file("version = 1\n"),
		"site/app.py":    file("print('site')\n"),
		"package.json":   file(`{"name": "site", "scripts": {"lint": "eslint ."}}`),
		"pnpm-lock.yaml": file("lockfileVersion: '9.0'\n"),
		"assets/main.js": file("export {}\n"),
	}
	got := propose(t, files)
	if len(got.Folders) != 1 || got.Folders[0].Path != "." {
		t.Fatalf("the proposal is\n%s\nwant the one folder at the top", described(got))
	}
	for _, want := range []string{"install: uv sync --locked\n", "install: pnpm install --frozen-lockfile\n", "test: uv run pytest\n", "lint: pnpm lint\n"} {
		if !strings.Contains(described(got), want) {
			t.Errorf("the proposal has no %q:\n%s", want, described(got))
		}
	}
}

func TestNoFileToCopyIsEverProposed(t *testing.T) {
	files := with(shop(), map[string]string{
		"api/.env.example": "SECRET=\n",
		".gitignore":       ".env\napi/config/roles.py\n",
	})
	if got := propose(t, files); got.Copy == nil || len(got.Copy) != 0 {
		t.Errorf("the proposal copies %q, want an empty list", got.Copy)
	}
}

func lines(t *testing.T, workflow string) []string {
	t.Helper()
	files := fstest.MapFS{".github/workflows/ci.yml": file(workflow)}
	var read []string
	for _, l := range runLines(files, []survey.Workflow{{Path: ".github/workflows/ci.yml"}}) {
		read = append(read, l.folder+": "+l.text())
	}
	return read
}

func TestThePlainCommandsOfAWorkflowAreReadWithTheirFolder(t *testing.T) {
	for name, tc := range map[string]struct {
		workflow string
		want     []string
	}{
		"a step with no folder runs at the top": {
			"jobs:\n  a:\n    steps:\n      - run: go test ./...\n",
			[]string{".: go test ./..."},
		},
		"the folder of a step comes before the one of its job, and that before the one of the file": {
			"defaults:\n  run:\n    working-directory: one\njobs:\n  a:\n    steps:\n      - run: make one\n  b:\n    defaults:\n      run:\n        working-directory: two\n    steps:\n      - run: make two\n      - run: make three\n        working-directory: three\n",
			[]string{"one: make one", "two: make two", "three: make three"},
		},
		"the jobs are read in the order of the file": {
			"jobs:\n  zeta:\n    steps:\n      - run: make first\n  alpha:\n    steps:\n      - run: make second\n",
			[]string{".: make first", ".: make second"},
		},
		"a script moves from folder to folder": {
			"jobs:\n  a:\n    steps:\n      - run: |\n          make top\n          cd api\n          make api\n          cd app\n          make app\n          cd ../../web\n          make web\n",
			[]string{".: make top", "api: make api", "api/app: make app", "web: make web"},
		},
		"each step starts where it is told, whatever the one before did": {
			"jobs:\n  a:\n    steps:\n      - run: cd api\n      - run: make top\n",
			[]string{".: make top"},
		},
		"words are separated by one space": {
			"jobs:\n  a:\n    steps:\n      - run: \"  uv   sync \\t --locked  \"\n",
			nil, // a tab is no plain separator
		},
		"several spaces are one": {
			"jobs:\n  a:\n    steps:\n      - run: \"  uv   sync   --locked  \"\n",
			[]string{".: uv sync --locked"},
		},
		"what a shell reads as its own is left in the workflow": {
			"jobs:\n  a:\n    steps:\n      - run: |\n          make one | tee log\n          make two > out\n          make three && make four\n          make $TARGET\n          make \"five\"\n          make 'six'\n          make ${{ matrix.target }}\n          make seven; make eight\n          make `nine`\n          make *.txt\n          make ~/ten\n          (make eleven)\n          make plain\n",
			[]string{".: make plain"},
		},
		"comments and empty lines are passed over": {
			"jobs:\n  a:\n    steps:\n      - run: |\n          # make hidden\n\n          make shown\n",
			[]string{".: make shown"},
		},
		"a command over several lines is not plain, and neither are its lines": {
			"jobs:\n  a:\n    steps:\n      - run: |\n          make one \\\n            two \\\n            three\n          make four\n",
			[]string{".: make four"},
		},
		"after a move to a folder that is not known, nothing more is read": {
			"jobs:\n  a:\n    steps:\n      - run: |\n          make before\n          cd \"$WHERE\"\n          make after\n",
			[]string{".: make before"},
		},
		"nor after a move out of the repository, or one that is not understood": {
			"jobs:\n  a:\n    steps:\n      - run: |\n          cd ../elsewhere\n          make there\n      - run: |\n          cd\n          make home\n      - run: |\n          pushd api\n          make pushed\n      - run: |\n          cd /tmp\n          make tmp\n",
			nil,
		},
		"a step run by another shell is not read": {
			"jobs:\n  a:\n    steps:\n      - run: make pwsh\n        shell: pwsh\n      - run: print('python')\n        shell: python\n      - run: make bash\n        shell: bash -e {0}\n      - run: make sh\n        shell: sh\n",
			[]string{".: make bash", ".: make sh"},
		},
		"a folder that is not a plain path is not read": {
			"jobs:\n  a:\n    steps:\n      - run: make matrix\n        working-directory: ${{ matrix.folder }}\n      - run: make outside\n        working-directory: ../outside\n      - run: make root\n        working-directory: /tmp\n      - run: make spaced\n        working-directory: my folder\n      - run: make fine\n        working-directory: ./api/\n",
			[]string{"api: make fine"},
		},
		"a step that uses an action runs nothing": {
			"jobs:\n  a:\n    steps:\n      - uses: actions/checkout@v4\n        with:\n          run: make hidden\n",
			nil,
		},
		"a file that is no workflow": {"- just\n- a list\n", nil},
		"a file that is not YAML":    {"jobs: [unclosed\n", nil},
		"a job that is no job":       {"jobs:\n  a: nothing\n  b:\n    steps:\n      - run: make b\n", []string{".: make b"}},
		"an empty file":              {"", nil},
	} {
		if got := lines(t, tc.workflow); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: the commands are %q, want %q", name, got, tc.want)
		}
	}
}

func TestAWorkflowThatCannotBeReadHasNoCommand(t *testing.T) {
	files := fstest.MapFS{
		".github/workflows/huge.yml": file("jobs:\n  a:\n    steps:\n      - run: make huge\n# " + strings.Repeat("x", maxWorkflowSize)),
		".github/workflows/folder":   &fstest.MapFile{Mode: 0o755 | 1<<31},
	}
	listed := []survey.Workflow{{Path: ".github/workflows/huge.yml"}, {Path: ".github/workflows/folder"}, {Path: ".github/workflows/gone.yml"}}
	if got := runLines(files, listed); len(got) != 0 {
		t.Errorf("the commands are %+v, want none", got)
	}
}

// A command of a workflow is taken for a unit only when it runs in the
// folder of the unit and is a command of its tool.
func TestACommandOfAnotherFolderOrAnotherToolIsNotTaken(t *testing.T) {
	files := with(shop(), map[string]string{
		".github/workflows/ci.yml": `jobs:
  a:
    steps:
      - run: uv sync --locked --extra top
      - run: pnpm test --at-the-top
      - run: uv run pytest --in-web
        working-directory: web
      - run: pnpm lint --in-api
        working-directory: api
      - run: npm ci
        working-directory: web
      - run: uv sync --locked --extra docs
        working-directory: api/docs
`,
	})
	same(t, "the proposal", propose(t, files), `api
  install: uv sync --locked
  test: uv run pytest
  lint: uv run ruff check .
web
  install: pnpm install --frozen-lockfile
  test: pnpm test
  lint: pnpm lint
`)
}

func TestACommandRunTwiceIsProposedOnceAndTheListIsBounded(t *testing.T) {
	var steps strings.Builder
	steps.WriteString("jobs:\n  a:\n    defaults:\n      run:\n        working-directory: api\n    steps:\n")
	steps.WriteString("      - run: uv run pytest\n      - run: uv run pytest\n")
	steps.WriteString("      - run: uv run pytest " + strings.Repeat("x", MaxCommandLength) + "\n")
	for i := range MaxCommands + 5 {
		fmt.Fprintf(&steps, "      - run: uv run pytest tests/test_%d.py\n", i)
	}
	got := propose(t, with(shop(), map[string]string{".github/workflows/ci.yml": steps.String()}))
	tests := got.Folders[0].Test
	if len(tests) != MaxCommands || tests[0] != "uv run pytest" || tests[1] != "uv run pytest tests/test_0.py" {
		t.Errorf("%d test commands are proposed, starting with %q, want %d of them and each once", len(tests), tests[:min(len(tests), 2)], MaxCommands)
	}
}
