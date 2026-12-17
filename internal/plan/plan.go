// Package plan reads plan files: the Markdown files in which a person writes
// down what they mean to do in a project.
//
// A plan file stays the source of truth. This package finds the files, cuts
// each into its sections, and says which of the paths a section names are no
// longer there. It reads through io/fs and runs nothing.
package plan

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxFileSize bounds a plan file. A plan is a few thousand lines at most,
	// and a file far beyond that is something else under a plan's name.
	MaxFileSize = 1 << 20
	// maxDepth is how many folders below the top a plan file is looked for.
	maxDepth = 4
	// maxEntries bounds the search, so a checkout with a huge folder nobody
	// told git to ignore does not hold the program up.
	maxEntries = 50000
	// maxPatterns and maxPatternLength bound what a person can configure.
	maxPatterns      = 20
	maxPatternLength = 100
	// maxTitleLength bounds the title of a plan or of a section, in
	// characters.
	maxTitleLength = 200
)

// skippedFolders hold what a project did not write or what a build made. No
// plan is looked for under them. Folders whose name starts with a dot are
// skipped too.
var skippedFolders = []string{"node_modules", "vendor", "third_party", "venv", "__pycache__", "dist", "build", "target"}

// DefaultPatterns returns the names a plan file goes by when a project has
// not said otherwise.
func DefaultPatterns() []string {
	return []string{"*_plan.md", "*next_step*.md"}
}

