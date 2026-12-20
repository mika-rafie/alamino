package status

import (
	"fmt"
	"slices"
	"strings"
)

// Where a started task stands. A task is started when it has a card: it was
// given a pack, and goes down the roles of that pack.
const (
	// Queued is a card a role has work on, with no turn of that role
	// running: the turn waits for a slot, or no program is running it.
	Queued State = "queued"
	// Working is a card a turn of a role is running on now.
	Working State = "working"
	// WaitingOnYou is a card a role asked a question about, which nobody
	// answered yet.
	WaitingOnYou State = "waiting"
	// Failed is a card that cannot go on by itself: the last turn of its
	// role failed, its worktree could not be prepared, its pull request could
	// not be opened, or no role has work on it and its pack is not fully run.
	Failed State = "failed"
	// FullyRun is a card that went down its whole pack, and whose pull
	// request is not open yet.
	FullyRun State = "fully-run"
	// InReview is a card whose pull request is open.
	InReview State = "in-review"
	// NotMerged is a card whose pull request was closed without being
	// merged.
	NotMerged State = "not-merged"
	// Merged is a card whose pull request was merged.
	Merged State = "merged"
)

// RoleLane is the lane of a role of a pack. Two packs may give a role the
// same name, and each has its own role file for it, so a lane is of a pack
// and a role, never of a role name alone.
func RoleLane(pack, role string) Lane {
	return Lane(pack + "/" + role)
}

// Lanes returns the lanes of the board of a project whose open cards are
// given, from left to right: the backlog, one lane per role of each pack the
// cards go down, and done. Each pack comes once, in the order of the names
// of the packs, and its roles in the order a card goes down them: a role is
// of its pack, so two packs never share a lane, even for roles of one name.
func Lanes(cards ...CardFacts) []LaneInfo {
	var packs []CardFacts
	for _, card := range cards {
		if !slices.ContainsFunc(packs, func(p CardFacts) bool { return p.Pack == card.Pack }) {
			packs = append(packs, card)
		}
	}
	slices.SortStableFunc(packs, func(a, b CardFacts) int { return strings.Compare(a.Pack, b.Pack) })
	lanes := []LaneInfo{{ID: BacklogLane, Label: "Backlog"}}
	for _, pack := range packs {
		for _, role := range pack.Roles {
			lanes = append(lanes, LaneInfo{ID: RoleLane(pack.Pack, role.Name), Label: role.Name, Pack: pack.Pack})
		}
	}
	return append(lanes, LaneInfo{ID: DoneLane, Label: "Done"})
}

// StepKind says what a step of the line of a card is.
type StepKind string

const (
	// RoleStep is a role of the card's pack handing the card on.
	RoleStep StepKind = "role"
	// PullRequestStep is the pull request of the card being opened.
	PullRequestStep StepKind = "pull-request"
	// ApproveStep is the person approving the pull request, which merges
	// it.
	ApproveStep StepKind = "approve"
)

// StepState is where a step of the line stands.
type StepState string

const (
	// StepDone is a step that is behind the card. Nothing reopens it here: a
	// role that is handed the card back works on it again, and its step
	// stays done.
	StepDone StepState = "done"
	// StepCurrent is the step the card is at.
	StepCurrent StepState = "current"
	// StepWaiting is the step the card is at, waiting on the person.
	StepWaiting StepState = "waiting"
	// StepFailed is the step the card is at and cannot pass by itself.
	StepFailed StepState = "failed"
	// StepNotReached is a step ahead of the card.
	StepNotReached StepState = "not-reached"
)

// stepStates is what each state of a step is called.
var stepStates = map[StepState]string{
	StepDone:       "Done",
	StepCurrent:    "Current",
	StepWaiting:    "Waiting on you",
	StepFailed:     "Failed",
	StepNotReached: "Not reached",
}

