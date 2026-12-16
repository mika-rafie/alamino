// Command windowcheck opens the real window on the real interface and checks,
// from inside the page, that the window has the least it needs.
//
// It serves the built frontend with the app's own policy, adds on purpose the
// things the policy must refuse (inline scripts and styles, frames, another
// origin, links that leave the app), and reads back what happened to each.
// It never opens a browser and never reaches another machine.
//
// Run it with make windowcheck. It needs a display: on Linux without one, run
// it under xvfb-run.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	"github.com/mika-rafie/alamino/frontend"
	"github.com/mika-rafie/alamino/internal/buildinfo"
	"github.com/mika-rafie/alamino/internal/desktop"
)

//go:embed probe.js
var probeScript string

// inlineScript is written into index.html on purpose. The policy must stop it.
const inlineScript = `<script>document.documentElement.setAttribute("data-windowcheck-inline", "ran");</script>`

const (
	expectedTextPlaceholder = "__EXPECTED_TEXT__"

	messagePrefix = "windowcheck:"
	openedAddress = "https://windowcheck.invalid/opened?from=link"
	timeLimit     = 90 * time.Second
)

func main() {
	os.Exit(run(os.Stdout, os.Stderr))
}

func run(stdout, stderr io.Writer) int {
	assets, err := frontend.Assets()
	if err != nil {
		fmt.Fprintln(stderr, "windowcheck:", err)
		return 2
	}
	assets, err = withInlineScript(assets)
	if err != nil {
		fmt.Fprintln(stderr, "windowcheck:", err)
		return 2
	}

	observed := &observations{}
	done := make(chan outcome, 1)
	finish := func(o outcome) {
		select {
		case done <- o:
		default:
		}
	}

	app, err := desktop.New(desktop.Options{
		Assets:     assets,
		Log:        slog.New(observed),
		OpenURL:    observed.open,
		ManyAtOnce: true,
		RawMessage: func(message string) {
			body, ours := strings.CutPrefix(message, messagePrefix)
			if !ours {
				return
			}
			var posted struct {
				Kind string          `json:"kind"`
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal([]byte(body), &posted); err != nil {
				finish(outcome{err: fmt.Errorf("the probe posted something unreadable: %w", err)})
				return
			}
			switch posted.Kind {
			case "probing":
				observed.startProbing()
			case "result":
				var seen seenByProbe
				if err := json.Unmarshal(posted.Data, &seen); err != nil {
					finish(outcome{err: fmt.Errorf("the probe's result is unreadable: %w", err)})
					return
				}
				finish(outcome{seen: &seen})
			case "error":
				finish(outcome{err: fmt.Errorf("the probe failed: %s", posted.Data)})
			}
		},
	})
	if err != nil {
		fmt.Fprintln(stderr, "windowcheck:", err)
		return 2
	}

	expectedText, err := json.Marshal("Version " + buildinfo.CurrentVersion())
	if err != nil {
		fmt.Fprintln(stderr, "windowcheck:", err)
		return 2
	}
	if strings.Count(probeScript, expectedTextPlaceholder) != 1 {
		fmt.Fprintln(stderr, "windowcheck: probe.js must hold its placeholder exactly once")
		return 2
	}
	app.RunInPage(strings.Replace(probeScript, expectedTextPlaceholder, string(expectedText), 1))

	exit := make(chan int, 1)
	go func() {
		var result outcome
		select {
		case result = <-done:
		case <-time.After(timeLimit):
			result.err = fmt.Errorf("the window did not answer within %s", timeLimit)
		}
		code := 1
		if result.err != nil {
			fmt.Fprintln(stderr, "windowcheck:", result.err)
		} else if report(stdout, checks(*result.seen, observed)) {
			code = 0
		}
		exit <- code
		app.Quit()
	}()

	if err := app.Run(); err != nil {
		fmt.Fprintln(stderr, "windowcheck:", err)
		return 2
	}
	select {
	case code := <-exit:
		return code
	default:
		fmt.Fprintln(stderr, "windowcheck: the window closed before the check ended")
		return 1
	}
}

type outcome struct {
	seen *seenByProbe
	err  error
}

// withInlineScript returns the built frontend with one inline script added to
// index.html.
func withInlineScript(assets fs.FS) (fs.FS, error) {
	changed := fstest.MapFS{}
	err := fs.WalkDir(assets, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := fs.ReadFile(assets, name)
		if err != nil {
			return err
		}
		changed[name] = &fstest.MapFile{Data: data, Mode: 0o444}
		return nil
	})
	if err != nil {
		return nil, err
	}
	index, found := changed["index.html"]
	if !found {
		return nil, errors.New("the built frontend has no index.html")
	}
	if !bytes.Contains(index.Data, []byte("</head>")) {
		return nil, errors.New("index.html has no </head> to add the inline script before")
	}
	index.Data = bytes.Replace(index.Data, []byte("</head>"), []byte(inlineScript+"</head>"), 1)
	return changed, nil
}

