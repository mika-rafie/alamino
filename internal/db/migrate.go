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
	{name: "cards and handoffs", sql: cardsStep},
	{name: "pull requests of cards", sql: cardPullRequestStep},
	{name: "role turns", sql: roleTurnsStep},
	{name: "returns of cards", sql: cardReturnsStep},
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

// A card is a task started with a pack: it goes down the roles of the pack
// on a branch of the app's clone, in one worktree under the home that is
// named after its id. A task has at most one card. base_commit is the commit
// of origin's default branch the branch started from.
//
// A handoff is what was sent on a card: the item the app gives the role a
// card starts with (type task, from no role), a role's note, or a role's
// git_handoff of commit_id. recipients is the JSON list of the roles it was
// sent to, in the order they were written. What a role reads of it is made
// from these columns when it is read, and never stored.
//
// An inbox item is a handoff as one role received it. It is waiting until it
// is dequeued, in process until it is completed, and done after. base_commit
// is the head of the card's worktree when it was dequeued. A merge-only copy
// (a copy back by the propagation of the sender, or a handoff of the last
// role) is stored dequeued and completed when it is sent, because no role
// runs for it.
//
// An audit is one challenge of the audit gate: the first time a role hands
// off a candidate, the candidate is stored and the role is asked to audit it.
// A role has at most one pending challenge on a card, and a challenge is
// settled when its candidate is handed off or another one replaces it. The
// audit count of a role is its number of challenges.
//
// A question is what a role asked the person while it worked on an inbox
// item, with the answer once there is one.
const cardsStep = `
CREATE TABLE card (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	task_id     INTEGER NOT NULL UNIQUE REFERENCES task (id) ON DELETE CASCADE,
	pack        TEXT NOT NULL,
	branch      TEXT NOT NULL UNIQUE,
	base_commit TEXT NOT NULL,
	started_at  TEXT NOT NULL
) STRICT;
CREATE TABLE handoff (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	card_id    INTEGER NOT NULL REFERENCES card (id) ON DELETE CASCADE,
	sender     TEXT NOT NULL,
	type       TEXT NOT NULL CHECK (type IN ('task', 'git_handoff', 'note')),
	recipients TEXT NOT NULL,
	priority   INTEGER NOT NULL CHECK (priority BETWEEN 0 AND 99),
	commit_id  TEXT NOT NULL DEFAULT '',
	message    TEXT NOT NULL DEFAULT '',
	sent_at    TEXT NOT NULL,
	CHECK ((type = 'git_handoff') = (commit_id <> '')),
	CHECK ((type = 'task') = (sender = ''))
) STRICT;
CREATE INDEX handoff_by_card ON handoff (card_id);
CREATE TABLE inbox_item (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	handoff_id   INTEGER NOT NULL REFERENCES handoff (id) ON DELETE CASCADE,
	role         TEXT NOT NULL,
	dequeued_at  TEXT NOT NULL DEFAULT '',
	base_commit  TEXT NOT NULL DEFAULT '',
	completed_at TEXT NOT NULL DEFAULT '',
	UNIQUE (handoff_id, role),
	CHECK (completed_at = '' OR dequeued_at <> '')
) STRICT;
CREATE TABLE handoff_audit (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	card_id       INTEGER NOT NULL REFERENCES card (id) ON DELETE CASCADE,
	role          TEXT NOT NULL,
	candidate     TEXT NOT NULL,
	commit_id     TEXT NOT NULL,
	challenged_at TEXT NOT NULL,
	settled_at    TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE UNIQUE INDEX handoff_audit_pending ON handoff_audit (card_id, role) WHERE settled_at = '';
CREATE TABLE card_question (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id     INTEGER NOT NULL REFERENCES inbox_item (id) ON DELETE CASCADE,
	text        TEXT NOT NULL,
	asked_at    TEXT NOT NULL,
	answer      TEXT NOT NULL DEFAULT '',
	answered_at TEXT NOT NULL DEFAULT '',
	CHECK ((answer = '') = (answered_at = ''))
) STRICT;
CREATE INDEX card_question_by_item ON card_question (item_id);
`

