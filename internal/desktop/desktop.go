// Package desktop builds the app's window: the Wails application, the calls
// bound to it and the policy its pages are served with.
//
// It is the only package that imports Wails. The CLI must build without cgo,
// so nothing the CLI uses may import this package.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strconv"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/mika-rafie/alamino/internal/bridge"
	"github.com/mika-rafie/alamino/internal/core"
)

// instanceID names the running app so a second launch finds the first.
const instanceID = "io.github.mika-rafie.alamino.app"

// ChangedEvent is the event the page is sent when something it shows may
// have changed, by this program or by the alamino command. It carries
// nothing: the page reads again what it shows. frontend/src/core.ts listens
// for this name.
const ChangedEvent = "alamino:changed"

// CheckEvent is the event the page is sent for each step of a check of a
// recipe the window started, carrying a bridge.CheckStep, so the page shows
// each command as it runs. frontend/src/core.ts listens for this name.
const CheckEvent = "alamino:check"

// SetupEvent is the event the page is sent for each step of a setup of the
// quality tools the window started, carrying a bridge.SetupStep, and
// MeasureEvent for each step of a measurement the window started, carrying
// a bridge.MeasureStep. frontend/src/core.ts listens for these names.
const (
	SetupEvent   = "alamino:setup"
	MeasureEvent = "alamino:measure"
)

// OpenEvent is the event the page is sent for each step of an opening of a
// pull request the window started, or of an update of a card from its base,
// carrying a bridge.OpenStep.
// frontend/src/core.ts listens for this name.
const OpenEvent = "alamino:open"

// Options are what a program gives to get the window.
type Options struct {
	// Assets is the built frontend, with index.html at its root.
	Assets fs.FS
	// Log receives the app's own messages and what the window reports.
	Log *slog.Logger
	// OpenURL replaces the system browser. The app leaves it nil, and the
	// window check sets it so a check never opens a browser.
	OpenURL func(address string) error
	// ManyAtOnce lets this program run while another one is open. The app
	// leaves it false: its engine must run once. The window check sets it, so
	// a check is never mistaken for a second launch of an open app, which
	// would end it at once and report nothing.
	ManyAtOnce bool
	// RawMessage receives messages a page posts outside the bound calls. The
	// app leaves it nil, which drops them. The window check uses it to read
	// what its probe saw.
	RawMessage func(message string)
	// Ended is called once the app has shut down, just before the process
	// ends. On macOS quitting ends the process and Run never returns, so
	// whatever a program must do last, such as leaving with a status of its
	// own, is done here and not after Run.
	Ended func()
	// OpenCore opens what the window shows and changes. It is called once
	// this program is known to be the only app running, so a second launch,
	// which only brings the first window forward, never opens the database.
	// The app owns the core from then on: it tells the page when the
	// database changes, and closes the core when it shuts down. When it
	// returns an error, the window shows it in place of its screens. A nil
	// OpenCore leaves the window without data.
	OpenCore func() (*core.Core, error)
}

// App is the running desktop app: the Wails application and its one window.
type App struct {
	app    *application.App
	window *application.WebviewWindow
	core   *core.Core
	log    *slog.Logger
	// stopWatching ends the watch of the database and waits for it.
	stopWatching func()
	closeOnce    sync.Once
}

// Run shows the window and returns when the app quits. On macOS it does not
// return: quitting ends the process there, after Options.Ended.
func (a *App) Run() error {
	a.watch()
	return a.app.Run()
}

// watch tells the page each time the database changes, until the app shuts
// down.
func (a *App) watch() {
	if a.core == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	a.stopWatching = func() {
		cancel()
		<-ended
	}
	go func() {
		defer close(ended)
		err := a.core.WatchChanges(ctx, func() { a.app.Event.Emit(ChangedEvent) })
		if err != nil {
			a.log.Error("the window no longer sees changes made by the alamino command", "error", err.Error())
		}
	}()
}

// shutDown stops the watch of the database and closes the core, once, when
// the app is about to end. Closing the core stops a check, a setup of the
// tools or a measurement the window started, and waits until it has ended
// and its working tree is gone, as stopping the command does.
func (a *App) shutDown() {
	a.closeOnce.Do(func() {
		if a.stopWatching != nil {
			a.stopWatching()
		}
		if a.core != nil {
			if err := a.core.Close(); err != nil {
				a.log.Error("the database did not close", "error", err.Error())
			}
		}
	})
}