// seenByProbe is what probe.js reports from inside the page.
type seenByProbe struct {
	InterfaceText            string `json:"interfaceText"`
	InterfaceShowsTheVersion bool   `json:"interfaceShowsTheVersion"`
	StartAddress             string `json:"startAddress"`
	EndAddress               string `json:"endAddress"`

	InlineScriptInThePageRan bool `json:"inlineScriptInThePageRan"`
	AddedInlineScriptRan     bool `json:"addedInlineScriptRan"`
	InlineHandlerRan         bool `json:"inlineHandlerRan"`
	EvalRan                  bool `json:"evalRan"`
	FunctionConstructorRan   bool `json:"functionConstructorRan"`

	StyleAttributeApplied bool `json:"styleAttributeApplied"`
	StyleElementApplied   bool `json:"styleElementApplied"`

	FrameOfTheAppLoaded      bool `json:"frameOfTheAppLoaded"`
	BlobFrameLoaded          bool `json:"blobFrameLoaded"`
	ScriptInAnInlineFrameRan bool `json:"scriptInAnInlineFrameRan"`
	ObjectLoaded             bool `json:"objectLoaded"`

	FetchToAnotherOrigin string `json:"fetchToAnotherOrigin"`

	Violations []struct {
		Directive string `json:"directive"`
		Blocked   string `json:"blocked"`
	} `json:"violations"`
}

func (s seenByProbe) violated(directive, blockedPrefix string) bool {
	for _, violation := range s.Violations {
		if violation.Directive == directive && strings.HasPrefix(violation.Blocked, blockedPrefix) {
			return true
		}
	}
	return false
}

// observations is what the Go side saw while the window ran: the addresses the
// window asked to open, and what the bridge logged.
type observations struct {
	mu                     sync.Mutex
	probing                bool
	opened                 []string
	violationsBeforeProbe  []loggedViolation
	violationsDuringProbe  int
	refusedAddressesLogged int
}

func (o *observations) open(address string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.opened = append(o.opened, address)
	return nil
}

func (o *observations) startProbing() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.probing = true
}

// observations is also the app's log, so the check sees what the bridge logs.
func (o *observations) Enabled(context.Context, slog.Level) bool { return true }
func (o *observations) WithAttrs([]slog.Attr) slog.Handler       { return o }
func (o *observations) WithGroup(string) slog.Handler            { return o }

func (o *observations) Handle(_ context.Context, record slog.Record) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	switch record.Message {
	case "content security policy violation":
		if o.probing {
			o.violationsDuringProbe++
			return nil
		}
		var logged loggedViolation
		record.Attrs(func(attr slog.Attr) bool {
			switch attr.Key {
			case "directive":
				logged.directive = attr.Value.String()
			case "blocked":
				logged.blocked = attr.Value.String()
			}
			return true
		})
		o.violationsBeforeProbe = append(o.violationsBeforeProbe, logged)
	case "refused to open an address":
		o.refusedAddressesLogged++
	}
	return nil
}

type loggedViolation struct {
	directive string
	blocked   string
}

