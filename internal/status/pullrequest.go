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
	// SendBack comments on the pull request and gives the card back to the
	// entry role of its pack, with the comment: the card goes down the whole
	// pack again on the same branch, and its pull request stays open.
	SendBack Action = "send-back"
	// UpdateFromBase merges the default branch into the card's branch. A
	// clean merge is tested, measured and pushed to the pull request; a
	// conflict is given to the role that writes the change, and the card goes
	// down the pack again from it.
	UpdateFromBase Action = "update-from-base"
	// StopOpening stops the opening of the pull request of a card that this
	// program runs: its measurement, its push and its call to GitHub. It
	// stops an update of the card from its base that this program runs too,
	// before its merge or while the pull request is brought up to date.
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
	// RecipeUnreadable is why the recipe the project stored cannot be read,
	// and empty when it can or none is stored. It disables only what runs
	// the recipe: what was shown can still be read, approved or sent back.
	RecipeUnreadable string
	// Tools says whether a setup of the quality tools or a measurement runs
	// now, and where. One runs at a time, and opening measures.
	Tools ToolsUse
	// Opening says this program is opening the pull request of the card
	// now, bringing it up to date or updating the card from its base, seen
	// from what runs and never stored. It holds the lock of the pull request
	// then, so Updating says so too. FromBase says it is an update of the
	// card from its base.
	Opening  bool
	FromBase bool
	// Copied is a file the recipe copies from the person's checkout that a
	// commit of the card's branch adds or changes, or empty. A copied file
	// can hold a secret, so such a branch is never pushed.
	Copied string
	// CardHead is the commit the card's branch is at in the app's clone,
	// and empty when it was not read: once the card went down its pack
	// again after a send back, or was updated from its base, it is not the
	// commit its pull request shows until the pull request is brought up to
	// date.
	CardHead string
	// Updating says the pull request of the card is being opened or brought
	// up to date or approved, its card sent back or updated from its base,
	// by an alamino program, this one or another. One does it at a time, and Opening says
	// when it is this program opening it, which it can stop.
	Updating bool
	// Merging says a merge is in progress in the worktree of the card, and
	// Changed names a tracked file of the worktree with a change no role
	// committed, or is empty. Both are read while the pull request is open,
	// for an action on it or its show, and never for the line of steps
	// (Summary).
	// Files git neither tracks nor ignores, which a role can leave behind,
	// are not counted: a merge leaves them as they are, and one that would
	// write over one is refused once it is worked out.
	Merging bool
	Changed string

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
	// it, or brings it up to date. FromBase says it updates the card from
	// its base: it merges the default branch into it, then brings the pull
	// request up to date. Only this program can stop either.
	Opening  bool `json:"opening"`
	FromBase bool `json:"fromBase"`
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
// runs again, has not gone down its whole pack since it was given back, or
// its branch is at a commit the pull request does not show,
// when the app's own run of the recipe did not pass, and while a check on
// GitHub fails or has not finished. A pull request on which no check runs
// is not held back by checks.
//
// An open pull request can send its card back to the pack, or bring the
// default branch into it, while no role has the card. Once the card went
// down its pack again, or a clean update moved its branch, Open brings the
// pull request up to date: the app tests and measures the new head and
// pushes it, and the pull request shows it.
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
	s.Opening, s.FromBase = f.Opening, f.Opening && f.FromBase
	s.Controls = []Control{openControl(f), approveControl(f), sendBackControl(f), updateControl(f), stopOpeningControl(f)}
	return s
}

// outdated says the card of an open pull request went down its pack again,
// or was updated from its base, to a head the pull request does not show.
func (f CardEndFacts) outdated() bool {
	return f.Number != 0 && !f.Merged && !f.Closed && f.FullyRun && f.moved()
}

// moved says the card's branch is at a commit that is not the one the pull
// request shows.
func (f CardEndFacts) moved() bool {
	return f.CardHead != "" && f.CardHead != f.Shown
}

