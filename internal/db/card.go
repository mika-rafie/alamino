package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrCardExists is returned when a card is started for a task that has one.
var ErrCardExists = errors.New("the task has a card already")

// ErrAnswered is returned when a question that has an answer is answered
// again.
var ErrAnswered = errors.New("the question has an answer already")

// ErrCardChanged is returned when a change of a card asks for an inbox item
// to move from a state it is no longer in.
var ErrCardChanged = errors.New("the records of the card changed")

// The types of a handoff.
const (
	// HandoffTask is the item the app gives the role a card starts with.
	HandoffTask = "task"
	// HandoffGit is a role's handoff of a commit.
	HandoffGit = "git_handoff"
	// HandoffNote is a role's short note.
	HandoffNote = "note"
)

// Card is one row of the card table.
type Card struct {
	ID     int64
	TaskID int64
	// Pack is the name of the pack the card goes down.
	Pack string
	// Branch is the card's branch in the app's clone, and BaseCommit the
	// commit of origin's default branch it started from.
	Branch     string
	BaseCommit string
	StartedAt  time.Time
}

// NewCard is what a card is started with. Entry is the role the card starts
// with, which is given the card's task as its first inbox item.
type NewCard struct {
	TaskID     int64
	Pack       string
	Branch     string
	BaseCommit string
	Entry      string
	At         time.Time
}

// Handoff is one row of the handoff table.
type Handoff struct {
	ID     int64
	CardID int64
	// Sender is the role that sent it, and empty for the task the app gives.
	Sender string
	// Type is HandoffTask, HandoffGit or HandoffNote.
	Type string
	// Recipients are the roles it was sent to, in the order written.
	Recipients []string
	Priority   int
	// Commit is the full id of the commit of a git_handoff.
	Commit string
	// Message is the message of a note.
	Message string
	SentAt  time.Time
}

// InboxItem is one row of the inbox_item table: a handoff as one role
// received it.
type InboxItem struct {
	ID        int64
	HandoffID int64
	Role      string
	// DequeuedAt is the zero time while the item waits.
	DequeuedAt time.Time
	// BaseCommit is the head of the card's worktree when it was dequeued.
	BaseCommit string
	// CompletedAt is the zero time until the item is done.
	CompletedAt time.Time
}

// Waiting says the item waits for its role to take it.
func (i InboxItem) Waiting() bool { return i.DequeuedAt.IsZero() }

// InProcess says the role took the item and has not finished it.
func (i InboxItem) InProcess() bool { return !i.DequeuedAt.IsZero() && i.CompletedAt.IsZero() }

// Audit is one row of the handoff_audit table: one challenge of the audit
// gate.
type Audit struct {
	ID     int64
	CardID int64
	Role   string
	// Candidate names the handoff that was challenged, by a digest.
	Candidate    string
	Commit       string
	ChallengedAt time.Time
	// SettledAt is the zero time while the challenge is pending.
	SettledAt time.Time
}

// Question is one row of the card_question table.
type Question struct {
	ID int64
	// ItemID is the inbox item the role was working on when it asked.
	ItemID  int64
	Text    string
	AskedAt time.Time
	// Answer is empty and AnsweredAt the zero time until it is answered.
	Answer     string
	AnsweredAt time.Time
}

// The kinds of a return of a card.
const (
	// ReturnSendBack is a person sending the pull request of a card back to
	// its pack, with a comment.
	ReturnSendBack = "send-back"
	// ReturnUpdate is the app bringing the default branch into a card's
	// branch: Update from base.
	ReturnUpdate = "update"
)

// Return is one row of the card_return table: the pull request of a card
// sent back to its pack, or the default branch brought into it.
type Return struct {
	ID     int64
	CardID int64
	// Kind is ReturnSendBack or ReturnUpdate.
	Kind string
	// HandoffID is the handoff that gave the card back to a role, and 0 for
	// an update whose merge was clean, which gave it to none.
	HandoffID int64
	// Comment is the person's comment of a send back.
	Comment string
	// Head is the commit the card's branch was at when it was asked.
	Head string
	// Merged is the commit of the default branch an update merged, and Made
	// the merge commit the app made when the merge was clean.
	Merged string
	Made   string
	At     time.Time
}

