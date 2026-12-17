package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/git"
	"github.com/mika-rafie/alamino/internal/status"
)

// Task is a task, as the command prints it and the window draws it.
type Task struct {
	ID int64 `json:"id"`
	// Project is the name of the project the task belongs to.
	Project string `json:"project"`
	Title   string `json:"title"`
	// Body is the rest of what the person typed, on any number of lines. It
	// may be empty.
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	// ClosedAt is nil while the task is open.
	ClosedAt *time.Time `json:"closedAt"`
	// From is the item of a plan the task was made from, or nil for a task a
	// person typed.
	From *TaskOrigin `json:"from"`
	// Status is derived from the rest: where the task stands, and every
	// control with whether it is enabled.
	Status status.Status `json:"status"`
}

// NewTask is what a person gives to add a task.
type NewTask struct {
	// Project is the name of the project the task belongs to.
	Project string
	// Title is the task on one line.
	Title string
	// Body is the rest, on any number of lines. It may be empty.
	Body string
}

// TaskQuery chooses the tasks to list.
type TaskQuery struct {
	// Project is the name of a project. Empty means every project.
	Project string
	// Closed adds the tasks that are done or dropped after the open ones, the
	// last closed first.
	Closed bool
}

// Board is the board: the projects, and in each the lanes with their tasks.
type Board struct {
	Projects []ProjectBoard `json:"projects"`
}

// ProjectBoard is the band of one project on the board.
type ProjectBoard struct {
	Name string `json:"name"`
	// Repo is the owner/name of the repository on GitHub.
	Repo  string `json:"repo"`
	Lanes []Lane `json:"lanes"`
	// Captured is the work agents did in the project outside the app, branch
	// by branch, the branch last worked on first.
	Captured []CapturedWork `json:"captured"`
	// CapturedMore is how many older branches of such work are not listed.
	CapturedMore int `json:"capturedMore"`
}

// Lane is one lane of one project.
type Lane struct {
	ID    status.Lane `json:"id"`
	Label string      `json:"label"`
	Tasks []Task      `json:"tasks"`
	// More is how many older tasks of the lane are not listed.
	More int `json:"more"`
}

// ErrNoSuchTask is returned when no task has the number given.
var ErrNoSuchTask = errors.New("no such task")

// ErrNoProjectHere is returned when a folder is not inside the checkout of a
// registered project.
var ErrNoProjectHere = errors.New("no project here")

// Refusal is returned for an action whose control is disabled. The window
// never offers such an action, but the command can ask for it, and so can a
// window that shows something the other program has just changed.
type Refusal struct {
	// Subject is what the action was asked of, as in "task 12".
	Subject string
	Control status.Control
}

func (r *Refusal) Error() string {
	return fmt.Sprintf("%s is not possible for %s. %s", r.Control.Label, r.Subject, r.Control.Reason)
}

const (
	// maxTitleLength and maxBodyLength bound a task, in characters.
	maxTitleLength = 200
	maxBodyLength  = 20000
	// doneShown is how many done tasks the board lists for a project. The
	// older ones are counted.
	doneShown = 20
)

// closings is what each action that closes a task records.
var closings = map[status.Action]status.Closing{
	status.MarkDone: status.ClosedDone,
	status.Drop:     status.ClosedDropped,
}

// AddTask adds a task to the backlog of a project.
func (c *Core) AddTask(ctx context.Context, n NewTask) (Task, error) {
	title, err := checkedLine("the title of a task", n.Title, maxTitleLength)
	if err != nil {
		return Task{}, err
	}
	if title == "" {
		return Task{}, errors.New("a task needs a title")
	}
	body, err := checkedBlock("the body of a task", n.Body, maxBodyLength)
	if err != nil {
		return Task{}, err
	}
	project, err := c.find(ctx, n.Project)
	if err != nil {
		return Task{}, err
	}
	row, err := c.db.CreateTask(ctx, db.NewTask{ProjectID: project.ID, Title: title, Body: body, CreatedAt: c.now()})
	if err != nil {
		return Task{}, err
	}
	return taskView(row, project.Name, nil), nil
}