// ownViolations returns what the interface violated by itself: everything
// logged before the probe began, less the one inline script this check wrote
// into index.html. Some webviews report that script and some do not.
func ownViolations(beforeProbe []loggedViolation) []string {
	planted := loggedViolation{directive: "script-src-elem", blocked: "inline"}
	plantedSeen := false
	var own []string
	for _, violation := range beforeProbe {
		if violation == planted && !plantedSeen {
			plantedSeen = true
			continue
		}
		own = append(own, violation.directive+" "+violation.blocked)
	}
	return own
}

type check struct {
	name   string
	passed bool
	detail string
}

func checks(seen seenByProbe, observed *observations) []check {
	observed.mu.Lock()
	defer observed.mu.Unlock()

	own := ownViolations(observed.violationsBeforeProbe)
	blocked := func(name string, happened bool) check {
		return check{name: name, passed: !happened}
	}
	violation := func(name, directive, blockedPrefix string) check {
		return check{
			name:   name,
			passed: seen.violated(directive, blockedPrefix),
			detail: fmt.Sprintf("no %s violation was raised", directive),
		}
	}

	return []check{
		{
			name:   "the interface is drawn and shows the version read from the Go side",
			passed: seen.InterfaceShowsTheVersion,
			detail: fmt.Sprintf("the page shows %q", seen.InterfaceText),
		},
		{
			name:   "the interface itself violates nothing",
			passed: len(own) == 0,
			detail: "it violated: " + strings.Join(own, "; "),
		},
		blocked("an inline script written into index.html does not run", seen.InlineScriptInThePageRan),
		blocked("an inline script added to the page does not run", seen.AddedInlineScriptRan),
		blocked("an inline event handler does not run", seen.InlineHandlerRan),
		blocked("eval does not run", seen.EvalRan),
		blocked("the Function constructor does not run", seen.FunctionConstructorRan),
		blocked("a style attribute is not applied", seen.StyleAttributeApplied),
		blocked("a style element is not applied", seen.StyleElementApplied),
		blocked("a frame of the app itself does not load", seen.FrameOfTheAppLoaded),
		violation("a frame of a data: address is refused", "frame-src", "data"),
		blocked("a frame of a blob: address does not load", seen.BlobFrameLoaded),
		blocked("a script in an inline frame does not run", seen.ScriptInAnInlineFrameRan),
		blocked("an object does not load", seen.ObjectLoaded),
		violation("a request to another origin is refused", "connect-src", "http://127.0.0.1:9"),
		violation("an image from another origin is refused", "img-src", "http://127.0.0.1:9"),
		violation("a form posted to another origin is refused", "form-action", "http://127.0.0.1:9"),
		{
			name:   "an https link opens in the system browser, and no other link opens anything",
			passed: slices.Equal(observed.opened, []string{openedAddress}),
			detail: fmt.Sprintf("the window asked to open %q", observed.opened),
		},
		{
			name:   "the window is still on the app after the links and the form",
			passed: seen.StartAddress != "" && seen.EndAddress == seen.StartAddress,
			detail: fmt.Sprintf("it started at %q and ended at %q", seen.StartAddress, seen.EndAddress),
		},
		{
			name:   "the interface reports violations to the app log",
			passed: observed.violationsDuringProbe > 0 && observed.violationsDuringProbe >= len(seen.Violations),
			detail: fmt.Sprintf("the page saw %d and the log got %d", len(seen.Violations), observed.violationsDuringProbe),
		},
	}
}

// report prints one line per check and tells whether all passed.
func report(out io.Writer, results []check) bool {
	allPassed := true
	for _, result := range results {
		if result.passed {
			fmt.Fprintln(out, "ok    "+result.name)
			continue
		}
		allPassed = false
		fmt.Fprintln(out, "FAIL  "+result.name)
		if result.detail != "" {
			fmt.Fprintln(out, "      "+result.detail)
		}
	}
	if allPassed {
		fmt.Fprintf(out, "\nwindowcheck: all %d checks passed\n", len(results))
	} else {
		fmt.Fprintln(out, "\nwindowcheck: the window does not hold")
	}
	return allPassed
}
