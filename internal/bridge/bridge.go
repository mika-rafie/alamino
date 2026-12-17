// Package bridge is everything the window can ask of the Go side.
//
// Every exported method of Service can be called by the window's script, so a
// method is added only when a screen uses it, and the list is pinned by a test.
// The frontend reaches these methods through one module, frontend/src/core.ts,
// and no screen calls a binding directly.
//
// Whatever arrives here from the window is data: it is checked, bounded and
// never used as markup or as a command.
//
// What the window shows comes from internal/core, the functions the alamino
// command calls, and a method here passes on what they return. No method
// decides a state, a lane or whether something can be done.
package bridge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/mika-rafie/alamino/internal/buildinfo"
	"github.com/mika-rafie/alamino/internal/core"
)

// About is what the window shows about the running program. Commit and Date
// are empty in a build that was not told them.
type About struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// Violation is one content security policy violation the window observed.
type Violation struct {
	Directive   string `json:"directive"`
	BlockedURI  string `json:"blockedURI"`
	SourceFile  string `json:"sourceFile"`
	Line        int    `json:"line"`
	Disposition string `json:"disposition"`
}

// Options are the things a Service needs from the program that owns it.
type Options struct {
	// OpenURL opens an address in the system browser.
	OpenURL func(address string) error
	// Log receives what the window reports. A nil Log discards it.
	Log *slog.Logger
	// Core is what the window shows and changes. It is nil when it could not
	// be opened, and Unavailable then says why.
	Core *core.Core
	// Unavailable is why the core could not be opened. Every call that needs
	// the core returns it, so the window shows it in place of a screen.
	Unavailable error
}

// Service is the set of calls bound to the window.
type Service struct {
	openURL     func(address string) error
	log         *slog.Logger
	core        *core.Core
	unavailable error
}

// New returns the service bound to the window.
func New(opts Options) *Service {
	log := opts.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	unavailable := opts.Unavailable
	if opts.Core == nil && unavailable == nil {
		unavailable = errors.New("this window was opened without the data of alamino")
	}
	return &Service{openURL: opts.OpenURL, log: log, core: opts.Core, unavailable: unavailable}
}

// opened is the core, or why there is none.
func (s *Service) opened() (*core.Core, error) {
	if s.core == nil {
		return nil, s.unavailable
	}
	return s.core, nil
}

// Board returns the board of every project: its lanes with their tasks, each
// with its status and every control, then the work agents did in it. It is
// what alamino status --json prints.
func (s *Service) Board(ctx context.Context) (core.Board, error) {
	c, err := s.opened()
	if err != nil {
		return core.Board{}, err
	}
	return c.Board(ctx, "")
}

// Projects returns every registered project, as alamino project list --json
// prints them.
func (s *Service) Projects(ctx context.Context) ([]core.Project, error) {
	c, err := s.opened()
	if err != nil {
		return nil, err
	}
	return c.Projects(ctx)
}

// Tasks returns the open tasks of every project, or of the one named, the
// oldest first, and after them the closed ones when closed is true. It is
// what alamino task list --json prints, with --project and --all.
func (s *Service) Tasks(ctx context.Context, project string, closed bool) ([]core.Task, error) {
	c, err := s.opened()
	if err != nil {
		return nil, err
	}
	return c.Tasks(ctx, core.TaskQuery{Project: project, Closed: closed})
}

// Task returns the task with a number, with its status and every control. It
// is what alamino task show --json prints.
func (s *Service) Task(ctx context.Context, id int64) (core.Task, error) {
	c, err := s.opened()
	if err != nil {
		return core.Task{}, err
	}
	return c.Task(ctx, id)
}

// AddTask adds a task to the backlog of the project named, as alamino task add
// does with --project and --body. The core checks the text and refuses what it
// does not take.
func (s *Service) AddTask(ctx context.Context, project, title, body string) (core.Task, error) {
	c, err := s.opened()
	if err != nil {
		return core.Task{}, err
	}
	return c.AddTask(ctx, core.NewTask{Project: project, Title: title, Body: body})
}

// MarkTaskDone closes a task as done, as alamino task done does. The core
// refuses it when the status of the task has the control disabled.
func (s *Service) MarkTaskDone(ctx context.Context, id int64) (core.Task, error) {
	c, err := s.opened()
	if err != nil {
		return core.Task{}, err
	}
	return c.MarkTaskDone(ctx, id)
}

// DropTask closes a task that will not be done, as alamino task drop does. The
// core refuses it when the status of the task has the control disabled.
func (s *Service) DropTask(ctx context.Context, id int64) (core.Task, error) {
	c, err := s.opened()
	if err != nil {
		return core.Task{}, err
	}
	return c.DropTask(ctx, id)
}

// About returns the version of the running program.
func (s *Service) About() About {
	return About{
		Version: buildinfo.CurrentVersion(),
		Commit:  known(buildinfo.Commit),
		Date:    known(buildinfo.Date),
	}
}

// known turns the placeholder of a build that was not told a value into an
// empty text, so the window has one way to see "not known".
func known(value string) string {
	if value == "unknown" {
		return ""
	}
	return value
}

// maxAddressLength bounds an address the window asks to open. Browsers refuse
// longer ones, and nothing the app links to comes close.
const maxAddressLength = 2048

// OpenExternal opens an https address in the system browser, so the window
// itself never leaves the app. Any other kind of address is refused, because
// the text of a link can come from outside (a pull request, a comment) and the
// system would open a file or start a program for other schemes.
func (s *Service) OpenExternal(address string) error {
	checked, err := externalAddress(address)
	if err != nil {
		s.log.Warn("refused to open an address", "reason", err.Error())
		return err
	}
	if s.openURL == nil {
		return errors.New("this program cannot open the system browser")
	}
	if err := s.openURL(checked); err != nil {
		s.log.Error("the system browser did not open", "error", err.Error())
		return fmt.Errorf("open the system browser: %w", err)
	}
	return nil
}

func externalAddress(address string) (string, error) {
	if len(address) > maxAddressLength {
		return "", errors.New("the address is too long to open")
	}
	if strings.ContainsFunc(address, isControl) {
		return "", errors.New("the address holds control characters")
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return "", errors.New("the address is not a valid URL")
	}
	if parsed.Scheme != "https" {
		return "", errors.New("only https addresses are opened")
	}
	if parsed.Hostname() == "" {
		return "", errors.New("the address has no host")
	}
	if parsed.User != nil {
		return "", errors.New("an address that carries a login is not opened")
	}
	return parsed.String(), nil
}

func isControl(r rune) bool {
	return r < 0x20 || r == 0x7f
}

// maxReportedText bounds each text field of a violation report.
const maxReportedText = 300

// ReportViolation records a content security policy violation in the app log.
// A violation means a bug in the window or markup that should not be there,
// and without this record nobody would see it.
func (s *Service) ReportViolation(v Violation) {
	s.log.Warn("content security policy violation",
		"directive", bounded(v.Directive),
		"blocked", bounded(v.BlockedURI),
		"source", bounded(v.SourceFile),
		"line", v.Line,
		"disposition", bounded(v.Disposition),
	)
}

// bounded makes a text from the window safe to keep on one log line.
func bounded(text string) string {
	text = strings.Map(func(r rune) rune {
		if isControl(r) {
			return ' '
		}
		return r
	}, text)
	if len(text) <= maxReportedText {
		return text
	}
	cut := maxReportedText
	for cut > 0 && !isRuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "..."
}

func isRuneStart(b byte) bool {
	return b&0xC0 != 0x80
}