// CheckedPatterns returns the patterns a person gave, ready to be stored, or
// says what is wrong with one. A pattern is a shell pattern such as
// *_plan.md. One without a slash is matched against the name of a file, and
// one with a slash against its path from the top of the project.
func CheckedPatterns(patterns []string) ([]string, error) {
	if len(patterns) > maxPatterns {
		return nil, fmt.Errorf("%d patterns are given, and %d is the most", len(patterns), maxPatterns)
	}
	checked := []string{}
	for _, pattern := range patterns {
		pattern = strings.TrimSpace(pattern)
		switch {
		case pattern == "":
			return nil, errors.New("a pattern is empty")
		case !utf8.ValidString(pattern) || strings.ContainsFunc(pattern, unicode.IsControl):
			return nil, errors.New("a pattern is not plain text")
		case utf8.RuneCountInString(pattern) > maxPatternLength:
			return nil, fmt.Errorf("the pattern %q is longer than %d characters", pattern, maxPatternLength)
		case strings.Contains(pattern, `\`):
			return nil, fmt.Errorf("the pattern %q has a backslash in it: write a path with forward slashes", pattern)
		case strings.HasPrefix(pattern, "/") || slices.Contains(strings.Split(pattern, "/"), ".."):
			return nil, fmt.Errorf("the pattern %q leaves the project: a pattern is a name, or a path from the top of the project", pattern)
		}
		if _, err := path.Match(strings.ToLower(pattern), "x"); err != nil {
			return nil, fmt.Errorf("the pattern %q is not a pattern: check its brackets", pattern)
		}
		if !slices.Contains(checked, pattern) {
			checked = append(checked, pattern)
		}
	}
	return checked, nil
}

// matches reports whether a file is a plan file by one of the patterns. Case
// is not looked at, because a file system may not look at it either.
func matches(patterns []string, file string) bool {
	file = strings.ToLower(file)
	for _, pattern := range patterns {
		pattern = strings.ToLower(pattern)
		name := file
		if !strings.Contains(pattern, "/") {
			name = path.Base(file)
		}
		if ok, err := path.Match(pattern, name); err == nil && ok {
			return true
		}
	}
	return false
}

// Note is something the search could not look at, and why.
type Note struct {
	Path    string `json:"path"`
	Problem string `json:"problem"`
}

// Found is what a search for plan files found.
type Found struct {
	// Files is the plan files, as slash paths from the top, sorted.
	Files []string
	// Notes is what was left out and why. It is never nil.
	Notes []Note
}

// Find returns the plan files of a folder: the regular files whose name
// matches one of the patterns, down to a few folders below the top. Folders
// that start with a dot and folders of installed or built code are not
// looked into.
func Find(ctx context.Context, tree fs.FS, patterns []string) (Found, error) {
	found := Found{Files: []string{}, Notes: []Note{}}
	seen := 0
	err := fs.WalkDir(tree, ".", func(file string, entry fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			if file == "." {
				return err
			}
			// A folder that cannot be read is left out, and the rest is
			// still looked at.
			found.Notes = append(found.Notes, Note{Path: file, Problem: "it could not be read"})
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if file == "." {
			return nil
		}
		if seen++; seen > maxEntries {
			found.Notes = append(found.Notes, Note{Path: ".", Problem: fmt.Sprintf("the project has more than %d files and folders near its top, and the search stopped there", maxEntries)})
			return fs.SkipAll
		}
		if entry.IsDir() {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || slices.Contains(skippedFolders, name) || strings.Count(file, "/") >= maxDepth {
				return fs.SkipDir
			}
			return nil
		}
		if !matches(patterns, file) {
			return nil
		}
		if !entry.Type().IsRegular() {
			found.Notes = append(found.Notes, Note{Path: file, Problem: "it is not a regular file"})
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			found.Notes = append(found.Notes, Note{Path: file, Problem: "it could not be read"})
			return nil
		}
		if info.Size() > MaxFileSize {
			found.Notes = append(found.Notes, Note{Path: file, Problem: fmt.Sprintf("it is larger than %d KB, which no plan is", MaxFileSize/1024)})
			return nil
		}
		found.Files = append(found.Files, file)
		return nil
	})
	if err != nil {
		return Found{}, fmt.Errorf("look for plan files: %w", err)
	}
	slices.Sort(found.Files)
	return found, nil
}

// Plan is what a plan file says: its title and its sections.
type Plan struct {
	// Title is the first heading of the file when that is a heading of the
	// first level, and empty otherwise.
	Title string
	// Items is the sections, in the order of the file. A file with no
	// heading below its title is one item. It is never nil.
	Items []Item
}

// Item is one section of a plan: a heading and the text under it, up to the
// next heading.
type Item struct {
	// Anchor names the item inside its file and stays the same as long as its
	// heading and the headings above it do: their titles, written as GitHub
	// writes a heading in a link, joined by slashes.
	Anchor string
	// Level is the level of the heading, from 1 to 6, or 0 for the one item
	// of a file with no heading.
	Level int
	Title string
	// Line is the line of the heading, counted from 1.
	Line int
	// Text is the text under the heading, as written.
	Text string
	// Paths is what the text names, between backticks, that reads as a path
	// from the top of the project. It is never nil.
	Paths []string
}

var (
	heading = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)
	fence   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	// code is a span between single backticks on one line.
	code = regexp.MustCompile("`([^`\n]+)`")
	// position is a line number after a path, as in file.go:12 or
	// file.go#L12.
	position = regexp.MustCompile(`(:\d+(-\d+)?(:\d+)?|#L\d+(-L?\d+)?)$`)
)

// Parse cuts a plan file into its sections. Whatever the bytes are, it
// returns a plan: a file that is not Markdown is one item.
func Parse(content []byte) Plan {
	// What is not text is replaced, and so is a NUL, which no program takes
	// inside an argument and a task made from a section may be passed as one.
	text := strings.ToValidUTF8(string(content), "\uFFFD")
	text = strings.ReplaceAll(text, "\x00", "\uFFFD")
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")

	type open struct {
		level int
		slug  string
	}
	var (
		plan      = Plan{Items: []Item{}}
		above     []open // the headings the current line is under
		used      = map[string]int{}
		body      []string
		prose     []string // body without the lines inside a fence
		current   = -1     // index of the item being read
		fenced    string   // the fence the current line is inside
		titleSeen bool
		whole     []string // every line that is not the title
		wholeText []string
	)
	closeItem := func() {
		if current >= 0 {
			plan.Items[current].Text = strings.TrimSpace(strings.Join(body, "\n"))
			plan.Items[current].Paths = paths(prose)
		}
		body, prose = nil, nil
	}

	for i, line := range lines {
		if fenced != "" {
			if marker := fence.FindStringSubmatch(line); marker != nil && marker[1][0] == fenced[0] && len(marker[1]) >= len(fenced) && strings.TrimSpace(line) == marker[1] {
				fenced = ""
			}
			body, whole = append(body, line), append(whole, line)
			continue
		}
		if marker := fence.FindStringSubmatch(line); marker != nil {
			fenced = marker[1]
			body, whole = append(body, line), append(whole, line)
			continue
		}
		found := heading.FindStringSubmatch(line)
		title := ""
		if found != nil {
			title = cut(strings.TrimSpace(found[2]))
		}
		if found == nil || title == "" {
			body, prose = append(body, line), append(prose, line)
			whole, wholeText = append(whole, line), append(wholeText, line)
			continue
		}
		level := len(found[1])
		// The first heading of the file, when it is of the first level, is
		// the title of the plan and no section of it.
		if level == 1 && !titleSeen && len(plan.Items) == 0 {
			titleSeen = true
			plan.Title = title
			body, prose = nil, nil
			continue
		}
		closeItem()
		whole, wholeText = append(whole, line), append(wholeText, line)
		for len(above) > 0 && above[len(above)-1].level >= level {
			above = above[:len(above)-1]
		}
		above = append(above, open{level: level, slug: slug(title)})
		parts := make([]string, len(above))
		for j, heading := range above {
			parts[j] = heading.slug
		}
		anchor := strings.Join(parts, "/")
		// Two sections with the same headings above them and the same title
		// are told apart by their order, as GitHub does.
		if used[anchor]++; used[anchor] > 1 {
			anchor = fmt.Sprintf("%s-%d", anchor, used[anchor])
		}
		plan.Items = append(plan.Items, Item{Anchor: anchor, Level: level, Title: title, Line: i + 1, Paths: []string{}})
		current = len(plan.Items) - 1
	}
	closeItem()

	if len(plan.Items) == 0 {
		plan.Items = append(plan.Items, Item{
			Anchor: "plan", Level: 0, Title: plan.Title, Line: 1,
			Text: strings.TrimSpace(strings.Join(whole, "\n")), Paths: paths(wholeText),
		})
	}
	return plan
}

// cut bounds a title, in characters.
func cut(title string) string {
	if utf8.RuneCountInString(title) <= maxTitleLength {
		return title
	}
	return string([]rune(title)[:maxTitleLength-1]) + "\u2026"
}

// slug writes a heading as GitHub writes it in a link: in lower case, with
// dashes for spaces, and with nothing but letters, digits, dashes and
// underscores.
func slug(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "section"
	}
	return b.String()
}

// paths returns what the lines name between backticks that reads as a path
// from the top of the project, each once, in the order of the text.
func paths(lines []string) []string {
	list := []string{}
	for _, line := range lines {
		for _, span := range code.FindAllStringSubmatch(line, -1) {
			if candidate, ok := asPath(span[1]); ok && !slices.Contains(list, candidate) {
				list = append(list, candidate)
			}
		}
	}
	return list
}

// asPath returns a text between backticks as a path from the top of the
// project, when it reads as one: at least two parts joined by slashes, and
// nothing a command, an address or a pattern would have.
func asPath(text string) (string, bool) {
	text = strings.TrimSpace(text)
	text = strings.TrimRight(text, ".,;")
	text = position.ReplaceAllString(text, "")
	text = strings.TrimPrefix(text, "./")
	text = strings.TrimSuffix(text, "/")
	if !strings.Contains(text, "/") || strings.Contains(text, "://") {
		return "", false
	}
	if strings.ContainsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("*?<>|{}$\\\"'=()[]`,;&!%^", r)
	}) {
		return "", false
	}
	if strings.HasPrefix(text, "~") || strings.HasPrefix(text, "-") || strings.HasPrefix(text, "@") {
		return "", false
	}
	if !fs.ValidPath(text) {
		// A path from the root of the disk, or one that climbs with "..".
		return "", false
	}
	return text, true
}

// Missing returns the paths that are no longer in the project, out of the
// ones a section names.
//
// A text between backticks is taken for a path into the project only when its
// first part is a file or a folder at the top of the project. So
// "application/json" or the name of a package is never reported, and neither
// is a path under a top folder that was itself renamed: a signal that is
// sometimes missing is worth more than one that cries wolf.
func Missing(tree fs.FS, candidates []string) []string {
	missing := []string{}
	tops := map[string]bool{}
	for _, candidate := range candidates {
		if !fs.ValidPath(candidate) {
			continue
		}
		top, _, _ := strings.Cut(candidate, "/")
		known, asked := tops[top]
		if !asked {
			_, err := fs.Stat(tree, top)
			known = err == nil
			tops[top] = known
		}
		if !known {
			continue
		}
		if _, err := fs.Stat(tree, candidate); errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, candidate)
		}
	}
	return missing
}
