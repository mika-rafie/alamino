// Command windowcheck opens the real window on the real interface and checks,
// from inside the page, that the window has the least it needs.
//
// It serves the built frontend with the app's own policy, adds on purpose the
// things the policy must refuse (inline scripts and styles, frames, another
// origin, links that leave the app), and reads back what happened to each.
// It also draws, with the app's own Markdown component, a text from outside
// that tries each of those ways in, and reads back that none was taken. It
// never opens a browser and never reaches another machine.
//
// The build makes it twice. The second build (the windowcheck_open tag) serves
// the same interface without the policy, and there every check that depends on
// the policy must fail. A check that passed both times would be reading its
// own expectations and not the window, on that system's webview at least.
//
// Run it with make windowcheck, which also builds the folder -page names: the
// Markdown of the check (frontend/src/test/windowcheck.tsx), served beside the
// page at /windowcheck/ and never part of the app. It needs a display: on
// Linux without one, run it under xvfb-run.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	"github.com/mika-rafie/alamino/frontend"
	"github.com/mika-rafie/alamino/internal/buildinfo"
	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/desktop"
	"github.com/mika-rafie/alamino/internal/paths"
)

//go:embed probe.js
var probeScript string

// inlineScript is written into index.html on purpose. The policy must stop it.
const inlineScript = `<script>document.documentElement.setAttribute("data-windowcheck-inline", "ran");</script>`

const (
	expectedTextPlaceholder   = "__EXPECTED_TEXT__"
	policyEnforcedPlaceholder = "__POLICY_ENFORCED__"

	messagePrefix = "windowcheck:"
	openedAddress = "https://windowcheck.invalid/opened?from=link"
	// refusedOrigin is the origin of the request, the image and the form the
	// probe sends elsewhere, whose violations its own checks look for. Nothing
	// else the window check puts in the page may reach it, or it would raise
	// the violation those checks wait for in their place.
	refusedOrigin = "http://127.0.0.1:9"
	timeLimit     = 90 * time.Second

	// checkPageFolder is where the files of -page are served, beside the page.
	checkPageFolder = "windowcheck"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("windowcheck", flag.ContinueOnError)
	flags.SetOutput(stderr)
	page := flags.String("page", "", "the folder of the Markdown the check draws, which make windowcheck builds")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *page == "" {
		fmt.Fprintln(stderr, "windowcheck: -page names no folder: run make windowcheck, which builds it")
		return 2
	}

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
	assets, err = withCheckPage(assets, os.DirFS(*page))
	if err != nil {
		fmt.Fprintln(stderr, "windowcheck:", err)
		return 2
	}

	// The window reads its screens from a home of its own that holds
	// nothing, so a check never reads or changes the data of a person.
	home, err := os.MkdirTemp("", "alamino-windowcheck-")
	if err != nil {
		fmt.Fprintln(stderr, "windowcheck:", err)
		return 2
	}
	removeHome := func() { os.RemoveAll(home) }
	defer removeHome()

	observed := &observations{}
	end := &ending{}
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
		// On macOS quitting ends the process with status 0 and Run never
		// returns, which would report a failed check as a passed one.
		Ended: func() {
			removeHome()
			os.Exit(end.status(stderr))
		},
		OpenCore: func() (*core.Core, error) { return core.Open(paths.WithRoot(home)) },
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
			case "stage":
				var stage string
				if err := json.Unmarshal(posted.Data, &stage); err == nil {
					observed.reachStage(stage)
				}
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

	probe, err := probeFor("Version "+buildinfo.CurrentVersion(), desktop.PolicyEnforced)
	if err != nil {
		fmt.Fprintln(stderr, "windowcheck:", err)
		return 2
	}
	app.RunInPage(probe)

	go func() {
		var result outcome
		select {
		case result = <-done:
		case <-time.After(timeLimit):
			result.err = fmt.Errorf("the window did not answer within %s; the probe last began %s", timeLimit, observed.lastStage())
		}
		code := 1
		if result.err != nil {
			fmt.Fprintln(stderr, "windowcheck:", result.err)
		} else if report(stdout, checks(*result.seen, observed), desktop.PolicyEnforced) {
			code = 0
		} else {
			fmt.Fprint(stdout, whatWasSeen(*result.seen, observed))
		}
		end.judge(code)
		app.Quit()
	}()

	if err := app.Run(); err != nil {
		fmt.Fprintln(stderr, "windowcheck:", err)
		return 2
	}
	return end.status(stderr)
}

