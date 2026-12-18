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
	{name: "plans", sql: plansStep},
	{name: "sessions", sql: sessionsStep},
	{name: "setup", sql: setupStep},
	{name: "setup confirmed and checked", sql: setupConfirmedStep},
	{name: "quality samples", sql: qualitySampleStep},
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

// A plan is a plan file found in the checkout of a project, and a plan item
// is one section of it. The file stays the source of truth: these rows are
// what the last reading of it found, and they are replaced at every reading.
//
// An item is known by its anchor, which stays the same as long as its heading
// and the headings above it do, so a task made from an item still points at
// it after the file was edited elsewhere. An item or a plan that is no longer
// found is deleted, unless a task was made from it: then it is kept and
// marked gone, so the task still says where it came from.
//
// missing is the JSON list of the paths the item names that are not in the
// checkout.
//
// plan_patterns is the JSON list of the names a plan file goes by in a
// project. An empty list means the names the program looks for by default.
const plansStep = `
ALTER TABLE project ADD COLUMN plan_patterns TEXT NOT NULL DEFAULT '[]';
CREATE TABLE plan (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id INTEGER NOT NULL REFERENCES project (id) ON DELETE CASCADE,
	path       TEXT NOT NULL,
	title      TEXT NOT NULL,
	indexed_at TEXT NOT NULL,
	gone_at    TEXT NOT NULL DEFAULT '',
	UNIQUE (project_id, path)
) STRICT;
CREATE TABLE plan_item (
	id       INTEGER PRIMARY KEY AUTOINCREMENT,
	plan_id  INTEGER NOT NULL REFERENCES plan (id) ON DELETE CASCADE,
	anchor   TEXT NOT NULL,
	position INTEGER NOT NULL,
	level    INTEGER NOT NULL,
	line     INTEGER NOT NULL,
	title    TEXT NOT NULL,
	text     TEXT NOT NULL,
	missing  TEXT NOT NULL DEFAULT '[]',
	gone_at  TEXT NOT NULL DEFAULT '',
	UNIQUE (plan_id, anchor)
) STRICT;
CREATE TABLE task_link (
	task_id      INTEGER NOT NULL REFERENCES task (id) ON DELETE CASCADE,
	plan_item_id INTEGER NOT NULL REFERENCES plan_item (id) ON DELETE CASCADE,
	created_at   TEXT NOT NULL,
	PRIMARY KEY (task_id, plan_item_id)
) STRICT;
CREATE INDEX task_link_by_item ON task_link (plan_item_id);
`

// A session is a stretch of work an agent did in a project on one branch,
// outside the app: the agent kept a file of it, and the app found the file.
// A row holds where and when, and a pointer to that file. It holds nothing
// of what was said in the session.
//
// One session of an agent is one row per project it worked in and per branch
// it recorded there, which is what the unique key says. An empty branch is a
// session whose agent recorded none.
const sessionsStep = `
CREATE TABLE session (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id    INTEGER NOT NULL REFERENCES project (id) ON DELETE CASCADE,
	agent         TEXT NOT NULL,
	external_id   TEXT NOT NULL,
	branch        TEXT NOT NULL DEFAULT '',
	path          TEXT NOT NULL DEFAULT '',
	folder        TEXT NOT NULL,
	started_at    TEXT NOT NULL DEFAULT '',
	last_activity TEXT NOT NULL,
	seen_at       TEXT NOT NULL,
	UNIQUE (project_id, agent, external_id, branch)
) STRICT;
CREATE INDEX session_by_project ON session (project_id, last_activity);
`

// The setup of a project is its recipe as a person left it: the JSON text of
// the recipe, read as a whole and never queried by field. A project whose
// recipe nobody changed has no row, and its recipe is the one proposed from
// its files.
const setupStep = `
CREATE TABLE project_setup (
	project_id INTEGER PRIMARY KEY REFERENCES project (id) ON DELETE CASCADE,
	recipe     TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
`

// A recipe is run only as a person confirmed it: confirmed_at is when they
// did, and it is emptied by every change of the recipe. The last check of a
// confirmed recipe is kept next to it, as the JSON text of what each command
// came to, and it goes with the confirmation.
const setupConfirmedStep = `
ALTER TABLE project_setup ADD COLUMN confirmed_at TEXT NOT NULL DEFAULT '';
ALTER TABLE project_setup ADD COLUMN checked_at TEXT NOT NULL DEFAULT '';
ALTER TABLE project_setup ADD COLUMN check_result TEXT NOT NULL DEFAULT '';
`

// A quality sample is what one measurement of a project found at one
// commit, with the quality tools named by the digest of their sources. A
// commit measured twice has two samples. The scores are columns, so they can
// be compared from commit to commit; a NULL score is one the measurement
// could not take (a tool that did not run or did not pass, no function with
// a CRAP score, no coverage report), so it never reads as a zero.
// detail is the JSON text of the functions, duplicates and mutated forms
// behind the scores and of what each command came to, read as a whole and
// never queried by field. Nothing a tool or a command printed is in it.
const qualitySampleStep = `
CREATE TABLE quality_sample (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id       INTEGER NOT NULL REFERENCES project (id) ON DELETE CASCADE,
	commit_id        TEXT NOT NULL,
	measured_at      TEXT NOT NULL,
	tools            TEXT NOT NULL,
	functions        INTEGER,
	crap_worst       REAL,
	crap_above       INTEGER,
	duplicates       INTEGER,
	mutants_killed   INTEGER,
	mutants_survived INTEGER,
	coverage         REAL,
	tests_passed     INTEGER NOT NULL,
	tests_failed     INTEGER NOT NULL,
	detail           TEXT NOT NULL
) STRICT;
CREATE INDEX quality_sample_by_project ON quality_sample (project_id, measured_at);
CREATE INDEX quality_sample_by_commit ON quality_sample (project_id, commit_id);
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
