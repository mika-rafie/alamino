// Command alamino is the command-line program: a console program with no
// window, built without cgo. The desktop app is cmd/alamino-app. Both use the
// same packages and the same database.
package main

import (
	"fmt"
	"os"

	"github.com/mika-rafie/alamino/internal/cli"
	"github.com/mika-rafie/alamino/internal/shellenv"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	// On Windows a command that must be stoppable is started through this
	// same program, in a console of its own. That call is answered here,
	// before anything else reads the arguments.
	if handled, exitCode, err := shellenv.RunWindowsCooperativeCommandHelper(args); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		return exitCode
	}
	return cli.Run(args, os.Stdout, os.Stderr)
}
