// Package status derives where a task stands and what can be done with it,
// what can be done with an item of a plan, and where the setup recipe of a
// project stands.
//
// A status is never stored. It is worked out from the records the app keeps,
// so it cannot drift from them. The window and the alamino command both show
// what Of, OfPlanItem and OfRecipe return, and the core refuses an action
// whose control they disabled, so the screen, the command and the guard all
// follow one rule.
package status

import "fmt"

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

// Lane is a column of the board.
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
}

// Lanes returns the lanes of the board, from left to right.
func Lanes() []LaneInfo {
	return []LaneInfo{
		{ID: BacklogLane, Label: "Backlog"},
		{ID: DoneLane, Label: "Done"},
	}
}

// Action is something a person can do with a task.
type Action string

const (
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
}

// actions is every action, in the order the controls are shown.
var actions = []struct {
	action Action
	label  string
}{
	{MarkDone, "Done"},
	{Drop, "Drop"},
}

// Of derives the status of a task from its facts.
func Of(f Facts) Status {
	switch f.Closed {
	case ClosedDone:
		return closed(Done, "Done", DoneLane, "This task is already done.")
	case ClosedDropped:
		return closed(Dropped, "Dropped", NoLane, "This task was dropped.")
	default:
		return Status{State: Backlog, Label: "Backlog", Lane: BacklogLane, Controls: controls("")}
	}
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