// CardRecords is everything recorded of a card, each list in the order it
// was recorded.
type CardRecords struct {
	Card      Card
	Task      Task
	Handoffs  []Handoff
	Items     []InboxItem
	Audits    []Audit
	Questions []Question
	Returns   []Return
}

// ReturnOf returns the return a handoff delivered, and false for a handoff
// that is no return.
func (r CardRecords) ReturnOf(handoffID int64) (Return, bool) {
	for _, ret := range r.Returns {
		if ret.HandoffID != 0 && ret.HandoffID == handoffID {
			return ret, true
		}
	}
	return Return{}, false
}

// Handoff returns the handoff of that id among the records.
func (r CardRecords) Handoff(id int64) (Handoff, bool) {
	for _, h := range r.Handoffs {
		if h.ID == id {
			return h, true
		}
	}
	return Handoff{}, false
}

// querier is what both a database and a transaction read with.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const cardColumns = `id, task_id, pack, branch, base_commit, started_at`

func scanCard(row scanner) (Card, error) {
	var (
		c       Card
		started string
	)
	err := row.Scan(&c.ID, &c.TaskID, &c.Pack, &c.Branch, &c.BaseCommit, &started)
	if errors.Is(err, sql.ErrNoRows) {
		return Card{}, ErrNotFound
	}
	if err != nil {
		return Card{}, fmt.Errorf("read card: %w", err)
	}
	if c.StartedAt, err = parseTime(started); err != nil {
		return Card{}, err
	}
	return c, nil
}

// StartCard stores a new card of an open task, with the task given to the
// entry role as its first inbox item, in one transaction. It returns
// ErrNotOpen for a closed task, ErrNotFound for no task, and ErrCardExists
// when the task has a card.
func (d *DB) StartCard(ctx context.Context, n NewCard) (card Card, err error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return Card{}, fmt.Errorf("start a card: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	task, err := scanTask(tx.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM task WHERE id = ?`, n.TaskID))
	if err != nil {
		return Card{}, err
	}
	if task.ClosedAs != "" {
		return Card{}, ErrNotOpen
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM card WHERE task_id = ?)`, n.TaskID).Scan(&exists); err != nil {
		return Card{}, fmt.Errorf("start a card: %w", err)
	}
	if exists {
		return Card{}, ErrCardExists
	}
	var id int64
	if err = tx.QueryRowContext(ctx,
		`INSERT INTO card (task_id, pack, branch, base_commit, started_at) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		n.TaskID, n.Pack, n.Branch, n.BaseCommit, timeText(n.At)).Scan(&id); err != nil {
		return Card{}, fmt.Errorf("start a card: %w", err)
	}
	change := &CardChange{ctx: ctx, tx: tx, cardID: id}
	if _, err = change.Send(NewHandoff{
		Type: HandoffTask, Recipients: []string{n.Entry}, Priority: 50,
		Items: []NewItem{{Role: n.Entry}},
	}, n.At); err != nil {
		return Card{}, err
	}
	if card, err = scanCard(tx.QueryRowContext(ctx, `SELECT `+cardColumns+` FROM card WHERE id = ?`, id)); err != nil {
		return Card{}, err
	}
	if err = tx.Commit(); err != nil {
		return Card{}, fmt.Errorf("start a card: %w", err)
	}
	return card, nil
}

// Card returns the card with this id, or ErrNotFound.
func (d *DB) Card(ctx context.Context, id int64) (Card, error) {
	return scanCard(d.sql.QueryRowContext(ctx, `SELECT `+cardColumns+` FROM card WHERE id = ?`, id))
}

// CardOfTask returns the card of a task, or ErrNotFound when it has none.
func (d *DB) CardOfTask(ctx context.Context, taskID int64) (Card, error) {
	return scanCard(d.sql.QueryRowContext(ctx, `SELECT `+cardColumns+` FROM card WHERE task_id = ?`, taskID))
}

