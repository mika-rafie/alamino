package result

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/setup"
)

// sections are the sections of the body, in their order.
func sections(f Facts, t composedTitle) body {
	changes := slices.Clone(f.Changes)
	slices.SortFunc(changes, func(a, b Change) int { return cmp.Compare(a.Path, b.Path) })
	var b body
	b = append(b, intent(f.Task)...)
	b = append(b, whatChanged(f.WhatChanged, changes)...)
	b = append(b, risk(f, changes, t)...)
	b = append(b, testingSection(baseOf(f), f.Before, f.After)...)
	b = append(b, pipeline(f.Pack, f.Roles)...)
	return b
}

func intent(task Task) body {
	b := body{"## Intent\n\n"}
	if strings.TrimSpace(clean(task.Text)) == "" {
		return append(b, "The task has no text beyond its title.\n\n")
	}
	return append(b, fenced(task.Text, "the task", rankIntent))
}

func whatChanged(summary string, changes []Change) body {
	b := body{"## What Changed\n\n"}
	switch {
	case strings.TrimSpace(clean(summary)) != "":
		return append(b, "A summary drafted from the final diff:\n\n", fenced(summary, "the summary", rankSummary))
	case len(changes) == 0:
		return append(b, "The final diff changes no file.\n\n")
	}
	items := make([]string, len(changes))
	for i, c := range changes {
		items[i] = "- " + code(c.Path) + " (" + lines(c) + ")\n"
	}
	return append(b, "No summary was drafted, so these are the files the final diff changes:\n\n",
		list(rankChangedFiles, items, more("file", "")), "\n")
}

func lines(c Change) string {
	if c.Binary {
		return "binary"
	}
	return fmt.Sprintf("+%d -%d", c.Added, c.Deleted)
}

// more says how many items of a list were left out, indented as the list.
func more(noun, indent string) func(int) string {
	return func(n int) string {
		return indent + "- and " + count(n, noun) + " more, left out to keep this description within GitHub's limit\n"
	}
}

func risk(f Facts, changes []Change, t composedTitle) body {
	b := body{"## Risk Assessment\n\n"}
	b = append(b, size(changes)...)
	b = append(b, afterAuthor(f.Author, f.Roles, changes)...)
	if len(t.unprefixed) > 0 {
		b = append(b, "- Title: no changed file is in an area the prefixes of the project name ("+codes(t.unprefixed)+"), so the title has no prefix.\n")
	}
	if f.After == nil {
		b = append(b, "- The final commit was not measured, so no score, mutant or check of it is recorded.\n")
	} else {
		b = append(b, scoreChanges(baseOf(f), f.Before, f.After)...)
		b = append(b, survivors(f.After)...)
		b = append(b, failed(f.After)...)
	}
	return append(b, "\n")
}

func size(changes []Change) body {
	if len(changes) == 0 {
		return body{"- Size: the final diff changes no file.\n"}
	}
	added, deleted, binary := 0, 0, 0
	areas := map[string]int{}
	for _, c := range changes {
		added += c.Added
		deleted += c.Deleted
		if c.Binary {
			binary++
		}
		area, _, nested := strings.Cut(c.Path, "/")
		if !nested {
			area = ""
		}
		areas[area]++
	}
	text := "- Size: " + count(len(changes), "file") + " changed"
	if binary > 0 {
		text += fmt.Sprintf(" (%d binary)", binary)
	}
	text += fmt.Sprintf(", %s added and %d deleted", count(added, "line"), deleted)
	names := make([]string, 0, len(areas))
	for area := range areas {
		names = append(names, area)
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(areas[b], areas[a]), cmp.Compare(a, b)) })
	items := make([]string, len(names))
	for i, area := range names {
		where := "the top level"
		if area != "" {
			where = code(area)
		}
		items[i] = "  - " + where + ": " + count(areas[area], "file") + "\n"
	}
	return body{text + ".\n", "- Areas, by the folder at the top of each changed file:\n", list(rankAreas, items, more("area", "  "))}
}

