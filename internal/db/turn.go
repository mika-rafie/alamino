package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrNotRetried is returned when a retry is asked of a turn or a setup that
// has one asked already, whichever program asked.
var ErrNotRetried = errors.New("a retry was asked for already")

// Tokens is what a call of an agent spent.
type Tokens struct {
	Input         int64
	Output        int64
	CacheRead     int64
	CacheCreation int64
	Reasoning     int64
}

// Add adds the tokens of another call.
func (t *Tokens) Add(other Tokens) {
	t.Input += other.Input
	t.Output += other.Output
	t.CacheRead += other.CacheRead
	t.CacheCreation += other.CacheCreation
	t.Reasoning += other.Reasoning
}

// RoleTurn is one row of the role_turn table: one call of the agent of a
// role on an inbox item of a card. It holds nothing the agent said.
type RoleTurn struct {
	ID     int64
	CardID int64
	Role   string
	// ItemID is the inbox item the role worked on.
	ItemID int64
	// Step is why the call was made: the first run of the item, or a resume
	// of it.
	Step string
	// QuestionID is the question whose answer the call gave the role, and 0
	// for a call that gave none.
	QuestionID int64
	// Agent, Model and Effort are the agent as it was resolved for the call.
	Agent  string
	Model  string
	Effort string
	// Run names the live log of the call.
	Run string
	// Session is the session a later call resumes, and empty when the agent
	// reported none.
	Session string
	// Resumed says the call continued a session, and Fresh that it was a new
	// run in the place of a resume.
	Resumed bool
	Fresh   bool
	// QueuedAt is when the call was asked for, StartedAt when its agent
	// started, and EndedAt when it ended. The last two are the zero time
	// until then.
	QueuedAt  time.Time
	StartedAt time.Time
	EndedAt   time.Time
	// Kind is how the call ended, as the role runner says it, and empty
	// while it has not.
	Kind string
	// Reason is why a queued call waits, and once it ended the runner's
	// reason for a call that failed, timed out or was stopped.
	Reason string
	// Tokens is what the call spent and SessionTokens what its session spent
	// so far. TokensReported is false when the agent reported none, which
	// means unknown and not zero.
	Tokens         Tokens
	SessionTokens  Tokens
	TokensReported bool
	// Wall is how long the agent ran, and Queued how long the call waited
	// for a slot.
	Wall   time.Duration
	Queued time.Duration
	// RetriedAt is when a person asked for the step to run again after this
	// call, and the zero time when nobody did.
	RetriedAt time.Time
}

// Going says the call has not ended.
func (t RoleTurn) Going() bool { return t.EndedAt.IsZero() }

// NewRoleTurn is a call that was asked for.
type NewRoleTurn struct {
	CardID     int64
	Role       string
	ItemID     int64
	Step       string
	QuestionID int64
	Agent      string
	Model      string
	Effort     string
	Run        string
	QueuedAt   time.Time
}

// TurnEnd is how a call ended.
type TurnEnd struct {
	Kind           string
	Reason         string
	Session        string
	Resumed        bool
	Fresh          bool
	Tokens         Tokens
	SessionTokens  Tokens
	TokensReported bool
	Wall           time.Duration
	Queued         time.Duration
	At             time.Time
}

const roleTurnColumns = `id, card_id, role, item_id, step, question_id, agent, model, effort, run, session, resumed, fresh,
	queued_at, started_at, ended_at, kind, reason, tokens_reported,
	input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens, reasoning_tokens,
	session_input_tokens, session_output_tokens, session_cache_read_tokens, session_cache_creation_tokens, session_reasoning_tokens,
	wall_ms, queued_ms, retried_at`

func scanRoleTurn(row scanner) (RoleTurn, error) {
	var (
		t                               RoleTurn
		question                        sql.NullInt64
		queued, started, ended, retried string
		wall, waited                    int64
	)
	err := row.Scan(&t.ID, &t.CardID, &t.Role, &t.ItemID, &t.Step, &question, &t.Agent, &t.Model, &t.Effort, &t.Run, &t.Session,
		&t.Resumed, &t.Fresh, &queued, &started, &ended, &t.Kind, &t.Reason, &t.TokensReported,
		&t.Tokens.Input, &t.Tokens.Output, &t.Tokens.CacheRead, &t.Tokens.CacheCreation, &t.Tokens.Reasoning,
		&t.SessionTokens.Input, &t.SessionTokens.Output, &t.SessionTokens.CacheRead, &t.SessionTokens.CacheCreation, &t.SessionTokens.Reasoning,
		&wall, &waited, &retried)
	if err != nil {
		return RoleTurn{}, fmt.Errorf("read a role turn: %w", err)
	}
	t.QuestionID = question.Int64
	t.Wall, t.Queued = time.Duration(wall)*time.Millisecond, time.Duration(waited)*time.Millisecond
	return t, times(queued, &t.QueuedAt, started, &t.StartedAt, ended, &t.EndedAt, retried, &t.RetriedAt)
}

