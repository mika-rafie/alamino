// Package status derives where a task stands and what can be done with it,
// what can be done with an item of a plan, where the setup recipe of a
// project stands, where the quality tools stand, and whether a project can be
// measured.
//
// A status is never stored. It is worked out from the records the app keeps,
// so it cannot drift from them. The status of a started task, with its lane
// among the roles of its pack and its line of steps, is in card.go. The window and the alamino command both show
// what Of, OfPlanItem, OfRecipe, OfTools and OfMeasurement return, and the core
// refuses an action
// whose control they disabled, so the screen, the command and the guard all
// follow one rule.
package status

import (
	"fmt"
	"strings"
)

// State is where a task stands.
type State string

const (
	// Backlog is a task a person typed and has not closed.
	Backlog State = "backlog"
	// Done is a task a person closed as done.
	Done State = "done"
	// Dropped is a task a person gave up.
	Dropped State = "dropped"
)

// Lane is a column of the board: the backlog, done, or the lane of a role of
// a pack, which RoleLane names.
type Lane string

const (
	BacklogLane Lane = "backlog"
	DoneLane    Lane = "done"
	// NoLane is the lane of a task that is not on the board.
	NoLane Lane = ""
)

// LaneInfo is a lane and the name it is shown under.
type LaneInfo struct {
	ID    Lane   `json:"id"`
	Label string `json:"label"`
	// Pack is the pack of the role the lane is of, and empty for the
	// backlog and for done.
	Pack string `json:"pack"`
}

// Action is something a person can do with a task.
type Action string

const (
	// Start starts a task with a pack: it becomes a card that goes down the
	// roles of the pack.
	Start Action = "start"
	// Answer answers the question a role of a started task asked.
	Answer Action = "answer"
	// Retry runs again the step of a started task that failed: the
	// preparation of its worktree, or the turn of a role.
	Retry Action = "retry"
	// MarkDone closes a task as done.
	MarkDone Action = "done"
	// Drop closes a task that will not be done.
	Drop Action = "drop"
)

// AddToBacklog makes a task from an item of a plan.
const AddToBacklog Action = "add"

// Control is one action on one thing: enabled, or disabled with the reason.
type Control struct {
	Action Action `json:"action"`
	// Label is what the control is called on a button.
	Label   string `json:"label"`
	Enabled bool   `json:"enabled"`
	// Reason is a sentence on why the control is disabled. It is empty when
	// the control is enabled.
	Reason string `json:"reason"`
}

// Closing is how a person closed a task.
type Closing string

const (
	// NotClosed is the closing of an open task.
	NotClosed     Closing = ""
	ClosedDone    Closing = "done"
	ClosedDropped Closing = "dropped"
)

// Facts is what the app has recorded about a task. Nothing else decides its
// status.
type Facts struct {
	Closed Closing
	// Start is what starting the task with a pack needs, for a task that
	// has no card.
	Start StartFacts
	// Card is what is recorded of the card of the task, and nil for a task
	// that was not started.
	Card *CardFacts
}

// StartFacts is what starting a task with a pack needs.
type StartFacts struct {
	// Pack is the pack asked for, and PackCarried says this program carries
	// it.
	Pack        string
	PackCarried bool
	// Surveyed says the structure of the project was read, which the
	// article a role is given is written from.
	Surveyed bool
	// DefaultBranchKnown says the default branch of the project's origin is
	// known, which a card starts from.
	DefaultBranchKnown bool
	// RecipeConfirmed says a person confirmed the recipe of the project as
	// it is, which makes the worktree of a card ready.
	RecipeConfirmed bool
}

// Status is where a task stands and what can be done with it.
type Status struct {
	State State `json:"state"`
	// Label is what the state is called.
	Label string `json:"label"`
	// Lane is the lane of the board the task is in, or NoLane.
	Lane Lane `json:"lane"`
	// Controls is every action there is, in the same order for every task,
	// each enabled or disabled with its reason.
	Controls []Control `json:"controls"`
	// Steps is the line of steps of the card of a started task that is
	// open, in order, and empty for any other task.
	Steps []Step `json:"steps"`
	// Waits is what about the task waits on the person, and empty when
	// nothing does.
	Waits []Wait `json:"waits"`
}