// Cards returns the cards whose task is open, the oldest first.
func (d *DB) Cards(ctx context.Context) ([]Card, error) {
	return d.OpenCards(ctx, 0)
}

// OpenCards returns the cards whose task is open in one project, or in
// every project for 0, the oldest first.
func (d *DB) OpenCards(ctx context.Context, projectID int64) ([]Card, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT `+prefixed("card", cardColumns)+` FROM card JOIN task ON task.id = card.task_id
		 WHERE task.closed_as = '' AND (?1 = 0 OR task.project_id = ?1) ORDER BY card.id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("read cards: %w", err)
	}
	defer rows.Close()
	var cards []Card
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read cards: %w", err)
	}
	return cards, nil
}

// KnownCard is a card with the project of its task and whether its task is
// closed, which says the card ended.
type KnownCard struct {
	Card
	ProjectID int64
	Ended     bool
}

// AllCards returns every card there is, of open and of closed tasks, the
// oldest first.
func (d *DB) AllCards(ctx context.Context) ([]KnownCard, error) {
	return readRows(ctx, d.sql, func(row scanner) (KnownCard, error) {
		var (
			k                KnownCard
			started, closing string
		)
		if err := row.Scan(&k.ID, &k.TaskID, &k.Pack, &k.Branch, &k.BaseCommit, &started, &k.ProjectID, &closing); err != nil {
			return KnownCard{}, fmt.Errorf("read card: %w", err)
		}
		k.Ended = closing != ""
		var err error
		k.StartedAt, err = parseTime(started)
		return k, err
	}, `SELECT `+prefixed("card", cardColumns)+`, task.project_id, task.closed_as FROM card JOIN task ON task.id = card.task_id ORDER BY card.id`)
}

// prefixed writes each column of a list as a column of a table.
func prefixed(table, columns string) string {
	list := strings.Split(columns, ", ")
	for i, column := range list {
		list[i] = table + "." + column
	}
	return strings.Join(list, ", ")
}

// CardRecords returns everything recorded of a card, as one reading.
func (d *DB) CardRecords(ctx context.Context, id int64) (CardRecords, error) {
	tx, err := d.sql.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CardRecords{}, fmt.Errorf("read a card: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	return loadCard(ctx, tx, id)
}

// ChangeCard reads the records of a card and calls change with them, in one
// transaction that holds the database for writing from its start, so what
// change decides from the records is still true when it writes. When change
// returns an error nothing it wrote is kept.
func (d *DB) ChangeCard(ctx context.Context, id int64, change func(CardRecords, *CardChange) error) (err error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("change a card: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	records, err := loadCard(ctx, tx, id)
	if err != nil {
		return err
	}
	if err = change(records, &CardChange{ctx: ctx, tx: tx, cardID: id}); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("change a card: %w", err)
	}
	return nil
}

// AnswerQuestion stores the answer to a question. It returns ErrAnswered
// when it has one, whichever program gave it, and ErrNotFound when there is
// no such question.
func (d *DB) AnswerQuestion(ctx context.Context, id int64, answer string, at time.Time) error {
	result, err := d.sql.ExecContext(ctx,
		`UPDATE card_question SET answer = ?, answered_at = ? WHERE id = ? AND answered_at = ''`,
		answer, timeText(at), id)
	if err != nil {
		return fmt.Errorf("answer question %d: %w", id, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("answer question %d: %w", id, err)
	}
	if changed > 0 {
		return nil
	}
	var exists bool
	if err := d.sql.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM card_question WHERE id = ?)`, id).Scan(&exists); err != nil {
		return fmt.Errorf("answer question %d: %w", id, err)
	}
	if !exists {
		return ErrNotFound
	}
	return ErrAnswered
}

func loadCard(ctx context.Context, q querier, id int64) (CardRecords, error) {
	var (
		r   CardRecords
		err error
	)
	if r.Card, err = scanCard(q.QueryRowContext(ctx, `SELECT `+cardColumns+` FROM card WHERE id = ?`, id)); err != nil {
		return CardRecords{}, err
	}
	if r.Task, err = scanTask(q.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM task WHERE id = ?`, r.Card.TaskID)); err != nil {
		return CardRecords{}, err
	}
	if r.Handoffs, err = readRows(ctx, q, scanHandoff,
		`SELECT id, card_id, sender, type, recipients, priority, commit_id, message, sent_at
		 FROM handoff WHERE card_id = ? ORDER BY id`, id); err != nil {
		return CardRecords{}, err
	}
	if r.Items, err = readRows(ctx, q, scanItem,
		`SELECT inbox_item.id, handoff_id, role, dequeued_at, base_commit, completed_at
		 FROM inbox_item JOIN handoff ON handoff.id = inbox_item.handoff_id
		 WHERE handoff.card_id = ? ORDER BY inbox_item.id`, id); err != nil {
		return CardRecords{}, err
	}
	if r.Audits, err = readRows(ctx, q, scanAudit,
		`SELECT id, card_id, role, candidate, commit_id, challenged_at, settled_at
		 FROM handoff_audit WHERE card_id = ? ORDER BY id`, id); err != nil {
		return CardRecords{}, err
	}
	if r.Questions, err = readRows(ctx, q, scanQuestion,
		`SELECT card_question.id, item_id, text, asked_at, answer, answered_at
		 FROM card_question JOIN inbox_item ON inbox_item.id = card_question.item_id
		 JOIN handoff ON handoff.id = inbox_item.handoff_id
		 WHERE handoff.card_id = ? ORDER BY card_question.id`, id); err != nil {
		return CardRecords{}, err
	}
	if r.Returns, err = readRows(ctx, q, scanReturn,
		`SELECT id, card_id, kind, coalesce(handoff_id, 0), comment, head, merged, made, at
		 FROM card_return WHERE card_id = ? ORDER BY id`, id); err != nil {
		return CardRecords{}, err
	}
	return r, nil
}

