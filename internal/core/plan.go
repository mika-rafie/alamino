package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/plan"
	"github.com/mika-rafie/alamino/internal/status"
)

// Plan is a plan file of a project, as the command prints it and the window
// draws it.
type Plan struct {
	ID int64 `json:"id"`
	// Project is the name of the project the file is in.
	Project string `json:"project"`
	// Path is the slash path of the file from the top of the checkout.
	Path  string `json:"path"`
	Title string `json:"title"`
	// ReadAt is when the file was last read.
	ReadAt time.Time `json:"readAt"`
	// GoneAt is nil while the file is there. A file that is gone is still
	// listed when a task was made from one of its items.
	GoneAt *time.Time `json:"goneAt"`
	Items  []PlanItem `json:"items"`
}

// PlanItem is one section of a plan file: a heading and the text under it.
type PlanItem struct {
	ID int64 `json:"id"`
	// Anchor names the item inside its file.
	Anchor string `json:"anchor"`
	// Level is the level of the heading, or 0 for the one item of a file
	// with no heading.
	Level int    `json:"level"`
	Line  int    `json:"line"`
	Title string `json:"title"`
	Text  string `json:"text"`
	// Missing is the paths the item names that are not in the checkout: gone
	// since the plan was written, or not made yet.
	Missing []string `json:"missing"`
	// GoneAt is nil while the item is in its file.
	GoneAt *time.Time `json:"goneAt"`
	// Tasks is the tasks made from the item, the first made first.
	Tasks []Task `json:"tasks"`
	// Controls is what can be done with the item, each enabled or disabled
	// with its reason.
	Controls []status.Control `json:"controls"`
}

// PlanReading is what a reading of the plan files of a project found.
type PlanReading struct {
	Project string `json:"project"`
	// Patterns is the names a plan file goes by in the project.
	Patterns []string `json:"patterns"`
	Plans    []Plan   `json:"plans"`
	// Notes is what was left out and why.
	Notes []plan.Note `json:"notes"`
	// Problem says why the checkout could not be read, and is empty when it
	// was read. The plans are then the ones of the reading before.
	Problem string `json:"problem"`
}

// TaskOrigin says which item of which plan file a task was made from.
type TaskOrigin struct {
	// Plan is the path of the plan file from the top of the checkout.
	Plan   string `json:"plan"`
	ItemID int64  `json:"itemId"`
	// Item is the title of the item.
	Item string `json:"item"`
	// Gone says the item is no longer in the plan file.
	Gone bool `json:"gone"`
}

// ErrNoSuchPlanItem is returned when no item of a plan has the number given.
var ErrNoSuchPlanItem = errors.New("no such plan item")

// RefreshPlans reads the plan files in the checkout of every project, or of
// the one named, and stores what it found in place of what was stored before.
// A checkout that cannot be read is a problem of its reading and not an
// error, so that the plans of the other projects are still read.
//
// A checkout is only read: its folders are listed and its plan files are
// opened. Nothing is asked of git.
func (c *Core) RefreshPlans(ctx context.Context, project string) ([]PlanReading, error) {
	rows, err := c.projectRows(ctx, project)
	if err != nil {
		return nil, err
	}
	readings := make([]PlanReading, 0, len(rows))
	for _, row := range rows {
		reading := PlanReading{Project: row.Name, Patterns: planPatterns(row), Notes: []plan.Note{}}
		read, notes, err := readPlanFiles(ctx, row)
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case err != nil:
			reading.Problem = fmt.Sprintf("the checkout of %s cannot be read: %v", row.Name, err)
		default:
			reading.Notes = notes
			if err := c.db.StorePlans(ctx, row.ID, read, c.now()); err != nil {
				return nil, err
			}
		}
		if reading.Plans, err = c.plansOf(ctx, []db.Project{row}); err != nil {
			return nil, err
		}
		readings = append(readings, reading)
	}
	return readings, nil
}

// readPlanFiles finds and reads the plan files in the checkout of a project.
func readPlanFiles(ctx context.Context, row db.Project) ([]db.ReadPlan, []plan.Note, error) {
	// A root, so that a link inside the checkout cannot lead the reading out
	// of it.
	root, err := os.OpenRoot(row.Checkout)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	tree := root.FS()

	found, err := plan.Find(ctx, tree, planPatterns(row))
	if err != nil {
		return nil, nil, err
	}
	notes := found.Notes
	read := make([]db.ReadPlan, 0, len(found.Files))
	for _, file := range found.Files {
		content, err := fs.ReadFile(tree, file)
		if err != nil {
			notes = append(notes, plan.Note{Path: file, Problem: "it could not be read"})
			continue
		}
		if len(content) > plan.MaxFileSize {
			// It grew between the listing and the reading.
			notes = append(notes, plan.Note{Path: file, Problem: "it is too large to be a plan"})
			continue
		}
		read = append(read, readPlan(tree, file, plan.Parse(content)))
	}
	return read, notes, nil
}