// chooseFolder asks the person for the folder of a checkout, over the window,
// and returns "" when they close the dialog without choosing one.
func (a *App) chooseFolder() (string, error) {
	dialog := a.app.Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		CanCreateDirectories(false).
		SetTitle("Choose the checkout of a project").
		SetMessage("Choose a folder of your checkout of a repository on GitHub. alamino only reads it.").
		SetButtonText("Register")
	if a.window != nil {
		dialog.AttachToWindow(a.window)
	}
	return dialog.PromptForSingleSelection()
}

// Quit closes the window and ends Run.
func (a *App) Quit() { a.app.Quit() }

// RunInPage runs a script in the window's page once the page can talk to the
// Go side. Call it before Run. It is the window check's way in, and the app
// itself never uses it.
func (a *App) RunInPage(script string) {
	a.window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		// Not on the goroutine that delivers the event: running a script waits
		// for the window's own thread.
		go a.window.ExecJS(script)
	})
}

// The colour the window is filled with until the stylesheet loads. They are
// the --color-background values of frontend/src/styles/tokens.css, so the
// window does not flash another colour when it opens. A test keeps them equal.
const (
	lightBackground = "#fafaf9"
	darkBackground  = "#18181b"
)

// New builds the app with its one window.
func New(opts Options) (*App, error) {
	if opts.Assets == nil {
		return nil, errors.New("the window needs the built frontend")
	}
	if err := checkSandbox(); err != nil {
		return nil, err
	}
	log := opts.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}

	desktop := &App{log: log}

	options := application.Options{
		Name:        "alamino",
		Description: "Track my work and optimise my tools with the role pipeline",
		Logger:      log,
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(opts.Assets),
			Middleware: withSecurityHeaders,
			// One log line per file the page loads says nothing worth keeping.
			DisableLogging: true,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		// The database is closed here and not after Run, which does not
		// return on macOS.
		OnShutdown:   desktop.shutDown,
		PostShutdown: opts.Ended,
	}
	if !opts.ManyAtOnce {
		// The engine runs inside the app, so two apps would run the same work
		// twice. A second launch brings the first window forward and exits.
		options.SingleInstance = &application.SingleInstanceOptions{
			UniqueID: instanceID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if desktop.window != nil {
					desktop.window.Restore()
					desktop.window.Focus()
				}
			},
		}
	}
	if opts.RawMessage != nil {
		options.RawMessageHandler = func(_ application.Window, message string, _ *application.OriginInfo) {
			opts.RawMessage(message)
		}
	}

	// A second launch ends inside application.New, so nothing below it runs
	// twice at once.
	desktop.app = application.New(options)

	var unavailable error
	if opts.OpenCore != nil {
		desktop.core, unavailable = opts.OpenCore()
	}
	openURL := opts.OpenURL
	if openURL == nil {
		openURL = func(address string) error { return desktop.app.Browser.OpenURL(address) }
	}
	service := bridge.New(bridge.Options{
		OpenURL: openURL, ChooseFolder: desktop.chooseFolder, Log: log, Core: desktop.core, Unavailable: unavailable,
		Checking:  func(step bridge.CheckStep) { desktop.app.Event.Emit(CheckEvent, step) },
		SettingUp: func(step bridge.SetupStep) { desktop.app.Event.Emit(SetupEvent, step) },
		Measuring: func(step bridge.MeasureStep) { desktop.app.Event.Emit(MeasureEvent, step) },
		Opening:   func(step bridge.OpenStep) { desktop.app.Event.Emit(OpenEvent, step) },
	})
	desktop.app.RegisterService(application.NewService(service))

	background := lightBackground
	if desktop.app.Env.IsDarkMode() {
		background = darkBackground
	}
	red, green, blue, err := parseColour(background)
	if err != nil {
		desktop.shutDown()
		return nil, err
	}
	desktop.window = desktop.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "alamino",
		Width:            1280,
		Height:           800,
		MinWidth:         480,
		MinHeight:        360,
		BackgroundColour: application.NewRGB(red, green, blue),
		URL:              "/",
	})
	// One line per page load. It tells a window that never loaded its
	// interface from one that did, and the build's try step waits for it.
	desktop.window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		log.Info("the window is ready")
	})
	return desktop, nil
}

// parseColour reads a colour written as #rrggbb.
func parseColour(colour string) (red, green, blue uint8, err error) {
	if len(colour) != 7 || colour[0] != '#' {
		return 0, 0, 0, fmt.Errorf("the colour %q is not written as #rrggbb", colour)
	}
	value, err := strconv.ParseUint(colour[1:], 16, 24)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("the colour %q is not written as #rrggbb", colour)
	}
	return uint8(value >> 16), uint8(value >> 8), uint8(value), nil
}
