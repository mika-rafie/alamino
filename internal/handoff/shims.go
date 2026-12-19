package handoff

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mika-rafie/alamino/internal/atomicfile"
	"github.com/mika-rafie/alamino/internal/paths"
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
		if err := writeFile(filepath.Join(dir, h.Name), shim(h, home.Root(), program)); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// shim is the script of one helper command.
func shim(h Helper, home, program string) string {
	return "#!/bin/sh\n" +
		"# Written by alamino: " + h.Name + ", a helper command of a role, answered by the alamino program.\n" +
		"ALAMINO_HOME=" + shellQuote(shellPath(home)) + "\n" +
		"export ALAMINO_HOME\n" +
		"exec " + shellQuote(shellPath(program)) + " " + strings.Join(h.Args, " ") + ` "$@"` + "\n"
}

// shellPath writes a path as the shell of Git for Windows reads it, with
// forward slashes, which the programs of Windows read too.
func shellPath(path string) string {
	if runtime.GOOS == "windows" {
		return filepath.ToSlash(path)
	}
	return path
}

// shellQuote writes a text as one word of a POSIX shell, read as written.
func shellQuote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// writeFile writes a script whole, readable and runnable by its owner only:
// next to its place first, then moved over it, so a role never runs half of
// one.
func writeFile(path, text string) error {
	next := path + ".next"
	if err := os.WriteFile(next, []byte(text), 0o700); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := os.Chmod(next, 0o700); err != nil {
		os.Remove(next)
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := atomicfile.Replace(next, path); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	return nil
}