// afterAuthor names the files changed only by roles after the one that
// writes the change, which a review would otherwise take for the change
// itself, and the files no recorded role changed.
func afterAuthor(author string, roles []Role, changes []Change) body {
	order := map[string]int{}
	for i, r := range roles {
		order[r.Name] = i
	}
	var b body
	at, known := order[author]
	switch {
	case author == "":
		b = append(b, "- Files changed only by roles after the one that writes the change: not known, because which role writes it is not recorded.\n")
	case !known:
		b = append(b, "- Files changed only by roles after "+code(author)+": not known, because no run of that role is recorded.\n")
	}
	var after, unowned []string
	for _, c := range changes {
		if len(c.Roles) == 0 {
			unowned = append(unowned, "  - "+code(c.Path)+"\n")
			continue
		}
		if author == "" || !known {
			continue
		}
		by := slices.Clone(c.Roles)
		slices.SortFunc(by, func(x, y string) int { return cmp.Or(cmp.Compare(rank(order, x), rank(order, y)), cmp.Compare(x, y)) })
		if rank(order, by[0]) > at && rank(order, by[0]) < len(order) {
			after = append(after, "  - "+code(c.Path)+", by "+codes(slices.Compact(by))+"\n")
		}
	}
	if author != "" && known {
		if len(after) == 0 {
			b = append(b, "- Files changed only by roles after "+code(author)+": none.\n")
		} else {
			b = append(b, "- Files changed only by roles after "+code(author)+": "+strconv.Itoa(len(after))+".\n",
				list(rankAfterAuthor, after, more("file", "  ")))
		}
	}
	if len(unowned) > 0 {
		b = append(b, "- Files no recorded role changed: "+strconv.Itoa(len(unowned))+".\n", list(rankUnowned, unowned, more("file", "  ")))
	}
	return b
}

// rank is the place of a role in the pack, and after every role of the pack
// for a role no run of which is recorded.
func rank(order map[string]int, role string) int {
	if i, ok := order[role]; ok {
		return i
	}
	return len(order)
}

// baseOf is what the commit the work of a card is counted from is called.
func baseOf(f Facts) string {
	if f.Updated {
		return "the commit of the default branch the card was last updated from"
	}
	return "the commit the card started from"
}

func scoreChanges(base string, before, after *Measurement) body {
	switch {
	case before == nil:
		return body{"- Score changes: not known, because " + base + " was not measured.\n"}
	case after.Tools == "":
		return body{"- Score changes: not compared, because the quality tools did not run on the final commit.\n"}
	case before.Tools != after.Tools:
		return body{"- Score changes: not compared, because " + base + " was measured by other tools.\n"}
	}
	var items []string
	for _, s := range scores {
		if s.worse == 0 {
			continue
		}
		was, wasTaken := s.value(before.Scores)
		is, isTaken := s.value(after.Scores)
		switch {
		case wasTaken && !isTaken:
			items = append(items, "  - "+s.name+": "+s.format(was)+" before, not taken on the final commit\n")
		case wasTaken && isTaken && s.format(was) != s.format(is) && (is-was)*float64(s.worse) > 0:
			items = append(items, "  - "+s.name+": "+s.format(was)+" before, "+s.format(is)+" after\n")
		}
	}
	if len(items) == 0 {
		return body{"- Score changes: no score got worse.\n"}
	}
	return body{"- Scores that got worse or were not taken again:\n" + strings.Join(items, "")}
}

func survivors(after *Measurement) body {
	if after.Scores.Mutation == nil {
		return body{"- Surviving mutants: not known, because no mutation testing ran on the final commit, or it did not pass.\n"}
	}
	var items []string
	lived := 0
	for _, f := range after.Survivors {
		if f.Survived == 0 {
			continue
		}
		lived += f.Survived
		items = append(items, fmt.Sprintf("  - %s %s: %d lived, %d killed\n", code(fmt.Sprintf("%s:%d", f.Source, f.Line)), code(f.ID), f.Survived, f.Killed))
	}
	if len(items) == 0 {
		return body{"- Surviving mutants: none.\n"}
	}
	return body{"- Surviving mutants: " + strconv.Itoa(lived) + " in " + count(len(items), "function") + ".\n", list(rankSurvivors, items, more("function", "  "))}
}