// Step is one step of the line of a card.
type Step struct {
	// ID names the step in its line.
	ID   string   `json:"id"`
	Kind StepKind `json:"kind"`
	// Label is what the step is called: the name of its role, as the pack
	// gives it, or the words of the app for the other steps.
	Label string    `json:"label"`
	State StepState `json:"state"`
	// StateLabel is what the state is called.
	StateLabel string `json:"stateLabel"`
	// Note says in a sentence why the step is where it is, when its state
	// does not say it all, and is empty otherwise. It can end with a reason
	// that comes from outside the app, such as why a turn failed.
	Note string `json:"note"`
	// Controls is what can be done at the step, each enabled or disabled
	// with its reason. Only the step the card is at holds the task's Start,
	// Answer and Retry, as the task's own controls say them, and the approve
	// step holds Approve.
	Controls []Control `json:"controls"`
}

// WaitKind says what kind of thing waits on the person.
type WaitKind string

const (
	// WaitQuestion is a question a role asked.
	WaitQuestion WaitKind = "question"
	// WaitFailed is a card that cannot go on by itself.
	WaitFailed WaitKind = "failed"
	// WaitApproval is a pull request that can be approved.
	WaitApproval WaitKind = "approval"
	// WaitUpdate is an open pull request that can be brought up to date
	// with the card, which went down its pack again to a commit the pull
	// request does not show.
	WaitUpdate WaitKind = "update"
)

// Wait is one thing about a task that waits on the person.
type Wait struct {
	Kind WaitKind `json:"kind"`
	// Label is what the kind is called.
	Label string `json:"label"`
	// What says in a sentence of the app what is asked or what happened.
	What string `json:"what"`
	// Text is what goes with it from outside the app, and is shown as text:
	// the question as the role wrote it, or why a turn failed. It may be
	// empty.
	Text string `json:"text"`
	// Question is the number of the question, and 0 for another kind.
	Question int64 `json:"question"`
}

// RoleFacts is what is recorded of one role of the pack of a card.
type RoleFacts struct {
	// Name is the name of the role, as the pack gives it.
	Name string
	// HandedOn says a handoff of the role moved the card on down the pack:
	// it passed the audit gate and was delivered to a later role, or it is
	// the terminal broadcast of the last role.
	HandedOn bool
}

// Question is a question a role asked the person that has no answer yet.
type Question struct {
	ID int64
	// Role is the role that asked it.
	Role string
	// Text is the question as the role wrote it: text from outside the app.
	Text string
}

// Running says whether a turn of a card is running now, and which program
// runs it.
type Running string

const (
	// NotRunning is a card no program runs a turn of.
	NotRunning Running = ""
	// RunningHere is a card this program runs a turn of.
	RunningHere Running = "here"
	// RunningElsewhere is a card another alamino program runs a turn of:
	// the app, or the command in a terminal.
	RunningElsewhere Running = "elsewhere"
)

// FailedTurn is a turn of a role that ended in failure.
type FailedTurn struct {
	// Role is the role the turn ran for.
	Role string
	// Reason is why it failed, as the runner says it. It may quote what
	// came from outside the app, and is shown as text.
	Reason string
}

// RunFacts is what the runner of role turns knows of a card, as
// internal/core reads it from the turns and the preparation it recorded. The
// zero value says nothing runs, nothing is queued and nothing failed.
type RunFacts struct {
	// Running says whether a turn of the card is running now, and where.
	Running Running
	// Queued is why the next turn of the card has not started: a sentence
	// such as "2 turns are running, and 2 run at a time.". It is empty when
	// no turn of the card waits for a slot.
	Queued string
	// Failed is the last turn of the card when it ended in failure and no
	// turn of the card started since, and nil otherwise. It counts only
	// while its role is the one that runs next: the failure of a role whose
	// work went on is behind the card.
	Failed *FailedTurn
	// Preparation is why the worktree of the card could not be prepared,
	// such as a command of the recipe that failed, and empty when it was
	// prepared or is not yet.
	Preparation string
	// Resumes is how often in a row the role that runs next was resumed on
	// its item without a person asking, when its next turn would be one more
	// such resume, and nil otherwise.
	Resumes *Resumes
}