// actions is every action, in the order the controls are shown.
var actions = []struct {
	action Action
	label  string
}{
	{Start, "Start"},
	{Answer, "Answer"},
	{Retry, "Retry"},
	{MarkDone, "Done"},
	{Drop, "Drop"},
}

// ofTask derives where a task stands from its closing alone, and every
// control. Of adds what the card of a started task says.
func ofTask(f Facts) Status {
	switch f.Closed {
	case ClosedDone:
		return closed(Done, "Done", DoneLane, "This task is already done.")
	case ClosedDropped:
		return closed(Dropped, "Dropped", NoLane, "This task was dropped.")
	default:
		return Status{State: Backlog, Label: "Backlog", Lane: BacklogLane, Controls: openControls(f)}
	}
}

// StartWithoutRecipe is why a task of a project whose recipe is not
// confirmed cannot start.
const StartWithoutRecipe = "A project without a confirmed recipe cannot be measured and cannot start a card."

// openControls returns every control of an open task.
//
// A task starts once, with a pack this program carries, in a project whose
// structure was read, whose default branch is known and whose recipe a
// person confirmed, since the worktree of its card is made ready with the
// recipe's commands. A started task is closed only when nothing of its card
// holds it open (closeBlocked).
func openControls(f Facts) []Control {
	list := controls("")
	disable := func(action Action, reason string) {
		for i := range list {
			if list[i].Action == action {
				list[i].Enabled, list[i].Reason = false, reason
			}
		}
	}
	if card := f.Card; card != nil {
		disable(Start, fmt.Sprintf("This task was started with the %s pack.", card.Pack))
		if len(card.Questions) == 0 {
			disable(Answer, "No role of this task waits for an answer.")
		}
		switch failed, _ := card.failedStep(); {
		case failed == "":
			disable(Retry, "No step of this task failed.")
		case card.Run.Running != NotRunning:
			disable(Retry, "A turn of this task is running.")
		}
		if why := card.closeBlocked(); why != "" {
			disable(MarkDone, why)
			disable(Drop, why)
		}
		return list
	}
	disable(Answer, "This task was not started, so no role asked anything.")
	disable(Retry, "This task was not started, so no step of it failed.")
	switch s := f.Start; {
	case !s.Surveyed:
		disable(Start, "The structure of this project was not read: refresh the project first.")
	case !s.DefaultBranchKnown:
		disable(Start, "The default branch of this project is not known: refresh the project first.")
	case !s.RecipeConfirmed:
		disable(Start, StartWithoutRecipe)
	case !s.PackCarried:
		disable(Start, fmt.Sprintf("This program does not carry the pack %q.", s.Pack))
	}
	return list
}

// closeRules are why a task with a card cannot be closed, in the order the
// first that holds is given. Each reads only the facts of the card. They are
// one rule: a task with a card cannot be closed until the cleanup of a
// dropped card exists, and each entry says what closing would leave behind.
var closeRules = []struct {
	holds  func(CardFacts) bool
	reason string
}{
	{
		holds:  func(c CardFacts) bool { return c.Run.Running != NotRunning },
		reason: "A turn of this task is running, and closing the task would leave the turn with no card.",
	},
	{
		// Every card owns its worktree and the turns of its roles until
		// the cleanup of a card exists.
		holds:  func(CardFacts) bool { return true },
		reason: "A started task cannot be closed yet, because its worktree and the turns of its roles would be left with no owner.",
	},
}

// closeBlocked is why the task of a card cannot be closed, the first of
// closeRules that holds, and empty when none does.
func (c CardFacts) closeBlocked() string {
	for _, rule := range closeRules {
		if rule.holds(c) {
			return rule.reason
		}
	}
	return ""
}

// closed is the status of a task nothing more can be done with.
func closed(state State, label string, lane Lane, reason string) Status {
	return Status{State: state, Label: label, Lane: lane, Controls: controls(reason)}
}

