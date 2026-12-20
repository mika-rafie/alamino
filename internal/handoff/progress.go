package handoff

import (
	"slices"

	"github.com/mika-rafie/alamino/internal/db"
)

// Next says which role of the card runs next, as Engine.Next does, from the
// records these facts were read with: one reading gives the facts and the
// role, so the two never disagree.
func (f Facts) Next() (Turn, bool) {
	return next(f.Records)
}

// HandedOn says a git_handoff of a role moved the card on down its pack: it
// reached a role after the sender, or it came from the last role, whose
// git_handoff is the terminal broadcast. Each such handoff passed the audit
// gate and was delivered, since a handoff is recorded only then.
//
// A handoff back to an earlier role does not count, and neither does a note:
// the role that sent it still has the card to hand on. Nor does one sent
// before a return gave the card back to this role or to one before it (a
// send back, or an update from base that conflicts): the card goes down the
// pack again from there.
func (f Facts) HandedOn(role string) bool {
	at := slices.IndexFunc(f.Roles, func(r RoleFacts) bool { return r.Name == role })
	if at < 0 {
		return false
	}
	last := at == len(f.Roles)-1
	since := f.reopenedBy(at)
	for _, h := range f.Records.Handoffs {
		if h.Type != db.HandoffGit || h.Sender != role || h.ID < since {
			continue
		}
		if last {
			return true
		}
		for _, to := range h.Recipients {
			if slices.IndexFunc(f.Roles, func(r RoleFacts) bool { return r.Name == to }) > at {
				return true
			}
		}
	}
	return false
}

// Asked is a question a role asked the person that has no answer yet.
type Asked struct {
	// ID is the number of the question.
	ID int64
	// Role is the role that asked it.
	Role string
	// Text is the question as the role wrote it: text from outside the app.
	Text string
}

// Unanswered returns the questions of the card that have no answer yet, in
// the order they were asked. They are the ones RoleFacts.Questions counts.
func (f Facts) Unanswered() []Asked {
	var asked []Asked
	for _, q := range f.Records.Questions {
		if !q.AnsweredAt.IsZero() {
			continue
		}
		for _, item := range f.Records.Items {
			if item.ID == q.ItemID {
				asked = append(asked, Asked{ID: q.ID, Role: item.Role, Text: q.Text})
			}
		}
	}
	return asked
}