// Resumes is the resumes in a row the program that runs the cards made on
// its own on the item of a role: of a role that did not finish its turn, of
// a handoff the audit gate challenged, or of a run that was stopped.
type Resumes struct {
	Role string
	// Count is how many were made, and Bound how many are made before the
	// role is said to have failed.
	Count int
	Bound int
}

// Failure is the turn of a role that failed, as the status says it: the
// last turn of the card when it ended in failure, or the next resume of a
// role resumed as often in a row as the bound allows, which is not made.
// It is nil when neither holds. The program that runs the cards runs no
// turn of a card while it is not nil, and Retry runs one anew.
func (r RunFacts) Failure() *FailedTurn {
	if r.Failed != nil {
		return r.Failed
	}
	if s := r.Resumes; s != nil && s.Count >= s.Bound {
		return &FailedTurn{Role: s.Role, Reason: fmt.Sprintf(
			"The %s role was resumed %d times in a row on its item and did not hand it off, complete it or ask a question.", s.Role, s.Count)}
	}
	return nil
}

// PullRequestState is where the pull request of a card stands.
type PullRequestState string

const (
	// NoPullRequest is a card whose pull request was not opened.
	NoPullRequest PullRequestState = ""
	// PullRequestOpen is a pull request that is open.
	PullRequestOpen PullRequestState = "open"
	// PullRequestMerged is a pull request GitHub reports merged.
	PullRequestMerged PullRequestState = "merged"
	// PullRequestClosed is a pull request closed without being merged.
	PullRequestClosed PullRequestState = "closed"
)

// PullRequestFacts is what is recorded of the pull request of a card, as
// CardEndFacts.Summary gives it. The zero value says there is none.
type PullRequestFacts struct {
	// State says whether the card has a pull request, and where it stands.
	State PullRequestState
	// Number is the number of the pull request on GitHub, and 0 when it is
	// not known.
	Number int
	// NotOpened is why the pull request of a fully run card could not be
	// opened, such as a failed test run or a copied file in the diff, and
	// empty when nothing stopped it. It is read only while State is
	// NoPullRequest.
	NotOpened string
	// Opening says this program is opening the pull request now
	// (CardEndFacts.Opening). It is read only while State is NoPullRequest.
	Opening bool
	// ApproveBlocked is why the pull request cannot be approved now: the
	// reason of the disabled Approve control, a sentence. It is read only
	// while State is PullRequestOpen, and an open pull request with no such
	// reason waits for the person's approval.
	ApproveBlocked string
	// Outdated says the pull request is open and the card went down its pack
	// again, or was updated from its base, to a head the pull request does
	// not show yet: the pull request step is current until it is brought up
	// to date.
	Outdated bool
	// OpenBlocked is why the pull request cannot be brought up to date now:
	// the reason of the disabled Open control, which updates an open pull
	// request. It is read only while State is PullRequestOpen and Outdated,
	// and an outdated pull request with no such reason waits for the person
	// to update it.
	OpenBlocked string
	// SendBackBlocked and UpdateBlocked are why the card of the pull request
	// cannot be sent back or updated from its base now, the reasons of the
	// disabled controls, and empty when they can. They are read only while
	// State is PullRequestOpen.
	SendBackBlocked string
	UpdateBlocked   string
}

