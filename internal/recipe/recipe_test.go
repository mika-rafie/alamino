package recipe

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/lang"
)

func TestARecipeIsStoredInOneWay(t *testing.T) {
	got, err := Checked(Recipe{
		Folders: []Folder{
			{Path: "./web/", Install: []string{"  pnpm install --frozen-lockfile  ", "", "   "}, Test: []string{"pnpm test"}},
			{Path: "api/../api", Lint: []string{"uv run ruff check ."}},
			{Path: "."},
		},
		Copy: []string{"web/.env.local", "./api/.env", "api/config/../.env", "api/config/roles.py"},
	})
	if err != nil {
		t.Fatalf("Checked: %v", err)
	}
	want := Recipe{
		Version: Version,
		Folders: []Folder{
			{Path: ".", Install: []string{}, Test: []string{}, Lint: []string{}},
			{Path: "api", Install: []string{}, Test: []string{}, Lint: []string{"uv run ruff check ."}},
			{Path: "web", Install: []string{"pnpm install --frozen-lockfile"}, Test: []string{"pnpm test"}, Lint: []string{}},
		},
		Copy: []string{"api/.env", "api/config/roles.py", "web/.env.local"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the recipe is stored as\n%+v\nwant\n%+v", got, want)
	}
	if again, err := Checked(got); err != nil || !reflect.DeepEqual(again, got) {
		t.Errorf("a stored recipe checked again is\n%+v, %v\nwant it unchanged", again, err)
	}
}

// What the window loops over is never null.
func TestARecipeWithNothingHasEmptyLists(t *testing.T) {
	got, err := Checked(Recipe{Folders: []Folder{{Path: "api"}}})
	if err != nil {
		t.Fatalf("Checked: %v", err)
	}
	text, err := json.Marshal(got)
	if want := `{"version":1,"folders":[{"path":"api","install":[],"test":[],"lint":[]}],"copy":[]}`; err != nil || string(text) != want {
		t.Errorf("the recipe is written as %s, %v, want %s", text, err, want)
	}
	if !got.Empty() {
		t.Error("a recipe with a folder and no command is not said to be empty")
	}
	nothing, err := Checked(Recipe{})
	if text, _ := json.Marshal(nothing); err != nil || string(text) != `{"version":1,"folders":[],"copy":[]}` {
		t.Errorf("a recipe with nothing is written as %s, %v", text, err)
	}
	for name, r := range map[string]Recipe{
		"a command":      {Folders: []Folder{{Path: "api", Lint: []string{"ruff check ."}}}},
		"a file to copy": {Copy: []string{".env"}},
	} {
		if r.Empty() {
			t.Errorf("a recipe with %s is said to be empty", name)
		}
	}
}

func TestWhatCannotBeARecipeIsRefused(t *testing.T) {
	many := func(n int, of string) []string {
		list := make([]string, n)
		for i := range list {
			list[i] = of + strings.Repeat("x", i)
		}
		return list
	}
	folders := make([]Folder, MaxFolders+1)
	for i := range folders {
		folders[i].Path = "f" + strings.Repeat("x", i)
	}
	for name, tc := range map[string]struct {
		recipe Recipe
		want   string
	}{
		"a folder with no path":       {Recipe{Folders: []Folder{{}}}, `the folder "": it is empty: the top of the repository is written as a dot`},
		"a folder outside":            {Recipe{Folders: []Folder{{Path: "../other"}}}, `the folder "../other": it leads out of the repository`},
		"a folder outside, later":     {Recipe{Folders: []Folder{{Path: "api/../../other"}}}, "it leads out of the repository"},
		"a folder from the root":      {Recipe{Folders: []Folder{{Path: "/etc"}}}, "it starts at the top of a disk"},
		"a folder from a drive":       {Recipe{Folders: []Folder{{Path: "C:/code"}}}, "it starts at the top of a disk"},
		"a folder with backslashes":   {Recipe{Folders: []Folder{{Path: `api\app`}}}, "it holds a backslash: write the path with slashes"},
		"a folder of git":             {Recipe{Folders: []Folder{{Path: ".git/hooks"}}}, "it is in a folder of git itself"},
		"a folder twice":              {Recipe{Folders: []Folder{{Path: "api"}, {Path: "./api/"}}}, "the folder api is in the recipe twice"},
		"a folder with a line break":  {Recipe{Folders: []Folder{{Path: "api\nweb"}}}, "it holds a control character"},
		"a folder that is not text":   {Recipe{Folders: []Folder{{Path: "api\xff"}}}, "it is not valid text"},
		"a path too long":             {Recipe{Folders: []Folder{{Path: strings.Repeat("a", maxPathLength+1)}}}, "it is 1025 bytes long, and 1024 is the most"},
		"too many folders":            {Recipe{Folders: folders}, "the recipe has 65 folders, and 64 is the most"},
		"a command of two lines":      {Recipe{Folders: []Folder{{Path: "api", Test: []string{"pytest\nrm -r ."}}}}, `the test commands of api: the command "pytest\nrm -r ." holds a line break or another control character: a command is one line`},
		"a command with an escape":    {Recipe{Folders: []Folder{{Path: "api", Lint: []string{"ruff \x1b[2J"}}}}, "the lint commands of api"},
		"a command that is not text":  {Recipe{Folders: []Folder{{Path: "api", Install: []string{"uv \xff"}}}}, "the install commands of api: a command is not valid text"},
		"a command too long":          {Recipe{Folders: []Folder{{Path: "api", Install: []string{strings.Repeat("a", MaxCommandLength+1)}}}}, "a command is 2001 characters long, and 2000 is the most"},
		"too many commands":           {Recipe{Folders: []Folder{{Path: "api", Test: many(MaxCommands+1, "pytest ")}}}, "the test commands of api: there are 33 of them, and 32 is the most"},
		"a pattern to copy":           {Recipe{Copy: []string{"api/.env*"}}, `the file to copy "api/.env*": it holds a character of a pattern: a recipe names each file by its exact path`},
		"a class of files to copy":    {Recipe{Copy: []string{"api/[a-z].env"}}, "it holds a character of a pattern"},
		"the repository to copy":      {Recipe{Copy: []string{"."}}, "it is the repository itself, and a recipe copies files"},
		"a file outside to copy":      {Recipe{Copy: []string{"../secrets/.env"}}, "it leads out of the repository"},
		"a file from the root":        {Recipe{Copy: []string{"/etc/passwd"}}, "it starts at the top of a disk"},
		"a file of git to copy":       {Recipe{Copy: []string{".git/config"}}, "it is in a folder of git itself"},
		"a file of git, spelt loudly": {Recipe{Copy: []string{"api/.GIT/config"}}, "it is in a folder of git itself"},
		"too many files to copy":      {Recipe{Copy: many(MaxCopies+1, "f")}, "the recipe copies 65 files, and 64 is the most"},
	} {
		got, err := Checked(tc.recipe)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %+v, %v, want a refusal that says %q", name, got, err, tc.want)
		}
	}
}