// planPatterns is the names a plan file goes by in a project: the ones the
// person chose, or the default ones.
func planPatterns(row db.Project) []string {
	if len(row.PlanPatterns) > 0 {
		return row.PlanPatterns
	}
	return plan.DefaultPatterns()
}

// readPlan turns a parsed file into what is stored. A file with no title of
// its own goes by its name, and so does its one item when it has no heading.
func readPlan(tree fs.FS, file string, parsed plan.Plan) db.ReadPlan {
	title := parsed.Title
	if title == "" {
		title = path.Base(file)
	}
	read := db.ReadPlan{Path: file, Title: title, Items: make([]db.ReadItem, 0, len(parsed.Items))}
	for _, item := range parsed.Items {
		itemTitle := item.Title
		if itemTitle == "" {
			itemTitle = title
		}
		read.Items = append(read.Items, db.ReadItem{
			Anchor: item.Anchor, Level: item.Level, Line: item.Line, Title: itemTitle, Text: item.Text,
			Missing: plan.Missing(tree, item.Paths),
		})
	}
	return read
}

// Plans returns the plan files as they were last read, of every project or
// of the one named, with their items and the tasks made from them.
func (c *Core) Plans(ctx context.Context, project string) ([]Plan, error) {
	rows, err := c.projectRows(ctx, project)
	if err != nil {
		return nil, err
	}
	return c.plansOf(ctx, rows)
}

// projectRows returns every project, or the one named.
func (c *Core) projectRows(ctx context.Context, project string) ([]db.Project, error) {
	if project == "" {
		return c.db.Projects(ctx)
	}
	row, err := c.find(ctx, project)
	if err != nil {
		return nil, err
	}
	return []db.Project{row}, nil
}

func (c *Core) plansOf(ctx context.Context, projects []db.Project) ([]Plan, error) {
	plans := []Plan{}
	for _, project := range projects {
		rows, err := c.db.Plans(ctx, project.ID)
		if err != nil {
			return nil, err
		}
		items, err := c.db.PlanItems(ctx, project.ID)
		if err != nil {
			return nil, err
		}
		made, err := c.tasksByPlanItem(ctx, project)
		if err != nil {
			return nil, err
		}
		byPlan := map[int64][]PlanItem{}
		for _, item := range items {
			byPlan[item.PlanID] = append(byPlan[item.PlanID], planItemView(item, made[item.ID]))
		}
		for _, row := range rows {
			p := Plan{
				ID: row.ID, Project: project.Name, Path: row.Path, Title: row.Title, ReadAt: row.IndexedAt,
				GoneAt: moment(row.GoneAt), Items: byPlan[row.ID],
			}
			if p.Items == nil {
				p.Items = []PlanItem{}
			}
			plans = append(plans, p)
		}
	}
	return plans, nil
}

// tasksByPlanItem returns the tasks of a project that were made from an item
// of a plan, by the id of the item, the first made first.
func (c *Core) tasksByPlanItem(ctx context.Context, project db.Project) (map[int64][]Task, error) {
	origins, err := c.db.TaskOrigins(ctx, project.ID, 0)
	if err != nil {
		return nil, err
	}
	cards, err := c.started(ctx, project.ID)
	if err != nil {
		return nil, err
	}
	made := map[int64][]Task{}
	starts := c.starts()
	for _, origin := range origins {
		row, err := c.db.Task(ctx, origin.TaskID)
		if err != nil {
			return nil, err
		}
		task, err := c.viewTask(ctx, row, project.Name, originView(origin), cards[row.ID], starts)
		if err != nil {
			return nil, err
		}
		made[origin.Item.ID] = append(made[origin.Item.ID], task)
	}
	return made, nil
}

func planItemView(row db.PlanItem, tasks []Task) PlanItem {
	if tasks == nil {
		tasks = []Task{}
	}
	facts := status.PlanItemFacts{Gone: !row.GoneAt.IsZero()}
	for _, task := range tasks {
		if task.ClosedAt == nil {
			facts.OpenTask = task.ID
			break
		}
	}
	return PlanItem{
		ID: row.ID, Anchor: row.Anchor, Level: row.Level, Line: row.Line, Title: row.Title, Text: row.Text,
		Missing: row.Missing, GoneAt: moment(row.GoneAt), Tasks: tasks, Controls: status.OfPlanItem(facts),
	}
}