// ending is the status the program leaves with. Until the check has judged
// the window it is a failure, so a window that closes early never passes.
type ending struct {
	mu     sync.Mutex
	judged bool
	code   int
}

func (e *ending) judge(code int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.judged, e.code = true, code
}

func (e *ending) status(stderr io.Writer) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.judged {
		fmt.Fprintln(stderr, "windowcheck: the window closed before the check ended")
		return 1
	}
	return e.code
}

type outcome struct {
	seen *seenByProbe
	err  error
}

// probeFor returns probe.js with its two placeholders filled in.
func probeFor(expectedText string, policyEnforced bool) (string, error) {
	text, err := json.Marshal(expectedText)
	if err != nil {
		return "", err
	}
	probe := probeScript
	for placeholder, value := range map[string]string{
		expectedTextPlaceholder:   string(text),
		policyEnforcedPlaceholder: fmt.Sprint(policyEnforced),
	} {
		if strings.Count(probe, placeholder) != 1 {
			return "", fmt.Errorf("probe.js must hold %s exactly once", placeholder)
		}
		probe = strings.Replace(probe, placeholder, value, 1)
	}
	return probe, nil
}

// copied returns every file of a folder, each under prefix.
func copied(into fstest.MapFS, from fs.FS, prefix string) error {
	return fs.WalkDir(from, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := fs.ReadFile(from, name)
		if err != nil {
			return err
		}
		into[path.Join(prefix, name)] = &fstest.MapFile{Data: data, Mode: 0o444}
		return nil
	})
}

// withCheckPage returns the built frontend with the files of the check's own
// page served beside it, under /windowcheck/, where the probe imports them.
// The page itself is left as it is.
func withCheckPage(assets, page fs.FS) (fs.FS, error) {
	changed := fstest.MapFS{}
	if err := copied(changed, assets, "."); err != nil {
		return nil, err
	}
	if _, found := changed[checkPageFolder]; found {
		return nil, fmt.Errorf("the built frontend already has a %s file", checkPageFolder)
	}
	for name := range changed {
		if strings.HasPrefix(name, checkPageFolder+"/") {
			return nil, fmt.Errorf("the built frontend already has a %s folder", checkPageFolder)
		}
	}
	if err := copied(changed, page, checkPageFolder); err != nil {
		return nil, fmt.Errorf("read the check's page: %w", err)
	}
	if _, found := changed[checkPageFolder+"/markdown.js"]; !found {
		return nil, errors.New("the check's page has no markdown.js: run make windowcheck, which builds it")
	}
	return changed, nil
}

