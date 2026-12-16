// Command alamino-app is the desktop app: the window and the engine in one
// program. The command-line program is cmd/alamino. Both use the same packages
// and the same database.
package main

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/mika-rafie/alamino/frontend"
	"github.com/mika-rafie/alamino/internal/buildinfo"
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

	if err := openWindow(log); err != nil {
		log.Error("the app stopped", "error", err.Error())
		return err
	}
	return nil
}

func openWindow(log *slog.Logger) error {
	assets, err := frontend.Assets()
	if err != nil {
		return err
	}
	app, err := desktop.New(desktop.Options{Assets: assets, Log: log})
	if err != nil {
		return err
	}
	log.Info("the app started", "version", buildinfo.String())
	return app.Run()
}
