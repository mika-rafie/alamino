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
}

// ProjectSetup returns the stored recipe of a project, or ErrNotFound for a
// project whose recipe nobody changed.
func (d *DB) ProjectSetup(ctx context.Context, projectID int64) (ProjectSetup, error) {
	var (
		setup   = ProjectSetup{ProjectID: projectID}
		recipe  string
		updated string
	)
	err := d.sql.QueryRowContext(ctx, `SELECT recipe, updated_at FROM project_setup WHERE project_id = ?`, projectID).Scan(&recipe, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectSetup{}, ErrNotFound
	}
	if err != nil {
		return ProjectSetup{}, fmt.Errorf("read the recipe of a project: %w", err)
	}
	setup.Recipe = []byte(recipe)
	if setup.UpdatedAt, err = parseTime(updated); err != nil {
		return ProjectSetup{}, err
	}
	return setup, nil
}

// SetProjectSetup stores the recipe of a project in place of the one stored.
// Storing the recipe that is stored already changes nothing, the moment
// included, and it reports whether anything changed.
func (d *DB) SetProjectSetup(ctx context.Context, projectID int64, recipe []byte, at time.Time) (changed bool, err error) {
	result, err := d.sql.ExecContext(ctx,
		`INSERT INTO project_setup (project_id, recipe, updated_at) VALUES (?1, ?2, ?3)
		 ON CONFLICT (project_id) DO UPDATE SET recipe = excluded.recipe, updated_at = excluded.updated_at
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
