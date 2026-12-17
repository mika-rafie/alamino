package recipe

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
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
