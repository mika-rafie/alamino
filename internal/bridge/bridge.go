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
	"slices"
	"strings"
	"sync"

	"github.com/mika-rafie/alamino/internal/buildinfo"
	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/title"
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
	// ChooseFolder asks the person for a folder in the system's folder
	// dialog, and returns "" when they close it without choosing one. The
	// folder of a project to register comes only from here, so the page never
	// sends a path.
	ChooseFolder func() (string, error)
	// Log receives what the window reports. A nil Log discards it.
	Log *slog.Logger
	// Core is what the window shows and changes. It is nil when it could not
	// be opened, and Unavailable then says why.
	Core *core.Core
	// Unavailable is why the core could not be opened. Every call that needs
	// the core returns it, so the window shows it in place of a screen.
	Unavailable error
	// Checking is told each step of a check the window started, as it
	// happens, and sends it on to the page. A nil Checking drops them.
	Checking func(CheckStep)
	// SettingUp is told each step of a setup of the tools the window
	// started, and Measuring each step of a measurement the window started,
	// as they happen, and each sends them on to the page. A nil one drops
	// them.
	SettingUp func(SetupStep)
	Measuring func(MeasureStep)
	// Opening is told each step of an opening of a pull request the window
	// started, as it happens, and sends it on to the page. A nil Opening
	// drops them.
	Opening func(OpenStep)
}

// What a step of a check is.
const (
	// CheckStarted is told once the working tree is ready, before the first
	// command, with the commit it holds and the log the commands print to.
	CheckStarted = "started"
	// CheckRunning is told as a command starts.
	CheckRunning = "running"
	// CheckRan is told as a command ends, or as it is known that it will not
	// run.
	CheckRan = "ran"
	// CheckEnded is told once a check that started has ended and its working
	// tree is gone, with why nothing was kept when nothing was.
	CheckEnded = "ended"
)

// CheckStep is one step of a check the window started, told to the page as
// it happens, so the page shows each command as it runs. Nothing a command
// printed is in it: that stays in the log of the check.
type CheckStep struct {
	// Project is the project whose recipe is checked, as the page named it.
	Project string `json:"project"`
	// Kind is CheckStarted, CheckRunning, CheckRan or CheckEnded.
	Kind string `json:"kind"`
	// Commit is the commit the working tree holds, told when the check
	// started.
	Commit string `json:"commit"`
	// Log is the file the commands print to, told when the check started.
	Log string `json:"log"`
	// Index is the place of the command in the order the commands run,
	// counted from 0. A command is told running, then ran, at one index.
	Index int `json:"index"`
	// Command is the command that is running or ran, and nil for the other
	// steps.
	Command *setup.Command `json:"command"`
	// Error is why the check kept nothing, told when it ended, and empty
	// when its outcome was kept.
	Error string `json:"error"`
}

// What a step of a setup of the tools or of a measurement is: the words of a
// check, told the same way.
const (
	// StepStarted is told once nothing else uses the tools, before the
	// first step, with the log the setup or the measurement prints to, and
	// for a measurement the commit its working tree holds.
	StepStarted = CheckStarted
	// StepRunning is told as a step of a setup, a command of the recipe or
	// a run of a tool starts.
	StepRunning = CheckRunning
	// StepRan is told as one ends, or as it is known that it has nothing to
	// do or will not run.
	StepRan = CheckRan
	// StepEnded is told once a setup or a measurement that started has
	// ended, and the working tree of a measurement is gone, with why nothing
	// was kept, or why the setup did not end well, when that is so.
	StepEnded = CheckEnded
)

// SetupStep is one step of a setup of the tools the window started, told to
// the page as it happens. Nothing a program printed is in it: that stays in
// the log of the setup.
type SetupStep struct {
	// Kind is StepStarted, StepRunning, StepRan or StepEnded.
	Kind string `json:"kind"`
	// Log is the file the setup prints to, told when it started.
	Log string `json:"log"`
	// Index is the place of the step in the order the steps run, counted
	// from 0. A step is told running, then ran, at one index.
	Index int `json:"index"`
	// Step is the step that is running or ran, and nil for the other kinds.
	Step *qualitytools.Step `json:"step"`
	// Error is why the setup did not end well, told when it ended, and
	// empty when it did.
	Error string `json:"error"`
}