func TestAStoredRecipeIsReadBack(t *testing.T) {
	written, err := Checked(Recipe{
		Folders: []Folder{{Path: "api", Install: []string{"uv sync --locked"}, Test: []string{"uv run pytest"}}},
		Copy:    []string{"api/.env"},
	})
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(written)
	if err != nil {
		t.Fatal(err)
	}
	if read, found, err := Stored(text); err != nil || !found || !reflect.DeepEqual(read, written) {
		t.Errorf("read back as\n%+v, %v, %v\nwant\n%+v", read, found, err, written)
	}

	if _, found, err := Stored(nil); found || err != nil {
		t.Errorf("no stored recipe: %v, %v, want none and no error", found, err)
	}
	// Written in another shape, by another version of the program.
	if _, found, err := Stored([]byte(`{"version": 99, "steps": []}`)); found || err != nil {
		t.Errorf("a recipe of another shape: %v, %v, want none and no error", found, err)
	}
	for name, text := range map[string]string{
		"not JSON":                 `not json`,
		"a recipe that is not one": `{"version": 1, "folders": [{"path": "../other"}]}`,
	} {
		if _, found, err := Stored([]byte(text)); found || err == nil || !strings.Contains(err.Error(), "the stored recipe is not a recipe") {
			t.Errorf("%s: %v, %v, want an error", name, found, err)
		}
	}
}