// controls returns every control, all enabled, or all disabled for one
// reason.
func controls(reason string) []Control {
	list := make([]Control, len(actions))
	for i, a := range actions {
		list[i] = Control{Action: a.action, Label: a.label, Enabled: reason == "", Reason: reason}
	}
	return list
}

// Control returns the control of an action. The second result is false for
// an action this package does not know.
func (s Status) Control(action Action) (Control, bool) {
	for _, c := range s.Controls {
		if c.Action == action {
			return c, true
		}
	}
	return Control{}, false
}

// Enabled returns the controls a person can use now.
func (s Status) Enabled() []Control {
	enabled := []Control{}
	for _, c := range s.Controls {
		if c.Enabled {
			enabled = append(enabled, c)
		}
	}
	return enabled
}

// PlanItemFacts is what the app has recorded about an item of a plan.
type PlanItemFacts struct {
	// Gone says the item is no longer in its plan file.
	Gone bool
	// OpenTask is the number of an open task that was made from the item, or
	// 0 when there is none.
	OpenTask int64
}

// OfPlanItem returns what can be done with an item of a plan: every control,
// in the same order for every item, each enabled or disabled with its reason.
//
// An item becomes a task once at a time. While a task made from it is open,
// a second one would be the same work written twice.
func OfPlanItem(f PlanItemFacts) []Control {
	add := Control{Action: AddToBacklog, Label: "Add to backlog", Enabled: true}
	switch {
	case f.Gone:
		add.Enabled, add.Reason = false, "This item is no longer in the plan file."
	case f.OpenTask != 0:
		add.Enabled, add.Reason = false, fmt.Sprintf("Task %d was made from this item and is still open.", f.OpenTask)
	}
	return []Control{add}
}

// What a person can do with the setup recipe of a project.
const (
	// ConfirmRecipe says the recipe may be run as it is.
	ConfirmRecipe Action = "confirm"
	// CheckRecipe tries the recipe in a fresh working tree.
	CheckRecipe Action = "check"
	// StopCheck stops the check of the recipe that this program runs.
	StopCheck Action = "stop"
)

// RecipeState is where the setup recipe of a project stands.
type RecipeState string

const (
	// RecipeUnconfirmed is a recipe nobody confirmed as it is now. Nothing
	// of it is run.
	RecipeUnconfirmed RecipeState = "unconfirmed"
	// RecipeConfirmed is a recipe a person read and confirmed, and that
	// nobody changed since.
	RecipeConfirmed RecipeState = "confirmed"
)

// Checking says whether a check of the recipe of a project is running now,
// and which program runs it. One check of a project runs at a time, in
// either program.
type Checking string

const (
	// NotChecking is a recipe no program is checking.
	NotChecking Checking = ""
	// CheckingHere is a recipe this program is checking, so this program can
	// stop the check.
	CheckingHere Checking = "here"
	// CheckingElsewhere is a recipe another program is checking: the alamino
	// command in a terminal, or the app.
	CheckingElsewhere Checking = "elsewhere"
)

// RecipeFacts is what the app has recorded about the recipe of a project,
// and whether a check of it runs now.
type RecipeFacts struct {
	// Confirmed says a person confirmed the recipe as it is now.
	Confirmed bool
	// Empty says the recipe has no command and no file to copy.
	Empty bool
	// Checking says whether a check of the recipe runs now, and where. It is
	// seen from the lock a running check holds, and never stored.
	Checking Checking
}

// RecipeStatus is where a recipe stands and what can be done with it.
type RecipeStatus struct {
	State RecipeState `json:"state"`
	// Label is what the state is called.
	Label string `json:"label"`
	// Checking says whether a check of the recipe runs now, and where.
	Checking Checking `json:"checking"`
	// Controls is every action there is, in the same order for every
	// recipe, each enabled or disabled with its reason.
	Controls []Control `json:"controls"`
}

