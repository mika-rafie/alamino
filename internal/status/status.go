// Package status derives where a task stands and what can be done with it.
//
// A status is never stored. It is worked out from the records the app keeps,
// so it cannot drift from them. The window and the alamino command both show
// what Of returns, and the core refuses an action whose control Of disabled,
// so the screen, the command and the guard all follow one rule.
package status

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

// Control is one action on one task: enabled, or disabled with the reason.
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