// heldNow is why nothing more is done with the pull request of a card while
// a program opens it, brings it up to date, sends its card back or updates
// it from its base, and empty when none does. This program says what it
// does, since it can stop an opening and an update.
func heldNow(f CardEndFacts) string {
	switch {
	case f.Opening && f.FromBase:
		return "The default branch is being merged into this card, and then its pull request brought up to date."
	case f.Opening && f.Number != 0:
		return "The pull request of this card is being brought up to date."
	case f.Opening:
		return "The pull request of this card is being opened."
	case f.Updating:
		return "The pull request of this card is being opened, brought up to date or approved, or its card sent back or updated from its base, by an alamino program: show it again once that ends."
	}
	return ""
}

func openControl(f CardEndFacts) Control {
	open := Control{Action: OpenPullRequest, Label: "Open the pull request", Enabled: true}
	if f.Number != 0 && !f.Merged && !f.Closed {
		open.Label = "Update the pull request"
	}
	reason := ""
	switch {
	case !f.Started:
		reason = "This task was not started with a pack, so it has no card."
	case f.Number != 0 && (f.Merged || f.Closed):
		reason = fmt.Sprintf("This card has its pull request already: #%d.", f.Number)
	case f.Opening:
		reason = heldNow(f)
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
	case f.Number != 0 && !f.outdated():
		reason = fmt.Sprintf("This card has its pull request already: #%d, and it shows the head of the card's branch.", f.Number)
	case f.Updating:
		reason = heldNow(f)
	case f.Copied != "":
		reason = copiedReason(f.Copied)
	case f.RecipeUnreadable != "":
		reason = recipeUnreadable(f.RecipeUnreadable)
	case !f.RecipeConfirmed:
		reason = "The recipe of this project is not confirmed. The app runs its tests on the final commit first, so you read its commands and confirm them."
	default:
		reason = toolsHeld(f.Tools, "the final commit")
	}
	if reason != "" {
		open.Enabled, open.Reason = false, reason
	}
	return open
}

// recipeUnreadable is why the app does not run a stored recipe it cannot
// read.
func recipeUnreadable(why string) string {
	return fmt.Sprintf("The recipe of this project as it was stored cannot be read (%s): change the recipe and confirm it again.", why)
}

// toolsHeld is why the app cannot measure a commit now, or empty when it
// can: one setup of the quality tools or measurement runs at a time.
func toolsHeld(tools ToolsUse, what string) string {
	switch tools {
	case SettingUpHere:
		return "A setup of the quality tools is running. The app measures " + what + ", and one setup or measurement runs at a time."
	case MeasuringHere:
		return "A measurement is running. The app measures " + what + ", and one setup or measurement runs at a time."
	case ToolsUsedElsewhere:
		return elsewhereRuns
	}
	return ""
}

// returnHeld is why the card of a pull request cannot be given back to its
// pack or updated from its base now, or empty when it can.
func returnHeld(f CardEndFacts) string {
	switch {
	case !f.Started:
		return "This task was not started with a pack, so it has no card."
	case f.Number == 0:
		return "This card has no pull request."
	case f.Merged:
		return "This pull request is merged."
	case f.Closed:
		return "This pull request was closed on GitHub without a merge."
	case f.TaskClosed:
		return "This task is closed."
	case f.Running || f.Busy:
		return "A role of this card has it now: it goes back to its pack only once that role is through."
	case f.Opening || f.Updating:
		return heldNow(f)
	}
	return ""
}

func sendBackControl(f CardEndFacts) Control {
	send := Control{Action: SendBack, Label: "Send back", Enabled: true}
	if reason := returnHeld(f); reason != "" {
		send.Enabled, send.Reason = false, reason
	}
	return send
}

func updateControl(f CardEndFacts) Control {
	update := Control{Action: UpdateFromBase, Label: "Update from base", Enabled: true}
	reason := returnHeld(f)
	switch {
	case reason != "":
	case f.Merging:
		reason = "A merge is in progress in the worktree of the card: it goes back to its pack to be resolved and committed first."
	case f.Changed != "":
		reason = fmt.Sprintf("The worktree of the card holds a change to %s that no role committed: send the card back, and a role commits or undoes it.", f.Changed)
	case !f.FullyRun:
		reason = "The card has not gone down its whole pack, and a clean merge would push a head no role audited."
	case f.Copied != "":
		reason = copiedReason(f.Copied)
	case f.RecipeUnreadable != "":
		reason = recipeUnreadable(f.RecipeUnreadable)
	case !f.RecipeConfirmed:
		reason = "The recipe of this project is not confirmed. The app runs its tests on a clean merge before it pushes it, so you read its commands and confirm them."
	default:
		reason = toolsHeld(f.Tools, "a clean merge")
	}
	if reason != "" {
		update.Enabled, update.Reason = false, reason
	}
	return update
}