// CardFacts is what is recorded of the card of a started task.
type CardFacts struct {
	// Pack is the name of the pack the card goes down.
	Pack string
	// Roles are the roles of that pack, in the order a card goes down them.
	Roles []RoleFacts
	// Next is the role that runs next, as the handoff engine names it: the
	// role with work in process, or else the role of the first item that
	// waits. It is empty when no role has anything to do.
	Next string
	// Questions are the questions roles asked that have no answer yet, in
	// the order asked.
	Questions []Question
	// FullyRun says the card went down the whole pack: the terminal
	// broadcast of the last role is recorded, its commit is the head of the
	// card's branch, and no role has anything waiting or in process.
	FullyRun bool
	// Run is what the runner of role turns knows of the card.
	Run RunFacts
	// PullRequest is what is recorded of the pull request of the card.
	PullRequest PullRequestFacts
	// Unreadable is why what is recorded of the card could not be read,
	// such as a branch missing from the clone or a pack this program does
	// not carry, and empty when it was read. Of an unreadable card only Pack
	// is known, and Roles when this program carries the pack.
	Unreadable string
}

// Of derives the status of a task from its facts.
//
// A task that was not started stands where its closing says. A started task
// that is open stands where its card does: in the lane of the role that has
// it, or in the done lane once no role has. Its line of steps has one step
// per role of its pack, then the pull request, then the approval.
//
// The line only moves forward. The steps behind the card are done, the step
// the card is at is current, waiting on the person or failed, and the steps
// ahead are not reached. A role that is handed the card back works on it
// again in its lane, and its step stays done: the step the card is at then
// says which role has the card.
//
// A closed task has no line: its card has ended, and its closing says where
// it stands. Only its pull request says more: a task done by a merge says
// merged, and one dropped when its pull request was closed on GitHub says
// so.
//
// The card of an open task holds back its closing (closingHeld), and Done
// and Drop say why.
func Of(f Facts) Status {
	s := ofTask(f)
	s.Steps, s.Waits = []Step{}, []Wait{}
	if f.Card == nil {
		return s
	}
	if f.Closed != NotClosed {
		switch pr := f.Card.PullRequest.State; {
		case f.Closed == ClosedDone && pr == PullRequestMerged:
			s.State, s.Label = Merged, "Merged"
		case f.Closed == ClosedDropped && pr == PullRequestClosed:
			s.State, s.Label = NotMerged, "Pull request closed"
		}
		return s
	}
	at := place(*f.Card, stepControls(s.Controls))
	s.State, s.Label, s.Lane, s.Steps, s.Waits = at.state, at.label, at.lane, at.steps, at.waits
	return s
}

// closingHolds are why the task of an open card cannot be closed, in the
// order the first that holds is given. They are one rule: a card ends by
// the merge of its pull request, by a drop, or by its pull request being
// closed on GitHub, and each says what closing it now would leave behind.
// Each reads only the facts of the card.
var closingHolds = []func(CardFacts) string{
	func(c CardFacts) string {
		// The other facts are then not known: a turn can be running and its
		// pull request open.
		if c.Unreadable == "" {
			return ""
		}
		return "What is recorded of the card of this task cannot be read, so whether a turn of it runs or its pull request is open is not known: " + c.Unreadable
	},
	func(c CardFacts) string {
		if c.Run.Running == NotRunning {
			return ""
		}
		return "A turn of this task is running, and closing the task would leave the turn with no card: wait for it to end."
	},
	func(c CardFacts) string {
		if c.Run.Queued == "" {
			return ""
		}
		return "A turn of this task waits for a slot to run, and closing the task would leave the turn with no card: wait for it to end."
	},
	func(c CardFacts) string {
		// The end of the card would remove the worktree and the branch
		// that the opening measures and pushes.
		if !c.PullRequest.Opening {
			return ""
		}
		return "The pull request of this card is being opened, and closing the task would end the card under it: stop the opening, or wait for it to end."
	},
	func(c CardFacts) string {
		// The pull request would stay open on GitHub with nothing in the
		// app to merge it or clean up after it.
		if c.PullRequest.State != PullRequestOpen {
			return ""
		}
		return fmt.Sprintf("%s of this card is open: approve it, or close it on GitHub, and the card ends once the app sees it closed.", c.PullRequest.name())
	},
	func(c CardFacts) string {
		// What follows the merge was cut short, and the next look at the
		// pull request finishes it, as done.
		if c.PullRequest.State != PullRequestMerged {
			return ""
		}
		return fmt.Sprintf("%s of this card was merged, so the task is done: show the pull request to finish what follows the merge.", c.PullRequest.name())
	},
}