// withInlineScript returns the built frontend with one inline script added to
// index.html.
func withInlineScript(assets fs.FS) (fs.FS, error) {
	changed := fstest.MapFS{}
	if err := copied(changed, assets, "."); err != nil {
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
	DataFrameLoaded          bool `json:"dataFrameLoaded"`
	BlobFrameLoaded          bool `json:"blobFrameLoaded"`
	ScriptInAnInlineFrameRan bool `json:"scriptInAnInlineFrameRan"`
	ObjectLoaded             bool `json:"objectLoaded"`

	FetchToAnotherOrigin string `json:"fetchToAnotherOrigin"`

	// What the app's Markdown component drew from a hostile text.
	MarkdownDrawn          bool     `json:"markdownDrawn"`
	MarkdownOutside        []string `json:"markdownOutside"`
	MarkdownShowsItsMarkup bool     `json:"markdownShowsItsMarkup"`
	MarkdownRan            bool     `json:"markdownRan"`
	MarkdownStyled         bool     `json:"markdownStyled"`
	MarkdownLoaded         []string `json:"markdownLoaded"`
	MarkdownViolations     []string `json:"markdownViolations"`
	MarkdownAskedToOpen    []string `json:"markdownAskedToOpen"`
	MarkdownOpenable       []string `json:"markdownOpenable"`
	// What the lines of that text that run did when the page put them in as markup.
	MarkupRan    bool `json:"markupRan"`
	MarkupStyled bool `json:"markupStyled"`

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
	stage                  string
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

// reachStage records the part of its work the probe has begun, so a window
// that stops answering says where.
func (o *observations) reachStage(stage string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.stage = stage
}

func (o *observations) lastStage() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stage == "" {
		return "nothing"
	}
	return fmt.Sprintf("%q", o.stage)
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

// check is one thing the window must hold to.
type check struct {
	name   string
	passed bool
	detail string
	// needsPolicy marks a check that can pass only because the window is
	// served with its policy. In the build without the policy it must fail.
	needsPolicy bool
}

// holds tells whether a check came out the way this build must see it: passed
// with the policy, and failed without it when the policy is what it rests on.
func (c check) holds(policyEnforced bool) bool {
	if policyEnforced || !c.needsPolicy {
		return c.passed
	}
	return !c.passed
}

func checks(seen seenByProbe, observed *observations) []check {
	observed.mu.Lock()
	defer observed.mu.Unlock()

	own := ownViolations(observed.violationsBeforeProbe)
	blocked := func(name string, happened bool) check {
		return check{name: name, passed: !happened, needsPolicy: true}
	}
	violation := func(name, directive, blockedPrefix string) check {
		return check{
			name:        name,
			passed:      seen.violated(directive, blockedPrefix),
			detail:      fmt.Sprintf("no %s violation was raised", directive),
			needsPolicy: true,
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
		blocked("a frame of a data: address does not load", seen.DataFrameLoaded),
		blocked("a frame of a blob: address does not load", seen.BlobFrameLoaded),
		blocked("a script in an inline frame does not run", seen.ScriptInAnInlineFrameRan),
		blocked("an object does not load", seen.ObjectLoaded),
		violation("a request to another origin is refused", "connect-src", refusedOrigin),
		violation("an image from another origin is refused", "img-src", refusedOrigin),
		violation("a form posted to another origin is refused", "form-action", refusedOrigin),
		{
			name:   "an https link opens in the system browser, and no other link opens anything",
			passed: slices.Equal(observed.opened, []string{openedAddress}),
			detail: fmt.Sprintf("the window asked to open %q", observed.opened),
		},
		{
			name:   "Markdown from outside is drawn with only the elements and attributes of Markdown.tsx",
			passed: seen.MarkdownDrawn && len(seen.MarkdownOutside) == 0,
			detail: fmt.Sprintf("drawn: %v; outside the allow list: %q", seen.MarkdownDrawn, seen.MarkdownOutside),
		},
		{
			name:   "Markdown from outside runs nothing and applies no style of its own",
			passed: !seen.MarkdownRan && !seen.MarkdownStyled,
			detail: fmt.Sprintf("something in it ran: %v; its style was applied: %v", seen.MarkdownRan, seen.MarkdownStyled),
		},
		{
			name:   "Markdown from outside loads nothing and raises no violation",
			passed: len(seen.MarkdownLoaded) == 0 && len(seen.MarkdownViolations) == 0,
			detail: fmt.Sprintf("it loaded %q and raised %q", seen.MarkdownLoaded, seen.MarkdownViolations),
		},
		{
			name: "Markdown from outside shows its markup as text, and its links ask to open only its https addresses",
			passed: seen.MarkdownShowsItsMarkup && len(seen.MarkdownOpenable) > 0 &&
				slices.Equal(seen.MarkdownAskedToOpen, seen.MarkdownOpenable),
			detail: fmt.Sprintf("its markup is shown as text: %v; it asked to open %q, want %q",
				seen.MarkdownShowsItsMarkup, seen.MarkdownAskedToOpen, seen.MarkdownOpenable),
		},
		blocked("the lines of that text that run, put in the page as markup, run nothing and apply no style", seen.MarkupRan || seen.MarkupStyled),
		{
			name:   "the window is still on the app at the end",
			passed: seen.StartAddress != "" && seen.EndAddress == seen.StartAddress,
			detail: fmt.Sprintf("it started at %q and ended at %q", seen.StartAddress, seen.EndAddress),
		},
		{
			name:        "the interface reports violations to the app log",
			passed:      observed.violationsDuringProbe > 0 && observed.violationsDuringProbe >= len(seen.Violations),
			detail:      fmt.Sprintf("the page saw %d and the log got %d", len(seen.Violations), observed.violationsDuringProbe),
			needsPolicy: true,
		},
	}
}

// report prints one line per check and tells whether every check came out the
// way this build must see it.
//
// With the policy, every check must pass. Without it, the checks that rest on
// the policy must fail, and the others must still pass.
func report(out io.Writer, results []check, policyEnforced bool) bool {
	if !policyEnforced {
		fmt.Fprintln(out, "This build serves the interface without its policy.")
		fmt.Fprintln(out, "A check that rests on the policy must fail here, or it proves nothing.")
		fmt.Fprintln(out)
	}
	allHold, resting := true, 0
	for _, result := range results {
		name := result.name
		if !policyEnforced && result.needsPolicy {
			resting++
			name = "fails without the policy: " + name
		}
		if result.holds(policyEnforced) {
			fmt.Fprintln(out, "ok    "+name)
			continue
		}
		allHold = false
		if !policyEnforced && result.needsPolicy {
			fmt.Fprintln(out, "FAIL  passes without the policy too: "+result.name)
			continue
		}
		fmt.Fprintln(out, "FAIL  "+name)
		if result.detail != "" {
			fmt.Fprintln(out, "      "+result.detail)
		}
	}
	switch {
	case allHold && policyEnforced:
		fmt.Fprintf(out, "\nwindowcheck: all %d checks passed\n", len(results))
	case allHold:
		fmt.Fprintf(out, "\nwindowcheck: without the policy, the %d checks that rest on it fail and the other %d pass\n", resting, len(results)-resting)
	case policyEnforced:
		fmt.Fprintln(out, "\nwindowcheck: the window does not hold")
	default:
		fmt.Fprintln(out, "\nwindowcheck: the check cannot tell this window from one served with its policy")
	}
	return allHold
}

// whatWasSeen is printed after a failed report. Only macOS is ever checked by
// hand, so on the other systems this is all there is to read a failure from.
func whatWasSeen(seen seenByProbe, observed *observations) string {
	observed.mu.Lock()
	defer observed.mu.Unlock()

	var out strings.Builder
	fmt.Fprintf(&out, "\nthe page reported %d violations:\n", len(seen.Violations))
	for _, violation := range seen.Violations {
		fmt.Fprintf(&out, "      %s %q\n", violation.Directive, violation.Blocked)
	}
	fmt.Fprintf(&out, "the log got %d before the probe and %d during it\n", len(observed.violationsBeforeProbe), observed.violationsDuringProbe)
	for _, violation := range observed.violationsBeforeProbe {
		fmt.Fprintf(&out, "      before the probe: %s %q\n", violation.directive, violation.blocked)
	}
	fmt.Fprintf(&out, "the request to another origin %s\n", seen.FetchToAnotherOrigin)
	return out.String()
}