// approveLabel is what the Approve control is called.
const approveLabel = "Approve"

func approveControl(f CardEndFacts) Control {
	approve := Control{Action: Approve, Label: approveLabel, Enabled: true}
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
	case !f.FullyRun:
		reason = "The card has not gone down its whole pack since it was given back, so what the pull request holds is not settled."
	case f.Opening || f.Updating:
		reason = heldNow(f)
	case f.moved():
		reason = fmt.Sprintf("The card's branch is at %s, which the pull request does not show yet: bring the pull request up to date first.", short(f.CardHead))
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
// request of a card, the bringing of it up to date, or the update of the
// card from its base, which only the program that does it can stop.
func stopOpeningControl(f CardEndFacts) Control {
	stop := Control{Action: StopOpening, Label: "Stop opening", Enabled: true}
	switch {
	case f.Opening && f.FromBase:
		stop.Label = "Stop the update"
	case !f.Opening:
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
// recorded: a role that has the card again (Busy or Running), a branch at a
// commit the pull request does not show, or the app's own run of the recipe
// that did not pass. What only GitHub knows (the head, a conflict, the
// checks) is shown and checked when the pull request is shown and approved,
// so an open pull request whose records hold nothing back waits for the
// person, who looks at it before approving it. SendBackBlocked and
// UpdateBlocked are the reasons of the controls of the same names, which
// need nothing from GitHub. The line does not look in the worktree of the
// card, where a role may work while the board is read: Merging and Changed
// are left out, so UpdateBlocked holds every other reason, and what the
// worktree holds is checked when Update from base is pressed, and said by
// the show of the pull request.
func (f CardEndFacts) Summary() PullRequestFacts {
	status := OfPullRequest(f)
	s := PullRequestFacts{State: status.State, Number: f.Number, Outdated: f.outdated()}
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
		if open, _ := status.Control(OpenPullRequest); !open.Enabled && s.Outdated {
			s.OpenBlocked = open.Reason
		}
		if send, _ := status.Control(SendBack); !send.Enabled {
			s.SendBackBlocked = send.Reason
		}
		if update, _ := status.Control(UpdateFromBase); !update.Enabled {
			s.UpdateBlocked = update.Reason
		}
	}
	return s
}

// returnControls are the Send back and Update from base controls of the
// line of steps of a card, drawn from what Summary said. fullyRun says the
// card went down its whole pack, and held why nothing is done with its pull
// request from the line now, or empty.
func (p PullRequestFacts) returnControls(fullyRun bool, held string) []Control {
	f := CardEndFacts{
		Started: true, Number: p.Number, Merged: p.State == PullRequestMerged, Closed: p.State == PullRequestClosed,
		FullyRun: fullyRun, RecipeConfirmed: true,
	}
	return []Control{
		holdBack(sendBackControl(f), p.SendBackBlocked, held),
		holdBack(updateControl(f), p.UpdateBlocked, held),
	}
}

// approveControl is the Approve control of the line of steps of a card:
// the one OfPullRequest derives from the records (Summary), and so enabled
// only where the card is at the approval of its pull request. held is why
// nothing is done with its pull request from the line now, or empty.
func (p PullRequestFacts) approveControl(held string) Control {
	approve := Control{Action: Approve, Label: approveLabel, Enabled: true}
	if p.State != PullRequestOpen {
		approve = approveControl(CardEndFacts{Number: p.Number, Merged: p.State == PullRequestMerged, Closed: p.State == PullRequestClosed})
	}
	return holdBack(approve, p.ApproveBlocked, held)
}

// holdBack disables a control of the line that the records alone leave
// enabled, for the first of the reasons given that says something.
func holdBack(control Control, reasons ...string) Control {
	for _, reason := range reasons {
		if control.Enabled && reason != "" {
			control.Enabled, control.Reason = false, reason
		}
	}
	return control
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
