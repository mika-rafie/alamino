package core

import (
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/roleturn"
)

// The steps of a turn, as the role_turn table stores them: why a call of a
// role's agent was made.
const (
	// stepWork is the first run of an item.
	stepWork = "work"
	// stepAudit resumes a run whose handoff the audit gate challenged.
	stepAudit = "audit"
	// stepAnswer resumes a run with the answer to the question it asked.
	stepAnswer = "answer"
	// stepContinue resumes a run that ended with its item still in process,
	// having handed off, completed and asked nothing.
	stepContinue = "continue"
	// stepResume resumes a run that was stopped because alamino stopped.
	stepResume = "resume"
	// stepRetry is a new run of an item in the place of one that failed,
	// asked for by a person.
	stepRetry = "retry"
)

// automatic says a step is a resume the engine makes on its own, which is
// bounded, as against one a person or a new item asks for.
func automatic(step string) bool {
	return step == stepAudit || step == stepContinue || step == stepResume
}

// maxAutomatic is how many resumes in a row the engine makes on one item.
// It is the bound internal/status is given with the count of those resumes
// (status.RunFacts.Resumes), and the status says the role failed once it
// is reached: a role that never finishes ends there, with a reason and a
// Retry, and does not run for ever.
const maxAutomatic = 5

// stepKind is what a card is at, as its records say.
type stepKind int

const (
	// atNothing is a card no role has anything to do on: it went down the
	// whole pack, or its last role handed nothing on.
	atNothing stepKind = iota
	// atPrepare is a card whose worktree is to be made ready with the
	// confirmed recipe.
	atPrepare
	// atTurn is a card whose next turn can run now.
	atTurn
	// atGoing is a card whose preparation or turn is recorded as going on.
	atGoing
	// atQuestion is a card a role waits on the person for: it asked a
	// question that has no answer.
	atQuestion
	// atFailed is a card whose preparation or last turn failed, with no
	// retry asked.
	atFailed
)

// cardStep is what a card is at and, for a turn, what runs next. It is
// derived from the records each time, and never stored.
type cardStep struct {
	kind stepKind
	// role, item and step are the turn that runs next, or that goes on or
	// failed.
	role string
	item int64
	step string
	// question is the question waited on, or answered and not yet given to
	// the role.
	question *db.Question
	// session is the turn whose session a resume continues, and nil for a
	// new run.
	session *db.RoleTurn
	// going is the turn that goes on, for atGoing, and nil while the
	// preparation goes on.
	going *db.RoleTurn
	// prepare says the step is the preparation of the worktree.
	prepare bool
	// reason says why the step failed.
	reason string
	// resumes counts the resumes in a row the engine made on its own on the
	// item, for a turn that would be one more.
	resumes int
	// fullyRun says the card went down the whole pack.
	fullyRun bool
	// clear says the last turn of the card did not end as a turn ends by
	// itself: a program that stopped left it, or it failed or ran out of
	// time. What it started may still stand in the worktree, so the turn
	// that follows stops that first, and does not start when it cannot.
	clear bool
}

// runnable says the engine can run the step now.
func (s cardStep) runnable() bool { return s.kind == atPrepare || s.kind == atTurn }

// cardRead is everything recorded of a card that what it is at is derived
// from.
type cardRead struct {
	card  db.Card
	facts handoff.Facts
	// next is the role that runs next, when hasNext.
	next    handoff.Turn
	hasNext bool
	turns   []db.RoleTurn
	// setup is the last preparation of the worktree, and nil before the
	// first.
	setup *db.CardSetup
}

// running says a turn of a card is recorded as going on, or the card waits
// to run again: what it is at is its preparation or a turn of a role that
// the status does not say failed. A card that went down its whole pack,
// waits on the person, failed or has nothing left to run does not, unless
// a turn is still recorded as going on, such as the last turn of a card
// that went down its whole pack while it ran.
func (r cardRead) running() bool {
	for _, t := range r.turns {
		if t.Going() {
			return true
		}
	}
	if r.facts.FullyRun {
		return false
	}
	switch step := stepOf(r, false); step.kind {
	case atPrepare, atGoing:
		return true
	case atTurn:
		return runFacts(step, Nowhere).Failure() == nil
	}
	return false
}