func originView(origin db.TaskOrigin) *TaskOrigin {
	return &TaskOrigin{
		Plan: origin.Plan.Path, ItemID: origin.Item.ID, Item: origin.Item.Title, Gone: !origin.Item.GoneAt.IsZero(),
	}
}

// moment is a point in time, or nil for one that has not come.
func moment(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

// PlanItem returns an item of a plan and the plan file it is in. The plan
// holds that one item.
func (c *Core) PlanItem(ctx context.Context, id int64) (Plan, error) {
	_, planRow, err := c.db.PlanItem(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return Plan{}, fmt.Errorf("%w with the number %d", ErrNoSuchPlanItem, id)
	}
	if err != nil {
		return Plan{}, err
	}
	project, err := c.db.Project(ctx, planRow.ProjectID)
	if err != nil {
		return Plan{}, err
	}
	plans, err := c.plansOf(ctx, []db.Project{project})
	if err != nil {
		return Plan{}, err
	}
	for _, p := range plans {
		for _, item := range p.Items {
			if item.ID == id {
				p.Items = []PlanItem{item}
				return p, nil
			}
		}
	}
	return Plan{}, fmt.Errorf("%w with the number %d", ErrNoSuchPlanItem, id)
}

// AddTaskFromPlanItem adds a task made from an item of a plan to the backlog
// of the item's project: the title of the item is its title, and the text of
// the item its body. It does so only when the item's control is enabled.
func (c *Core) AddTaskFromPlanItem(ctx context.Context, id int64) (Task, error) {
	p, err := c.freePlanItem(ctx, id)
	if err != nil {
		return Task{}, err
	}
	item := p.Items[0]
	title, err := checkedLine("the title of a task", item.Title, maxTitleLength)
	if err != nil {
		return Task{}, err
	}
	body, err := checkedBlock("the body of a task", bodyFrom(item.Text, p.Path, item.Title), maxBodyLength)
	if err != nil {
		return Task{}, err
	}
	project, err := c.find(ctx, p.Project)
	if err != nil {
		return Task{}, err
	}
	row, err := c.db.CreateTaskFromPlanItem(ctx, db.NewTask{ProjectID: project.ID, Title: title, Body: body, CreatedAt: c.now()}, id)
	if errors.Is(err, db.ErrPlanItemNotFree) || errors.Is(err, db.ErrNotFound) {
		// The other program changed the item between the two statements. The
		// answer is the one a person would have got a moment later.
		if _, err := c.freePlanItem(ctx, id); err != nil {
			return Task{}, err
		}
		return Task{}, fmt.Errorf("item %d of %s was changed by another program: try again", id, p.Path)
	}
	if err != nil {
		return Task{}, err
	}
	return c.Task(ctx, row.ID)
}

// freePlanItem returns an item of a plan, with its plan file, when the
// control that makes a task from it is enabled, and the refusal otherwise.
func (c *Core) freePlanItem(ctx context.Context, id int64) (Plan, error) {
	p, err := c.PlanItem(ctx, id)
	if err != nil {
		return Plan{}, err
	}
	for _, control := range p.Items[0].Controls {
		if control.Action == status.AddToBacklog && !control.Enabled {
			return Plan{}, &Refusal{Subject: fmt.Sprintf("item %d of %s", id, p.Path), Control: control}
		}
	}
	return p, nil
}

// bodyFrom returns the text of an item as the body of a task. A text longer
// than a body may be is cut at the end of a line, and its last line says
// where the rest is.
func bodyFrom(text, file, title string) string {
	if utf8.RuneCountInString(text) <= maxBodyLength {
		return text
	}
	pointer := fmt.Sprintf("\n\n(The rest is in %s, under %q.)", file, title)
	room := maxBodyLength - utf8.RuneCountInString(pointer)
	cut := string([]rune(text)[:room])
	if end := strings.LastIndex(cut, "\n"); end > 0 {
		cut = cut[:end]
	}
	return strings.TrimRight(cut, " \t\n") + pointer
}

// SetProjectPlanPatterns stores the names a plan file goes by in a project.
// No pattern means the names the program looks for by default.
func (c *Core) SetProjectPlanPatterns(ctx context.Context, name string, patterns []string) (Project, error) {
	row, err := c.find(ctx, name)
	if err != nil {
		return Project{}, err
	}
	checked, err := plan.CheckedPatterns(patterns)
	if err != nil {
		return Project{}, err
	}
	if err := c.db.SetProjectPlanPatterns(ctx, row.ID, checked); err != nil {
		return Project{}, err
	}
	return c.reread(ctx, row.ID)
}