// Task returns the task with a number.
func (c *Core) Task(ctx context.Context, id int64) (Task, error) {
	row, err := c.taskRow(ctx, id)
	if err != nil {
		return Task{}, err
	}
	project, err := c.db.Project(ctx, row.ProjectID)
	if err != nil {
		return Task{}, err
	}
	origins, err := c.origins(ctx, 0, id)
	if err != nil {
		return Task{}, err
	}
	return taskView(row, project.Name, origins[id]), nil
}

// origins returns where the tasks that were made from an item of a plan
// came from, by the number of the task. A project id of 0 means every
// project, and a task id of 0 every task.
func (c *Core) origins(ctx context.Context, projectID, taskID int64) (map[int64]*TaskOrigin, error) {
	rows, err := c.db.TaskOrigins(ctx, projectID, taskID)
	if err != nil {
		return nil, err
	}
	origins := make(map[int64]*TaskOrigin, len(rows))
	for _, row := range rows {
		if _, has := origins[row.TaskID]; !has {
			origins[row.TaskID] = originView(row)
		}
	}
	return origins, nil
}

func (c *Core) taskRow(ctx context.Context, id int64) (db.Task, error) {
	row, err := c.db.Task(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return db.Task{}, fmt.Errorf("%w with the number %d", ErrNoSuchTask, id)
	}
	return row, err
}

// Tasks lists tasks: the open ones, the oldest first, and after them the
// closed ones when the query asks for them.
func (c *Core) Tasks(ctx context.Context, q TaskQuery) ([]Task, error) {
	projects, err := c.db.Projects(ctx)
	if err != nil {
		return nil, err
	}
	var only int64
	if q.Project != "" {
		project, err := c.find(ctx, q.Project)
		if err != nil {
			return nil, err
		}
		only = project.ID
	}
	names := make(map[int64]string, len(projects))
	for _, p := range projects {
		names[p.ID] = p.Name
	}

	rows, err := c.db.OpenTasks(ctx, only)
	if err != nil {
		return nil, err
	}
	if q.Closed {
		closed, err := c.db.ClosedTasks(ctx, only, "", 0)
		if err != nil {
			return nil, err
		}
		rows = append(rows, closed...)
	}
	origins, err := c.origins(ctx, only, 0)
	if err != nil {
		return nil, err
	}
	tasks := make([]Task, 0, len(rows))
	for _, row := range rows {
		tasks = append(tasks, taskView(row, names[row.ProjectID], origins[row.ID]))
	}
	return tasks, nil
}

// MarkTaskDone closes a task as done.
func (c *Core) MarkTaskDone(ctx context.Context, id int64) (Task, error) {
	return c.closeTask(ctx, id, status.MarkDone)
}

// DropTask closes a task that will not be done.
func (c *Core) DropTask(ctx context.Context, id int64) (Task, error) {
	return c.closeTask(ctx, id, status.Drop)
}

