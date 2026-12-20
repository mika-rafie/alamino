package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrPullRequestExists is returned when a pull request is recorded for a
// card that has one.
var ErrPullRequestExists = errors.New("the card has a pull request already")

// PullRequest is one row of the card_pull_request table: the pull request
// the app opened for a card.
type PullRequest struct {
	CardID int64
	// Number is its number on GitHub, and Base the branch it was opened
	// into.
	Number int
	Base   string
	// OpenedCommit is the head it was opened at.
	OpenedAt     time.Time
	OpenedCommit string
	// ShownCommit is the head a person was last shown, the only one they
	// can approve, and SampleID the measurement of that commit, which holds
	// the app's own test run on it.
	ShownCommit string
	ShownAt     time.Time
	SampleID    int64
	// MergedAt is the zero time and MergeCommit empty until it is merged.
	MergedAt    time.Time
	MergeCommit string
	// ClosedAt is when it was last seen closed on GitHub without a merge,
	// and the zero time when it was not.
	ClosedAt time.Time
}

// Merged says the pull request was merged.
func (p PullRequest) Merged() bool { return !p.MergedAt.IsZero() }

// Closed says the pull request was last seen closed without a merge.
func (p PullRequest) Closed() bool { return !p.ClosedAt.IsZero() }

const pullRequestColumns = `card_id, number, base, opened_at, opened_commit, shown_commit, shown_at, sample_id, merged_at, merge_commit, closed_at`

func scanPullRequest(row scanner) (PullRequest, error) {
	var (
		p                             PullRequest
		opened, shown, merged, closed string
	)
	err := row.Scan(&p.CardID, &p.Number, &p.Base, &opened, &p.OpenedCommit, &p.ShownCommit, &shown, &p.SampleID, &merged, &p.MergeCommit, &closed)
	if errors.Is(err, sql.ErrNoRows) {
		return PullRequest{}, ErrNotFound
	}
	if err != nil {
		return PullRequest{}, fmt.Errorf("read the pull request of a card: %w", err)
	}
	if err := times(opened, &p.OpenedAt, shown, &p.ShownAt, merged, &p.MergedAt, closed, &p.ClosedAt); err != nil {
		return PullRequest{}, err
	}
	return p, nil
}

// RecordPullRequest stores the pull request that was opened for a card, as
// it was shown when it was opened. It returns ErrPullRequestExists when the
// card has one.
func (d *DB) RecordPullRequest(ctx context.Context, p PullRequest) error {
	result, err := d.sql.ExecContext(ctx,
		`INSERT INTO card_pull_request (card_id, number, base, opened_at, opened_commit, shown_commit, shown_at, sample_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (card_id) DO NOTHING`,
		p.CardID, p.Number, p.Base, timeText(p.OpenedAt), p.OpenedCommit, p.ShownCommit, timeText(p.ShownAt), p.SampleID)
	if err != nil {
		return fmt.Errorf("record the pull request of card %d: %w", p.CardID, err)
	}
	if changed, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("record the pull request of card %d: %w", p.CardID, err)
	} else if changed == 0 {
		return ErrPullRequestExists
	}
	return nil
}

// PullRequestOfCard returns the pull request of a card, and false when the
// card has none.
func (d *DB) PullRequestOfCard(ctx context.Context, cardID int64) (PullRequest, bool, error) {
	return found(scanPullRequest(d.sql.QueryRowContext(ctx,
		`SELECT `+pullRequestColumns+` FROM card_pull_request WHERE card_id = ?`, cardID)))
}

// ShowPullRequestAt records that the pull request of a card was brought up
// to date: the head pushed to it is the commit shown now, and the sample
// the measurement of that commit. Only an open pull request is changed, and
// it returns ErrNotOpen for one that was merged or closed, and ErrNotFound
// when the card has none.
func (d *DB) ShowPullRequestAt(ctx context.Context, cardID int64, commit string, sampleID int64, at time.Time) error {
	result, err := d.sql.ExecContext(ctx,
		`UPDATE card_pull_request SET shown_commit = ?, shown_at = ?, sample_id = ? WHERE card_id = ? AND merged_at = '' AND closed_at = ''`,
		commit, timeText(at), sampleID, cardID)
	if err != nil {
		return fmt.Errorf("record the head shown by the pull request of card %d: %w", cardID, err)
	}
	if changed, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("record the head shown by the pull request of card %d: %w", cardID, err)
	} else if changed > 0 {
		return nil
	}
	if _, ok, err := d.PullRequestOfCard(ctx, cardID); err != nil {
		return err
	} else if !ok {
		return ErrNotFound
	}
	return ErrNotOpen
}

