package handoff

import (
	"context"
	"errors"
	"slices"

	"github.com/mika-rafie/alamino/internal/db"
)

// A return gives a card that has a pull request back to its pack, or brings
// the default branch into it. Swarm-forge has no such thing: its pack ends
// at the terminal broadcast. In alamino a person reads the pull request of a
// card, and two actions take the card on from there.
//
// A send back delivers the person's comment to the entry role of the pack,
// and the card goes down the whole pack again on the same branch. An update
// from base whose merge conflicts delivers the conflict to the role that
// writes the change (pack.Author), and the card goes down the pack again
// from that role. Each is recorded as a return, with a handoff from no role
// of type task, as the task the card started with is: the app gives the
// card, so no role passes the audit gate for it, and the items it makes
// wait, are taken and are completed as any other. An update whose merge is
// clean gives the card to no role, and is recorded with the merge commit
// the app made, which the card's branch then ends at (Facts.FullyRun).

// ErrCardBusy is returned when a card is given back while a role of it has
// work waiting or in process: the roles share the card's worktree, and the
// card goes down its pack again only once it is through.
var ErrCardBusy = errors.New("a role of the card has work waiting or in process")

// The senders ready_for_next.sh names for the items of a return, which no
// role sent.
const (
	SendBackSender = "(Send Back)"
	UpdateSender   = "(Update From Base)"
)

// SendBack gives a card back to the entry role of its pack with a person's
// comment on its pull request. head is the commit the card's branch is at.
func (e *Engine) SendBack(ctx context.Context, cardID int64, comment, head string) error {
	return e.giveBack(ctx, cardID, func(r db.CardRecords) (db.NewReturn, error) {
		p, err := e.pack(r.Card)
		if err != nil {
			return db.NewReturn{}, err
		}
		return db.NewReturn{Kind: db.ReturnSendBack, To: p.Entry().Name, Comment: comment, Head: head}, nil
	})
}

// Conflicted gives a card back to the role of its pack that writes the
// change, once a merge of the default branch at merged into the card's
// branch at head conflicts and the conflict is left in its worktree.
func (e *Engine) Conflicted(ctx context.Context, cardID int64, head, merged string) error {
	return e.giveBack(ctx, cardID, func(r db.CardRecords) (db.NewReturn, error) {
		p, err := e.pack(r.Card)
		if err != nil {
			return db.NewReturn{}, err
		}
		return db.NewReturn{Kind: db.ReturnUpdate, To: p.Author().Name, Head: head, Merged: merged}, nil
	})
}

// Updated records a clean merge of the default branch at merged into the
// card's branch at head: made is the merge commit, and no role is given the
// card.
func (e *Engine) Updated(ctx context.Context, cardID int64, head, merged, made string) error {
	return e.giveBack(ctx, cardID, func(db.CardRecords) (db.NewReturn, error) {
		return db.NewReturn{Kind: db.ReturnUpdate, Head: head, Merged: merged, Made: made}, nil
	})
}

// giveBack records a return of a card, refused while a role has work on it.
func (e *Engine) giveBack(ctx context.Context, cardID int64, of func(db.CardRecords) (db.NewReturn, error)) error {
	return e.db.ChangeCard(ctx, cardID, func(r db.CardRecords, c *db.CardChange) error {
		if slices.ContainsFunc(r.Items, func(item db.InboxItem) bool { return item.Waiting() || item.InProcess() }) {
			return ErrCardBusy
		}
		n, err := of(r)
		if err != nil {
			return err
		}
		_, err = c.Return(n, e.now())
		return err
	})
}

// reopenedBy returns the id of the last handoff of a return that gave the
// card to the role at a place of the pack or to one before it, and 0 when
// none did. A handoff of that role before it is behind the card no more:
// the card goes down the pack again from there.
func (f Facts) reopenedBy(at int) int64 {
	var last int64
	for _, ret := range f.Records.Returns {
		h, ok := f.Records.Handoff(ret.HandoffID)
		if !ok || len(h.Recipients) == 0 {
			continue
		}
		if to := slices.IndexFunc(f.Roles, func(r RoleFacts) bool { return r.Name == h.Recipients[0] }); to >= 0 && to <= at {
			last = max(last, h.ID)
		}
	}
	return last
}

// ends returns the commits the work of a card that went down its pack ends
// at: the commit of its terminal broadcast, and each merge commit a clean
// update made on top of one of them.
func (f Facts) ends() []string {
	if f.Terminal == nil {
		return nil
	}
	ends := []string{f.Terminal.Commit}
	for _, ret := range f.Records.Returns {
		if ret.Made != "" && slices.Contains(ends, ret.Head) {
			ends = append(ends, ret.Made)
		}
	}
	return ends
}

// Base is the commit the work of the card is counted from: the commit of the
// default branch the last update from base merged, or else the one the card
// started from.
func (f Facts) Base() string {
	base := f.Records.Card.BaseCommit
	for _, ret := range f.Records.Returns {
		if ret.Kind == db.ReturnUpdate {
			base = ret.Merged
		}
	}
	return base
}