// OfRecipe derives where the setup recipe of a project stands.
//
// The commands of a recipe are run by a shell, and its files can hold
// secrets. So a recipe is run only as a person confirmed it, and a change
// to it asks for the confirmation again.
//
// One check of a project runs at a time, because each makes its working
// tree in the same place. A check is stopped by the program that runs it,
// the only one that holds what it started.
func OfRecipe(f RecipeFacts) RecipeStatus {
	confirm := Control{Action: ConfirmRecipe, Label: "Confirm", Enabled: true}
	check := Control{Action: CheckRecipe, Label: "Check", Enabled: true}
	stop := Control{Action: StopCheck, Label: "Stop the check", Enabled: true}
	status := RecipeStatus{State: RecipeUnconfirmed, Label: "Not confirmed", Checking: f.Checking}
	switch {
	case f.Checking == CheckingHere:
		check.Enabled, check.Reason = false, "A check of this recipe is running. One check runs at a time."
	case f.Checking == CheckingElsewhere:
		check.Enabled, check.Reason = false, "A check of this recipe is running in another alamino program. One check runs at a time."
	case !f.Confirmed:
		check.Enabled, check.Reason = false, "This recipe is not confirmed. A shell runs its commands, so you read them and confirm them first."
	case f.Empty:
		check.Enabled, check.Reason = false, "This recipe has no command to run and no file to copy."
	}
	switch f.Checking {
	case NotChecking:
		stop.Enabled, stop.Reason = false, "No check of this recipe is running."
	case CheckingElsewhere:
		stop.Enabled, stop.Reason = false, "The check of this recipe runs in another alamino program, and only that program can stop it."
	}
	if f.Confirmed {
		status.State, status.Label = RecipeConfirmed, "Confirmed"
		confirm.Enabled, confirm.Reason = false, "This recipe is confirmed as it is."
	}
	status.Controls = []Control{confirm, check, stop}
	return status
}

// Control returns the control of an action on a recipe. The second result is
// false for an action a recipe does not have.
func (s RecipeStatus) Control(action Action) (Control, bool) {
	for _, c := range s.Controls {
		if c.Action == action {
			return c, true
		}
	}
	return Control{}, false
}

// What a person can do with the quality tools.
const (
	// SetUpTools makes what the quality tools need: their Python
	// environment, their packages and their grammars.
	SetUpTools Action = "setup"
	// StopSetup stops the setup of the tools that this program runs.
	StopSetup Action = "stop-setup"
)

// ToolsState is where the quality tools stand.
type ToolsState string

const (
	// ToolsReady is a setup with nothing missing: a measurement can run.
	ToolsReady ToolsState = "ready"
	// ToolsIncomplete is a setup that was not made, or that lacks a part.
	ToolsIncomplete ToolsState = "incomplete"
	// ToolsNoPython is a machine with no Python the tools run on, and no
	// environment made from one.
	ToolsNoPython ToolsState = "no-python"
)

// ToolsUse says what uses the quality tools now, and which program runs it.
// One setup of the tools or measurement runs at a time, in either program,
// and only the program that runs it can stop it.
type ToolsUse string

const (
	// ToolsIdle is no setup of the tools and no measurement running.
	ToolsIdle ToolsUse = ""
	// SettingUpHere is a setup of the tools that this program runs.
	SettingUpHere ToolsUse = "setting-up"
	// MeasuringHere is a measurement that this program runs.
	MeasuringHere ToolsUse = "measuring"
	// ToolsUsedElsewhere is a setup or a measurement that another alamino
	// program runs: the command in a terminal, or the app. Which of the two
	// it is is not known here.
	ToolsUsedElsewhere ToolsUse = "elsewhere"
)

// ToolsFacts is what is on the machine and under the home about the quality
// tools.
type ToolsFacts struct {
	// PythonFound says the environment was made from an interpreter, or that
	// one recent enough is on the machine. PythonProblem says what was found
	// when none is, such as "Python 3.11 or later was not found (python3 is
	// Python 3.7.13)".
	PythonFound   bool
	PythonProblem string
	// Environment says the Python environment is there with the pinned
	// packages, and Tools that the tools written out are the program's.
	Environment bool
	Tools       bool
	// MissingGrammars are the grammars the languages need that are not
	// there.
	MissingGrammars []string
	// Use says whether a setup of the tools or a measurement runs now, and
	// where. It is seen from the lock each holds, and never stored.
	Use ToolsUse
}

