// Command alamino-app is the desktop app: the window and the engine in one
// program. The command-line program is cmd/alamino. Both use the same packages
// and the same database.
package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"

	"github.com/mika-rafie/alamino/frontend"
	"github.com/mika-rafie/alamino/internal/agent"
	"github.com/mika-rafie/alamino/internal/buildinfo"
	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/desktop"
	"github.com/mika-rafie/alamino/internal/logstore"
	"github.com/mika-rafie/alamino/internal/paths"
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
	if err := runApp(); err != nil {
		fmt.Fprintln(os.Stderr, "alamino-app:", err)
		return 1
	}
	return 0
}

func runApp() error {
	home, err := paths.New()
	if err != nil {
		return err
	}
	if err := home.EnsureDirs(); err != nil {
		return err
	}
	logFile, err := logstore.Open(home.AppLog(), logstore.ProgramLogPolicy())
	if err != nil {
		return err
	}
	defer logFile.Close()
	log := slog.New(slog.NewTextHandler(logFile, nil))
	// What the agents and the shell environment say goes to the app's log,
	// never to a terminal.
	agent.SetLogger(log)
	shellenv.SetLogger(log)

	if err := openWindow(home, log); err != nil {
		log.Error("the app stopped", "error", err.Error())
		return err
	}
	return nil
}

func openWindow(home *paths.Paths, log *slog.Logger) error {
	assets, err := frontend.Assets()
	if err != nil {
		return err
	}
	app, err := desktop.New(desktop.Options{
		Assets: assets,
		Log:    log,
		// A database the app cannot open, such as one a newer alamino
		// wrote, does not stop the window: the window says why in place of
		// its screens, where a person sees it.
		OpenCore: func() (*core.Core, error) {
			data, err := core.Open(home)
			if err != nil {
				log.Error("the data of alamino could not be opened", "error", err.Error())
				return nil, fmt.Errorf("alamino could not open its data: %w", err)
			}
			startCards(data, log)
			return data, nil
		},
	})
	if err != nil {
		return err
	}
	log.Info("the app started", "version", buildinfo.String())
	return app.Run()
}

// startCards runs the roles of the started tasks while the app is open. It
// is called once this program is known to be the only app running, and the
// core stops the run when it closes. A command-line program that runs them
// already goes on, and the app takes over once it ends.
func startCards(c *core.Core, log *slog.Logger) {
	program, err := cliProgram()
	if err != nil {
		log.Error("the roles of the started tasks do not run", "error", err.Error())
		return
	}
	c.StartCards(core.CardOptions{
		Program: program,
		Problem: cardProblem(log),
		Swept: func(swept core.Swept) {
			log.Info("swept the cards that ended", "removed", swept.Ended, "stopped", swept.Stopped, "left", swept.Left, "unowned", swept.Unowned)
		},
	}, func(err error) {
		log.Error("the roles of the started tasks stopped running", "error", err.Error())
	})
}

// cardProblem logs what went wrong with a card, and what went wrong with
// the run of the cards as a whole, which the core tells as the card 0: the
// read of the pull requests in review, or the sweep of the cards that
// ended.
func cardProblem(log *slog.Logger) func(card int64, err error) {
	return func(card int64, err error) {
		if card == 0 {
			log.Error("the run of the cards could not read the pull requests in review or sweep the cards that ended", "error", err.Error())
			return
		}
		log.Error("a card could not go on", "card", card, "error", err.Error())
	}
}

// cliProgram is the alamino command-line program, which every release puts
// beside the app. The helper commands of a role call it.
func cliProgram() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	name := "alamino"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	program := filepath.Join(filepath.Dir(self), name)
	if _, err := os.Stat(program); err != nil {
		return "", fmt.Errorf("the alamino program is not beside the app: %w", err)
	}
	return program, nil
}