// MarkPullRequestMerged records that the pull request of a card was merged,
// as the commit given. One that is recorded merged already keeps what it
// has, so the first record of a merge is the one kept. It returns
// ErrNotFound when the card has no pull request.
func (d *DB) MarkPullRequestMerged(ctx context.Context, cardID int64, commit string, at time.Time) error {
	return d.changePullRequest(ctx, cardID,
		`UPDATE card_pull_request SET merged_at = ?, merge_commit = ?, closed_at = '' WHERE card_id = ? AND merged_at = ''`,
		timeText(at), commit, cardID)
}

// SetPullRequestClosed records when the pull request of a card was seen
// closed on GitHub without a merge, or, with the zero time, that it was
// seen open again. A merged one is left as it is. It returns ErrNotFound
// when the card has no pull request.
func (d *DB) SetPullRequestClosed(ctx context.Context, cardID int64, at time.Time) error {
	return d.changePullRequest(ctx, cardID,
		`UPDATE card_pull_request SET closed_at = ? WHERE card_id = ? AND merged_at = ''`, timeText(at), cardID)
}

// changePullRequest runs a change of the one row of a card. A statement
// that changed nothing is no error when the row is there.
func (d *DB) changePullRequest(ctx context.Context, cardID int64, statement string, values ...any) error {
	result, err := d.sql.ExecContext(ctx, statement, values...)
	if err != nil {
		return fmt.Errorf("change the pull request of card %d: %w", cardID, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("change the pull request of card %d: %w", cardID, err)
	}
	if changed > 0 {
		return nil
	}
	if _, ok, err := d.PullRequestOfCard(ctx, cardID); err != nil {
		return err
	} else if !ok {
		return ErrNotFound
	}
	return nil
}

// EndedCard is a card of a closed task whose pull request was merged, or
// closed on GitHub without a merge.
type EndedCard struct {
	TaskID int64
	Pack   string
	Number int
	// Merged says the pull request was merged, and Closed that it was closed
	// without a merge.
	Merged bool
	Closed bool
}

// EndedCards returns the cards of the closed tasks of one project, or of
// every project for 0, whose pull request was merged or closed, by the
// number of the task. It is one query, whatever the number of closed tasks.
func (d *DB) EndedCards(ctx context.Context, projectID int64) (map[int64]EndedCard, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT card.task_id, card.pack, card_pull_request.number,
			card_pull_request.merged_at != '', card_pull_request.closed_at != ''
		 FROM card_pull_request JOIN card ON card.id = card_pull_request.card_id JOIN task ON task.id = card.task_id
		 WHERE (card_pull_request.merged_at != '' OR card_pull_request.closed_at != '')
		   AND task.closed_as != '' AND (?1 = 0 OR task.project_id = ?1)`, projectID)
	if err != nil {
		return nil, fmt.Errorf("read the ended cards: %w", err)
	}
	defer rows.Close()
	ended := map[int64]EndedCard{}
	for rows.Next() {
		var e EndedCard
		if err := rows.Scan(&e.TaskID, &e.Pack, &e.Number, &e.Merged, &e.Closed); err != nil {
			return nil, fmt.Errorf("read the ended cards: %w", err)
		}
		ended[e.TaskID] = e
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the ended cards: %w", err)
	}
	return ended, nil
}

// CardsInReview returns the cards of the open tasks whose pull request was
// opened, the oldest first: the cards whose pull request GitHub is read for
// at an interval, and those whose merge or closing was recorded and whose
// end was cut short.
func (d *DB) CardsInReview(ctx context.Context) ([]Card, error) {
	return readRows(ctx, d.sql, scanCard,
		`SELECT `+prefixed("card", cardColumns)+` FROM card
		 JOIN task ON task.id = card.task_id JOIN card_pull_request ON card_pull_request.card_id = card.id
		 WHERE task.closed_as = '' ORDER BY card.id`)
}
