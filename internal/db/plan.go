package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Plan is one row of the plan table: a plan file of a project.
type Plan struct {
	ID        int64
	ProjectID int64
	// Path is the slash path of the file from the top of the checkout.
	Path      string
	Title     string
	IndexedAt time.Time
	// GoneAt is the moment the file was first not found. It is the zero time
	// while the file is there.
	GoneAt time.Time
}

// PlanItem is one row of the plan_item table: a section of a plan file.
type PlanItem struct {
	ID     int64
	PlanID int64
	Anchor string
	Level  int
	Line   int
	Title  string
	Text   string
	// Missing is the paths the section names that are not in the checkout.
	Missing []string
	// GoneAt is the moment the section was first not found in its file. It
	// is the zero time while the section is there.
	GoneAt time.Time
}

// ReadPlan is a plan file as it was just read, to be stored.
type ReadPlan struct {
	Path  string
	Title string
	Items []ReadItem
}

// ReadItem is a section as it was just read, to be stored.
type ReadItem struct {
	Anchor  string
	Level   int
	Line    int
	Title   string
	Text    string
	Missing []string
}

// TaskOrigin says which section of which plan a task was made from.
type TaskOrigin struct {
	TaskID int64
	Item   PlanItem
	Plan   Plan
}

// notSeen is the position of a section while a reading is being stored and
// the section has not been found in it yet.
const notSeen = -1

// StorePlans replaces what is known of the plan files of a project with what
// was just read, in one transaction.
//
// A section that is read again keeps its row, and so its id and the tasks
// made from it. A section or a file that is no longer found is deleted,
// unless a task was made from it: then it is kept and marked gone.
func (d *DB) StorePlans(ctx context.Context, projectID int64, plans []ReadPlan, at time.Time) (err error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store plans: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	fail := func(err error) error { return fmt.Errorf("store the plans of project %d: %w", projectID, err) }

	// Every section of the project is not seen until the reading names it.
	if _, err = tx.ExecContext(ctx,
		`UPDATE plan_item SET position = ? WHERE plan_id IN (SELECT id FROM plan WHERE project_id = ?)`, notSeen, projectID); err != nil {
		return fail(err)
	}
	seen := make([]any, 0, len(plans))
	for _, p := range plans {
		var planID int64
		err = tx.QueryRowContext(ctx,
			`INSERT INTO plan (project_id, path, title, indexed_at) VALUES (?, ?, ?, ?)
			 ON CONFLICT (project_id, path) DO UPDATE SET title = excluded.title, indexed_at = excluded.indexed_at, gone_at = ''
			 RETURNING id`,
			projectID, p.Path, p.Title, timeText(at)).Scan(&planID)
		if err != nil {
			return fail(err)
		}
		seen = append(seen, planID)
		for position, item := range p.Items {
			missing := item.Missing
			if missing == nil {
				missing = []string{}
			}
			var list []byte
			if list, err = json.Marshal(missing); err != nil {
				return fail(err)
			}
			if _, err = tx.ExecContext(ctx,
				`INSERT INTO plan_item (plan_id, anchor, position, level, line, title, text, missing) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				 ON CONFLICT (plan_id, anchor) DO UPDATE SET position = excluded.position, level = excluded.level,
				 	line = excluded.line, title = excluded.title, text = excluded.text, missing = excluded.missing, gone_at = ''`,
				planID, item.Anchor, position, item.Level, item.Line, item.Title, item.Text, string(list)); err != nil {
				return fail(err)
			}
		}
	}

	// What the reading did not name: deleted when no task was made from it,
	// and marked gone otherwise, at the moment it was first missed.
	if _, err = tx.ExecContext(ctx,
		`DELETE FROM plan_item WHERE position = ?1
		 AND plan_id IN (SELECT id FROM plan WHERE project_id = ?2)
		 AND NOT EXISTS (SELECT 1 FROM task_link WHERE plan_item_id = plan_item.id)`, notSeen, projectID); err != nil {
		return fail(err)
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE plan_item SET gone_at = ?1 WHERE position = ?2 AND gone_at = ''
		 AND plan_id IN (SELECT id FROM plan WHERE project_id = ?3)`, timeText(at), notSeen, projectID); err != nil {
		return fail(err)
	}
	notRead := `project_id = ? AND id NOT IN (` + placeholders(len(seen)) + `)`
	args := append([]any{projectID}, seen...)
	if _, err = tx.ExecContext(ctx,
		`DELETE FROM plan WHERE `+notRead+` AND NOT EXISTS (SELECT 1 FROM plan_item WHERE plan_id = plan.id)`, args...); err != nil {
		return fail(err)
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE plan SET gone_at = ? WHERE gone_at = '' AND `+notRead, append([]any{timeText(at)}, args...)...); err != nil {
		return fail(err)
	}
	if err = tx.Commit(); err != nil {
		return fail(err)
	}
	return nil
}

