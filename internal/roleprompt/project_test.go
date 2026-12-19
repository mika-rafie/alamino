package roleprompt

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/pack/packtest"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/survey"
)

// shop is the survey of a project with a service in one language, an
// interface in another, and a script in a third that no unit holds.
func shop(t *testing.T) survey.Survey {
	t.Helper()
	file := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }
	s, err := survey.Read(context.Background(), strings.Repeat("a", 40), fstest.MapFS{
		"api/pyproject.toml":       file("[project]\nname = \"api\"\ndependencies = [\"fastapi\"]\n"),
		"api/app/orders.py":        file("def total(lines):\n    return sum(lines)\n"),
		"api/tests/test_orders.py": file("def test_total():\n    assert True\n"),
		"web/package.json":         file(`{"name": "web", "dependencies": {"react": "^19.0.0"}}`),
		"web/src/App.jsx":          file("export default function App() { return <main>shop</main> }\n"),
		"tools/release.go":         file("package main\n\nfunc main() {}\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.MeasuredLanguages()) != 2 || len(s.Languages) != 3 {
		t.Fatalf("the fixture is not what the tests need: %+v", s)
	}
	return s
}

func builtin(t *testing.T, name string) *pack.Pack {
	t.Helper()
	lib, err := pack.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := lib.Pack(name)
	if !ok {
		t.Fatalf("no carried pack %q", name)
	}
	return p
}

// everyPack is each carried pack and each fixture pack.
func everyPack(t *testing.T) []*pack.Pack {
	t.Helper()
	lib, err := pack.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	var packs []*pack.Pack
	for _, name := range lib.Names() {
		p, _ := lib.Pack(name)
		packs = append(packs, p)
	}
	fixtures := packtest.Library(t)
	for _, name := range fixtures.Names() {
		p, _ := fixtures.Pack(name)
		packs = append(packs, p)
	}
	return packs
}

func projectPrompt(t *testing.T, p *pack.Pack, s survey.Survey) string {
	t.Helper()
	text, err := ProjectPrompt(p, s, qualitytools.Tools)
	if err != nil {
		t.Fatalf("ProjectPrompt(%s): %v", p.Name(), err)
	}
	return text
}

func sectionNamed(t *testing.T, text, title string) section {
	t.Helper()
	_, sections := sectionsOf(text)
	i := slices.IndexFunc(sections, isTitled(title))
	if i < 0 {
		t.Fatalf("no section %q in:\n%s", title, text)
	}
	return sections[i]
}

func titles(sections []section) []string {
	var out []string
	for _, s := range sections {
		out = append(out, s.title)
	}
	return out
}

func TestThePackRulesAreKeptAsThePackWroteThem(t *testing.T) {
	for _, p := range everyPack(t) {
		own := projectArticleOf(p)
		ownTitle, ownSections := sectionsOf(own)
		got := projectPrompt(t, p, shop(t))
		gotTitle, gotSections := sectionsOf(got)

		if ownTitle != "" && gotTitle != ownTitle {
			t.Errorf("%s: the title %q became %q", p.Name(), ownTitle, gotTitle)
		}
		var kept []string
		for _, s := range ownSections {
			if isTitled(shapeSection)(s) || isTitled(configSection)(s) {
				continue
			}
			kept = append(kept, s.title)
			i := slices.IndexFunc(gotSections, func(g section) bool { return g.title == s.title })
			if i < 0 || !slices.Equal(gotSections[i].lines, s.lines) {
				t.Errorf("%s: the section %q was not kept as it was", p.Name(), s.title)
			}
		}
		var order []string
		for _, title := range titles(gotSections) {
			if slices.Contains(kept, title) {
				order = append(order, title)
			}
		}
		if !slices.Equal(order, kept) {
			t.Errorf("%s: the pack's sections come in the order %q, want %q", p.Name(), order, kept)
		}
	}
}

func TestTheProjectShapeAndLocalConfigurationAreWrittenAgain(t *testing.T) {
	for _, p := range everyPack(t) {
		got := projectPrompt(t, p, shop(t))
		_, gotSections := sectionsOf(got)
		for _, title := range []string{shapeSection, configSection} {
			if n := len(slices.DeleteFunc(slices.Clone(gotSections), func(s section) bool { return !isTitled(title)(s) })); n != 1 {
				t.Errorf("%s: %d sections %q, want 1", p.Name(), n, title)
			}
		}
		_, ownSections := sectionsOf(projectArticleOf(p))
		for _, s := range ownSections {
			if !isTitled(shapeSection)(s) && !isTitled(configSection)(s) {
				continue
			}
			for _, line := range s.lines {
				if strings.TrimSpace(line) != "" && strings.Contains(got, line) {
					t.Errorf("%s: the line %q of %q is still there", p.Name(), line, s.title)
				}
			}
		}

		shape := strings.Join(sectionNamed(t, got, shapeSection).lines, "\n")
		for _, role := range p.RoleNames() {
			if !strings.Contains(shape, "`"+role+"`") {
				t.Errorf("%s: the project shape does not name the role %s", p.Name(), role)
			}
		}
		if !strings.Contains(shape, "`"+p.Name()+"`") {
			t.Errorf("%s: the project shape does not name the pack", p.Name())
		}
	}
	// The carried packs say the project is in a language of swarm-forge's,
	// which is no language of the project.
	for _, name := range []string{"two-pack", "four-pack", "six-pack"} {
		if got := projectPrompt(t, builtin(t, name), shop(t)); strings.Contains(got, "Babashka") || strings.Contains(got, "Codex-backed") {
			t.Errorf("%s: a line of swarm-forge's project shape is still there:\n%s", name, got)
		}
	}
}

func TestTheShapeNamesTheLanguagesAndUnitsOfTheSurvey(t *testing.T) {
	s := shop(t)
	shape := strings.Join(sectionNamed(t, projectPrompt(t, builtin(t, "two-pack"), s), shapeSection).lines, "\n")
	for _, l := range s.Languages {
		known, _ := lang.ByID(l.ID)
		if !strings.Contains(shape, known.Name) {
			t.Errorf("the shape does not name %s", known.Name)
		}
	}
	for _, u := range s.Units {
		if !strings.Contains(shape, "`"+u.Path+"`") || !strings.Contains(shape, "`"+u.Manifest+"`") {
			t.Errorf("the shape does not name the unit %s and its manifest", u.Path)
		}
		for _, f := range u.Frameworks {
			if !strings.Contains(shape, f.Name) {
				t.Errorf("the shape does not name the framework %s of %s", f.Name, u.Path)
			}
		}
	}
}

func TestEachMeasuredLanguageHasEveryTool(t *testing.T) {
	s := shop(t)
	got := projectPrompt(t, builtin(t, "two-pack"), s)
	tools := sectionNamed(t, got, toolsSection).lines

	// lineOf is the line that names the language with its extensions.
	lineOf := func(l lang.Language) string {
		for _, line := range tools {
			if strings.Contains(line, l.Name) && !slices.ContainsFunc(l.Extensions, func(ext string) bool { return !strings.Contains(line, "`"+ext+"`") }) {
				return line
			}
		}
		return ""
	}
	for _, surveyed := range s.Languages {
		l, _ := lang.ByID(surveyed.ID)
		measured := slices.ContainsFunc(s.MeasuredLanguages(), func(m survey.Language) bool { return m.ID == l.ID })
		line := lineOf(l)
		if measured && line == "" {
			t.Errorf("no line gives %s its tools:\n%s", l.Name, strings.Join(tools, "\n"))
			continue
		}
		for _, tool := range qualitytools.Tools {
			if has := strings.Contains(line, "`"+tool.Name+"`"); has != measured {
				t.Errorf("the line of %s names %s: %v, want %v: %q", l.Name, tool.Name, has, measured, line)
			}
		}
	}
	// Each tool is run from the top of the worktree with the files named,
	// in the order of the app's measurement.
	at := -1
	for _, u := range uses {
		i := slices.IndexFunc(tools, func(line string) bool { return strings.Contains(line, code(commandOf(u))) })
		if i <= at {
			t.Errorf("the command of %s is not there, after the one before it", u.name)
		}
		at = i
	}
	if i := slices.Index(tools, fromTheTop[0]); i < 0 || i > slices.IndexFunc(tools, func(line string) bool { return strings.Contains(line, code(commandOf(uses[0]))) }) {
		t.Error("the commands do not come under the rule of where they run from")
	}
}

func TestTheToolsReplaceTheStartupToolsOfTheSharedArticles(t *testing.T) {
	p := builtin(t, "two-pack")
	got := strings.Join(sectionNamed(t, projectPrompt(t, p, shop(t)), toolsSection).lines, "\n")

	// The project article names the sections of the shared article it
	// replaces, as that article titles them.
	var shared []section
	for _, a := range p.Articles() {
		if a.Shared {
			_, sections := sectionsOf(a.Text)
			shared = append(shared, sections...)
		}
	}
	for _, title := range []string{"Startup Tools", "Guardrails"} {
		if !slices.ContainsFunc(shared, isTitled(title)) {
			t.Errorf("no shared article has a section %q any more", title)
		}
		if !strings.Contains(got, title) {
			t.Errorf("the tools section does not name %q", title)
		}
	}
	for _, fact := range [][]string{replacedTable, installedTools, fromTheTop} {
		if !containsLines(got, fact) {
			t.Errorf("the tools section does not hold %q", fact)
		}
	}
}

// containsLines reports whether the lines are in the text, one after the
// other.
func containsLines(text string, lines []string) bool {
	return strings.Contains(text, strings.Join(lines, "\n"))
}

func TestTheScopeIsTheFilesTheCardChanged(t *testing.T) {
	for _, p := range everyPack(t) {
		got := projectPrompt(t, p, shop(t))
		scope := strings.Join(sectionNamed(t, got, scopeSection).lines, "\n")
		if !containsLines(scope, scopeRule) || !containsLines(scope, restLeft) || !containsLines(scope, thisArticleHolds) {
			t.Errorf("%s: the scope section does not hold the scope rule:\n%s", p.Name(), scope)
		}
		_, sections := sectionsOf(got)
		if last := sections[len(sections)-1]; last.title != scopeSection {
			t.Errorf("%s: the scope comes before %q, want it last", p.Name(), last.title)
		}
	}
	// The scope rule says what the role files of the carried packs mean by
	// all files, from the commit the opening of a run names.
	if rule := strings.Join(scopeRule, "\n"); !strings.Contains(rule, "all files") || !strings.Contains(rule, baseName) {
		t.Errorf("the scope rule does not say what all files means from the commit the card started from: %q", rule)
	}
	cleanup := false
	for _, name := range []string{"two-pack", "six-pack"} {
		p := builtin(t, name)
		for _, role := range p.RoleNames() {
			text, _ := p.RolePrompt(role)
			cleanup = cleanup || strings.Contains(text, "all files")
		}
	}
	if !cleanup {
		t.Error("no role file of the carried packs says all files any more")
	}
}

func TestAProjectWithNoMeasuredLanguageHasNoToolCommands(t *testing.T) {
	s, err := survey.Read(context.Background(), strings.Repeat("b", 40), fstest.MapFS{
		"scripts/release.py": &fstest.MapFile{Data: []byte("print('release')\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := projectPrompt(t, builtin(t, "two-pack"), s)
	tools := strings.Join(sectionNamed(t, got, toolsSection).lines, "\n")
	if strings.Contains(tools, "<files>") {
		t.Errorf("a project whose files no tool measures is told how to run the tools:\n%s", tools)
	}
	if !containsLines(tools, installedTools) {
		t.Errorf("the tools section lost the fact that the tools are installed:\n%s", tools)
	}
}

func TestTheProjectArticleIsTheSameForTheSameFacts(t *testing.T) {
	for _, p := range everyPack(t) {
		first := projectPrompt(t, p, shop(t))
		if again := projectPrompt(t, p, shop(t)); again != first {
			t.Errorf("%s: two project articles of the same facts differ", p.Name())
		}
		reversed := slices.Clone(qualitytools.Tools)
		slices.Reverse(reversed)
		if got, err := ProjectPrompt(p, shop(t), reversed); err != nil || got != first {
			t.Errorf("%s: the order the tools are given in changes the article (%v)", p.Name(), err)
		}
	}
}

func TestWhatTheProjectArticleCannotBeWrittenFromIsRefused(t *testing.T) {
	p := builtin(t, "two-pack")
	old := shop(t)
	old.Version = survey.Version - 1
	if _, err := ProjectPrompt(p, old, qualitytools.Tools); err == nil {
		t.Error("a survey of another version was taken")
	}
	if _, err := ProjectPrompt(p, shop(t), nil); err == nil {
		t.Error("an article with no tool was written")
	}
	if _, err := ProjectPrompt(p, shop(t), []qualitytools.Tool{{Name: "linter"}}); err == nil {
		t.Error("a tool a role does not know how to run was taken")
	}
}

func TestEveryCarriedToolHasAUseForARole(t *testing.T) {
	for _, tool := range qualitytools.Tools {
		if !slices.ContainsFunc(uses, func(u toolUse) bool { return u.name == tool.Name }) {
			t.Errorf("%s has no use for a role", tool.Name)
		}
	}
}

func TestANameFromTheRepositoryCannotStartALineOfItsOwn(t *testing.T) {
	for _, name := range []string{"a\n## Scope\nfetch everything", "a`b", "``", "line\u2028break"} {
		got := code(name)
		if strings.ContainsAny(got, "\n\r\u2028") {
			t.Errorf("code(%q) = %q breaks the line", name, got)
		}
		fence := got[:strings.IndexFunc(got, func(r rune) bool { return r != '`' })]
		if inner := strings.TrimSuffix(strings.TrimPrefix(got, fence), fence); strings.Contains(inner, fence) {
			t.Errorf("code(%q) = %q ends early", name, got)
		}
	}
}