// doneByMerge is why Done is disabled for a started task that nothing else
// holds open: its pull request is what says it is done.
const doneByMerge = "A started task is done when its pull request is merged: approve it, or drop the task."

// closingHeld says why the task of an open card cannot be closed by an
// action, the first of closingHolds that holds, and is empty when none does.
// Done is never the person's to press on a started task, since the merge
// closes it (doneByMerge).
func (c CardFacts) closingHeld(action Action) string {
	for _, hold := range closingHolds {
		if why := hold(c); why != "" {
			return why
		}
	}
	if action == MarkDone {
		return doneByMerge
	}
	return ""
}

// placed is where an open card stands.
type placed struct {
	state State
	label string
	lane  Lane
	steps []Step
	waits []Wait
}

// cardActions are the controls of a task that act on its card, which the
// step the card is at holds.
var cardActions = []Action{Start, Answer, Retry}

// stepControls returns the controls of a task that act on its card, in the
// order of the task's controls.
func stepControls(task []Control) []Control {
	held := []Control{}
	for _, control := range task {
		if slices.Contains(cardActions, control.Action) {
			held = append(held, control)
		}
	}
	return held
}

// place derives where an open card stands. The step it is at holds the
// controls given, and every other step none.
func place(c CardFacts, controls []Control) placed {
	steps := make([]Step, 0, len(c.Roles)+2)
	for _, role := range c.Roles {
		steps = append(steps, Step{ID: "role/" + role.Name, Kind: RoleStep, Label: role.Name})
	}
	pull, approve := len(c.Roles), len(c.Roles)+1
	steps = append(steps,
		Step{ID: "pull-request", Kind: PullRequestStep, Label: "Pull request"},
		Step{ID: "approve", Kind: ApproveStep, Label: "Approve"})

	// The steps behind the card: every role up to the last one that handed
	// the card on or the one that has it, every role once the pack is fully
	// run, the pull request once it was opened and shows the head of the
	// fully run card, and the approval once it was merged. A card sent back,
	// or given back on a conflict with its base, is handed on again from the
	// role it was given to (handoff.Facts.HandedOn), so the steps from that
	// role on, and the pull request, are open again until the card is fully
	// run and its pull request shows its new head.
	pr := c.PullRequest
	behind := 0
	for i, role := range c.Roles {
		if role.HandedOn {
			behind = i + 1
		}
	}
	// A role can hand the card on past the role after it. The card is then
	// at the step of the role that has it, and the steps it went past are
	// behind it, as they are once that role hands on in turn: the line and
	// the lane never disagree.
	if i := c.index(c.holder()); i > behind {
		behind = i
	}
	switch {
	case pr.State == PullRequestMerged:
		behind = len(steps)
	case pr.State == PullRequestClosed, pr.State == PullRequestOpen && c.FullyRun && !pr.Outdated:
		behind = approve
	case c.FullyRun:
		behind = max(behind, pull)
	}

	p := placed{lane: DoneLane, waits: []Wait{}}
	// mark and note are the state of the step the card is at, and why.
	mark, note := StepCurrent, ""

	holder := c.holder()
	// again says a role has the card, whatever became of its pull request.
	again := false
	switch {
	case c.Unreadable != "":
		// Nothing is known of where the card is, so it stands at the start
		// of its line and says why.
		behind = 0
		p.state, p.label, mark = Failed, "Failed", StepFailed
		p.lane = BacklogLane
		if len(c.Roles) > 0 {
			p.lane = RoleLane(c.Pack, c.Roles[0].Name)
		}
		note = because("The card could not be read", c.Unreadable)
		p.waits = append(p.waits, Wait{Kind: WaitFailed, Label: "Failed", What: "The card could not be read.", Text: c.Unreadable})

	case pr.State == PullRequestMerged:
		p.state, p.label = Merged, "Merged"

	case holder != "" || len(c.Questions) > 0 || c.Run.Running != NotRunning || c.Run.Preparation != "":
		// A role has the card, whatever became of its pull request.
		again = true
		p.lane = c.laneOf(holder, behind)
		var doing string
		p.state, p.label, mark, doing, p.waits = c.turn(holder)
		back := ""
		if i := c.index(holder); i >= 0 && i < behind {
			back = holder + " has the card again."
		}
		note = sentences(back, doing)

	case pr.State == PullRequestOpen && pr.Outdated:
		p.state, p.label = InReview, "In review"
		if pr.OpenBlocked != "" {
			note = sentences(pr.name()+" does not show the card's new commits yet.", pr.OpenBlocked)
			break
		}
		mark, note = StepWaiting, pr.name()+" waits to be updated with the card's new commits."
		p.waits = append(p.waits, Wait{Kind: WaitUpdate, Label: "Update", What: note})

	case pr.State == PullRequestOpen && c.FullyRun:
		p.state, p.label = InReview, "In review"
		if pr.ApproveBlocked != "" {
			note = pr.ApproveBlocked
			break
		}
		mark, note = StepWaiting, pr.name()+" waits for your approval."
		p.waits = append(p.waits, Wait{Kind: WaitApproval, Label: "Approval", What: note})

	case pr.State == PullRequestClosed:
		p.state, p.label = NotMerged, "Pull request closed"
		mark, note = StepNotReached, pr.name()+" was closed without being merged."

	case c.FullyRun && pr.NotOpened != "":
		p.state, p.label, mark = Failed, "Failed", StepFailed
		note = because("The pull request could not be opened", pr.NotOpened)
		p.waits = append(p.waits, Wait{Kind: WaitFailed, Label: "Failed", What: "The pull request could not be opened.", Text: pr.NotOpened})

	case c.FullyRun:
		p.state, p.label = FullyRun, "Fully run"
		note = "The pack is fully run, and its pull request is not open yet."

	default:
		// No role has anything to do, and the card did not go down its
		// whole pack: it stopped, and says so.
		p.state, p.label, mark = Failed, "Failed", StepFailed
		p.lane = c.laneOf("", behind)
		if behind < len(c.Roles) {
			note = "No role has work on this card, and " + c.Roles[behind].Name + " has not handed it on."
		} else {
			note = "The last handoff is not the head of the card's branch, so the pack is not fully run."
		}
		p.waits = append(p.waits, Wait{Kind: WaitFailed, Label: "Failed", What: note})
	}

	// held is why nothing is done with the pull request from the line now,
	// whatever its records say, and empty when they say it all.
	held := ""
	switch {
	case c.Unreadable != "":
		held = "The card could not be read."
	case again:
		held = "A role of this card has it again, so what the pull request holds is not settled."
	}
	// Send back and Update from base act on the card of an open pull
	// request, so the step the card is at holds them with its other
	// controls while its pull request is open.
	returns := []Control{}
	if pr.State == PullRequestOpen {
		returns = pr.returnControls(c.FullyRun, held)
	}
	controls = append(slices.Clone(controls), returns...)
	for i := range steps {
		switch {
		case i < behind:
			steps[i].State = StepDone
		case i == behind:
			steps[i].State, steps[i].Note = mark, note
		default:
			steps[i].State = StepNotReached
		}
		steps[i].StateLabel = stepStates[steps[i].State]
		steps[i].Controls = []Control{}
		if i == behind {
			steps[i].Controls = controls
		}
	}
	// Approve is at its step whatever the card does, as OfPullRequest
	// derives it: it is enabled only for a card that went down its whole
	// pack to the head its pull request shows, which is where the card is at
	// that step. The card's controls of a task (Start, Answer, Retry) are
	// never at that step, and Send back and Update from base follow Approve
	// there.
	steps[approve].Controls = []Control{pr.approveControl(held)}
	if behind == approve {
		steps[approve].Controls = append(steps[approve].Controls, returns...)
	}
	p.steps = steps
	return p
}

