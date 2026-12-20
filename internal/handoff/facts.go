package handoff

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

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
	turn, ok := next(r)
	return turn, ok, nil
}

// next is Next for the records of a card as they were read.
func next(r db.CardRecords) (Turn, bool) {
	if busy := inProcess(r, ""); len(busy) > 0 {
		return Turn{Card: r.Card, Role: busy[0].Role, Item: busy[0].ID, Resume: true}, true
	}
	if next := waiting(r, ""); len(next) > 0 {
		return Turn{Card: r.Card, Role: next[0].Role, Item: next[0].ID}, true
	}
	return Turn{}, false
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
	// terminal broadcast is recorded after the last return that gave the
	// card back to a role, its audited commit is the head of the card's
	// branch, or a clean update from base made the head on top of it, and no
	// role has anything waiting or in process.
	FullyRun bool
	// base is what Base says, worked out when the facts were read.
	base string
}

// Facts reads what is recorded of a card, and where its branch is.
func (e *Engine) Facts(ctx context.Context, cardID int64) (Facts, error) {
	return e.Reader().Facts(ctx, cardID)
}

// Reader reads the facts of many cards, as a board does. It looks at the
// branches of the clone of each project once, whatever the number of its
// cards, so it is meant for one read and then dropped.
type Reader struct {
	e     *Engine
	heads map[int64]branchHeads
}

// branchHeads is what one look at the branches of a clone found.
type branchHeads struct {
	heads map[string]string
	err   error
}

// Reader returns a Reader that has looked at no clone yet.
func (e *Engine) Reader() *Reader {
	return &Reader{e: e, heads: map[int64]branchHeads{}}
}

// head returns the commit the branch of a card is at.
func (rd *Reader) head(ctx context.Context, task db.Task, branch string) (string, error) {
	seen, looked := rd.heads[task.ProjectID]
	if !looked {
		seen.heads, seen.err = rd.e.cloneOf(task).BranchHeads(ctx)
		rd.heads[task.ProjectID] = seen
	}
	if seen.err != nil {
		return "", seen.err
	}
	head, ok := seen.heads[branch]
	if !ok {
		return "", fmt.Errorf("the branch %s of the card is not in the app's clone of its project", branch)
	}
	return head, nil
}

// base returns the commit the work of a card at head is counted from: the
// commit of the default branch that the last update from base whose merge
// the branch holds merged, or else the one the card started from. A merge
// that conflicts counts while it is being resolved, before any commit is
// made on the head it was left on. A merge that did not reach the branch,
// a clean one recorded whose fast-forward failed or a conflicting one the
// author dropped for a commit of its own, is not counted.
func (rd *Reader) base(ctx context.Context, r db.CardRecords, head string) (string, error) {
	for i := len(r.Returns) - 1; i >= 0; i-- {
		ret := r.Returns[i]
		switch {
		case ret.Kind != db.ReturnUpdate:
			continue
		case ret.Made == head, ret.Made == "" && ret.Head == head:
			return ret.Merged, nil
		}
		held, err := rd.e.cloneOf(r.Task).IsAncestor(ctx, ret.Merged, head)
		if err != nil {
			return "", err
		}
		if held {
			return ret.Merged, nil
		}
	}
	return r.Card.BaseCommit, nil
}

// Facts reads what is recorded of a card, and where its branch is.
func (rd *Reader) Facts(ctx context.Context, cardID int64) (Facts, error) {
	r, err := rd.e.db.CardRecords(ctx, cardID)
	if err != nil {
		return Facts{}, err
	}
	p, err := rd.e.pack(r.Card)
	if err != nil {
		return Facts{}, err
	}
	f := Facts{Records: r}
	if f.Head, err = rd.head(ctx, r.Task, r.Card.Branch); err != nil {
		return Facts{}, err
	}
	if f.base, err = rd.base(ctx, r, f.Head); err != nil {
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
	// A terminal broadcast from before the last return is behind the card
	// no more, and the branch ends at it, or at a merge commit a clean update
	// made on top of it.
	f.FullyRun = f.Terminal != nil && f.Terminal.ID > f.reopenedBy(len(f.Roles)-1) &&
		slices.Contains(f.ends(), f.Head) && open == 0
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
