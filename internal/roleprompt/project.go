package roleprompt

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/survey"
)

// ProjectArticle is the name of the article the app writes for a project,
// in the place of the pack's own article of that name.
const ProjectArticle = "project.prompt"

// The sections of a pack's project article that say how swarm-forge set a
// project up. The app writes them again for the project it runs.
const (
	shapeSection  = "Project Shape"
	configSection = "Local Configuration"
)

// The sections the app adds to a pack's project article.
const (
	toolsSection = "Quality Tools"
	scopeSection = "Scope"
)

// defaultTitle heads a project article whose pack gives it no title.
const defaultTitle = "# Project Rules"

// baseName is how the project article calls the commit a card started from,
// which the opening of each run names.
const baseName = "<base>"

// workers is the worker limit a role gives the mutation tool, the one the
// shared engineering article asks of every tool that takes one.
const workers = "4"

// toolUse is how a role runs one quality tool: its name, what the
// constitution calls it, the arguments it is given before the files, and
// what it does and writes.
type toolUse struct {
	name     string
	measures string
	args     []string
	does     string
}

// uses are the tools of qualitytools.Tools in the order a role runs them:
// crapper writes the coverage mutator reads, as in the app's measurement.
var uses = []toolUse{
	{
		name: qualitytools.Crapper, measures: "CRAP",
		does: "runs the tests of each unit with coverage, scores each function, and writes `.metrics/crap.edn` and the coverage reports",
	},
	{
		name: qualitytools.Dryer, measures: "DRY",
		does: "finds the functions shaped like another, and writes `.metrics/dry.edn`",
	},
	{
		name: qualitytools.Mutator, measures: "mutation",
		args: []string{"--use-existing-coverage", "--max-workers", workers},
		does: "changes the code one site at a time and runs the tests, from the coverage the last run of `" + qualitytools.Crapper +
			"` wrote, and writes `.metrics/mutate/`. It exits 3 when a mutant lived, which is a result to work on, and 2 when the tests failed before any mutant ran",
	},
}

// ProjectPrompt writes the project article of a project for a pack, from
// the pack's own article, the project's survey and the quality tools the
// app carries (qualitytools.Tools).
//
// The pack's rules (its workflow, handoffs, handbacks and ownership) are
// kept as the pack wrote them, in their order. Its project shape and its
// local configuration are written again for the project. The languages of
// the survey and the tools of each, the scope rule of a card's quality work
// and the fact that the tools are installed are added. The same pack,
// survey and tools always give the same text.
func ProjectPrompt(p *pack.Pack, s survey.Survey, tools []qualitytools.Tool) (string, error) {
	if s.Version != survey.Version {
		return "", fmt.Errorf("the structure of the project was read by another version of alamino (%d, not %d): read it again", s.Version, survey.Version)
	}
	used, err := toolsOf(tools)
	if err != nil {
		return "", err
	}
	measured := s.MeasuredLanguages()

	title, sections := sectionsOf(projectArticleOf(p))
	if title == "" {
		title = defaultTitle
	}
	shape := section{title: shapeSection, lines: shapeLines(p, s)}
	config := section{title: configSection, lines: configLines()}

	var out []section
	if !slices.ContainsFunc(sections, isTitled(shapeSection)) {
		out = append(out, shape)
	}
	if !slices.ContainsFunc(sections, isTitled(configSection)) {
		out = append(out, config)
	}
	for _, sec := range sections {
		switch {
		case isTitled(shapeSection)(sec):
			out = append(out, shape)
		case isTitled(configSection)(sec):
			out = append(out, config)
		default:
			out = append(out, sec)
		}
	}
	out = append(out,
		section{title: toolsSection, lines: toolsLines(used, s, measured)},
		section{title: scopeSection, lines: scopeLines(measured)},
	)
	return render(title, out), nil
}

// projectArticleOf returns the pack's own project article, and an empty
// text for a pack that carries none.
func projectArticleOf(p *pack.Pack) string {
	for _, a := range p.Articles() {
		if a.Name == ProjectArticle {
			return a.Text
		}
	}
	return ""
}

