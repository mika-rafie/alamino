package qualitytools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/shellenv"
)

// The oldest Python the tools run on, which their pyproject.toml asks for.
const (
	minimumMajor = 3
	minimumMinor = 11
)

// MinimumPython is the oldest Python the tools run on, as it is written to a
// person.
var MinimumPython = fmt.Sprintf("Python %d.%d", minimumMajor, minimumMinor)

// PythonVariable names the interpreter to use, when it is set, in the place
// of the ones looked for on the PATH.
const PythonVariable = "ALAMINO_PYTHON"

// Python is an interpreter found on the machine.
type Python struct {
	// Path is the interpreter as Python reports it, a whole path.
	Path string `json:"path"`
	// Version is its version, such as 3.12.4.
	Version string `json:"version"`
}

// ErrNoPython is the error of FindPython when no interpreter is recent enough.
var ErrNoPython = errors.New("no Python recent enough was found")

// candidate is a command that may start an interpreter.
type candidate struct {
	name string
	args []string
}

// candidates are the commands tried, the most precise first. On Windows the
// launcher py is asked for its latest Python 3.
func candidates() []candidate {
	if runtime.GOOS == "windows" {
		return []candidate{{"py", []string{"-3"}}, {"python", nil}, {"python3", nil}}
	}
	list := []candidate{}
	for minor := 14; minor >= minimumMinor; minor-- {
		list = append(list, candidate{fmt.Sprintf("python3.%d", minor), nil})
	}
	return append(list, candidate{"python3", nil}, candidate{"python", nil})
}

// probeTimeout bounds one look at an interpreter.
const probeTimeout = 20 * time.Second

// probe is what an interpreter is asked: its version and where it is.
const probe = "import sys; print('%d.%d.%d' % sys.version_info[:3]); print(sys.executable)"

// FindPython returns the first interpreter that is recent enough: the one
// PythonVariable names when it is set, or else the first of candidates on
// the PATH. When none is, the error wraps ErrNoPython and says what was
// found, such as "python3 is Python 3.7.13".
func FindPython(ctx context.Context) (Python, error) {
	list := candidates()
	if named := os.Getenv(PythonVariable); named != "" {
		list = []candidate{{named, nil}}
	}
	var found []string
	for _, c := range list {
		if _, err := exec.LookPath(c.name); err != nil {
			continue
		}
		py, err := ask(ctx, c)
		if err != nil {
			if ctx.Err() != nil {
				return Python{}, ctx.Err()
			}
			continue
		}
		if recentEnough(py.Version) {
			return py, nil
		}
		found = append(found, fmt.Sprintf("%s is Python %s", c.name, py.Version))
	}
	why := fmt.Sprintf("%s or later was not found", MinimumPython)
	if named := os.Getenv(PythonVariable); named != "" {
		why = fmt.Sprintf("%s or later was not found at %s, which %s names", MinimumPython, named, PythonVariable)
	}
	if len(found) > 0 {
		why += " (" + strings.Join(found, ", ") + ")"
	}
	return Python{}, fmt.Errorf("%w: %s", ErrNoPython, why)
}

// ask runs an interpreter to learn its version and its whole path.
func ask(ctx context.Context, c candidate) (Python, error) {
	limited, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	args := append(append([]string{}, c.args...), "-I", "-c", probe)
	cmd := exec.CommandContext(limited, c.name, args...)
	cmd.Stdin = nil
	shellenv.ConfigureShellCommand(cmd)
	out, err := shellenv.OutputShellCommand(cmd)
	if err != nil {
		return Python{}, err
	}
	lines := strings.Split(strings.TrimSpace(string(bytes.ReplaceAll(out, []byte("\r\n"), []byte("\n")))), "\n")
	if len(lines) != 2 || lines[1] == "" {
		return Python{}, fmt.Errorf("%s did not answer as Python does", c.name)
	}
	return Python{Version: strings.TrimSpace(lines[0]), Path: strings.TrimSpace(lines[1])}, nil
}

// recentEnough reports whether a version such as 3.12.4 is the minimum or
// later.
func recentEnough(version string) bool {
	parts := strings.Split(version, ".")
	if len(parts) < 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return major > minimumMajor || (major == minimumMajor && minor >= minimumMinor)
}
