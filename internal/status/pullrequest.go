package status

import "fmt"

// What a person can do with the pull request of a card.
const (
	// OpenPullRequest tests and measures the final commit of a card that went
	// down its whole pack, pushes its branch and opens its pull request.
	OpenPullRequest Action = "open-pr"
	// Approve merges the pull request at the commit that was shown, as one
	// squashed commit, and deletes its branch.
	Approve Action = "approve"
	// StopOpening stops the opening of the pull request of a card that this
	// program runs: its measurement, its push and its call to GitHub.
	StopOpening Action = "stop-open"
)

// CardEndFacts is what the app has recorded about a card and its pull
// request, and what GitHub said of it when it was asked. Nothing else
// decides what can be done with it. Where the pull request stands is a
// PullRequestState (card.go).
type CardEndFacts struct {
	// Started says the task was started with a pack, so it has a card, and
	// TaskClosed that the task is closed.
	Started    bool
	TaskClosed bool
	// FullyRun says the card went down its whole pack, as the handoff
	// engine says. When it did not, HandedOff says the last role of the pack
	// handed off, and Busy that a role has work waiting or in process, which
	// say why not. Busy with a pull request open says a role has the card
	// again.
	FullyRun  bool
	HandedOff bool
	Busy      bool
	// Running says a turn or the preparation of the card is recorded as
	// going on, or the card waits to run one again.
	Running bool
	// RecipeConfirmed says a person confirmed the recipe of the project as
	// it is: the app runs its commands on the final commit before it opens
	// the pull request.
	RecipeConfirmed bool
	// Tools says whether a setup of the quality tools or a measurement runs
	// now, and where. One runs at a time, and opening measures.
	Tools ToolsUse
	// Opening says this program is opening the pull request of the card
	// now, seen from what runs and never stored.
	Opening bool
	// Copied is a file the recipe copies from the person's checkout that a
	// commit of the card's branch adds or changes, or empty. A copied file
	// can hold a secret, so such a branch is never pushed.
	Copied string

	// Number is the number of the pull request the app opened for the card,
	// and 0 when it opened none.
	Number int
	// Merged and Closed say the pull request was merged, or last seen
	// closed on GitHub without a merge, as recorded or as GitHub says now.
	Merged bool
	Closed bool
	// CommandsFailed counts the test and lint commands of the recipe that
	// did not pass in the app's own run on the commit shown.
	CommandsFailed int

	// Asked says GitHub was asked how the pull request stands now. What
	// follows is what it said, and means nothing when it was not asked.
	Asked bool
	// Shown is the head commit the app showed and tested, the only one
	// Approve merges, and Head the commit the pull request is at on GitHub.
	Shown string
	Head  string
	// Conflict says the pull request conflicts with its base, Behind that
	// GitHub merges it only once it is up to date with its base, and
	// Unsettled that GitHub has not worked out yet whether it can be merged.
	Conflict  bool
	Behind    bool
	Unsettled bool
	// ChecksFailing and ChecksPending count the checks GitHub reports on
	// the head that finished without passing (failed or cancelled), and
	// those not finished yet.
	ChecksFailing int
	ChecksPending int
}

// PullRequestStatus is where the pull request of a card stands and what can
// be done with it.
type PullRequestStatus struct {
	State PullRequestState `json:"state"`
	// Label is what the state is called.
	Label string `json:"label"`
	// AwaitsApproval says the pull request is open, so it waits for the
	// person to approve it. Whether Approve can be pressed now is its
	// control.
	AwaitsApproval bool `json:"awaitsApproval"`
	// Opening says this program is opening the pull request now: it
	// measures the final commit, pushes the branch or asks GitHub to open
	// it. Only this program can stop it.
	Opening bool `json:"opening"`
	// Controls is every action there is, in the same order every time, each
	// enabled or disabled with its reason.
	Controls []Control `json:"controls"`
}

// OfPullRequest derives where the pull request of a card stands.
//
// A pull request is opened for a card that went down its whole pack, once,
// and only when no commit of its branch adds a file the recipe copies. The
// app runs the recipe on the final commit first, so the recipe must be
// confirmed and the tools free.
//
// Only what was shown is merged: Approve takes the commit the app showed
// and tested, and is disabled while it is not the head GitHub has, while
// the pull request conflicts or GitHub cannot merge it yet, while the card
// runs again, when the app's own run of the recipe did not pass, and while
// a check on GitHub fails or has not finished. A pull request on which no
// check runs is not held back by checks.
func OfPullRequest(f CardEndFacts) PullRequestStatus {
	s := PullRequestStatus{State: NoPullRequest, Label: "No pull request"}
	switch {
	case f.Number == 0:
	case f.Merged:
		s.State, s.Label = PullRequestMerged, "Merged"
	case f.Closed:
		s.State, s.Label = PullRequestClosed, "Closed on GitHub"
	default:
		s.State, s.Label = PullRequestOpen, "In review"
		s.AwaitsApproval = true
	}
	s.Opening = f.Opening
	s.Controls = []Control{openControl(f), approveControl(f), stopOpeningControl(f)}
	return s
}