// closeTask does one of the actions that close a task, when the status of
// the task has its control enabled.
func (c *Core) closeTask(ctx context.Context, id int64, action status.Action) (Task, error) {
	row, err := c.taskRow(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if err := allowed(row, action); err != nil {
		return Task{}, err
	}
	err = c.db.CloseTask(ctx, id, string(closings[action]), c.now())
	if errors.Is(err, db.ErrNotOpen) {
		// The other program closed it between the two statements. The answer
		// is the one a person would have got a moment later.
		if row, err = c.taskRow(ctx, id); err != nil {
			return Task{}, err
		}
		if err := allowed(row, action); err != nil {
			return Task{}, err
		}
		return Task{}, fmt.Errorf("task %d was changed by another program: try again", id)
	}
	if err != nil {
		return Task{}, err
	}
	return c.Task(ctx, id)
}

// allowed returns nil when the status of a task has the control of an action
// enabled, and the refusal otherwise.
func allowed(row db.Task, action status.Action) error {
	control, known := statusOf(row).Control(action)
	if !known {
		return fmt.Errorf("%q is not something that can be done with a task", action)
	}
	if !control.Enabled {
		return &Refusal{Subject: fmt.Sprintf("task %d", row.ID), Control: control}
	}
	return nil
}

// Board returns the board of every project, or of the one named.
func (c *Core) Board(ctx context.Context, project string) (Board, error) {
	var (
		rows []db.Project
		err  error
	)
	if project == "" {
		rows, err = c.db.Projects(ctx)
	} else {
		var row db.Project
		row, err = c.find(ctx, project)
		rows = []db.Project{row}
	}
	if err != nil {
		return Board{}, err
	}
	board := Board{Projects: make([]ProjectBoard, 0, len(rows))}
	for _, row := range rows {
		band, err := c.band(ctx, row)
		if err != nil {
			return Board{}, err
		}
		board.Projects = append(board.Projects, band)
	}
	return board, nil
}

// band builds the lanes of one project: its open tasks, and the last of its
// done ones.
func (c *Core) band(ctx context.Context, project db.Project) (ProjectBoard, error) {
	open, err := c.db.OpenTasks(ctx, project.ID)
	if err != nil {
		return ProjectBoard{}, err
	}
	done, err := c.db.ClosedTasks(ctx, project.ID, string(status.ClosedDone), doneShown)
	if err != nil {
		return ProjectBoard{}, err
	}
	counts, err := c.db.CountTasks(ctx, project.ID)
	if err != nil {
		return ProjectBoard{}, err
	}
	origins, err := c.origins(ctx, project.ID, 0)
	if err != nil {
		return ProjectBoard{}, err
	}

	band := ProjectBoard{Name: project.Name, Repo: project.Repo}
	at := map[status.Lane]int{}
	for i, lane := range status.Lanes() {
		band.Lanes = append(band.Lanes, Lane{ID: lane.ID, Label: lane.Label, Tasks: []Task{}})
		at[lane.ID] = i
	}
	// A task goes where its status says. This function never decides a lane.
	for _, row := range append(open, done...) {
		task := taskView(row, project.Name, origins[row.ID])
		if i, onBoard := at[task.Status.Lane]; onBoard {
			band.Lanes[i].Tasks = append(band.Lanes[i].Tasks, task)
		}
	}
	// The done tasks that were not read are counted in the lane the status
	// gives to a done task.
	if i, onBoard := at[status.Of(status.Facts{Closed: status.ClosedDone}).Lane]; onBoard {
		band.Lanes[i].More = max(0, counts.Closed[string(status.ClosedDone)]-len(done))
	}
	if band.Captured, band.CapturedMore, err = c.capturedWork(ctx, project); err != nil {
		return ProjectBoard{}, err
	}
	return band, nil
}

// ProjectAt returns the project whose checkout holds a folder. A folder in a
// worktree of the checkout counts too. The checkout is only read.
func (c *Core) ProjectAt(ctx context.Context, path string) (Project, error) {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	root, err := git.FindMainRepoRoot(path)
	if err != nil {
		return Project{}, fmt.Errorf("%w: %s is not inside a git repository", ErrNoProjectHere, path)
	}
	here, err := os.Stat(root)
	if err != nil {
		return Project{}, fmt.Errorf("%w: %v", ErrNoProjectHere, err)
	}
	rows, err := c.db.Projects(ctx)
	if err != nil {
		return Project{}, err
	}
	for _, row := range rows {
		// The same folder, whatever name it was reached by.
		if there, err := os.Stat(row.Checkout); err == nil && os.SameFile(here, there) {
			return view(row)
		}
	}
	return Project{}, fmt.Errorf("%w: the repository at %s is not a registered project", ErrNoProjectHere, root)
}

func statusOf(row db.Task) status.Status {
	return status.Of(status.Facts{Closed: status.Closing(row.ClosedAs)})
}

func taskView(row db.Task, project string, from *TaskOrigin) Task {
	return Task{
		ID: row.ID, Project: project, Title: row.Title, Body: row.Body, CreatedAt: row.CreatedAt,
		ClosedAt: moment(row.ClosedAt), From: from, Status: statusOf(row),
	}
}