func failed(after *Measurement) body {
	var items []string
	for _, c := range after.Commands {
		if c.Outcome != setup.Passed {
			items = append(items, "  - "+command(c)+"\n")
		}
	}
	ran := len(after.Commands)
	// A tool that did not run did not fail: it is not measured, and says
	// why, the tools of one reason together in the order they ran.
	var reasons []string
	notRun := map[string][]string{}
	for _, r := range after.Runs {
		switch {
		case r.Outcome == setup.Skipped:
			if _, ok := notRun[r.Note]; !ok {
				reasons = append(reasons, r.Note)
			}
			notRun[r.Note] = append(notRun[r.Note], r.Tool)
			continue
		case r.Outcome != setup.Passed:
			items = append(items, "  - the quality tool "+code(r.Tool)+": "+word(string(r.Outcome), outcomes)+"\n")
		}
		ran++
	}
	var b body
	switch {
	case len(items) > 0:
		b = body{"- Checks that did not pass: " + strconv.Itoa(len(items)) + ".\n", list(rankFailed, items, more("check", "  "))}
	case ran == 0:
		b = body{"- Checks that did not pass: none ran on the final commit.\n"}
	default:
		b = body{"- Checks that did not pass: none.\n"}
	}
	for _, reason := range reasons {
		tools := notRun[reason]
		noun := "the quality tool "
		if len(tools) > 1 {
			noun = "the quality tools "
		}
		why := "not known why"
		if strings.TrimSpace(reason) != "" {
			why = "because " + word(reason, notes)
		}
		b = append(b, "- Not measured: "+noun+and(tools)+", "+why+".\n")
	}
	return b
}

// and puts each value in a code span, the last joined by "and".
func and(values []string) string {
	if len(values) < 2 {
		return codes(values)
	}
	return codes(values[:len(values)-1]) + " and " + code(values[len(values)-1])
}

// command is a command of the recipe on one line: its step, the command,
// where it ran and what came of it.
func command(c setup.Command) string {
	text := word(string(c.Step), steps) + " " + code(c.Command) + " in " + code(c.Folder) + ": "
	switch {
	case c.Outcome == setup.Failed && c.ExitCode != 0:
		return text + fmt.Sprintf("failed with exit code %d after %s", c.ExitCode, took(c.Millis))
	case c.Outcome == setup.Passed, c.Outcome == setup.TimedOut, c.Outcome == setup.Stopped:
		return text + word(string(c.Outcome), outcomes) + " after " + took(c.Millis)
	}
	return text + word(string(c.Outcome), outcomes)
}

func testingSection(base string, before, after *Measurement) body {
	b := body{"## Testing\n\n"}
	if after == nil {
		return append(b, "The final commit was not measured, so the app's own test run and its scores are not recorded.\n\n")
	}
	if len(after.Commands) == 0 {
		b = append(b, "The app ran no command of the recipe on the final commit, "+code(short(after.Commit))+".\n\n")
	} else {
		items := make([]string, len(after.Commands))
		for i, c := range after.Commands {
			items[i] = "- " + command(c) + "\n"
		}
		b = append(b, "The app ran the recipe on the final commit, "+code(short(after.Commit))+":\n\n", list(rankCommands, items, more("command", "")), "\n")
	}
	if len(after.Runs) == 0 {
		b = append(b, "No quality tool ran on the final commit.\n\n")
	} else {
		runs := make([]string, len(after.Runs))
		for i, r := range after.Runs {
			runs[i] = code(r.Tool) + " " + word(string(r.Outcome), outcomes)
		}
		b = append(b, "The quality tools: "+strings.Join(runs, ", ")+".\n\n")
	}
	switch {
	case before == nil:
		return append(b, capital(base)+" was not measured, so these are the scores of the final commit alone:\n\n", table(nil, after))
	case after.Tools == "":
		return append(b, "The quality tools did not run on the final commit, so these are its scores alone:\n\n", table(nil, after))
	case before.Tools != after.Tools:
		return append(b, capital(base)+", "+code(short(before.Commit))+", was measured by other tools, so these are the scores of the final commit alone:\n\n", table(nil, after))
	}
	return append(b, "The scores of "+base+", "+code(short(before.Commit))+", and of the final commit:\n\n", table(before, after))
}

