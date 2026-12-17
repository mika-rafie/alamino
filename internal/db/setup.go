package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ProjectSetup is the recipe of a project as a person left it.
type ProjectSetup struct {
	ProjectID int64
	// Recipe is the JSON text of the recipe.
	Recipe    []byte
	UpdatedAt time.Time
	// ConfirmedAt is when a person confirmed the recipe as it is, and the
	// zero time for a recipe nobody confirmed since its last change.
	ConfirmedAt time.Time
	// CheckedAt is when the confirmed recipe was last checked, and Check is
	// the JSON text of what the check came to. Both are empty for a recipe
	// that was not checked as it is.
	CheckedAt time.Time
	Check     []byte
}

// ProjectSetup returns the stored recipe of a project, or ErrNotFound for a
// project whose recipe nobody changed.
func (d *DB) ProjectSetup(ctx context.Context, projectID int64) (ProjectSetup, error) {
	var (
		setup                                      = ProjectSetup{ProjectID: projectID}
		recipe, updated, confirmed, checked, check string
	)
	err := d.sql.QueryRowContext(ctx,
		`SELECT recipe, updated_at, confirmed_at, checked_at, check_result FROM project_setup WHERE project_id = ?`, projectID).
		Scan(&recipe, &updated, &confirmed, &checked, &check)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectSetup{}, ErrNotFound
	}
	if err != nil {
		return ProjectSetup{}, fmt.Errorf("read the recipe of a project: %w", err)
	}
	setup.Recipe, setup.Check = []byte(recipe), []byte(check)
	for _, moment := range []struct {
		text string
		at   *time.Time
	}{{updated, &setup.UpdatedAt}, {confirmed, &setup.ConfirmedAt}, {checked, &setup.CheckedAt}} {
		if *moment.at, err = parseTime(moment.text); err != nil {
			return ProjectSetup{}, err
		}
	}
	return setup, nil
}

// SetProjectSetup stores the recipe of a project in place of the one stored.
// Storing the recipe that is stored already changes nothing, the moment
// included, and it reports whether anything changed.
//
// A change takes the confirmation and the last check with it: they were
// given to the recipe as it was.
func (d *DB) SetProjectSetup(ctx context.Context, projectID int64, recipe []byte, at time.Time) (changed bool, err error) {
	result, err := d.sql.ExecContext(ctx,
		`INSERT INTO project_setup (project_id, recipe, updated_at) VALUES (?1, ?2, ?3)
		 ON CONFLICT (project_id) DO UPDATE SET recipe = excluded.recipe, updated_at = excluded.updated_at,
			confirmed_at = '', checked_at = '', check_result = ''
		 WHERE project_setup.recipe <> excluded.recipe`,
		projectID, string(recipe), timeText(at))
	if err != nil {
		return false, fmt.Errorf("store the recipe of a project: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store the recipe of a project: %w", err)
	}
	return rows > 0, nil
}

// DeleteProjectSetup forgets the stored recipe of a project, and reports
// whether there was one.
func (d *DB) DeleteProjectSetup(ctx context.Context, projectID int64) (deleted bool, err error) {
	result, err := d.sql.ExecContext(ctx, `DELETE FROM project_setup WHERE project_id = ?`, projectID)
	if err != nil {
		return false, fmt.Errorf("forget the recipe of a project: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("forget the recipe of a project: %w", err)
	}
	return rows > 0, nil
}

// ConfirmProjectSetup records that a person confirmed a recipe, and reports
// whether it did. It does so only when that recipe is the one the project
// has now and it is not confirmed yet: a project with no stored recipe gets
// this one, and a stored one must be the same text. So a recipe that
// changed after it was shown is never confirmed by mistake.
func (d *DB) ConfirmProjectSetup(ctx context.Context, projectID int64, recipe []byte, at time.Time) (confirmed bool, err error) {
	result, err := d.sql.ExecContext(ctx,
		`INSERT INTO project_setup (project_id, recipe, updated_at, confirmed_at) VALUES (?1, ?2, ?3, ?3)
		 ON CONFLICT (project_id) DO UPDATE SET confirmed_at = excluded.confirmed_at
		 WHERE project_setup.recipe = excluded.recipe AND project_setup.confirmed_at = ''`,
		projectID, string(recipe), timeText(at))
	if err != nil {
		return false, fmt.Errorf("confirm the recipe of a project: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("confirm the recipe of a project: %w", err)
	}
	return rows > 0, nil
}

// SetProjectCheck stores what a check of a recipe came to, and reports
// whether it did. It does so only while that recipe is still the confirmed
// one of the project: the check of a recipe that was changed while it ran
// says nothing about the new one.
func (d *DB) SetProjectCheck(ctx context.Context, projectID int64, recipe, check []byte, at time.Time) (stored bool, err error) {
	result, err := d.sql.ExecContext(ctx,
		`UPDATE project_setup SET checked_at = ?3, check_result = ?4
		 WHERE project_id = ?1 AND recipe = ?2 AND confirmed_at <> ''`,
		projectID, string(recipe), timeText(at), string(check))
	if err != nil {
		return false, fmt.Errorf("store the check of a recipe: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store the check of a recipe: %w", err)
	}
	return rows > 0, nil
}
