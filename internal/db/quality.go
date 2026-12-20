package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// QualitySample is what one measurement of a project found at one commit.
type QualitySample struct {
	ID        int64
	ProjectID int64
	// CardID is the card the sample was taken for, and 0 for a sample of the
	// project's default branch.
	CardID     int64
	Commit     string
	MeasuredAt time.Time
	// Tools is the digest of the tools that measured, and empty when the
	// recipe ran without them.
	Tools string
	// Functions counts the functions crapper scored, CRAPWorst is the worst
	// score, and CRAPAbove counts the functions above the limit. Each is
	// nil when crapper did not pass, and CRAPWorst also when none was
	// scored.
	Functions *int64
	CRAPWorst *float64
	CRAPAbove *int64
	// Duplicates counts the pairs dryer found, and is nil when dryer did
	// not pass.
	Duplicates *int64
	// MutantsKilled and MutantsSurvived are nil when no mutation ran or
	// passed.
	MutantsKilled   *int64
	MutantsSurvived *int64
	// Coverage is the share of the measured code the tests ran, from 0 to
	// 1, and nil when there was no report.
	Coverage *float64
	// TestsPassed and TestsFailed count the test commands of the recipe.
	TestsPassed int
	TestsFailed int
	// Detail is the JSON text of what is behind the scores.
	Detail []byte
}

const qualitySampleColumns = `id, project_id, card_id, commit_id, measured_at, tools, functions, crap_worst, crap_above,
	duplicates, mutants_killed, mutants_survived, coverage, tests_passed, tests_failed, detail`

// AddQualitySample stores a sample and returns its id.
func (d *DB) AddQualitySample(ctx context.Context, s QualitySample) (int64, error) {
	result, err := d.sql.ExecContext(ctx,
		`INSERT INTO quality_sample (project_id, card_id, commit_id, measured_at, tools, functions, crap_worst, crap_above,
			duplicates, mutants_killed, mutants_survived, coverage, tests_passed, tests_failed, detail)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ProjectID, sql.NullInt64{Int64: s.CardID, Valid: s.CardID != 0}, s.Commit, timeText(s.MeasuredAt), s.Tools, s.Functions, s.CRAPWorst, s.CRAPAbove,
		s.Duplicates, s.MutantsKilled, s.MutantsSurvived, s.Coverage, s.TestsPassed, s.TestsFailed, string(s.Detail))
	if err != nil {
		return 0, fmt.Errorf("store a quality sample: %w", err)
	}
	return result.LastInsertId()
}

// QualitySamples returns the samples of a project's default branch, the
// last measured first, at most limit of them. A sample taken for a card is
// not among them.
func (d *DB) QualitySamples(ctx context.Context, projectID int64, limit int) ([]QualitySample, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT `+qualitySampleColumns+` FROM quality_sample WHERE project_id = ? AND card_id IS NULL
		 ORDER BY measured_at DESC, id DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("read the quality samples of a project: %w", err)
	}
	defer rows.Close()
	samples := []QualitySample{}
	for rows.Next() {
		s, err := scanQualitySample(rows)
		if err != nil {
			return nil, err
		}
		samples = append(samples, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the quality samples of a project: %w", err)
	}
	return samples, nil
}

// QualitySample returns the sample of that id, and ErrNotFound when there
// is none.
func (d *DB) QualitySample(ctx context.Context, id int64) (QualitySample, error) {
	return scanQualitySample(d.sql.QueryRowContext(ctx, `SELECT `+qualitySampleColumns+` FROM quality_sample WHERE id = ?`, id))
}

// SampleOfCommit returns the last sample of a commit of a project that the
// tools of that digest measured, whether it was taken for the default
// branch or for a card, and false when there is none.
func (d *DB) SampleOfCommit(ctx context.Context, projectID int64, commit, tools string) (QualitySample, bool, error) {
	return found(scanQualitySample(d.sql.QueryRowContext(ctx,
		`SELECT `+qualitySampleColumns+` FROM quality_sample WHERE project_id = ? AND commit_id = ? AND tools = ?
		 ORDER BY measured_at DESC, id DESC LIMIT 1`, projectID, commit, tools)))
}

// SampleOfCard returns the last sample of a commit that was taken for a
// card by the tools of that digest, and false when there is none.
func (d *DB) SampleOfCard(ctx context.Context, cardID int64, commit, tools string) (QualitySample, bool, error) {
	return found(scanQualitySample(d.sql.QueryRowContext(ctx,
		`SELECT `+qualitySampleColumns+` FROM quality_sample WHERE card_id = ? AND commit_id = ? AND tools = ?
		 ORDER BY measured_at DESC, id DESC LIMIT 1`, cardID, commit, tools)))
}

// found turns ErrNotFound into false.
func found[T any](row T, err error) (T, bool, error) {
	if errors.Is(err, ErrNotFound) {
		var none T
		return none, false, nil
	}
	return row, err == nil, err
}

func scanQualitySample(rows scanner) (QualitySample, error) {
	var (
		s                       QualitySample
		card                    sql.NullInt64
		measured                string
		detail                  string
		worst, covered          sql.NullFloat64
		functions, above, alike sql.NullInt64
		killed, lived           sql.NullInt64
	)
	err := rows.Scan(&s.ID, &s.ProjectID, &card, &s.Commit, &measured, &s.Tools, &functions, &worst, &above,
		&alike, &killed, &lived, &covered, &s.TestsPassed, &s.TestsFailed, &detail)
	if errors.Is(err, sql.ErrNoRows) {
		return QualitySample{}, ErrNotFound
	}
	if err != nil {
		return QualitySample{}, fmt.Errorf("read a quality sample: %w", err)
	}
	s.CardID = card.Int64
	if s.MeasuredAt, err = parseTime(measured); err != nil {
		return QualitySample{}, err
	}
	s.Detail = []byte(detail)
	if worst.Valid {
		s.CRAPWorst = &worst.Float64
	}
	if covered.Valid {
		s.Coverage = &covered.Float64
	}
	s.Functions, s.CRAPAbove, s.Duplicates = nullable(functions), nullable(above), nullable(alike)
	if killed.Valid {
		s.MutantsKilled = &killed.Int64
	}
	if lived.Valid {
		s.MutantsSurvived = &lived.Int64
	}
	return s, nil
}

// nullable is a column that can be NULL, as nil or a value.
func nullable(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	return &n.Int64
}