// toolsOf returns how a role runs each tool, in the order it runs them, and
// refuses a tool it does not know how to run.
func toolsOf(tools []qualitytools.Tool) ([]toolUse, error) {
	if len(tools) == 0 {
		return nil, fmt.Errorf("no quality tool was given")
	}
	for _, t := range tools {
		if !slices.ContainsFunc(uses, func(u toolUse) bool { return u.name == t.Name }) {
			return nil, fmt.Errorf("the quality tool %q has no use for a role", t.Name)
		}
	}
	var used []toolUse
	for _, u := range uses {
		if slices.ContainsFunc(tools, func(t qualitytools.Tool) bool { return t.Name == u.name }) {
			used = append(used, u)
		}
	}
	return used, nil
}

func shapeLines(p *pack.Pack, s survey.Survey) []string {
	roles := p.RoleNames()
	lines := []string{
		fmt.Sprintf("- alamino runs this project with the %s pack, whose roles take a card in this order: %s.", code(p.Name()), strings.Join(codes(roles), ", then ")),
		fmt.Sprintf("- %s is the role a card starts with.", code(p.Entry().Name)),
	}
	if len(s.Languages) == 0 {
		return append(lines, "- No language that alamino knows was found in this project.")
	}
	var languages []string
	for _, l := range s.Languages {
		languages = append(languages, fmt.Sprintf("%s (%s)", nameOf(l.ID), filesAndTests(l.Files, l.Tests)))
	}
	lines = append(lines, fmt.Sprintf("- Languages, the largest first: %s.", strings.Join(languages, ", ")))
	if len(s.Units) == 0 {
		return append(lines, "- No folder of the project has a manifest of its own, so nothing is installed or tested by itself.")
	}
	lines = append(lines, "- Units, each installed and tested from its own folder:")
	for _, u := range s.Units {
		line := fmt.Sprintf("  - %s: %s, from %s", code(u.Path), nameOf(u.Language), code(u.Manifest))
		if len(u.Frameworks) > 0 {
			var names []string
			for _, f := range u.Frameworks {
				names = append(names, f.Name)
			}
			line += "; built with " + strings.Join(names, ", ")
		}
		lines = append(lines, line+".")
	}
	return lines
}

func configLines() []string {
	return []string{
		"- alamino keeps the pack's configuration, its constitution, its role files, the handoffs and the board outside the project, and gives each run of a role the constitution, its articles and the role file.",
		"- Each card has a worktree of its own, on a branch of its own, and the roles of the pack work in it one after another.",
		"  It is the assigned worktree of every role, the master worktree role included: work only in it, never in another checkout of the project.",
		"- Do not add `swarmforge/`, `.swarmforge/` or `.worktrees/` to the project, and do not commit `./tmp/`.",
	}
}

// The facts of the project article, each a group of lines the article
// always holds when it holds the section they are in.
var (
	// installedTools says the tools are installed, are not to be fetched,
	// and what to do when one is missing.
	installedTools = []string{
		"- They are installed already, at the version the app measures with, and they are on PATH.",
		"  Do not fetch, clone, install, build or update them or any other tool, and do not run `swarm_tool.sh ensure`.",
		"  A tool that is missing is a startup failure: stop and report it.",
		"- They run offline: the tests they start cannot download what is missing.",
	}
	// replacedTable says the tools replace the tools the shared engineering
	// article names, by the titles of its sections.
	replacedTable = []string{
		"  They replace the Startup Tools and the language tool table of the shared engineering article, and they are the constitution tools its Guardrails name.",
	}
	// fromTheTop says where the tools run from: the folder the app's
	// measurement runs them from, with the files named from there.
	fromTheTop = []string{
		"- Run them one at a time, in this order, from the top of the worktree, the folder the app measures from, never from the folder of a unit.",
		"  Name each file by its path from the top of the worktree:",
	}
	// scopeRule says a card's quality work covers the files the card
	// changed, and what "all files" in a role file means.
	scopeRule = []string{
		"- A card's quality work covers the files the card changed.",
		"  Where a role file or an article says all files, in this project it means the files changed by the card.",
		"- The files changed by the card are those `git diff --name-only --diff-filter=d " + baseName + "` lists, and the new files not committed yet, where " + baseName + " is the commit the card started from, which the opening of each run names.",
	}
	// restLeft says the rest of the repository is left to cleanup cards.
	restLeft = []string{
		"- Leave the rest of the repository as it is, however it scores: cleanup cards of its own improve it, one area at a time.",
	}
	// thisArticleHolds says the project article wins over a role file or
	// another article on the tools and the scope.
	thisArticleHolds = []string{
		"- Where a role file or another article disagrees with this article on the tools or on the scope, this article holds.",
	}
)