// MeasureStep is one step of a measurement the window started, told to the
// page as it happens: a command of the recipe, then a run of each tool.
// Nothing a command or a tool printed is in it: that stays in the log of the
// measurement.
type MeasureStep struct {
	// Project is the project measured, as the page named it.
	Project string `json:"project"`
	// Kind is StepStarted, StepRunning, StepRan or StepEnded.
	Kind string `json:"kind"`
	// Commit is the commit the working tree holds, and Log the file the
	// commands and the tools print to, told when the measurement started.
	Commit string `json:"commit"`
	Log    string `json:"log"`
	// Index is the place of the command or the run in the order they run,
	// the commands first, counted from 0. Each is told running, then ran, at
	// one index.
	Index int `json:"index"`
	// Command is the command of the recipe that is running or ran, and Tool
	// the run of a tool, with the outcome "running" while it runs. Both are
	// nil for the other kinds, and one of them is nil for the others.
	Command *setup.Command `json:"command"`
	Tool    *core.ToolRun  `json:"tool"`
	// Error is why the measurement kept nothing, told when it ended, and
	// empty when it kept its sample.
	Error string `json:"error"`
}

// Service is the set of calls bound to the window.
type Service struct {
	checking     func(CheckStep)
	settingUp    func(SetupStep)
	measuring    func(MeasureStep)
	opening      func(OpenStep)
	openURL      func(address string) error
	chooseFolder func() (string, error)
	// choosing is held while the folder dialog is open, so the page cannot
	// open a second one over it.
	choosing    sync.Mutex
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
	return &Service{
		checking: orDrop(opts.Checking), settingUp: orDrop(opts.SettingUp), measuring: orDrop(opts.Measuring),
		opening: orDrop(opts.Opening),
		openURL: opts.OpenURL, chooseFolder: opts.ChooseFolder, log: log, core: opts.Core, unavailable: unavailable,
	}
}