func readRows[T any](ctx context.Context, q querier, scan func(scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read a card: %w", err)
	}
	defer rows.Close()
	var list []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read a card: %w", err)
	}
	return list, nil
}

// times parses stored moments into their places, in order.
func times(pairs ...any) error {
	for i := 0; i+1 < len(pairs); i += 2 {
		t, err := parseTime(pairs[i].(string))
		if err != nil {
			return err
		}
		*pairs[i+1].(*time.Time) = t
	}
	return nil
}

func scanHandoff(row scanner) (Handoff, error) {
	var (
		h                Handoff
		recipients, sent string
	)
	if err := row.Scan(&h.ID, &h.CardID, &h.Sender, &h.Type, &recipients, &h.Priority, &h.Commit, &h.Message, &sent); err != nil {
		return Handoff{}, fmt.Errorf("read a handoff: %w", err)
	}
	if err := json.Unmarshal([]byte(recipients), &h.Recipients); err != nil {
		return Handoff{}, fmt.Errorf("read the recipients of handoff %d: %w", h.ID, err)
	}
	return h, times(sent, &h.SentAt)
}

func scanItem(row scanner) (InboxItem, error) {
	var (
		i                   InboxItem
		dequeued, completed string
	)
	if err := row.Scan(&i.ID, &i.HandoffID, &i.Role, &dequeued, &i.BaseCommit, &completed); err != nil {
		return InboxItem{}, fmt.Errorf("read an inbox item: %w", err)
	}
	return i, times(dequeued, &i.DequeuedAt, completed, &i.CompletedAt)
}

func scanAudit(row scanner) (Audit, error) {
	var (
		a                   Audit
		challenged, settled string
	)
	if err := row.Scan(&a.ID, &a.CardID, &a.Role, &a.Candidate, &a.Commit, &challenged, &settled); err != nil {
		return Audit{}, fmt.Errorf("read an audit: %w", err)
	}
	return a, times(challenged, &a.ChallengedAt, settled, &a.SettledAt)
}

func scanQuestion(row scanner) (Question, error) {
	var (
		q               Question
		asked, answered string
	)
	if err := row.Scan(&q.ID, &q.ItemID, &q.Text, &asked, &q.Answer, &answered); err != nil {
		return Question{}, fmt.Errorf("read a question: %w", err)
	}
	return q, times(asked, &q.AskedAt, answered, &q.AnsweredAt)
}