// ToolsStatus is where the quality tools stand and what can be done.
type ToolsStatus struct {
	State ToolsState `json:"state"`
	// Label is what the state is called.
	Label string `json:"label"`
	// Missing says what a measurement needs that is not there, a sentence
	// each, and is empty when nothing is.
	Missing []string `json:"missing"`
	// Use says whether a setup of the tools or a measurement runs now, and
	// where.
	Use ToolsUse `json:"use"`
	// Controls is every action there is, in the same order every time, each
	// enabled or disabled with its reason.
	Controls []Control `json:"controls"`
}

// elsewhereRuns is why nothing can be started while another program sets
// the tools up or measures.
const elsewhereRuns = "A setup of the tools or a measurement is running in another alamino program. One runs at a time."

// elsewhereStops is why this program cannot stop what another one runs.
const elsewhereStops = "A setup of the tools or a measurement runs in another alamino program, and only that program can stop it."

// OfTools derives where the quality tools stand.
//
// A setup is what fetches the tools' packages and grammars, and a
// measurement never does, so a measurement needs a setup with nothing
// missing. A setup does not change the tools under a measurement, so one
// setup or measurement runs at a time, and the program that runs it is the
// one that can stop it.
func OfTools(f ToolsFacts) ToolsStatus {
	s := ToolsStatus{State: ToolsReady, Label: "Set up", Missing: []string{}, Use: f.Use}
	if !f.PythonFound {
		s.Missing = append(s.Missing, f.PythonProblem+": install it, then set up the tools.")
	}
	if !f.Environment {
		s.Missing = append(s.Missing, "The Python environment of the tools is not made with the packages they need.")
	}
	if !f.Tools {
		s.Missing = append(s.Missing, "The tools are not written out as this program carries them.")
	}
	if len(f.MissingGrammars) > 0 {
		s.Missing = append(s.Missing, fmt.Sprintf("The grammars of %s are not fetched.", strings.Join(f.MissingGrammars, ", ")))
	}

	setup := Control{Action: SetUpTools, Label: "Set up the tools", Enabled: true}
	switch {
	case !f.PythonFound:
		s.State, s.Label = ToolsNoPython, "No Python"
		setup.Enabled, setup.Reason = false, f.PythonProblem+": install it first."
	case len(s.Missing) > 0:
		s.State, s.Label = ToolsIncomplete, "Not set up"
	default:
		setup.Enabled, setup.Reason = false, "The tools are set up, and nothing is missing."
	}
	if setup.Enabled {
		switch f.Use {
		case SettingUpHere:
			setup.Enabled, setup.Reason = false, "A setup of the tools is running. One runs at a time."
		case MeasuringHere:
			setup.Enabled, setup.Reason = false, "A measurement is running, and the tools are not changed under it. One setup or measurement runs at a time."
		case ToolsUsedElsewhere:
			setup.Enabled, setup.Reason = false, elsewhereRuns
		}
	}

	stop := Control{Action: StopSetup, Label: "Stop the setup", Enabled: true}
	switch f.Use {
	case ToolsUsedElsewhere:
		stop.Enabled, stop.Reason = false, elsewhereStops
	case SettingUpHere:
	default:
		stop.Enabled, stop.Reason = false, "No setup of the tools is running."
	}
	s.Controls = []Control{setup, stop}
	return s
}

// Control returns the control of an action on the tools. The second result
// is false for an action the tools do not have.
func (s ToolsStatus) Control(action Action) (Control, bool) {
	for _, c := range s.Controls {
		if c.Action == action {
			return c, true
		}
	}
	return Control{}, false
}