// openCard is the condition that the task of the card ?1 names is open.
const openCard = `EXISTS (SELECT 1 FROM card JOIN task ON task.id = card.task_id WHERE card.id = ?1 AND task.closed_as = '')`

// AddRoleTurn stores a call that was asked for, queued, and returns its id.
// It returns ErrNotOpen when the task of the card is closed: a card that
// ended runs no turn, and of a turn and the closing that come together
// exactly one is kept (CloseTask).
func (d *DB) AddRoleTurn(ctx context.Context, n NewRoleTurn) (int64, error) {
	var question any
	if n.QuestionID != 0 {
		question = n.QuestionID
	}
	var id int64
	err := d.sql.QueryRowContext(ctx,
		`INSERT INTO role_turn (card_id, role, item_id, step, question_id, agent, model, effort, run, queued_at)
		 SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10 WHERE `+openCard+` RETURNING id`,
		n.CardID, n.Role, n.ItemID, n.Step, question, n.Agent, n.Model, n.Effort, n.Run, timeText(n.QueuedAt)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotOpen
	}
	if err != nil {
		return 0, fmt.Errorf("store a role turn: %w", err)
	}
	return id, nil
}

// QueueRoleTurn stores why a call that has not started waits.
func (d *DB) QueueRoleTurn(ctx context.Context, id int64, reason string) error {
	_, err := d.sql.ExecContext(ctx,
		`UPDATE role_turn SET reason = ? WHERE id = ? AND started_at = '' AND ended_at = ''`, reason, id)
	if err != nil {
		return fmt.Errorf("store why role turn %d waits: %w", id, err)
	}
	return nil
}

// StartRoleTurn stores that the agent of a call started.
func (d *DB) StartRoleTurn(ctx context.Context, id int64, at time.Time) error {
	_, err := d.sql.ExecContext(ctx,
		`UPDATE role_turn SET started_at = ?, reason = '' WHERE id = ? AND started_at = '' AND ended_at = ''`, timeText(at), id)
	if err != nil {
		return fmt.Errorf("store the start of role turn %d: %w", id, err)
	}
	return nil
}

// EndRoleTurn stores how a call ended. A call that ended already is left as
// it is.
func (d *DB) EndRoleTurn(ctx context.Context, id int64, e TurnEnd) error {
	_, err := d.sql.ExecContext(ctx,
		`UPDATE role_turn SET ended_at = ?, kind = ?, reason = ?, session = ?, resumed = ?, fresh = ?, tokens_reported = ?,
			input_tokens = ?, output_tokens = ?, cache_read_tokens = ?, cache_creation_tokens = ?, reasoning_tokens = ?,
			session_input_tokens = ?, session_output_tokens = ?, session_cache_read_tokens = ?,
			session_cache_creation_tokens = ?, session_reasoning_tokens = ?, wall_ms = ?, queued_ms = ?
		 WHERE id = ? AND ended_at = ''`,
		timeText(e.At), e.Kind, e.Reason, e.Session, e.Resumed, e.Fresh, e.TokensReported,
		e.Tokens.Input, e.Tokens.Output, e.Tokens.CacheRead, e.Tokens.CacheCreation, e.Tokens.Reasoning,
		e.SessionTokens.Input, e.SessionTokens.Output, e.SessionTokens.CacheRead,
		e.SessionTokens.CacheCreation, e.SessionTokens.Reasoning, e.Wall.Milliseconds(), e.Queued.Milliseconds(), id)
	if err != nil {
		return fmt.Errorf("store the end of role turn %d: %w", id, err)
	}
	return nil
}

// CardsGoingOn returns the cards with a call or a preparation that has not
// ended, by their ID. The program that runs the cards reads them when it
// starts, before it ends the calls (EndGoingRoleTurns), to stop what a
// program that stopped left running in their worktrees.
func (d *DB) CardsGoingOn(ctx context.Context) ([]int64, error) {
	return readRows(ctx, d.sql, func(row scanner) (int64, error) {
		var id int64
		err := row.Scan(&id)
		return id, err
	}, `SELECT card_id FROM role_turn WHERE ended_at = ''
		UNION SELECT card_id FROM card_setup WHERE ended_at = ''
		ORDER BY card_id`)
}

