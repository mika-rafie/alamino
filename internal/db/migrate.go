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

// migrations is the chain. It is empty until the first feature needs a table.
var migrations = []migration{}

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
