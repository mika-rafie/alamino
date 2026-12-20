package handoff

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/mika-rafie/alamino/internal/clone"
	"github.com/mika-rafie/alamino/internal/db"
)

// Turn is the role of a card that runs next.
type Turn struct {
	Card db.Card
	Role string
	// Item is the number of the inbox item the role runs for: the first it
	// has in process, or else the first that waits for it.
	Item int64
	// Resume says the role has work in process: it was stopped before it
	// finished, and runs again on the same work.
	Resume bool
}

// Next says which role of a card runs next: the role that has work in
// process, which a program that stopped left unfinished, or else the role
// of the first item that waits, by priority and then in the order sent. It
// is false when no role has anything to do.
//
// The roles of a card share its worktree, so one runs at a time.
func (e *Engine) Next(ctx context.Context, cardID int64) (Turn, bool, error) {
	r, err := e.db.CardRecords(ctx, cardID)
	if err != nil {
		return Turn{}, false, err
	}
	if busy := inProcess(r, ""); len(busy) > 0 {
		return Turn{Card: r.Card, Role: busy[0].Role, Item: busy[0].ID, Resume: true}, true, nil
	}
	if next := waiting(r, ""); len(next) > 0 {
		return Turn{Card: r.Card, Role: next[0].Role, Item: next[0].ID}, true, nil
	}
	return Turn{}, false, nil
}

// Turns is Next for every card whose task is open, in the order the cards
// were started. A program that starts again runs these: a role that was
// stopped resumes its work, which was neither lost nor done twice.
func (e *Engine) Turns(ctx context.Context) ([]Turn, error) {
	cards, err := e.db.Cards(ctx)
	if err != nil {
		return nil, err
	}
	var turns []Turn
	for _, card := range cards {
		turn, ok, err := e.Next(ctx, card.ID)
		if err != nil {
			return nil, err
		}
		if ok {
			turns = append(turns, turn)
		}
	}
	return turns, nil
}

// RoleFacts is what is recorded of one role of a card.
type RoleFacts struct {
	Name string
	// Waiting and InProcess count its inbox items in each state.
	Waiting   int
	InProcess int
	// Handoffs counts its git_handoffs. Each passed the audit gate and was
	// delivered, since a handoff is recorded only then.
	Handoffs int
	// Audits counts the challenges of the audit gate, and PendingAudit says
	// one waits for the role to hand off again.
	Audits       int
	PendingAudit bool
	// Questions counts the questions it asked that have no answer yet.
	Questions int
}

// Facts is what is recorded of a card, with what it means for its pack.
// The status of a card is derived from it.
type Facts struct {
	Records db.CardRecords
	// Roles are the roles of the card's pack, in order.
	Roles []RoleFacts
	// Terminal is the last terminal broadcast of the card, the git_handoff
	// of the last role, and nil before there is one.
	Terminal *db.Handoff
	// Head is the commit the card's branch is at.
	Head string
	// FullyRun says the card went down the whole pack: the last role's
	// terminal broadcast is recorded, its audited commit is the head of the
	// card's branch, and no role has anything waiting or in process.
	FullyRun bool
}

// Facts reads what is recorded of a card, and where its branch is.
func (e *Engine) Facts(ctx context.Context, cardID int64) (Facts, error) {
	r, err := e.db.CardRecords(ctx, cardID)
	if err != nil {
		return Facts{}, err
	}
	p, err := e.pack(r.Card)
	if err != nil {
		return Facts{}, err
	}
	f := Facts{Records: r}
	// A card is recorded before its branch is made with its worktree, so a
	// card whose branch is not made yet is at the commit it starts from.
	f.Head, err = e.cloneOf(r.Task).BranchHead(ctx, r.Card.Branch)
	switch {
	case errors.Is(err, clone.ErrNoBranch):
		f.Head = r.Card.BaseCommit
	case err != nil:
		return Facts{}, err
	}
	byRole := map[string]*RoleFacts{}
	for _, role := range p.Roles() {
		f.Roles = append(f.Roles, RoleFacts{Name: role.Name})
	}
	for i := range f.Roles {
		byRole[f.Roles[i].Name] = &f.Roles[i]
	}
	open := 0
	for _, item := range r.Items {
		rf := byRole[item.Role]
		switch {
		case rf == nil:
		case item.Waiting():
			rf.Waiting++
			open++
		case item.InProcess():
			rf.InProcess++
			open++
		}
	}
	last := p.Last().Name
	for i, h := range r.Handoffs {
		if h.Type != db.HandoffGit {
			continue
		}
		if rf := byRole[h.Sender]; rf != nil {
			rf.Handoffs++
		}
		if h.Sender == last {
			f.Terminal = &r.Handoffs[i]
		}
	}
	for _, a := range r.Audits {
		if rf := byRole[a.Role]; rf != nil {
			rf.Audits++
			rf.PendingAudit = rf.PendingAudit || a.SettledAt.IsZero()
		}
	}
	for _, q := range r.Questions {
		for _, item := range r.Items {
			if item.ID == q.ItemID && q.AnsweredAt.IsZero() {
				if rf := byRole[item.Role]; rf != nil {
					rf.Questions++
				}
			}
		}
	}
	f.FullyRun = f.Terminal != nil && f.Terminal.Commit == f.Head && open == 0
	return f, nil
}

// Ask stores the question a role asks the person while it works on an item,
// as pack_dashboard_request.sh clarify, and returns its number. The role's
// work stays in process until the answer comes.
func (e *Engine) Ask(ctx context.Context, s Seat, questionPath string) (int64, error) {
	data, err := readSmall(questionPath, "Question file")
	if err != nil {
		return 0, err
	}
	if !utf8.Valid(data) {
		return 0, refuse(1, "The question is not UTF-8 text: %s", questionPath)
	}
	text := strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
	if text == "" || strings.ContainsRune(text, 0) {
		return 0, refuse(1, "Missing clarification question: %s holds none.", questionPath)
	}
	var id int64
	err = e.db.ChangeCard(ctx, s.Card.ID, func(r db.CardRecords, c *db.CardChange) error {
		mine := inProcess(r, s.Role.Name)
		if len(mine) == 0 {
			return refuse(1, "Nothing is in process for %s on this card: a role asks while it works on an item.", s.Role.Name)
		}
		id, err = c.Ask(mine[0].ID, text, e.now())
		return err
	})
	return id, err
}

// Answer stores the person's answer to a question a role asked.
func (e *Engine) Answer(ctx context.Context, questionID int64, answer string) error {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return fmt.Errorf("an answer says something")
	}
	return e.db.AnswerQuestion(ctx, questionID, answer, e.now())
}