// table is the scores of the final commit, after those of the commit the
// card started from when before is not nil.
func table(before, after *Measurement) string {
	var b strings.Builder
	if before == nil {
		b.WriteString("| Score | Final commit |\n| --- | ---: |\n")
	} else {
		b.WriteString("| Score | Before | After |\n| --- | ---: | ---: |\n")
	}
	cell := func(s score, m *Measurement) string {
		if v, ok := s.value(m.Scores); ok {
			return s.format(v)
		}
		return "not taken"
	}
	for _, s := range scores {
		b.WriteString("| " + s.name + " | ")
		if before != nil {
			b.WriteString(cell(s, before) + " | ")
		}
		b.WriteString(cell(s, after) + " |\n")
	}
	return b.String() + "\n"
}

func pipeline(p Pack, roles []Role) body {
	b := body{"## Pipeline\n\n"}
	switch {
	case strings.TrimSpace(p.Name) == "":
		b = append(b, "The pack the card went down is not recorded.\n")
	case strings.TrimSpace(p.Recommended) == "":
		b = append(b, "The card went down the pack "+code(p.Name)+".\nNo recommendation of a pack is recorded for the project.\n")
	case p.Recommended == p.Name:
		b = append(b, "The card went down the pack "+code(p.Name)+", the one recommended for the project.\n")
	default:
		b = append(b, "The card went down the pack "+code(p.Name)+", chosen for this task over "+code(p.Recommended)+", the one recommended for the project.\n")
	}
	if strings.TrimSpace(p.Recommended) != "" {
		if p.FromSurvey {
			b = append(b, "The recommendation was made from the structure survey alone, because the agent call failed.\n")
		}
		if strings.TrimSpace(clean(p.Reasons)) != "" {
			b = append(b, "The reasons recorded with the recommendation:\n\n", fenced(p.Reasons, "the reasons", rankReasons))
		} else {
			b = append(b, "No reason is recorded with the recommendation.\n\n")
		}
	} else {
		b = append(b, "\n")
	}
	if len(roles) == 0 {
		return append(b, "No run of a role is recorded.\n")
	}
	items := make([]string, len(roles))
	for i, r := range roles {
		items[i] = "- " + roleLine(r) + "\n"
	}
	return append(b, "What each role did, in the order of the pack:\n\n", list(rankRoles, items, more("role", "")))
}

func roleLine(r Role) string {
	agent := "an agent not recorded"
	if strings.TrimSpace(r.Agent) != "" {
		agent = code(r.Agent)
	}
	tokens := "tokens not recorded"
	if r.Tokens.Reported {
		tokens = thousands(r.Tokens.Input) + " tokens in and " + thousands(r.Tokens.Output) + " out"
	}
	wall := "time not recorded"
	if r.Wall > 0 {
		wall = took(r.Wall.Milliseconds())
	}
	return fmt.Sprintf("%s, with %s: %s, %s, %s, %s.", code(r.Name), agent, count(r.Commits, "commit"), count(r.Audits, "audit"), tokens, wall)
}

// short is a commit as GitHub shortens it, or a word that it is missing.
func short(commit string) string {
	commit = line(commit)
	if commit == "" {
		return "not recorded"
	}
	return commit[:min(len(commit), 12)]
}

// outcomes and steps are the words of the records the body writes as they
// are.
var (
	outcomes = []string{string(setup.Passed), string(setup.Failed), string(setup.TimedOut), string(setup.Stopped), string(setup.Skipped)}
	steps    = []string{string(lang.StepInstall), string(lang.StepTest), string(lang.StepLint)}
	notes    = []string{ToolsNotSetUp}
)

// word is a value of a record written as it is when it is one of known,
// and as text from outside otherwise.
func word(value string, known []string) string {
	if slices.Contains(known, value) {
		return value
	}
	return code(value)
}