// EndGoingRoleTurns ends every call that has not ended, with a kind and a
// reason, and returns how many there were. The program that runs the cards
// calls it when it starts: it is the only one that runs calls, so a call
// still going on then is one a program left when it stopped.
func (d *DB) EndGoingRoleTurns(ctx context.Context, kind, reason string, at time.Time) (int64, error) {
	result, err := d.sql.ExecContext(ctx,
		`UPDATE role_turn SET ended_at = ?, kind = ?, reason = ? WHERE ended_at = ''`, timeText(at), kind, reason)
	if err != nil {
		return 0, fmt.Errorf("end the role turns a program left: %w", err)
	}
	return result.RowsAffected()
}

// RetryRoleTurn stores that a person asked for the step to run again after
// a call. It returns ErrNotRetried when one was asked already.
func (d *DB) RetryRoleTurn(ctx context.Context, id int64, at time.Time) error {
	return d.retry(ctx, `UPDATE role_turn SET retried_at = ? WHERE id = ? AND retried_at = '' AND ended_at <> ''`, at, id)
}

func (d *DB) retry(ctx context.Context, statement string, at time.Time, id int64) error {
	result, err := d.sql.ExecContext(ctx, statement, timeText(at), id)
	if err != nil {
		return fmt.Errorf("store a retry: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store a retry: %w", err)
	}
	if changed == 0 {
		return ErrNotRetried
	}
	return nil
}