// What a person can do with the quality of a project.
const (
	// Measure measures the quality of a project at the head of its default
	// branch.
	Measure Action = "measure"
	// StopMeasurement stops the measurement of a project that this program
	// runs.
	StopMeasurement Action = "stop-measurement"
)

// MeasurementFacts is what a measurement of a project needs, as it is now.
type MeasurementFacts struct {
	// Project is the name of the project.
	Project string
	// ToolsReady says the quality tools are set up with nothing missing.
	ToolsReady bool
	// RecipeConfirmed says a person confirmed the recipe of the project as
	// it is, so its commands may run.
	RecipeConfirmed bool
	// Surveyed says the structure of the project was read at a commit the
	// app's clone holds, and Measurable that some of it is in a language
	// the tools read.
	Surveyed   bool
	Measurable bool
	// Use says whether a setup of the tools or a measurement runs now, and
	// where, and Measured names the project this program measures when Use
	// is MeasuringHere. Both are seen from what runs, and never stored.
	Use      ToolsUse
	Measured string
}

// MeasurementStatus is whether the quality of a project can be measured now.
type MeasurementStatus struct {
	// Use says whether a setup of the tools or a measurement runs now, and
	// where, and Measured names the project this program measures when Use
	// is "measuring".
	Use      ToolsUse `json:"use"`
	Measured string   `json:"measured"`
	// Controls is every action there is, in the same order every time, each
	// enabled or disabled with its reason.
	Controls []Control `json:"controls"`
}

// OfMeasurement derives whether the quality of a project can be measured.
//
// A measurement runs the commands of the recipe in a working tree before
// the tools, so it needs the same confirmation as a check. One setup or
// measurement runs at a time, and the program that runs a measurement is
// the one that can stop it.
func OfMeasurement(f MeasurementFacts) MeasurementStatus {
	measured := ""
	if f.Use == MeasuringHere {
		measured = f.Measured
	}
	measuringThis := f.Use == MeasuringHere && measured == f.Project

	measure := Control{Action: Measure, Label: "Measure", Enabled: true}
	switch {
	case !f.ToolsReady && f.Use == SettingUpHere:
		measure.Enabled, measure.Reason = false, "The quality tools are being set up. A measurement can start once the setup ends."
	case !f.ToolsReady:
		measure.Enabled, measure.Reason = false, "The quality tools are not set up: set them up first."
	case !f.Surveyed:
		measure.Enabled, measure.Reason = false, "The structure of this project was not read: refresh the project first."
	case !f.Measurable:
		measure.Enabled, measure.Reason = false, "No part of this project is written in a language the quality tools read."
	case !f.RecipeConfirmed:
		measure.Enabled, measure.Reason = false, "The recipe of this project is not confirmed. A measurement runs its commands first, so you read them and confirm them."
	case f.Use == SettingUpHere:
		measure.Enabled, measure.Reason = false, "A setup of the tools is running. One setup or measurement runs at a time."
	case measuringThis:
		measure.Enabled, measure.Reason = false, "A measurement of this project is running. One setup or measurement runs at a time."
	case f.Use == MeasuringHere:
		measure.Enabled, measure.Reason = false, fmt.Sprintf("A measurement of %s is running. One setup or measurement runs at a time.", measured)
	case f.Use == ToolsUsedElsewhere:
		measure.Enabled, measure.Reason = false, elsewhereRuns
	}

	stop := Control{Action: StopMeasurement, Label: "Stop the measurement", Enabled: true}
	switch {
	case measuringThis:
	case f.Use == ToolsUsedElsewhere:
		stop.Enabled, stop.Reason = false, elsewhereStops
	default:
		stop.Enabled, stop.Reason = false, "No measurement of this project is running."
	}
	return MeasurementStatus{Use: f.Use, Measured: measured, Controls: []Control{measure, stop}}
}

// Control returns the control of an action on a measurement. The second
// result is false for an action there is not.
func (s MeasurementStatus) Control(action Action) (Control, bool) {
	for _, c := range s.Controls {
		if c.Action == action {
			return c, true
		}
	}
	return Control{}, false
}
