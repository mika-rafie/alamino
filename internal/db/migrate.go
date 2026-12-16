package db

import (
	"database/sql"
	"fmt"
)

// migration is one step of the schema's one chain.
//
// The chain is append-only: a step that has shipped is never edited or
// reordered, and a change to the schema is a new step at the end. The number
// of applied steps is stored in the database as its user_version.
type migration struct {
	name string
	sql  string
}

// migrations is the chain.
var migrations = []migration{
	{name: "projects", sql: projectsStep},
	{name: "tasks", sql: tasksStep},
}

// A project is a GitHub repository the person registered from a checkout of
// it. The ids are never used twice (AUTOINCREMENT), because the folder of the
// app's clone is named after the id and must never be taken for another
// project's.
//
// The survey is the JSON text of the structure survey, read as a whole and
// never queried by field. The title columns are the project's pull request
// title convention.
const projectsStep = `
CREATE TABLE project (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	name           TEXT NOT NULL UNIQUE,
	host           TEXT NOT NULL,
	repo           TEXT NOT NULL,
	origin         TEXT NOT NULL,
	checkout       TEXT NOT NULL,
	default_branch TEXT NOT NULL DEFAULT '',
	mission        TEXT NOT NULL DEFAULT '',
	title_kind     TEXT NOT NULL DEFAULT 'conventional',
	title_prefixes TEXT NOT NULL DEFAULT '[]',
	survey         TEXT NOT NULL DEFAULT '',
	surveyed_at    TEXT NOT NULL DEFAULT '',
	created_at     TEXT NOT NULL,
	UNIQUE (host, repo)
) STRICT;
`

// A task is something a person means to do in a project. It is open until a
// person closes it, as done or as dropped, and the two closing columns are
// both empty or both set. Everything else shown about a task (its state, its
// lane, what can be done with it) is derived from these columns and never
// stored.
//
// The ids are never used twice, because a person types one to close a task
// and an old id must never reach a newer task. The tasks of a project go with
// it.
const tasksStep = `
CREATE TABLE task (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id INTEGER NOT NULL REFERENCES project (id) ON DELETE CASCADE,
	title      TEXT NOT NULL,
	body       TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	closed_at  TEXT NOT NULL DEFAULT '',
	closed_as  TEXT NOT NULL DEFAULT '' CHECK (closed_as IN ('', 'done', 'dropped')),
	CHECK ((closed_at = '') = (closed_as = ''))
) STRICT;
CREATE INDEX task_by_project ON task (project_id, closed_as, closed_at);
`

// migrate applies the steps the database has not seen yet, each in its own
// transaction together with the new version, so a step is applied whole or
// not at all.
func migrate(sqlDB *sql.DB, steps []migration) error {
	for {
		done, err := applyNext(sqlDB, steps)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
}

// applyNext applies at most one step and reports whether the schema is now
// up to date. The version is read inside the transaction, which holds the
// write lock, so two programs starting together cannot apply the same step.
func applyNext(sqlDB *sql.DB, steps []migration) (done bool, err error) {
	tx, err := sqlDB.Begin()
	if err != nil {
		return false, fmt.Errorf("migrate database: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	version, err := schemaVersion(tx)
	if err != nil {
		return false, err
	}
	if version > len(steps) {
		return false, fmt.Errorf("the database has schema version %d and this program knows %d: update alamino", version, len(steps))
	}
	if version == len(steps) {
		return true, tx.Commit()
	}

	step := steps[version]
	if _, err = tx.Exec(step.sql); err != nil {
		return false, fmt.Errorf("migrate database: step %d (%s): %w", version+1, step.name, err)
	}
	// PRAGMA takes no bound parameter. The value is an int this function computed.
	if _, err = tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", version+1)); err != nil {
		return false, fmt.Errorf("migrate database: record step %d: %w", version+1, err)
	}
	return false, tx.Commit()
}