func scanReturn(row scanner) (Return, error) {
	var (
		ret Return
		at  string
	)
	if err := row.Scan(&ret.ID, &ret.CardID, &ret.Kind, &ret.HandoffID, &ret.Comment, &ret.Head, &ret.Merged, &ret.Made, &at); err != nil {
		return Return{}, fmt.Errorf("read a return of a card: %w", err)
	}
	return ret, times(at, &ret.At)
}

// CardChange writes the records of one card, inside the transaction of
// ChangeCard.
type CardChange struct {
	ctx    context.Context
	tx     *sql.Tx
	cardID int64
}

// NewHandoff is a handoff to store, with the inbox items it makes.
type NewHandoff struct {
	Sender     string
	Type       string
	Recipients []string
	Priority   int
	Commit     string
	Message    string
	Items      []NewItem
}

// NewItem is one inbox item of a new handoff. A merge-only item is stored
// dequeued and completed at once, because no role runs for it.
type NewItem struct {
	Role      string
	MergeOnly bool
}

// Send stores a handoff and its inbox items, and returns the handoff's id.
func (c *CardChange) Send(h NewHandoff, at time.Time) (int64, error) {
	recipients, err := json.Marshal(h.Recipients)
	if err != nil {
		return 0, fmt.Errorf("store a handoff: %w", err)
	}
	var id int64
	if err := c.tx.QueryRowContext(c.ctx,
		`INSERT INTO handoff (card_id, sender, type, recipients, priority, commit_id, message, sent_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		c.cardID, h.Sender, h.Type, string(recipients), h.Priority, h.Commit, h.Message, timeText(at)).Scan(&id); err != nil {
		return 0, fmt.Errorf("store a handoff: %w", err)
	}
	for _, item := range h.Items {
		done := ""
		if item.MergeOnly {
			done = timeText(at)
		}
		if _, err := c.tx.ExecContext(c.ctx,
			`INSERT INTO inbox_item (handoff_id, role, dequeued_at, completed_at) VALUES (?, ?, ?, ?)`,
			id, item.Role, done, done); err != nil {
			return 0, fmt.Errorf("deliver a handoff to %s: %w", item.Role, err)
		}
	}
	return id, nil
}

// NewReturn is a return of a card to store. To is the role the return gives
// the card back to, and empty for an update whose merge was clean, which
// names the merge commit in Made.
type NewReturn struct {
	Kind    string
	To      string
	Comment string
	Head    string
	Merged  string
	Made    string
}

// Return stores a return of the card, with the handoff that gives the card
// back to a role when it names one, and returns the id of the return. That
// handoff is of type task, from no role, at the priority of the task the
// card started with.
func (c *CardChange) Return(n NewReturn, at time.Time) (int64, error) {
	var handoff any
	if n.To != "" {
		id, err := c.Send(NewHandoff{Type: HandoffTask, Recipients: []string{n.To}, Priority: 50, Items: []NewItem{{Role: n.To}}}, at)
		if err != nil {
			return 0, err
		}
		handoff = id
	}
	var id int64
	if err := c.tx.QueryRowContext(c.ctx,
		`INSERT INTO card_return (card_id, kind, handoff_id, comment, head, merged, made, at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		c.cardID, n.Kind, handoff, n.Comment, n.Head, n.Merged, n.Made, timeText(at)).Scan(&id); err != nil {
		return 0, fmt.Errorf("store a return of the card: %w", err)
	}
	if n.Kind == ReturnSendBack {
		if _, err := c.tx.ExecContext(c.ctx, `DELETE FROM send_back_try WHERE card_id = ?`, c.cardID); err != nil {
			return 0, fmt.Errorf("clear the try of the send back of the card: %w", err)
		}
	}
	return id, nil
}

// Dequeue marks waiting inbox items of the card as taken, at a head of the
// worktree. It returns ErrCardChanged when one of them is not waiting.
func (c *CardChange) Dequeue(ids []int64, base string, at time.Time) error {
	return c.moveItems(ids, `UPDATE inbox_item SET dequeued_at = ?, base_commit = ? WHERE id = ? AND dequeued_at = ''
		AND handoff_id IN (SELECT id FROM handoff WHERE card_id = ?)`, timeText(at), base)
}

// Complete marks inbox items of the card that are in process as done. It
// returns ErrCardChanged when one of them is not in process.
func (c *CardChange) Complete(ids []int64, at time.Time) error {
	return c.moveItems(ids, `UPDATE inbox_item SET completed_at = ? WHERE id = ? AND dequeued_at <> '' AND completed_at = ''
		AND handoff_id IN (SELECT id FROM handoff WHERE card_id = ?)`, timeText(at))
}

func (c *CardChange) moveItems(ids []int64, statement string, values ...any) error {
	for _, id := range ids {
		args := append(append(append([]any{}, values...), id), c.cardID)
		result, err := c.tx.ExecContext(c.ctx, statement, args...)
		if err != nil {
			return fmt.Errorf("move inbox item %d: %w", id, err)
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("move inbox item %d: %w", id, err)
		}
		if changed != 1 {
			return ErrCardChanged
		}
	}
	return nil
}

// Challenge stores a new challenge of a role, in the place of its pending
// one.
func (c *CardChange) Challenge(role, candidate, commit string, at time.Time) error {
	if err := c.Settle(role, at); err != nil {
		return err
	}
	if _, err := c.tx.ExecContext(c.ctx,
		`INSERT INTO handoff_audit (card_id, role, candidate, commit_id, challenged_at) VALUES (?, ?, ?, ?, ?)`,
		c.cardID, role, candidate, commit, timeText(at)); err != nil {
		return fmt.Errorf("store a challenge: %w", err)
	}
	return nil
}

// Settle settles the pending challenge of a role, when it has one.
func (c *CardChange) Settle(role string, at time.Time) error {
	if _, err := c.tx.ExecContext(c.ctx,
		`UPDATE handoff_audit SET settled_at = ? WHERE card_id = ? AND role = ? AND settled_at = ''`,
		timeText(at), c.cardID, role); err != nil {
		return fmt.Errorf("settle a challenge: %w", err)
	}
	return nil
}

// Ask stores a question asked while working on an inbox item of the card,
// and returns its id.
func (c *CardChange) Ask(itemID int64, text string, at time.Time) (int64, error) {
	var id int64
	err := c.tx.QueryRowContext(c.ctx,
		`INSERT INTO card_question (item_id, text, asked_at)
		 SELECT inbox_item.id, ?, ? FROM inbox_item JOIN handoff ON handoff.id = inbox_item.handoff_id
		 WHERE inbox_item.id = ? AND handoff.card_id = ? RETURNING id`,
		text, timeText(at), itemID, c.cardID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrCardChanged
	}
	if err != nil {
		return 0, fmt.Errorf("store a question: %w", err)
	}
	return id, nil
}

// SendBackTried records a try of a send back of a card with a comment,
// before the comment is posted, with seen the number of comments of that
// text the person has on the pull request now, and returns that number as
// the first try of the same comment found it: a try of the same comment
// kept from before stays, and one of another comment is replaced. A send
// back recorded clears it (CardChange.Return).
func (d *DB) SendBackTried(ctx context.Context, cardID int64, comment string, seen int) (int, error) {
	if _, err := d.sql.ExecContext(ctx,
		`INSERT INTO send_back_try (card_id, comment, seen) VALUES (?, ?, ?)
		 ON CONFLICT (card_id) DO UPDATE SET comment = excluded.comment, seen = excluded.seen WHERE comment <> excluded.comment`,
		cardID, comment, seen); err != nil {
		return 0, fmt.Errorf("record a try of the send back of card %d: %w", cardID, err)
	}
	var first int
	if err := d.sql.QueryRowContext(ctx, `SELECT seen FROM send_back_try WHERE card_id = ?`, cardID).Scan(&first); err != nil {
		return 0, fmt.Errorf("read the try of the send back of card %d: %w", cardID, err)
	}
	return first, nil
}