// placeholders is n question marks for a list in a statement. With none, the
// list holds a value no id has, so NOT IN stays true for every row.
func placeholders(n int) string {
	if n == 0 {
		return "-1"
	}
	marks := make([]byte, 0, 2*n)
	for i := range n {
		if i > 0 {
			marks = append(marks, ',')
		}
		marks = append(marks, '?')
	}
	return string(marks)
}

const (
	planColumns     = `plan.id, plan.project_id, plan.path, plan.title, plan.indexed_at, plan.gone_at`
	planItemColumns = `plan_item.id, plan_item.plan_id, plan_item.anchor, plan_item.level, plan_item.line, plan_item.title, plan_item.text, plan_item.missing, plan_item.gone_at`
)

// planFields and planItemFields are where a row of each table is scanned
// into, in the order of the columns above.
func planFields(p *Plan, indexedAt, goneAt *string) []any {
	return []any{&p.ID, &p.ProjectID, &p.Path, &p.Title, indexedAt, goneAt}
}

func planItemFields(i *PlanItem, missing, goneAt *string) []any {
	return []any{&i.ID, &i.PlanID, &i.Anchor, &i.Level, &i.Line, &i.Title, &i.Text, missing, goneAt}
}

func (p *Plan) read(indexedAt, goneAt string) (err error) {
	if p.IndexedAt, err = parseTime(indexedAt); err != nil {
		return err
	}
	p.GoneAt, err = parseTime(goneAt)
	return err
}

func (i *PlanItem) read(missing, goneAt string) (err error) {
	if err := json.Unmarshal([]byte(missing), &i.Missing); err != nil {
		return fmt.Errorf("read plan item %d: its missing paths are not a list: %w", i.ID, err)
	}
	i.GoneAt, err = parseTime(goneAt)
	return err
}