// RoleTurns returns the calls of a card in the order they were asked for,
// every role together. TurnsOf and SumByRole read them per role.
func (d *DB) RoleTurns(ctx context.Context, cardID int64) ([]RoleTurn, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT `+roleTurnColumns+` FROM role_turn WHERE card_id = ? ORDER BY id`, cardID)
	if err != nil {
		return nil, fmt.Errorf("read the role turns of card %d: %w", cardID, err)
	}
	defer rows.Close()
	turns := []RoleTurn{}
	for rows.Next() {
		t, err := scanRoleTurn(rows)
		if err != nil {
			return nil, err
		}
		turns = append(turns, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the role turns of card %d: %w", cardID, err)
	}
	return turns, nil
}

// TurnsOf returns the calls of one role among the calls of a card, in
// order.
func TurnsOf(turns []RoleTurn, role string) []RoleTurn {
	var mine []RoleTurn
	for _, t := range turns {
		if t.Role == role {
			mine = append(mine, t)
		}
	}
	return mine
}

// RoleSum is what the calls of one role of a card came to.
type RoleSum struct {
	Role string
	// Agent, Model and Effort are those of the role's last call.
	Agent  string
	Model  string
	Effort string
	// Calls counts the calls that ended.
	Calls int
	// Tokens is what the calls that reported tokens spent, and Unreported
	// counts the ended calls that reported none, so a sum with some is a
	// lower bound.
	Tokens     Tokens
	Unreported int
	// Wall is how long the agent ran over all calls, and Queued how long
	// they waited for a slot.
	Wall   time.Duration
	Queued time.Duration
}

// SumByRole sums the calls of a card per role, the roles in the order of
// their first call.
func SumByRole(turns []RoleTurn) []RoleSum {
	var sums []RoleSum
	at := map[string]int{}
	for _, t := range turns {
		i, seen := at[t.Role]
		if !seen {
			i = len(sums)
			at[t.Role] = i
			sums = append(sums, RoleSum{Role: t.Role})
		}
		s := &sums[i]
		s.Agent, s.Model, s.Effort = t.Agent, t.Model, t.Effort
		if t.Going() {
			continue
		}
		s.Calls++
		s.Wall += t.Wall
		s.Queued += t.Queued
		if t.TokensReported {
			s.Tokens.Add(t.Tokens)
		} else {
			s.Unreported++
		}
	}
	return sums
}

// CardSetup is one row of the card_setup table: the last run of the
// confirmed recipe in the worktree of a card.
type CardSetup struct {
	CardID    int64
	StartedAt time.Time
	// EndedAt is the zero time while the setup is going on, and for one a
	// program left when it stopped.
	EndedAt time.Time
	Passed  bool
	// Reason says why it did not pass, in the program's own words.
	Reason string
	// Commands is the JSON text of what came of each command, never what
	// one printed, and Copied the JSON list of the files the recipe copied
	// into the worktree.
	Commands []byte
	Copied   []byte
	// RetriedAt is when a person asked for it to run again, and the zero
	// time when nobody did.
	RetriedAt time.Time
}

// Going says the setup has not ended.
func (s CardSetup) Going() bool { return s.EndedAt.IsZero() }

// CardSetup returns the last setup of the worktree of a card, or
// ErrNotFound when none was started.
func (d *DB) CardSetup(ctx context.Context, cardID int64) (CardSetup, error) {
	var (
		s                       = CardSetup{CardID: cardID}
		started, ended, retried string
		commands, copied        string
	)
	err := d.sql.QueryRowContext(ctx,
		`SELECT started_at, ended_at, passed, reason, commands, copied, retried_at FROM card_setup WHERE card_id = ?`, cardID).
		Scan(&started, &ended, &s.Passed, &s.Reason, &commands, &copied, &retried)
	if errors.Is(err, sql.ErrNoRows) {
		return CardSetup{}, ErrNotFound
	}
	if err != nil {
		return CardSetup{}, fmt.Errorf("read the setup of card %d: %w", cardID, err)
	}
	s.Commands, s.Copied = []byte(commands), []byte(copied)
	return s, times(started, &s.StartedAt, ended, &s.EndedAt, retried, &s.RetriedAt)
}

// SetCardSetup stores the setup of the worktree of a card in the place of
// the one stored, with no retry asked. One with no end is going on. It
// returns ErrNotOpen when the task of the card is closed: the worktree of a
// card that ended is not made ready again.
func (d *DB) SetCardSetup(ctx context.Context, s CardSetup) error {
	if s.Commands == nil {
		s.Commands = []byte("[]")
	}
	if s.Copied == nil {
		s.Copied = []byte("[]")
	}
	result, err := d.sql.ExecContext(ctx,
		`INSERT INTO card_setup (card_id, started_at, ended_at, passed, reason, commands, copied)
		 SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7 WHERE `+openCard+`
		 ON CONFLICT (card_id) DO UPDATE SET started_at = excluded.started_at, ended_at = excluded.ended_at,
			passed = excluded.passed, reason = excluded.reason, commands = excluded.commands, copied = excluded.copied, retried_at = ''`,
		s.CardID, timeText(s.StartedAt), timeText(s.EndedAt), s.Passed, s.Reason, string(s.Commands), string(s.Copied))
	if err != nil {
		return fmt.Errorf("store the setup of card %d: %w", s.CardID, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store the setup of card %d: %w", s.CardID, err)
	}
	if changed == 0 {
		return ErrNotOpen
	}
	return nil
}

// EndGoingOfCard ends what of one card is recorded as going on: its turns,
// with a kind and a reason, and its preparation, as one that did not pass,
// with the reason. It is for a program that holds the lock of the run of
// the cards (paths.EngineLock), so that nothing of the card can be running:
// what is going on then was left by a program that stopped.
func (d *DB) EndGoingOfCard(ctx context.Context, cardID int64, kind, reason string, at time.Time) error {
	if _, err := d.sql.ExecContext(ctx,
		`UPDATE role_turn SET ended_at = ?, kind = ?, reason = ? WHERE card_id = ? AND ended_at = ''`,
		timeText(at), kind, reason, cardID); err != nil {
		return fmt.Errorf("end the role turns card %d was left with: %w", cardID, err)
	}
	if _, err := d.sql.ExecContext(ctx,
		`UPDATE card_setup SET ended_at = ?, passed = 0, reason = ? WHERE card_id = ? AND ended_at = ''`,
		timeText(at), reason, cardID); err != nil {
		return fmt.Errorf("end the setup card %d was left with: %w", cardID, err)
	}
	return nil
}

// RetryCardSetup stores that a person asked for the setup of a card that
// did not pass to run again. It returns ErrNotRetried when one was asked
// already, when the setup passed, or while it is going on.
func (d *DB) RetryCardSetup(ctx context.Context, cardID int64, at time.Time) error {
	return d.retry(ctx, `UPDATE card_setup SET retried_at = ? WHERE card_id = ? AND retried_at = '' AND passed = 0 AND ended_at <> ''`, at, cardID)
}

// CopiedIntoCards returns the JSON lists of the files copied into the
// worktrees of the cards of a project whose task is open.
func (d *DB) CopiedIntoCards(ctx context.Context, projectID int64) ([][]byte, error) {
	return readRows(ctx, d.sql, func(row scanner) ([]byte, error) {
		var copied string
		err := row.Scan(&copied)
		return []byte(copied), err
	}, `SELECT card_setup.copied FROM card_setup JOIN card ON card.id = card_setup.card_id JOIN task ON task.id = card.task_id
		WHERE task.project_id = ? AND task.closed_as = '' ORDER BY card.id`, projectID)
}

// StartedTasks counts the open tasks of a project that have a card.
func (d *DB) StartedTasks(ctx context.Context, projectID int64) (int, error) {
	var n int
	err := d.sql.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM card JOIN task ON task.id = card.task_id WHERE task.project_id = ? AND task.closed_as = ''`,
		projectID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count the started tasks: %w", err)
	}
	return n, nil
}