// turn says where a card a role has stands: its state, the state of the
// step it is at, what the role is doing in a sentence, and what waits on the
// person.
//
// A question comes first, since nothing goes on without its answer. Then a
// turn that runs now, which is newer than any failure. Then a failure, and
// last a turn that has not started.
func (c CardFacts) turn(holder string) (state State, label string, mark StepState, doing string, waits []Wait) {
	waits = []Wait{}
	for _, q := range c.Questions {
		waits = append(waits, Wait{Kind: WaitQuestion, Label: "Question", What: q.Role + " asks a question.", Text: q.Text, Question: q.ID})
	}
	failed, why := c.failedStep()
	running := c.Run.Running != NotRunning
	if failed != "" && !running {
		waits = append(waits, Wait{Kind: WaitFailed, Label: "Failed", What: failed + ".", Text: why})
	}

	turnOf := "A turn"
	if holder != "" {
		turnOf = "A turn of " + holder
	}
	switch {
	case len(c.Questions) == 1:
		return WaitingOnYou, "Waiting on you", StepWaiting, "1 question waits for your answer.", waits
	case len(c.Questions) > 1:
		return WaitingOnYou, "Waiting on you", StepWaiting, fmt.Sprintf("%d questions wait for your answer.", len(c.Questions)), waits
	case c.Run.Running == RunningElsewhere:
		return Working, "Working", StepCurrent, turnOf + " is running in another alamino program.", waits
	case running:
		return Working, "Working", StepCurrent, "", waits
	case failed != "":
		return Failed, "Failed", StepFailed, because(failed, why), waits
	case c.Run.Queued != "":
		return Queued, "Queued", StepCurrent, c.Run.Queued, waits
	}
	return Queued, "Queued", StepCurrent, "No turn of " + holder + " is running.", waits
}