// Plans returns the plan files of a project, by path. A project id of 0
// means every project.
func (d *DB) Plans(ctx context.Context, projectID int64) ([]Plan, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT `+planColumns+` FROM plan WHERE (?1 = 0 OR project_id = ?1) ORDER BY project_id, path`, projectID)
	if err != nil {
		return nil, fmt.Errorf("read plans: %w", err)
	}
	defer rows.Close()
	var plans []Plan
	for rows.Next() {
		var (
			p                 Plan
			indexedAt, goneAt string
		)
		if err := rows.Scan(planFields(&p, &indexedAt, &goneAt)...); err != nil {
			return nil, fmt.Errorf("read plans: %w", err)
		}
		if err := p.read(indexedAt, goneAt); err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read plans: %w", err)
	}
	return plans, nil
}

// PlanItems returns the sections of the plan files of a project: file after
// file in the order Plans gives them, and in each file in the order of its
// text. The sections that are gone come last in their file. A project id of
// 0 means every project.
func (d *DB) PlanItems(ctx context.Context, projectID int64) ([]PlanItem, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT `+planItemColumns+` FROM plan_item JOIN plan ON plan.id = plan_item.plan_id
		 WHERE (?1 = 0 OR plan.project_id = ?1) ORDER BY plan.project_id, plan.path, plan_item.gone_at != '', plan_item.position, plan_item.id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("read plan items: %w", err)
	}
	defer rows.Close()
	var items []PlanItem
	for rows.Next() {
		var (
			item            PlanItem
			missing, goneAt string
		)
		if err := rows.Scan(planItemFields(&item, &missing, &goneAt)...); err != nil {
			return nil, fmt.Errorf("read plan items: %w", err)
		}
		if err := item.read(missing, goneAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read plan items: %w", err)
	}
	return items, nil
}

// PlanItem returns a section and the plan file it is in, or ErrNotFound.
func (d *DB) PlanItem(ctx context.Context, id int64) (PlanItem, Plan, error) {
	var (
		item                               PlanItem
		p                                  Plan
		missing, itemGone, indexedAt, gone string
	)
	fields := append(planItemFields(&item, &missing, &itemGone), planFields(&p, &indexedAt, &gone)...)
	err := d.sql.QueryRowContext(ctx,
		`SELECT `+planItemColumns+`, `+planColumns+` FROM plan_item JOIN plan ON plan.id = plan_item.plan_id WHERE plan_item.id = ?`, id).Scan(fields...)
	if errors.Is(err, sql.ErrNoRows) {
		return PlanItem{}, Plan{}, ErrNotFound
	}
	if err != nil {
		return PlanItem{}, Plan{}, fmt.Errorf("read plan item: %w", err)
	}
	if err := item.read(missing, itemGone); err != nil {
		return PlanItem{}, Plan{}, err
	}
	if err := p.read(indexedAt, gone); err != nil {
		return PlanItem{}, Plan{}, err
	}
	return item, p, nil
}

// ErrPlanItemNotFree is returned when a task is made from a section that has
// left its file, or that an open task was made from already.
var ErrPlanItemNotFree = errors.New("plan item not free")

// CreateTaskFromPlanItem stores a new task and the link to the section it
// was made from, both or neither, on the condition that the section is still
// in its file and that no open task was made from it. It returns
// ErrPlanItemNotFree when that does not hold, and ErrNotFound for a section
// nobody has.
func (d *DB) CreateTaskFromPlanItem(ctx context.Context, n NewTask, planItemID int64) (task Task, err error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, fmt.Errorf("store task: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	// The condition is part of the statement, so of two programs making a
	// task from the same section at the same moment exactly one succeeds.
	result, err := tx.ExecContext(ctx,
		`INSERT INTO task (project_id, title, body, created_at)
		 SELECT ?1, ?2, ?3, ?4
		 WHERE EXISTS (SELECT 1 FROM plan_item WHERE id = ?5 AND gone_at = '')
		   AND NOT EXISTS (
			SELECT 1 FROM task_link JOIN task ON task.id = task_link.task_id
			WHERE task_link.plan_item_id = ?5 AND task.closed_as = '')`,
		n.ProjectID, n.Title, n.Body, timeText(n.CreatedAt), planItemID)
	if err != nil {
		return Task{}, fmt.Errorf("store task: %w", err)
	}
	stored, err := result.RowsAffected()
	if err != nil {
		return Task{}, fmt.Errorf("store task: %w", err)
	}
	if stored == 0 {
		var there int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM plan_item WHERE id = ?`, planItemID).Scan(&there); err != nil {
			return Task{}, fmt.Errorf("read plan item %d: %w", planItemID, err)
		}
		if there == 0 {
			err = ErrNotFound
			return Task{}, err
		}
		err = ErrPlanItemNotFree
		return Task{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Task{}, fmt.Errorf("store task: %w", err)
	}
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO task_link (task_id, plan_item_id, created_at) VALUES (?, ?, ?)`, id, planItemID, timeText(n.CreatedAt)); err != nil {
		return Task{}, fmt.Errorf("link task %d to plan item %d: %w", id, planItemID, err)
	}
	if task, err = scanTask(tx.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM task WHERE id = ?`, id)); err != nil {
		return Task{}, err
	}
	if err = tx.Commit(); err != nil {
		return Task{}, fmt.Errorf("store task: %w", err)
	}
	return task, nil
}

// TaskOrigins returns, for the tasks that were made from a section of a
// plan, that section and its plan file. A project id of 0 means every
// project, and a task id of 0 means every task.
func (d *DB) TaskOrigins(ctx context.Context, projectID, taskID int64) ([]TaskOrigin, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT task_link.task_id, `+planItemColumns+`, `+planColumns+`
		 FROM task_link
		 JOIN plan_item ON plan_item.id = task_link.plan_item_id
		 JOIN plan ON plan.id = plan_item.plan_id
		 WHERE (?1 = 0 OR plan.project_id = ?1) AND (?2 = 0 OR task_link.task_id = ?2)
		 ORDER BY task_link.task_id, plan_item.id`, projectID, taskID)
	if err != nil {
		return nil, fmt.Errorf("read task links: %w", err)
	}
	defer rows.Close()
	var origins []TaskOrigin
	for rows.Next() {
		var (
			o                                  TaskOrigin
			missing, itemGone, indexedAt, gone string
		)
		fields := append([]any{&o.TaskID}, planItemFields(&o.Item, &missing, &itemGone)...)
		fields = append(fields, planFields(&o.Plan, &indexedAt, &gone)...)
		if err := rows.Scan(fields...); err != nil {
			return nil, fmt.Errorf("read task links: %w", err)
		}
		if err := o.Item.read(missing, itemGone); err != nil {
			return nil, err
		}
		if err := o.Plan.read(indexedAt, gone); err != nil {
			return nil, err
		}
		origins = append(origins, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read task links: %w", err)
	}
	return origins, nil
}
