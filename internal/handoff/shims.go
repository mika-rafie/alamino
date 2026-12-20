package handoff

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/shim"
)

// Helper is a helper command the role files name, and the arguments of the
// alamino program that answer it.
type Helper struct {
	Name string
	Args []string
}

// Helpers are the helper commands a role runs, under the names its role
// files give them.
var Helpers = []Helper{
	{Name: "ready_for_next.sh", Args: []string{"handoff", "ready"}},
	{Name: "done_with_current.sh", Args: []string{"handoff", "done"}},
	{Name: "swarm_handoff.sh", Args: []string{"handoff", "send"}},
	{Name: "merge_and_process.sh", Args: []string{"handoff", "merge"}},
	{Name: "pack_dashboard_request.sh", Args: []string{"handoff", "request"}},
	{Name: "swarm_tool.sh", Args: []string{"handoff", "tool"}},
}

// WriteShims writes the helper commands into the helpers folder of a home,
// each a POSIX shell script of the name a role file gives it that runs the
// alamino program at program with the home set, and returns the folder. A
// role runner puts the folder first on the PATH of a role.
//
// They are written again each time, so they call the program that wrote
// them. A shell runs them by their .sh names, so on Windows a role needs a
// POSIX shell, the one Git for Windows carries, as its agent's shell.
func WriteShims(home *paths.Paths, program string) (string, error) {
	if !filepath.IsAbs(program) {
		return "", fmt.Errorf("the alamino program is given whole, and %q is not", program)
	}
	dir := home.HelpersDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("make the folder of the helper commands: %w", err)
	}
	for _, h := range Helpers {
		if err := shim.Write(filepath.Join(dir, h.Name), script(h, home.Root(), program)); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// script is the script of one helper command.
func script(h Helper, home, program string) string {
	return shim.Header(h.Name+", a helper command of a role, answered by the alamino program.") +
		shim.Export("ALAMINO_HOME", shim.Path(home)) +
		"exec " + shim.Quote(shim.Path(program)) + " " + strings.Join(h.Args, " ") + ` "$@"` + "\n"
}
