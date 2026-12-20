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
)

// PullRequestState is where the pull request of a card stands.
type PullRequestState string

const (
	// NoPullRequest is a card the app opened no pull request for.
	NoPullRequest PullRequestState = "none"
	// PullRequestOpen is a pull request that is neither merged nor closed.
	PullRequestOpen PullRequestState = "open"
	// PullRequestMerged is a pull request that was merged, by the app or on
	// GitHub.
	PullRequestMerged PullRequestState = "merged"
	// PullRequestClosed is a pull request that was last seen closed on
	// GitHub without a merge.
	PullRequestClosed PullRequestState = "closed"
)

// PullRequestFacts is what the app has recorded about a card and its pull
// request, and what GitHub said of it when it was asked. Nothing else
// decides what can be done with it.
type PullRequestFacts struct {
	// Started says the task was started with a pack, so it has a card, and
	// TaskClosed that the task is closed.
	Started    bool
	TaskClosed bool
	// FullyRun says the card went down its whole pack, as the handoff
	// engine says. When it did not, HandedOff says the last role of the pack
	// handed off, and Busy that a role has work waiting or in process, which
	// say why not.
	FullyRun  bool
	HandedOff bool
	Busy      bool
	// Running says a role of the card runs now.
	Running bool
	// RecipeConfirmed says a person confirmed the recipe of the project as
	// it is: the app runs its commands on the final commit before it opens
	// the pull request.
	RecipeConfirmed bool
	// Tools says whether a setup of the quality tools or a measurement runs
	// now, and where. One runs at a time, and opening measures.
	Tools ToolsUse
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
func OfPullRequest(f PullRequestFacts) PullRequestStatus {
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
	s.Controls = []Control{openControl(f), approveControl(f)}
	return s
}

func openControl(f PullRequestFacts) Control {
	open := Control{Action: OpenPullRequest, Label: "Open the pull request", Enabled: true}
	reason := ""
	switch {
	case !f.Started:
		reason = "This task was not started with a pack, so it has no card."
	case f.Number != 0:
		reason = fmt.Sprintf("This card has its pull request already: #%d.", f.Number)
	case f.TaskClosed:
		reason = "This task is closed."
	case f.Running:
		reason = "A role of this card is running."
	case !f.FullyRun && !f.HandedOff:
		reason = "The card has not gone down its whole pack: its last role has not handed off yet."
	case !f.FullyRun && f.Busy:
		reason = "The card has not gone down its whole pack: a role has work waiting or in process."
	case !f.FullyRun:
		reason = "The branch of the card has a commit after its last role handed off, which no role audited."
	case f.Copied != "":
		reason = fmt.Sprintf("A commit of the card's branch adds %s, a file the recipe copies from your checkout. A copied file can hold a secret, so the branch is not pushed.", f.Copied)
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

func approveControl(f PullRequestFacts) Control {
	approve := Control{Action: Approve, Label: "Approve", Enabled: true}
	reason := ""
	switch {
	case f.Number == 0:
		reason = "This card has no pull request."
	case f.Merged:
		reason = "This pull request is merged."
	case f.Closed:
		reason = "This pull request was closed on GitHub without a merge."
	case f.Running:
		reason = "A role of this card is running again, so what the pull request holds is not settled."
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