// stepOf derives what a card is at from its records.
//
// The program that runs the cards asks with stale set: it runs every turn
// and preparation, so one recorded as going on that it is not running was
// left by a program that stopped, and is run again. Any other program sees
// it going on.
//
// What follows a turn is read from what the role recorded with its helper
// commands. A role that handed its item off or completed it is done with
// it, and the next role runs. A role whose handoff the audit gate
// challenged is resumed for the audit step. A role that asked a question
// waits for the answer, which resumes it. A role that did none of these is
// resumed to finish, and so is a run that was stopped. Each of those
// resumes is counted, and internal/status says whether the count reached
// its bound (runFacts). A run that failed or passed its wall time waits for
// a person to retry it.
func stepOf(r cardRead, stale bool) cardStep {
	switch s := r.setup; {
	case s == nil:
		return cardStep{kind: atPrepare, prepare: true}
	case s.Going() && stale:
		return cardStep{kind: atPrepare, prepare: true}
	case s.Going():
		return cardStep{kind: atGoing, prepare: true}
	case !s.Passed && s.RetriedAt.IsZero():
		return cardStep{kind: atFailed, prepare: true, reason: s.Reason}
	case !s.Passed:
		return cardStep{kind: atPrepare, prepare: true}
	}
	if r.facts.FullyRun {
		return cardStep{kind: atNothing, fullyRun: true}
	}
	if !r.hasNext {
		return cardStep{kind: atNothing}
	}
	role, item := r.next.Role, r.next.Item
	clear := len(r.turns) > 0 && r.turns[len(r.turns)-1].Kind != string(roleturn.Ended)
	turn := func(step string) cardStep {
		return cardStep{kind: atTurn, role: role, item: item, step: step, clear: clear}
	}
	mine := itemTurns(r.turns, item)
	var last db.RoleTurn
	if len(mine) > 0 {
		last = mine[len(mine)-1]
	}
	if len(mine) > 0 && last.Going() {
		if !stale {
			return cardStep{kind: atGoing, role: role, item: item, step: last.Step, going: &last}
		}
		// A call a program left when it stopped: it ends as one that was
		// stopped, which the program that runs the cards records when it
		// starts.
		last.Kind = string(roleturn.Stopped)
	}
	// A question waits for its answer, whatever became of the run that
	// asked it.
	q := lastQuestion(r.facts.Records, item)
	if r.next.Resume && q != nil && q.AnsweredAt.IsZero() {
		return cardStep{kind: atQuestion, role: role, item: item, question: q}
	}
	if len(mine) == 0 {
		return turn(stepWork)
	}
	if !last.RetriedAt.IsZero() {
		return turn(stepRetry)
	}
	resume := func(step string, question *db.Question) cardStep {
		s := turn(step)
		s.question = question
		s.session = sessionOf(mine)
		if automatic(step) {
			s.resumes = automaticInARow(mine)
		}
		return s
	}
	switch roleturn.Kind(last.Kind) {
	case roleturn.Failed, roleturn.TimedOut:
		return cardStep{kind: atFailed, role: role, item: item, step: last.Step, reason: last.Reason}
	case roleturn.Stopped:
		return resume(stepResume, nil)
	}
	if !r.next.Resume {
		// The item waits: the run that took it gave it back. It runs anew.
		return turn(stepWork)
	}
	if q != nil && !answerGiven(mine, q.ID) {
		return resume(stepAnswer, q)
	}
	if pendingAudit(r.facts, role) {
		return resume(stepAudit, nil)
	}
	return resume(stepContinue, nil)
}

// itemTurns returns the turns of an item in order, without the calls that
// were stopped before their agent started: those ran nothing, and the call
// that takes their place is the same step again.
func itemTurns(turns []db.RoleTurn, item int64) []db.RoleTurn {
	var mine []db.RoleTurn
	for _, t := range turns {
		if t.ItemID != item {
			continue
		}
		if t.Kind == string(roleturn.Stopped) && t.StartedAt.IsZero() {
			continue
		}
		mine = append(mine, t)
	}
	return mine
}

// sessionOf returns the last turn of an item that reported a session, which
// a resume continues, and nil when none did. A retry started a session of
// its own, so nothing before it is looked at.
func sessionOf(mine []db.RoleTurn) *db.RoleTurn {
	for i := len(mine) - 1; i >= 0; i-- {
		if mine[i].Session != "" {
			return &mine[i]
		}
		if mine[i].Step == stepRetry {
			break
		}
	}
	return nil
}

// automaticInARow counts the resumes the engine made on its own at the end
// of the turns of an item.
func automaticInARow(mine []db.RoleTurn) int {
	n := 0
	for i := len(mine) - 1; i >= 0 && automatic(mine[i].Step); i-- {
		n++
	}
	return n
}

// lastQuestion returns the last question asked on an item, or nil.
func lastQuestion(r db.CardRecords, item int64) *db.Question {
	var last *db.Question
	for i, q := range r.Questions {
		if q.ItemID == item {
			last = &r.Questions[i]
		}
	}
	return last
}

// answerGiven says a turn gave a role the answer to a question.
func answerGiven(mine []db.RoleTurn, question int64) bool {
	for _, t := range mine {
		if t.QuestionID == question {
			return true
		}
	}
	return false
}

// pendingAudit says the audit gate challenged a handoff of a role, and the
// role has not handed off again.
func pendingAudit(f handoff.Facts, role string) bool {
	for _, rf := range f.Roles {
		if rf.Name == role {
			return rf.PendingAudit
		}
	}
	return false
}