func twoFolders(t *testing.T) Recipe {
	t.Helper()
	r, err := Checked(Recipe{
		Folders: []Folder{
			{Path: "api", Install: []string{"uv sync --locked"}, Test: []string{"uv run pytest"}, Lint: []string{"uv run ruff check ."}},
			{Path: "web", Install: []string{"pnpm install --frozen-lockfile"}, Test: []string{"pnpm test"}},
		},
		Copy: []string{"api/.env"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestARecipeIsChangedPartByPart(t *testing.T) {
	before := twoFolders(t)
	for name, tc := range map[string]struct {
		edit Edit
		want string
	}{
		"the commands of one step": {
			Edit{Folder: "api", Steps: map[lang.Step][]string{lang.StepInstall: {"uv sync --locked --all-extras"}}},
			"api\n  install: uv sync --locked --all-extras\n  test: uv run pytest\n  lint: uv run ruff check .\nweb\n  install: pnpm install --frozen-lockfile\n  test: pnpm test\ncopy api/.env\n",
		},
		"two steps at once, one of them left with nothing": {
			Edit{Folder: "./api/", Steps: map[lang.Step][]string{lang.StepLint: {"uv run ruff check .", "uv run ruff format --check ."}, lang.StepTest: {""}}},
			"api\n  install: uv sync --locked\n  lint: uv run ruff check .\n  lint: uv run ruff format --check .\nweb\n  install: pnpm install --frozen-lockfile\n  test: pnpm test\ncopy api/.env\n",
		},
		"a folder the recipe did not have": {
			Edit{Folder: "docs", Steps: map[lang.Step][]string{lang.StepTest: {"make linkcheck"}}},
			"api\n  install: uv sync --locked\n  test: uv run pytest\n  lint: uv run ruff check .\ndocs\n  test: make linkcheck\nweb\n  install: pnpm install --frozen-lockfile\n  test: pnpm test\ncopy api/.env\n",
		},
		"a folder taken out": {
			Edit{DropFolders: []string{"web"}},
			"api\n  install: uv sync --locked\n  test: uv run pytest\n  lint: uv run ruff check .\ncopy api/.env\n",
		},
		"a folder taken out and written again": {
			Edit{DropFolders: []string{"web"}, Folder: "web", Steps: map[lang.Step][]string{lang.StepTest: {"npm test"}}},
			"api\n  install: uv sync --locked\n  test: uv run pytest\n  lint: uv run ruff check .\nweb\n  test: npm test\ncopy api/.env\n",
		},
		"other files to copy": {
			Edit{SetCopy: true, Copy: []string{"web/.env.local", "api/config/roles.py"}},
			"api\n  install: uv sync --locked\n  test: uv run pytest\n  lint: uv run ruff check .\nweb\n  install: pnpm install --frozen-lockfile\n  test: pnpm test\ncopy api/config/roles.py\ncopy web/.env.local\n",
		},
		"no file to copy": {
			Edit{SetCopy: true, Copy: []string{""}},
			"api\n  install: uv sync --locked\n  test: uv run pytest\n  lint: uv run ruff check .\nweb\n  install: pnpm install --frozen-lockfile\n  test: pnpm test\n",
		},
		"no change at all": {
			Edit{Copy: []string{"ignored/without/SetCopy"}},
			"api\n  install: uv sync --locked\n  test: uv run pytest\n  lint: uv run ruff check .\nweb\n  install: pnpm install --frozen-lockfile\n  test: pnpm test\ncopy api/.env\n",
		},
	} {
		got, err := before.With(tc.edit)
		if err != nil || described(got) != tc.want {
			t.Errorf("%s: the recipe is\n%s%v\nwant\n%s", name, described(got), err, tc.want)
		}
		if again, err := Checked(got); err != nil || !reflect.DeepEqual(again, got) {
			t.Errorf("%s: the changed recipe is not as it is stored: %v", name, err)
		}
	}
	// A change makes another recipe and leaves the one it was made from.
	if after := twoFolders(t); !reflect.DeepEqual(before, after) {
		t.Errorf("the recipe the changes were made from is now\n%s", described(before))
	}
}

func TestAChangeThatCannotBeMadeIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		edit Edit
		want string
	}{
		"commands for no folder":        {Edit{Steps: map[lang.Step][]string{lang.StepTest: {"pytest"}}}, "commands were given with no folder to give them to"},
		"a folder outside":              {Edit{Folder: "../other"}, `the folder "../other": it leads out of the repository`},
		"a folder that is not there":    {Edit{DropFolders: []string{"docs"}}, "the recipe has no folder docs to take out"},
		"a folder taken out by no name": {Edit{DropFolders: []string{""}}, `the folder "": it is empty`},
		"a command of two lines":        {Edit{Folder: "api", Steps: map[lang.Step][]string{lang.StepTest: {"one\ntwo"}}}, "the test commands of api"},
		"a pattern to copy":             {Edit{SetCopy: true, Copy: []string{"api/*.env"}}, "it holds a character of a pattern"},
	} {
		got, err := twoFolders(t).With(tc.edit)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %s%v, want a refusal that says %q", name, described(got), err, tc.want)
		}
	}
}

func TestAFingerprintNamesARecipeByEverythingItHolds(t *testing.T) {
	base := twoFolders(t)
	print := Fingerprint(base)
	if len(print) != 16 || strings.Trim(print, "0123456789abcdef") != "" {
		t.Fatalf("the fingerprint is %q, want 16 characters of 0-9 and a-f", print)
	}
	// The same recipe, however it was written, has the same fingerprint.
	again, err := Checked(Recipe{
		Copy: []string{"api/.env", "./api/.env"},
		Folders: []Folder{
			{Path: "web/", Install: []string{" pnpm install --frozen-lockfile "}, Test: []string{"pnpm test"}},
			{Path: "api", Install: []string{"uv sync --locked"}, Test: []string{"uv run pytest", ""}, Lint: []string{"uv run ruff check ."}},
		},
	})
	if err != nil || Fingerprint(again) != print {
		t.Errorf("the same recipe written another way has the fingerprint %q (err %v), want %q", Fingerprint(again), err, print)
	}

	seen := map[string]string{print: "the recipe itself"}
	for name, edit := range map[string]Edit{
		"another command":            {Folder: "api", Steps: map[lang.Step][]string{lang.StepTest: {"uv run pytest -x"}}},
		"a command more":             {Folder: "api", Steps: map[lang.Step][]string{lang.StepTest: {"uv run pytest", "true"}}},
		"the same command elsewhere": {Folder: "api", Steps: map[lang.Step][]string{lang.StepTest: {}, lang.StepLint: {"uv run ruff check .", "uv run pytest"}}},
		"two commands in one":        {Folder: "api", Steps: map[lang.Step][]string{lang.StepInstall: {"uv sync --locked uv run pytest"}, lang.StepTest: {}}},
		"a folder less":              {DropFolders: []string{"web"}},
		"a folder more":              {Folder: "docs"},
		"another file":               {SetCopy: true, Copy: []string{"api/.env.local"}},
		"a file more":                {SetCopy: true, Copy: []string{"api/.env", "web/.env"}},
		"no file":                    {SetCopy: true},
	} {
		changed, err := base.With(edit)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := Fingerprint(changed)
		if other, taken := seen[got]; taken {
			t.Errorf("%s has the fingerprint of %s", name, other)
		}
		seen[got] = name
	}
}