// A card that was fully run has at most one pull request, opened by the app
// from the card's branch into the branch base of the same repository.
// opened_commit is the head it was opened at, and shown_commit the head a
// person was last shown, which is the only one they can approve. sample_id
// is the measurement of shown_commit, which holds the app's own test run on
// it: how many of the recipe's test commands passed and failed, and never
// what one printed.
//
// What GitHub says of a pull request is read when it is shown and not kept,
// but for what must be known with GitHub out of reach: merged_at and
// merge_commit once it was merged, and closed_at when it was last seen
// closed without a merge. Its status is derived from this row and from what
// GitHub answers, and never stored.
//
// A sample taken for a card names the card. It is of a commit of the card's
// branch, or of the commit the card started from, measured for the card, so
// it is no part of the history of the project's default branch.
const cardPullRequestStep = `
ALTER TABLE quality_sample ADD COLUMN card_id INTEGER REFERENCES card (id) ON DELETE CASCADE;
CREATE INDEX quality_sample_by_card ON quality_sample (card_id) WHERE card_id IS NOT NULL;
CREATE TABLE card_pull_request (
	card_id       INTEGER PRIMARY KEY REFERENCES card (id) ON DELETE CASCADE,
	number        INTEGER NOT NULL CHECK (number > 0),
	base          TEXT NOT NULL CHECK (base <> ''),
	opened_at     TEXT NOT NULL CHECK (opened_at <> ''),
	opened_commit TEXT NOT NULL CHECK (opened_commit <> ''),
	shown_commit  TEXT NOT NULL CHECK (shown_commit <> ''),
	shown_at      TEXT NOT NULL CHECK (shown_at <> ''),
	sample_id     INTEGER NOT NULL REFERENCES quality_sample (id),
	merged_at     TEXT NOT NULL DEFAULT '',
	merge_commit  TEXT NOT NULL DEFAULT '',
	closed_at     TEXT NOT NULL DEFAULT '',
	CHECK ((merged_at = '') = (merge_commit = '')),
	CHECK (merged_at = '' OR closed_at = '')
) STRICT;
`