// orDrop is tell, or a function that drops what it is told when tell is nil.
func orDrop[T any](tell func(T)) func(T) {
	if tell == nil {
		return func(T) {}
	}
	return tell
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

// Project returns the project that goes by a name, with the structure read
// from its repository. It is what alamino project show --json prints.
func (s *Service) Project(ctx context.Context, name string) (core.Project, error) {
	c, err := s.opened()
	if err != nil {
		return core.Project{}, err
	}
	return c.Project(ctx, name)
}

// AddProject asks the person for the folder of a checkout in the system's
// folder dialog, and registers the repository on GitHub it was cloned from, as
// alamino project add does with --name and --mission. An empty name is the
// name of the repository.
//
// The page sends no path: only a folder the person chose in the dialog is
// registered. It returns null when they closed the dialog without choosing.
func (s *Service) AddProject(ctx context.Context, name, mission string) (*core.Project, error) {
	c, err := s.opened()
	if err != nil {
		return nil, err
	}
	if s.chooseFolder == nil {
		return nil, errors.New("this window cannot open the system's folder dialog")
	}
	if !s.choosing.TryLock() {
		return nil, errors.New("the folder dialog is already open")
	}
	folder, err := s.chooseFolder()
	s.choosing.Unlock()
	if err != nil {
		s.log.Error("the folder dialog did not open", "error", err.Error())
		return nil, fmt.Errorf("the folder dialog did not open: %w", err)
	}
	if folder == "" {
		// Closing the dialog is not an error, and null is how the page hears it.
		return nil, nil
	}
	added, err := c.AddProject(ctx, core.NewProject{Path: folder, Name: name, Mission: mission})
	if err != nil {
		return nil, err
	}
	return &added, nil
}

// RefreshProject fetches the default branch of a project into the app's clone
// and reads its structure again, as alamino project refresh does. It reaches
// the project's origin, so it lasts as long as the fetch.
func (s *Service) RefreshProject(ctx context.Context, name string) (core.Project, error) {
	c, err := s.opened()
	if err != nil {
		return core.Project{}, err
	}
	return c.RefreshProject(ctx, name)
}

// SetProjectMission stores the mission of a project, as alamino project set
// --mission does.
func (s *Service) SetProjectMission(ctx context.Context, name, mission string) (core.Project, error) {
	c, err := s.opened()
	if err != nil {
		return core.Project{}, err
	}
	return c.SetProjectMission(ctx, name, mission)
}

// SetProjectTitle stores the pull request title convention of a project, as
// alamino project set --title does with its --prefix. The core checks it.
func (s *Service) SetProjectTitle(ctx context.Context, name string, convention title.Convention) (core.Project, error) {
	c, err := s.opened()
	if err != nil {
		return core.Project{}, err
	}
	return c.SetProjectTitle(ctx, name, convention)
}

// SetProjectPlanPatterns stores the names a plan file goes by in a project, as
// alamino project set --plans does. No pattern is the default names, as
// --default-plans is. The core checks each pattern.
func (s *Service) SetProjectPlanPatterns(ctx context.Context, name string, patterns []string) (core.Project, error) {
	c, err := s.opened()
	if err != nil {
		return core.Project{}, err
	}
	return c.SetProjectPlanPatterns(ctx, name, patterns)
}

// RemoveProject forgets a project and deletes the app's clone of it and its
// tasks, as alamino project remove does. A project with open tasks is removed
// only with withOpenTasks, as with --with-tasks, and the core checks that
// again as it deletes.
func (s *Service) RemoveProject(ctx context.Context, name string, withOpenTasks bool) (core.Removed, error) {
	c, err := s.opened()
	if err != nil {
		return core.Removed{}, err
	}
	return c.RemoveProject(ctx, name, core.Removal{WithOpenTasks: withOpenTasks})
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

// RefreshPlans reads the plan files in the checkout of every project, or of
// the one named, stores what it found in place of what was stored, and
// returns each reading with what it left out. It is what alamino plan list
// --json prints, with --project.
//
// A checkout that cannot be read is the problem of its reading, which holds
// what was read the time before, and not an error.
func (s *Service) RefreshPlans(ctx context.Context, project string) ([]core.PlanReading, error) {
	c, err := s.opened()
	if err != nil {
		return nil, err
	}
	return c.RefreshPlans(ctx, project)
}

// Plans returns the plan files of every project, or of the one named, as they
// were last read, with their items and the tasks made from them. It reads no
// file, so the window can ask it each time the data changes: reading the
// files is RefreshPlans, which writes what it read.
func (s *Service) Plans(ctx context.Context, project string) ([]core.Plan, error) {
	c, err := s.opened()
	if err != nil {
		return nil, err
	}
	return c.Plans(ctx, project)
}

// PlanItem returns an item of a plan inside its plan file, with every control
// of the item. It is what alamino plan show --json prints.
func (s *Service) PlanItem(ctx context.Context, id int64) (core.Plan, error) {
	c, err := s.opened()
	if err != nil {
		return core.Plan{}, err
	}
	return c.PlanItem(ctx, id)
}

// AddTaskFromPlanItem adds a task made from an item of a plan to the backlog
// of its project, as alamino task add --plan-item does. The core refuses it
// when the control of the item is disabled.
func (s *Service) AddTaskFromPlanItem(ctx context.Context, id int64) (core.Task, error) {
	c, err := s.opened()
	if err != nil {
		return core.Task{}, err
	}
	return c.AddTaskFromPlanItem(ctx, id)
}

// CaptureSessions looks at the sessions Claude Code, Codex and Copilot kept in
// the last seven days, and stores the ones that worked in a registered
// project, as alamino session capture does. Of a session, only where it ran,
// when, and the path of its file are stored, never what was said.
//
// The sessions of an agent that cannot be read are a problem of the capture,
// told in its answer, and not an error, so those of the others still count.
func (s *Service) CaptureSessions(ctx context.Context) (core.Capture, error) {
	c, err := s.opened()
	if err != nil {
		return core.Capture{}, err
	}
	return c.CaptureSessions(ctx, 0)
}

// Sessions returns the stored sessions of every project, or of the one named,
// the last active first: as many as alamino session list prints, or every one
// when all is true, as with --all. It is what alamino session list --json
// prints, with --project. It reads no session file, so the window can ask it
// each time the data changes.
func (s *Service) Sessions(ctx context.Context, project string, all bool) (core.SessionList, error) {
	c, err := s.opened()
	if err != nil {
		return core.SessionList{}, err
	}
	query := core.SessionQuery{Project: project, Limit: core.SessionsListed}
	if all {
		query.Limit = 0
	}
	return c.Sessions(ctx, query)
}

// Recipe returns the setup recipe of a project: the one the person left, or
// the proposed one while they changed nothing, with its status and its last
// check. It is what alamino recipe show --json prints.
func (s *Service) Recipe(ctx context.Context, project string) (core.ProjectRecipe, error) {
	c, err := s.opened()
	if err != nil {
		return core.ProjectRecipe{}, err
	}
	return c.Recipe(ctx, project)
}

// ProposedRecipe returns the recipe the program proposes for a project from
// its repository as it was last read, whatever the person made of it since.
// It is what alamino recipe show --proposed --json prints.
func (s *Service) ProposedRecipe(ctx context.Context, project string) (core.ProjectRecipe, error) {
	c, err := s.opened()
	if err != nil {
		return core.ProjectRecipe{}, err
	}
	return c.ProposedRecipe(ctx, project)
}

// RecipeNotice returns what a person is told before they confirm a recipe,
// sentence by sentence: the words alamino recipe confirm prints.
func (s *Service) RecipeNotice() []string {
	return slices.Clone(core.RecipeNotice)
}

// SetRecipeFolder gives a folder of the recipe of a project the commands of
// each step, in place of the ones it had, as alamino recipe set --folder does
// with --install, --test and --lint. A folder the recipe does not have is
// added, and a step with no command is left with none. The core checks each
// command and refuses what cannot be one.
func (s *Service) SetRecipeFolder(ctx context.Context, project, folder string, install, test, lint []string) (core.ProjectRecipe, error) {
	c, err := s.opened()
	if err != nil {
		return core.ProjectRecipe{}, err
	}
	return c.EditRecipe(ctx, project, recipe.Edit{Folder: folder, Steps: map[lang.Step][]string{
		lang.StepInstall: install, lang.StepTest: test, lang.StepLint: lint,
	}})
}

// DropRecipeFolder takes a folder out of the recipe of a project, as alamino
// recipe set --drop-folder does.
func (s *Service) DropRecipeFolder(ctx context.Context, project, folder string) (core.ProjectRecipe, error) {
	c, err := s.opened()
	if err != nil {
		return core.ProjectRecipe{}, err
	}
	return c.EditRecipe(ctx, project, recipe.Edit{DropFolders: []string{folder}})
}

// SetRecipeCopy names the files the recipe of a project copies from the
// person's checkout, in place of the ones named before, as alamino recipe set
// --copy does. The core refuses a pattern, a path out of the repository and a
// file of git itself.
func (s *Service) SetRecipeCopy(ctx context.Context, project string, files []string) (core.ProjectRecipe, error) {
	c, err := s.opened()
	if err != nil {
		return core.ProjectRecipe{}, err
	}
	return c.EditRecipe(ctx, project, recipe.Edit{Copy: files, SetCopy: true})
}

// ResetRecipe forgets the recipe the person left for a project, so that it
// has the proposed one again, as alamino recipe reset does.
func (s *Service) ResetRecipe(ctx context.Context, project string) (core.ProjectRecipe, error) {
	c, err := s.opened()
	if err != nil {
		return core.ProjectRecipe{}, err
	}
	return c.ResetRecipe(ctx, project)
}

// CopyCandidates lists the files git ignores in the checkout of a project,
// which a recipe could copy, as alamino recipe files --json prints them. Only
// their names are read, and nothing is stored.
func (s *Service) CopyCandidates(ctx context.Context, project string) (core.CopyCandidates, error) {
	c, err := s.opened()
	if err != nil {
		return core.CopyCandidates{}, err
	}
	return c.CopyCandidates(ctx, project)
}

// ConfirmRecipe lets the recipe of a project be run as it is, as alamino
// recipe confirm does with a fingerprint. shown is the fingerprint of the
// recipe the page drew, so a recipe that changed since is refused, and the
// core refuses it too when the status disables the confirmation.
func (s *Service) ConfirmRecipe(ctx context.Context, project, shown string) (core.ProjectRecipe, error) {
	c, err := s.opened()
	if err != nil {
		return core.ProjectRecipe{}, err
	}
	return c.ConfirmRecipe(ctx, project, shown)
}

// CheckRecipe tries the confirmed recipe of a project in a fresh working tree
// that is removed afterwards, as alamino recipe check does, and returns the
// recipe with the check it kept. It returns when the check ends, and the page
// is told each step as it happens. The core refuses it when the status
// disables the check: while a check of the project runs in either program,
// and for a recipe not confirmed as it is.
//
// What the commands print goes to the log of the check only, and never to
// the page. The check is stopped by StopCheck or by quitting the app, and
// not by the page going away: the page can be drawn again meanwhile and still
// stop it.
func (s *Service) CheckRecipe(ctx context.Context, project string) (core.ProjectRecipe, error) {
	c, err := s.opened()
	if err != nil {
		return core.ProjectRecipe{}, err
	}
	started := false
	next := 0
	checked, err := c.CheckRecipe(context.WithoutCancel(ctx), project, core.CheckProgress{
		Started: func(commit, log string) {
			started = true
			s.checking(CheckStep{Project: project, Kind: CheckStarted, Commit: commit, Log: log})
		},
		Running: func(command setup.Command) {
			s.checking(CheckStep{Project: project, Kind: CheckRunning, Index: next, Command: &command})
		},
		Ran: func(command setup.Command) {
			s.checking(CheckStep{Project: project, Kind: CheckRan, Index: next, Command: &command})
			next++
		},
	})
	// A check refused before it started is the refusal of the call alone.
	if started {
		ended := CheckStep{Project: project, Kind: CheckEnded}
		if err != nil {
			ended.Error = err.Error()
		}
		s.checking(ended)
	}
	return checked, err
}

// StopCheck stops the check of the recipe of a project that the window
// started, and returns once it has ended and its working tree is gone. A
// stopped check keeps nothing. The core refuses it when the status disables
// it: when no check runs, and for a check of the alamino command, which
// only the command stops.
func (s *Service) StopCheck(ctx context.Context, project string) (core.ProjectRecipe, error) {
	c, err := s.opened()
	if err != nil {
		return core.ProjectRecipe{}, err
	}
	return c.StopCheck(ctx, project)
}

// Tools says where the quality tools stand: the Python they run on, the
// grammars that are there, what a measurement needs that is not, and every
// control. It is what alamino tools status --json prints.
func (s *Service) Tools(ctx context.Context) (core.Tools, error) {
	c, err := s.opened()
	if err != nil {
		return core.Tools{}, err
	}
	return c.Tools(ctx)
}

// ToolsNotice returns what a person is told before a setup of the tools,
// sentence by sentence: the words alamino tools setup prints.
func (s *Service) ToolsNotice() []string {
	return slices.Clone(core.ToolsNotice)
}

// SetUpTools makes what the quality tools need and is not there, as alamino
// tools setup does, and returns where the tools stand once it ends. It is
// the one call that reaches PyPI and the host of the grammars. It returns
// when the setup ends, and the page is told each step as it happens. The
// core refuses it when the status disables the setup: with no Python, with
// nothing missing, and while a setup or a measurement runs in either
// program.
//
// What it runs prints to the log of the setup only, and never to the page.
// It is stopped by StopSetup or by quitting the app, and not by the page
// going away.
func (s *Service) SetUpTools(ctx context.Context) (core.Tools, error) {
	c, err := s.opened()
	if err != nil {
		return core.Tools{}, err
	}
	started := false
	next := 0
	tools, err := c.SetUpTools(context.WithoutCancel(ctx), core.SetupProgress{
		Started: func(log string) {
			started = true
			s.settingUp(SetupStep{Kind: StepStarted, Log: log})
		},
		Running: func(step qualitytools.Step) {
			s.settingUp(SetupStep{Kind: StepRunning, Index: next, Step: &step})
		},
		Ran: func(step qualitytools.Step) {
			s.settingUp(SetupStep{Kind: StepRan, Index: next, Step: &step})
			next++
		},
	})
	// A setup refused before it started is the refusal of the call alone.
	if started {
		ended := SetupStep{Kind: StepEnded}
		if err != nil {
			ended.Error = err.Error()
		}
		s.settingUp(ended)
	}
	return tools, err
}

// StopSetup stops the setup of the tools that the window started, and
// returns once it has ended. What it finished is kept, and the next setup
// does the rest. The core refuses it when the status disables it: when no
// setup runs, and for one the alamino command runs, which only the command
// stops.
func (s *Service) StopSetup(ctx context.Context) (core.Tools, error) {
	c, err := s.opened()
	if err != nil {
		return core.Tools{}, err
	}
	return c.StopSetup(ctx)
}

// Quality says whether a project can be measured now, with every control,
// and returns its last samples, the last measured first. It is what alamino
// quality show --json prints.
func (s *Service) Quality(ctx context.Context, project string) (core.Quality, error) {
	c, err := s.opened()
	if err != nil {
		return core.Quality{}, err
	}
	return c.Quality(ctx, project)
}

// MeasureQuality measures a project at the head of its default branch, as
// alamino quality measure does, with mutator on the files the commit
// changed, and returns the sample it kept. It returns when the measurement
// ends, and the page is told each command and each run of a tool as it
// starts and ends. The core refuses it when the status disables it: without
// the tools, the structure of the project or its confirmed recipe, and
// while a setup or a measurement runs in either program.
//
// What the commands and the tools print goes to the log of the measurement
// only, and never to the page. It is stopped by StopMeasurement or by
// quitting the app, and not by the page going away.
func (s *Service) MeasureQuality(ctx context.Context, project string) (core.Sample, error) {
	c, err := s.opened()
	if err != nil {
		return core.Sample{}, err
	}
	started := false
	next := 0
	sample, err := c.MeasureQuality(context.WithoutCancel(ctx), project, core.MeasureOptions{
		Started: func(commit, log string) {
			started = true
			s.measuring(MeasureStep{Project: project, Kind: StepStarted, Commit: commit, Log: log})
		},
		Running: func(command setup.Command) {
			s.measuring(MeasureStep{Project: project, Kind: StepRunning, Index: next, Command: &command})
		},
		Ran: func(command setup.Command) {
			s.measuring(MeasureStep{Project: project, Kind: StepRan, Index: next, Command: &command})
			next++
		},
		ToolRunning: func(run core.ToolRun) {
			s.measuring(MeasureStep{Project: project, Kind: StepRunning, Index: next, Tool: &run})
		},
		Tool: func(run core.ToolRun) {
			s.measuring(MeasureStep{Project: project, Kind: StepRan, Index: next, Tool: &run})
			next++
		},
	})
	// A measurement refused before it started is the refusal of the call
	// alone.
	if started {
		ended := MeasureStep{Project: project, Kind: StepEnded}
		if err != nil {
			ended.Error = err.Error()
		}
		s.measuring(ended)
	}
	return sample, err
}

// StopMeasurement stops the measurement of a project that the window
// started, and returns once it has ended and its working tree is gone. A
// stopped measurement keeps nothing. The core refuses it when the status
// disables it: when the window does not measure the project, and for a
// measurement the alamino command runs, which only the command stops.
func (s *Service) StopMeasurement(ctx context.Context, project string) (core.Quality, error) {
	c, err := s.opened()
	if err != nil {
		return core.Quality{}, err
	}
	return c.StopMeasurement(ctx, project)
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
