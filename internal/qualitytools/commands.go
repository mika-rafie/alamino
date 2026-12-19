package qualitytools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mika-rafie/alamino/internal/shim"
)

// notSetUp is what a command of a tool prints on a home whose tools are not
// set up, and the code it ends with, the one a shell gives a command it
// does not find.
const (
	notSetUp     = "alamino: the quality tools are not set up. Set them up with alamino tools setup, or from Quality in the app."
	notSetUpCode = 127
)

// WriteCommands writes a command named after each tool into the commands
// folder of the home, and returns the folder. A role runner puts it on the
// PATH of a role, so a role runs a tool by its name.
//
// Each is a POSIX shell script that runs the tool as a measurement of the
// app runs it: with the interpreter of the tools' environment, through
// run.py, with Offline in its environment, from the folder it is started
// in. On a home whose tools are not set up it says so and runs nothing.
//
// They are written again each time, so they follow the home and the tools
// the program carries. A shell runs them, so on Windows a role needs a POSIX
// shell, the one Git for Windows carries, as its agent's shell.
func (e Environment) WriteCommands() (string, error) {
	dir := e.home.ToolsCommands()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("make the folder of the tools' commands: %w", err)
	}
	for _, tool := range Tools {
		if err := shim.Write(filepath.Join(dir, tool.Name), e.command(tool.Name)); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// command is the script of one tool.
func (e Environment) command(tool string) string {
	python := shim.Quote(shim.Path(e.python()))
	run := shim.Quote(shim.Path(filepath.Join(e.home.ToolsSource(), "run.py")))
	var b strings.Builder
	b.WriteString(shim.Header(tool + ", a quality tool, run as a measurement of the app runs it."))
	fmt.Fprintf(&b, "if [ ! -f %s ] || [ ! -f %s ]; then\n  echo %s >&2\n  exit %d\nfi\n", python, run, shim.Quote(notSetUp), notSetUpCode)
	for _, variable := range e.Offline() {
		name, value, _ := strings.Cut(variable, "=")
		b.WriteString(shim.Export(name, value))
	}
	fmt.Fprintf(&b, "exec %s -I %s %s \"$@\"\n", python, run, tool)
	return b.String()
}