// A role turn is one call of the agent of a role on an inbox item of a card:
// the first run of the item, or a resume of it for the audit step, for the
// answer to a question, or because the item was left unfinished. It is
// queued until it starts, going on until it ends, and how it ended is the
// kind the role runner gives, with the runner's own reason. Nothing the
// agent said is stored: that is in the live log the run names.
//
// agent, model and effort are the agent as it was resolved for the call, and
// session is the session a later call resumes. The tokens of the call and of
// its session so far are kept apart, because an agent that counts the whole
// session needs the second to tell the first of the next call.
// tokens_reported is 0 when the agent reported none, which means unknown and
// not zero. retried_at is when a person asked for the step to be run again
// after this call.
//
// A card setup is the last run of the confirmed recipe in the worktree of a
// card, one row per card: whether it passed, why not in the program's own
// words, and what came of each command as JSON, never what one printed.
const roleTurnsStep = `
CREATE TABLE role_turn (
	id                            INTEGER PRIMARY KEY AUTOINCREMENT,
	card_id                       INTEGER NOT NULL REFERENCES card (id) ON DELETE CASCADE,
	role                          TEXT NOT NULL,
	item_id                       INTEGER NOT NULL REFERENCES inbox_item (id) ON DELETE CASCADE,
	step                          TEXT NOT NULL CHECK (step IN ('work', 'audit', 'answer', 'continue', 'resume', 'retry')),
	question_id                   INTEGER REFERENCES card_question (id) ON DELETE SET NULL,
	agent                         TEXT NOT NULL,
	model                         TEXT NOT NULL DEFAULT '',
	effort                        TEXT NOT NULL DEFAULT '',
	run                           TEXT NOT NULL,
	session                       TEXT NOT NULL DEFAULT '',
	resumed                       INTEGER NOT NULL DEFAULT 0 CHECK (resumed IN (0, 1)),
	fresh                         INTEGER NOT NULL DEFAULT 0 CHECK (fresh IN (0, 1)),
	queued_at                     TEXT NOT NULL,
	started_at                    TEXT NOT NULL DEFAULT '',
	ended_at                      TEXT NOT NULL DEFAULT '',
	kind                          TEXT NOT NULL DEFAULT '' CHECK (kind IN ('', 'ended', 'failed', 'timed-out', 'stopped')),
	reason                        TEXT NOT NULL DEFAULT '',
	tokens_reported               INTEGER NOT NULL DEFAULT 0 CHECK (tokens_reported IN (0, 1)),
	input_tokens                  INTEGER NOT NULL DEFAULT 0,
	output_tokens                 INTEGER NOT NULL DEFAULT 0,
	cache_read_tokens             INTEGER NOT NULL DEFAULT 0,
	cache_creation_tokens         INTEGER NOT NULL DEFAULT 0,
	reasoning_tokens              INTEGER NOT NULL DEFAULT 0,
	session_input_tokens          INTEGER NOT NULL DEFAULT 0,
	session_output_tokens         INTEGER NOT NULL DEFAULT 0,
	session_cache_read_tokens     INTEGER NOT NULL DEFAULT 0,
	session_cache_creation_tokens INTEGER NOT NULL DEFAULT 0,
	session_reasoning_tokens      INTEGER NOT NULL DEFAULT 0,
	wall_ms                       INTEGER NOT NULL DEFAULT 0,
	queued_ms                     INTEGER NOT NULL DEFAULT 0,
	retried_at                    TEXT NOT NULL DEFAULT '',
	CHECK ((ended_at = '') = (kind = ''))
) STRICT;
CREATE INDEX role_turn_by_card ON role_turn (card_id, id);
CREATE TABLE card_setup (
	card_id    INTEGER PRIMARY KEY REFERENCES card (id) ON DELETE CASCADE,
	started_at TEXT NOT NULL,
	ended_at   TEXT NOT NULL,
	passed     INTEGER NOT NULL CHECK (passed IN (0, 1)),
	reason     TEXT NOT NULL DEFAULT '',
	commands   TEXT NOT NULL DEFAULT '[]',
	copied     TEXT NOT NULL DEFAULT '[]',
	retried_at TEXT NOT NULL DEFAULT '',
	CHECK (passed = 0 OR (reason = '' AND ended_at <> ''))
) STRICT;
`

// A return of a card is a person sending its pull request back to the
// pack, or the app bringing the default branch into it (Update from base).
//
// A send back keeps the person's comment, and an update the commit of the
// default branch it merged. head is the commit the card's branch was at when
// it was asked. A return that gives the card back to a role names the
// handoff that delivered it: a send back always, to the entry role of the
// pack, and an update whose merge conflicts, to the role that writes the
// change. That handoff is of type task, from no role, as the task the card
// started with is. An update whose merge was clean gives the card to no role:
// made is the merge commit the app made then.
//
// A send back tried and not recorded, since gh did not confirm its comment,
// keeps the comment and how many comments of that text the person had on
// the pull request before its first try, so the next try takes one more for
// its own and does not post it twice. A send back recorded clears it.
const cardReturnsStep = `
CREATE TABLE card_return (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	card_id    INTEGER NOT NULL REFERENCES card (id) ON DELETE CASCADE,
	kind       TEXT NOT NULL CHECK (kind IN ('send-back', 'update')),
	handoff_id INTEGER UNIQUE REFERENCES handoff (id) ON DELETE CASCADE,
	comment    TEXT NOT NULL DEFAULT '',
	head       TEXT NOT NULL CHECK (head <> ''),
	merged     TEXT NOT NULL DEFAULT '',
	made       TEXT NOT NULL DEFAULT '',
	at         TEXT NOT NULL,
	CHECK ((kind = 'send-back') = (comment <> '')),
	CHECK ((kind = 'update') = (merged <> '')),
	CHECK ((handoff_id IS NULL) = (made <> ''))
) STRICT;
CREATE INDEX card_return_by_card ON card_return (card_id, id);
CREATE TABLE send_back_try (
	card_id INTEGER PRIMARY KEY REFERENCES card (id) ON DELETE CASCADE,
	comment TEXT NOT NULL CHECK (comment <> ''),
	seen    INTEGER NOT NULL CHECK (seen >= 0)
) STRICT;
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