func openControl(f CardEndFacts) Control {
	open := Control{Action: OpenPullRequest, Label: "Open the pull request", Enabled: true}
	reason := ""
	switch {
	case !f.Started:
		reason = "This task was not started with a pack, so it has no card."
	case f.Number != 0:
		reason = fmt.Sprintf("This card has its pull request already: #%d.", f.Number)
	case f.Opening:
		reason = "The pull request of this card is being opened."
	case f.TaskClosed:
		reason = "This task is closed."
	case !f.FullyRun && !f.HandedOff:
		reason = "The card has not gone down its whole pack: its last role has not handed off yet."
	case !f.FullyRun && f.Busy:
		reason = "The card has not gone down its whole pack: a role has work waiting or in process."
	case f.Running:
		reason = "A role of this card is running."
	case !f.FullyRun:
		reason = "The branch of the card has a commit after its last role handed off, which no role audited."
	case f.Copied != "":
		reason = copiedReason(f.Copied)
	case !f.RecipeConfirmed:
		reason = "The recipe of this project is not confirmed. The app runs its tests on the final commit first, so you read its commands and confirm them."
	case f.Tools == SettingUpHere:
		reason = "A setup of the quality tools is running. The app measures the final commit, and one setup or measurement runs at a time."
	case f.Tools == MeasuringHere:
		reason = "A measurement is running. The app measures the final commit, and one setup or measurement runs at a time."
	case f.Tools == ToolsUsedElsewhere:
		reason = elsewhereRuns
	}
	if reason != "" {
		open.Enabled, open.Reason = false, reason
	}
	return open
}

func approveControl(f CardEndFacts) Control {
	approve := Control{Action: Approve, Label: "Approve", Enabled: true}
	reason := ""
	switch {
	case f.Number == 0:
		reason = "This card has no pull request."
	case f.Merged:
		reason = "This pull request is merged."
	case f.Closed:
		reason = "This pull request was closed on GitHub without a merge."
	case f.TaskClosed:
		reason = "This task is closed."
	case f.Running || f.Busy:
		reason = "A role of this card has it again, so what the pull request holds is not settled."
	case f.CommandsFailed > 0:
		reason = fmt.Sprintf("The app's own run of the recipe on the commit shown did not pass: %s.", failed(f.CommandsFailed, "test or lint command"))
	case !f.Asked:
		reason = "GitHub was not asked how this pull request stands now: show it first."
	case f.Head != f.Shown:
		reason = fmt.Sprintf("The head of the pull request moved to %s, and the commit the app showed and tested is %s.", short(f.Head), short(f.Shown))
	case f.Conflict:
		reason = "The pull request conflicts with its base."
	case f.Unsettled:
		reason = "GitHub has not worked out yet whether the pull request can be merged: show it again in a moment."
	case f.Behind:
		reason = "GitHub merges this pull request only once its branch is up to date with its base."
	case f.ChecksFailing > 0:
		reason = fmt.Sprintf("On GitHub %s not pass.", plural(f.ChecksFailing, "check did", "checks did"))
	case f.ChecksPending > 0:
		reason = fmt.Sprintf("On GitHub %s not finished yet.", plural(f.ChecksPending, "check has", "checks have"))
	}
	if reason != "" {
		approve.Enabled, approve.Reason = false, reason
	}
	return approve
}

// stopOpeningControl is the control that stops the opening of the pull
// request of a card, which only the program that opens it can stop.
func stopOpeningControl(f CardEndFacts) Control {
	stop := Control{Action: StopOpening, Label: "Stop opening", Enabled: true}
	if !f.Opening {
		stop.Enabled, stop.Reason = false, "This program is not opening the pull request of this card."
	}
	return stop
}

// copiedReason is why the branch of a card that adds a copied file is not
// pushed.
func copiedReason(file string) string {
	return fmt.Sprintf("A commit of the card's branch adds %s, a file the recipe copies from your checkout. A copied file can hold a secret, so the branch is not pushed.", file)
}

// Summary is what the line of steps of a card shows of its pull request
// (CardFacts.PullRequest), from the records alone: the board is read on
// every change, so it does not ask GitHub.
//
// NotOpened is the one reason Open is refused that only a change of the
// card's branch can lift: a commit that adds a copied file. The others (the
// recipe not confirmed, the tools busy) are said by the Open control when
// the pull request is opened, and are not a failure of the card.
// ApproveBlocked is the reason Approve is disabled for what the app
// recorded: a role that has the card again (Busy or Running), or the app's own run of the
// recipe that did not pass. What only GitHub knows (the head, a conflict,
// the checks) is shown and checked when the pull request is shown and
// approved, so an open pull request whose records hold nothing back waits
// for the person, who looks at it before approving it.
func (f CardEndFacts) Summary() PullRequestFacts {
	s := PullRequestFacts{State: OfPullRequest(f).State, Number: f.Number}
	switch s.State {
	case NoPullRequest:
		s.Opening = f.Opening
		if f.FullyRun && f.Copied != "" {
			s.NotOpened = copiedReason(f.Copied)
		}
	case PullRequestOpen:
		if !f.Asked {
			f.Asked, f.Head = true, f.Shown
		}
		if approve := approveControl(f); !approve.Enabled {
			s.ApproveBlocked = approve.Reason
		}
	}
	return s
}

// approveControl is the Approve control of the line of steps of a card,
// drawn from what Summary said. again says a role has the card again.
func (p PullRequestFacts) approveControl(again bool) Control {
	f := CardEndFacts{
		Number: p.Number, Merged: p.State == PullRequestMerged, Closed: p.State == PullRequestClosed,
		Busy: again, Asked: true,
	}
	approve := approveControl(f)
	if approve.Enabled && p.ApproveBlocked != "" {
		approve.Enabled, approve.Reason = false, p.ApproveBlocked
	}
	return approve
}

// failed says how many of something failed: "1 test or lint command failed".
func failed(n int, noun string) string {
	return plural(n, noun, noun+"s") + " failed"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// short is the start of a commit id, as people read one.
func short(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

// Control returns the control of an action on a pull request. The second
// result is false for an action there is not.
func (s PullRequestStatus) Control(action Action) (Control, bool) {
	for _, c := range s.Controls {
		if c.Action == action {
			return c, true
		}
	}
	return Control{}, false
}
