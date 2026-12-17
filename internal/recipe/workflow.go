package recipe

import (
	"io/fs"
	"path"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/mika-rafie/alamino/internal/survey"
)

// line is a command a CI workflow of the project runs, and the folder it
// runs it in.
type line struct {
	// folder is the folder from the top of the repository, "." for the top.
	folder string
	words  []string
}

// text is the command as it is proposed: its words, a space between them.
func (l line) text() string { return strings.Join(l.words, " ") }

// maxWorkflowSize bounds a workflow file that is read. One is a few
// kilobytes, and a file far beyond that is not one.
const maxWorkflowSize = 1 << 20

// workflow is the part of a workflow file that says what it runs and where.
type workflow struct {
	Defaults runDefaults `yaml:"defaults"`
	// Jobs is kept as written, so that the jobs are read in the order of the
	// file, which a map would lose.
	Jobs yaml.Node `yaml:"jobs"`
}

type runDefaults struct {
	Run struct {
		WorkingDirectory string `yaml:"working-directory"`
	} `yaml:"run"`
}

type job struct {
	Defaults runDefaults `yaml:"defaults"`
	Steps    []struct {
		Run              string `yaml:"run"`
		Shell            string `yaml:"shell"`
		WorkingDirectory string `yaml:"working-directory"`
	} `yaml:"steps"`
}

// plain is a command made of plain words: no quote, no variable, no pipe, no
// redirection and nothing else a shell reads as its own. Only such a command
// means the same outside the workflow it was written for.
var plain = regexp.MustCompile(`^[A-Za-z0-9_./:=@,+-]+( +[A-Za-z0-9_./:=@,+-]+)*$`)

// runLines returns the plain commands the workflows run, in the order of
// the files and of what each file holds. A file that cannot be read as a
// workflow has none.
func runLines(files fs.FS, workflows []survey.Workflow) []line {
	var lines []line
	for _, listed := range workflows {
		info, err := fs.Stat(files, listed.Path)
		if err != nil || info.IsDir() || info.Size() > maxWorkflowSize {
			continue
		}
		content, err := fs.ReadFile(files, listed.Path)
		if err != nil {
			continue
		}
		var file workflow
		if err := yaml.Unmarshal(content, &file); err != nil || file.Jobs.Kind != yaml.MappingNode {
			continue
		}
		// A mapping holds a key and then its value, pair after pair.
		for i := 1; i < len(file.Jobs.Content); i += 2 {
			var j job
			if err := file.Jobs.Content[i].Decode(&j); err != nil {
				continue
			}
			for _, step := range j.Steps {
				if step.Run == "" || !isShell(step.Shell) {
					continue
				}
				folder, ok := folderOf(".", firstOf(step.WorkingDirectory, j.Defaults.Run.WorkingDirectory, file.Defaults.Run.WorkingDirectory))
				if !ok {
					continue
				}
				lines = append(lines, scriptLines(folder, step.Run)...)
			}
		}
	}
	return lines
}

func firstOf(texts ...string) string {
	for _, text := range texts {
		if strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

// isShell reports whether a step is run by a shell whose commands a recipe
// can hold: the default one, or one named sh or bash.
func isShell(named string) bool {
	words := strings.Fields(named)
	return len(words) == 0 || words[0] == "sh" || words[0] == "bash"
}

// folderOf returns the folder a path leads to from a folder, both from the
// top of the repository. It reports false for a path that is not plain or
// leads out of the repository.
func folderOf(from, to string) (string, bool) {
	to = strings.TrimSpace(to)
	if to == "" {
		return from, true
	}
	if !plain.MatchString(to) || strings.Contains(to, " ") || strings.HasPrefix(to, "/") {
		return "", false
	}
	folder := path.Join(from, to)
	if folder == ".." || strings.HasPrefix(folder, "../") {
		return "", false
	}
	return folder, true
}

// scriptLines returns the plain commands of a script that starts in a
// folder, each with the folder it runs in.
func scriptLines(folder, script string) []line {
	var (
		lines     []line
		continued bool
	)
	for _, raw := range strings.Split(script, "\n") {
		text := strings.TrimSpace(raw)
		// A command written over several lines is not a plain one, and
		// neither is any of its lines.
		if wasContinued := continued; wasContinued || strings.HasSuffix(text, `\`) {
			continued = strings.HasSuffix(text, `\`)
			continue
		}
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		words := strings.Fields(text)
		moves := words[0] == "cd" || words[0] == "pushd" || words[0] == "popd"
		if !plain.MatchString(text) {
			if moves {
				// Where the rest of the script runs is not known.
				return lines
			}
			continue
		}
		if moves {
			to, ok := "", false
			if words[0] == "cd" && len(words) == 2 {
				to, ok = folderOf(folder, words[1])
			}
			if !ok {
				return lines
			}
			folder = to
			continue
		}
		lines = append(lines, line{folder: folder, words: words})
	}
	return lines
}