func toolsLines(used []toolUse, s survey.Survey, measured []survey.Language) []string {
	var names, kinds []string
	for _, u := range used {
		names = append(names, code(u.name))
		kinds = append(kinds, u.measures)
	}
	lines := []string{fmt.Sprintf("- The %s tools of this project are %s, for every language below.", listed(kinds), listed(names))}
	lines = append(lines, replacedTable...)
	lines = append(lines, installedTools...)
	if len(measured) == 0 {
		lines = append(lines, "- No language of this project is in a unit of its own, so no tool measures it: there is no CRAP, DRY or mutation score to work on.")
	}
	for _, l := range measured {
		var each []string
		for _, u := range used {
			each = append(each, fmt.Sprintf("%s with %s", u.measures, code(u.name)))
		}
		lines = append(lines, fmt.Sprintf("- %s (%s): %s.", nameOf(l.ID), strings.Join(codes(extensionsOf(l.ID)), ", "), strings.Join(each, ", ")))
	}
	for _, l := range s.Languages {
		if !slices.ContainsFunc(measured, func(m survey.Language) bool { return m.ID == l.ID }) {
			lines = append(lines, fmt.Sprintf("- %s: its files are in no unit of their own, and no tool measures them.", nameOf(l.ID)))
		}
	}
	if len(measured) == 0 {
		return lines
	}
	lines = append(lines, fromTheTop...)
	for _, u := range used {
		lines = append(lines, fmt.Sprintf("  - %s %s.", code(commandOf(u)), u.does))
	}
	return append(lines,
		"- Always give a tool its files: given none, it walks the whole repository.",
		"- Do not commit what the tools write, and do not edit it by hand.",
	)
}

// commandOf is the command a role runs a tool with, the files last.
func commandOf(u toolUse) string {
	return strings.Join(append(append([]string{u.name}, u.args...), "<files>"), " ")
}

func scopeLines(measured []survey.Language) []string {
	lines := slices.Clone(scopeRule)
	if len(measured) > 0 {
		lines = append(lines, "- Give the quality tools the changed source files of the languages above, not their tests, and keep the thresholds of the role files on those files.")
	}
	lines = append(lines, restLeft...)
	return append(lines, thisArticleHolds...)
}

// filesAndTests says how many files there are and how many are tests.
func filesAndTests(files, tests int) string {
	counted := fmt.Sprintf("%d files", files)
	if files == 1 {
		counted = "1 file"
	}
	switch {
	case tests == 0:
		return counted + ", no test"
	case tests == 1:
		return counted + ", 1 of them a test"
	}
	return fmt.Sprintf("%s, %d of them tests", counted, tests)
}

// nameOf is the name of a language of the table, and its id for one the
// table no longer has.
func nameOf(id string) string {
	if l, ok := lang.ByID(id); ok {
		return l.Name
	}
	return code(id)
}

func extensionsOf(id string) []string {
	l, _ := lang.ByID(id)
	return l.Extensions
}

// listed joins words as a sentence does: "a", "a and b", "a, b and c".
func listed(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

func codes(words []string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = code(w)
	}
	return out
}

// code writes a text as inline code. A control character, which could start
// a line of its own, is written as the replacement character, and the text
// is fenced with more backticks than it holds in a row.
func code(text string) string {
	text = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == '\u2028' || r == '\u2029' {
			return '\uFFFD'
		}
		return r
	}, text)
	fence := "`"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		return fence + " " + text + " " + fence
	}
	return fence + text + fence
}