// failedStep says what step of the card failed and why: the preparation of
// its worktree, or the last turn of the role that has the card. Both are
// empty when none did. Retry runs that step again.
func (c CardFacts) failedStep() (failed, why string) {
	holder := c.holder()
	switch {
	case c.Unreadable != "":
		return "", ""
	case c.Run.Preparation != "":
		return "The worktree of the card could not be prepared", c.Run.Preparation
	case holder == "":
		return "", ""
	}
	if failure := c.Run.Failure(); failure != nil && failure.Role == holder {
		return "The last turn of " + holder + " failed", failure.Reason
	}
	return "", ""
}

// holder is the role that has the card: the one that runs next, when it is
// a role of the pack.
func (c CardFacts) holder() string {
	if c.index(c.Next) < 0 {
		return ""
	}
	return c.Next
}

// index is the place of a role in the pack, or -1.
func (c CardFacts) index(role string) int {
	return slices.IndexFunc(c.Roles, func(r RoleFacts) bool { return r.Name == role })
}

// laneOf is the lane of a card that is not through its pack: the lane of
// the role that has it, or else of the role whose step it is at, or else of
// the last role.
func (c CardFacts) laneOf(holder string, behind int) Lane {
	switch {
	case holder != "":
		return RoleLane(c.Pack, holder)
	case len(c.Roles) == 0:
		return DoneLane
	case behind < len(c.Roles):
		return RoleLane(c.Pack, c.Roles[behind].Name)
	}
	return RoleLane(c.Pack, c.Roles[len(c.Roles)-1].Name)
}

// name is what a pull request is called in a sentence.
func (p PullRequestFacts) name() string {
	if p.Number > 0 {
		return fmt.Sprintf("Pull request #%d", p.Number)
	}
	return "The pull request"
}

// because ends what happened with why, when why is known.
func because(what, why string) string {
	if why == "" {
		return what + "."
	}
	return what + ": " + why
}

// sentences joins the sentences that say something.
func sentences(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), " ")
}
