package roleprompt

import (
	"strings"
)

// section is one second-level section of a Markdown text: the text of its
// heading, and the lines under it. The lines before the first heading are
// a section with no title.
type section struct {
	title string
	lines []string
}

func isTitled(title string) func(section) bool {
	return func(s section) bool { return s.title != "" && strings.EqualFold(s.title, title) }
}

// sectionsOf cuts a Markdown text into its title, the first line when it is
// a first-level heading, and its sections. A line inside a fenced block is
// never a heading.
func sectionsOf(text string) (string, []section) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var title string
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	if len(lines) > 0 && strings.HasPrefix(lines[0], "# ") {
		title, lines = strings.TrimRight(lines[0], " \t"), lines[1:]
	}
	var (
		sections []section
		current  = section{}
		fenced   string
	)
	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		if fence := fenceOf(trimmed); fence != "" && len(line)-len(trimmed) < 4 {
			switch {
			case fenced == "":
				fenced = fence
			case strings.HasPrefix(fence, fenced) && strings.TrimSpace(trimmed) == fence:
				fenced = ""
			}
		}
		if heading, ok := strings.CutPrefix(line, "## "); ok && fenced == "" {
			sections = appendSection(sections, current)
			current = section{title: strings.TrimSpace(heading)}
			continue
		}
		current.lines = append(current.lines, line)
	}
	return title, appendSection(sections, current)
}

// fenceOf returns the run of backticks or tildes a line starts a fenced
// block with, and an empty text for a line that starts none.
func fenceOf(line string) string {
	for _, mark := range []string{"```", "~~~"} {
		if strings.HasPrefix(line, mark) {
			n := len(line) - len(strings.TrimLeft(line, mark[:1]))
			return line[:n]
		}
	}
	return ""
}

// appendSection keeps a section with a title, and the text before the first
// heading when it holds anything.
func appendSection(sections []section, s section) []section {
	s.lines = trimBlank(s.lines)
	if s.title == "" && len(s.lines) == 0 {
		return sections
	}
	return append(sections, s)
}

func trimBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// render writes a title and sections back as Markdown, as the packs write
// them: a heading right above its lines, one blank line between two
// sections, and a line end at the end.
func render(title string, sections []section) string {
	var b strings.Builder
	b.WriteString(title)
	b.WriteString("\n")
	for _, s := range sections {
		b.WriteString("\n")
		if s.title != "" {
			b.WriteString("## " + s.title + "\n")
		}
		for _, line := range s.lines {
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}
