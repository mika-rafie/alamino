package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrNotOpen is returned when a task that is already closed is closed again.
var ErrNotOpen = errors.New("not open")

// ErrCardRunning is returned when a task is closed while a turn or the
// preparation of its card is recorded as going on.
var ErrCardRunning = errors.New("a turn or the preparation of its card goes on")

// ErrHasOpenTasks is returned when a project is deleted on the condition that
// it has no open task, and it has one.
var ErrHasOpenTasks = errors.New("has open tasks")

// Task is one row of the task table.
type Task struct {
	ID        int64
	ProjectID int64
	Title     string
	Body      string
	CreatedAt time.Time
	// ClosedAt is the zero time and ClosedAs is empty while the task is open.
	ClosedAt time.Time
	ClosedAs string
}

// NewTask is what a task is created with.
type NewTask struct {
	ProjectID int64
	Title     string
	Body      string
	CreatedAt time.Time
}

// TaskCounts is how many tasks a project has, by how they stand.
type TaskCounts struct {
	Open int
	// Closed is the closed tasks by the way they were closed.
	Closed map[string]int
}

const taskColumns = `id, project_id, title, body, created_at, closed_at, closed_as`

func scanTask(row scanner) (Task, error) {
	var (
		t                   Task
		createdAt, closedAt string
	)
	err := row.Scan(&t.ID, &t.ProjectID, &t.Title, &t.Body, &createdAt, &closedAt, &t.ClosedAs)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, fmt.Errorf("read task: %w", err)
	}
	if t.CreatedAt, err = parseTime(createdAt); err != nil {
		return Task{}, err
	}
	if t.ClosedAt, err = parseTime(closedAt); err != nil {
		return Task{}, err
	}
	return t, nil
}

// CreateTask stores a new, open task and returns it with its id.
func (d *DB) CreateTask(ctx context.Context, n NewTask) (Task, error) {
	result, err := d.sql.ExecContext(ctx,
		`INSERT INTO task (project_id, title, body, created_at) VALUES (?, ?, ?, ?)`,
		n.ProjectID, n.Title, n.Body, timeText(n.CreatedAt))
	if err != nil {
		return Task{}, fmt.Errorf("store task: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Task{}, fmt.Errorf("store task: %w", err)
	}
	return d.Task(ctx, id)
}

// Task returns the task with this id, or ErrNotFound.
func (d *DB) Task(ctx context.Context, id int64) (Task, error) {
	return scanTask(d.sql.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM task WHERE id = ?`, id))
}

// OpenTasks returns the open tasks of a project, the oldest first. A project
// id of 0 means every project.
func (d *DB) OpenTasks(ctx context.Context, projectID int64) ([]Task, error) {
	return d.tasks(ctx,
		`SELECT `+taskColumns+` FROM task WHERE closed_as = '' AND (?1 = 0 OR project_id = ?1) ORDER BY id`,
		projectID)
}

// ClosedTasks returns the closed tasks of a project, the last closed first.
// A project id of 0 means every project, an empty closedAs means closed in
// any way, and a limit of 0 means all of them.
func (d *DB) ClosedTasks(ctx context.Context, projectID int64, closedAs string, limit int) ([]Task, error) {
	if limit <= 0 {
		limit = -1 // SQLite reads a negative limit as none
	}
	return d.tasks(ctx,
		`SELECT `+taskColumns+` FROM task
		 WHERE closed_as <> '' AND (?1 = 0 OR project_id = ?1) AND (?2 = '' OR closed_as = ?2)
		 ORDER BY closed_at DESC, id DESC LIMIT ?3`,
		projectID, closedAs, limit)
}

func (d *DB) tasks(ctx context.Context, query string, args ...any) ([]Task, error) {
	rows, err := d.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read tasks: %w", err)
	}
	defer rows.Close()
	var tasks []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read tasks: %w", err)
	}
	return tasks, nil
}

// CountTasks returns how many tasks a project has, by how they stand.
func (d *DB) CountTasks(ctx context.Context, projectID int64) (TaskCounts, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT closed_as, COUNT(*) FROM task WHERE project_id = ? GROUP BY closed_as`, projectID)
	if err != nil {
		return TaskCounts{}, fmt.Errorf("count tasks: %w", err)
	}
	defer rows.Close()
	counts := TaskCounts{Closed: map[string]int{}}
	for rows.Next() {
		var (
			closedAs string
			n        int
		)
		if err := rows.Scan(&closedAs, &n); err != nil {
			return TaskCounts{}, fmt.Errorf("count tasks: %w", err)
		}
		if closedAs == "" {
			counts.Open = n
		} else {
			counts.Closed[closedAs] = n
		}
	}
	if err := rows.Err(); err != nil {
		return TaskCounts{}, fmt.Errorf("count tasks: %w", err)
	}
	return counts, nil
}

// CloseTask closes an open task, when no turn and no preparation of its card
// is recorded as going on. It returns ErrNotOpen for a task that is closed
// already, whichever program closed it, ErrCardRunning while something of
// its card goes on, and ErrNotFound for a task that does not exist.
func (d *DB) CloseTask(ctx context.Context, id int64, closedAs string, at time.Time) error {
	// The conditions are part of the statement, so of two programs closing
	// the same task at the same moment exactly one succeeds, and a turn is
	// either recorded before the task is closed, which keeps it open, or
	// refused after (AddRoleTurn).
	result, err := d.sql.ExecContext(ctx,
		`UPDATE task SET closed_at = ?, closed_as = ? WHERE id = ?3 AND closed_as = ''
		 AND NOT EXISTS (SELECT 1 FROM role_turn JOIN card ON card.id = role_turn.card_id WHERE card.task_id = ?3 AND role_turn.ended_at = '')
		 AND NOT EXISTS (SELECT 1 FROM card_setup JOIN card ON card.id = card_setup.card_id WHERE card.task_id = ?3 AND card_setup.ended_at = '')`,
		timeText(at), closedAs, id)
	if err != nil {
		return fmt.Errorf("close task %d: %w", id, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("close task %d: %w", id, err)
	}
	if changed > 0 {
		return nil
	}
	task, err := d.Task(ctx, id)
	if err != nil {
		return err
	}
	if task.ClosedAs != "" {
		return ErrNotOpen
	}
	return ErrCardRunning
}

// DeleteProjectWithoutOpenTasks removes a project and its closed tasks, on
// the condition that it has no open task. It returns ErrHasOpenTasks when it
// has one, and nothing is removed then.
func (d *DB) DeleteProjectWithoutOpenTasks(ctx context.Context, id int64) error {
	// The condition is part of the statement, so a task the other program
	// adds at the same moment is never deleted unseen.
	result, err := d.sql.ExecContext(ctx,
		`DELETE FROM project WHERE id = ?1 AND NOT EXISTS (SELECT 1 FROM task WHERE project_id = ?1 AND closed_as = '')`, id)
	if err != nil {
		return fmt.Errorf("change project %d: %w", id, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("change project %d: %w", id, err)
	}
	if changed > 0 {
		return nil
	}
	if _, err := d.Project(ctx, id); err != nil {
		return err
	}
	return ErrHasOpenTasks
}
