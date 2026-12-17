package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/clone"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/git"
	"github.com/mika-rafie/alamino/internal/scm"
	"github.com/mika-rafie/alamino/internal/survey"
	"github.com/mika-rafie/alamino/internal/title"
)

// Project is a registered project, as the command prints it and the window
// draws it.
type Project struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Host and Repo name the repository on GitHub: "github.com" and
	// "owner/name".
	Host string `json:"host"`
	Repo string `json:"repo"`
	// Origin is the address the app's clone fetches from, with no password
	// or token in it.
	Origin string `json:"origin"`
	// Checkout is the person's own folder, which the app only reads.
	Checkout      string           `json:"checkout"`
	DefaultBranch string           `json:"defaultBranch"`
	Mission       string           `json:"mission"`
	Title         title.Convention `json:"title"`
	// Survey is nil until the repository has been read, and after an update
	// of the app that reads more than the stored survey holds. RefreshProject
	// makes it.
	Survey     *survey.Survey `json:"survey"`
	SurveyedAt time.Time      `json:"surveyedAt"`
	CreatedAt  time.Time      `json:"createdAt"`
	// PlanPatterns is the names a plan file goes by in the project: the ones
	// the person chose, or the ones the program looks for by default.
	PlanPatterns []string `json:"planPatterns"`
}

// NewProject is what a person gives to register a project.
type NewProject struct {
	// Path is a folder inside the person's checkout of the repository.
	Path string
	// Name is the short name the project goes by. Empty means the name of the
	// repository.
	Name string
	// Mission is a short text on what the project is for. It may be empty.
	Mission string
}

// ErrNoSuchProject is returned when no project goes by the name given.
var ErrNoSuchProject = errors.New("no such project")

const (
	// originRemote is the remote of the checkout a project is registered from.
	originRemote = "origin"
	// subjectsRead is how many recent commits the title convention is read
	// from.
	subjectsRead = 100
	// maxMissionLength bounds the mission text, in characters.
	maxMissionLength = 1000
)

// nameForm is what a project's name must look like: it is typed on a command
// line and shown in a narrow column.
var nameForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// AddProject registers the repository a checkout was cloned from. It makes
// the app's own clone, fetches the default branch of origin into it, surveys
// the structure of that branch and reads the title convention from its
// history.
//
// The checkout is only read: its origin address and the folder it is in.
// Nothing is fetched into it and nothing is written to it.
//
// A project is registered whole or not at all: when a step fails, the row and
// the clone made for it are removed.
func (c *Core) AddProject(ctx context.Context, n NewProject) (Project, error) {
	from, err := readCheckout(ctx, n.Path)
	if err != nil {
		return Project{}, err
	}
	name := n.Name
	if name == "" {
		_, name, _ = strings.Cut(from.repo, "/")
	}
	if !nameForm.MatchString(name) {
		return Project{}, fmt.Errorf("%q cannot be the name of a project: use letters, digits and . _ -, starting with a letter or a digit, at most 64 of them", name)
	}
	mission, err := checkedMission(n.Mission)
	if err != nil {
		return Project{}, err
	}

	existing, err := c.db.Projects(ctx)
	if err != nil {
		return Project{}, err
	}
	for _, p := range existing {
		if p.Host == from.host && strings.EqualFold(p.Repo, from.repo) {
			return Project{}, fmt.Errorf("%s is already registered, as %s", from.repo, p.Name)
		}
		if p.Name == name {
			return Project{}, fmt.Errorf("the name %s is taken by %s: give this project another name", name, p.Repo)
		}
	}

	row, err := c.db.CreateProject(ctx, db.NewProject{
		Name: name, Host: from.host, Repo: from.repo, Origin: from.origin, Checkout: from.root,
		Mission: mission, CreatedAt: c.now(),
	})
	if err != nil {
		return Project{}, err
	}
	surveyed, err := c.readRepository(ctx, row)
	if err != nil {
		// The cleanup must happen even when the person stopped the command,
		// which is one of the ways to get here.
		cleanup := context.WithoutCancel(ctx)
		if removeErr := c.cloneOf(row.ID).Remove(); removeErr != nil {
			return Project{}, fmt.Errorf("%w (and its clone could not be removed: %v: run alamino project remove %s)", err, removeErr, name)
		}
		if deleteErr := c.db.DeleteProject(cleanup, row.ID); deleteErr != nil {
			return Project{}, fmt.Errorf("%w (and the project could not be removed: %v: run alamino project remove %s)", err, deleteErr, name)
		}
		return Project{}, err
	}
	return view(surveyed)
}

// checkout is what registering reads from the person's checkout.
type checkout struct {
	root   string
	origin string
	host   string
	repo   string
}

func readCheckout(ctx context.Context, path string) (checkout, error) {
	if path == "" {
		path = "."
	}
	root, err := git.FindMainRepoRoot(path)
	if err != nil {
		return checkout{}, fmt.Errorf("%s is not inside a git repository", path)
	}
	return readRepositoryAt(ctx, root)
}

// readRepositoryAt reads which repository on GitHub the repository at a
// folder is a copy of, given the top of its main working tree.
func readRepositoryAt(ctx context.Context, root string) (checkout, error) {
	// The address as it is written in the checkout's config. The app's clone
	// applies the person's url.insteadOf rules itself when it fetches.
	addresses, err := git.GetConfiguredRemoteURLs(ctx, root, originRemote)
	if err != nil {
		return checkout{}, fmt.Errorf("the repository at %s has no remote named %s", root, originRemote)
	}
	if len(addresses) != 1 {
		return checkout{}, fmt.Errorf("the remote %s of %s has %d addresses, and a project is one repository", originRemote, root, len(addresses))
	}
	origin := clone.Address(addresses[0])
	if scm.DetectProviderContext(ctx, origin) != scm.ProviderGitHub {
		return checkout{}, fmt.Errorf("the origin of %s is not a repository on GitHub: %s", root, origin)
	}
	// A repository on GitHub is an owner and a name, and nothing below.
	repo := scm.RepoPath(origin)
	if owner, name, found := strings.Cut(repo, "/"); !found || owner == "" || name == "" || strings.Contains(name, "/") {
		return checkout{}, fmt.Errorf("the origin of %s does not name a repository as owner/name: %s", root, origin)
	}
	return checkout{root: root, origin: origin, host: scm.ResolveHost(ctx, origin), repo: repo}, nil
}

func checkedMission(mission string) (string, error) {
	mission = strings.TrimSpace(mission)
	if err := checkText("the mission", mission, maxMissionLength); err != nil {
		return "", err
	}
	return mission, nil
}

// readRepository brings the app's clone of a project up to date with origin,
// surveys the default branch and stores the survey. With the first survey of
// a project it also reads the title convention from the history. Later ones
// leave the convention alone, because a person may have corrected it.
func (c *Core) readRepository(ctx context.Context, row db.Project) (db.Project, error) {
	repository := c.cloneOf(row.ID)
	if err := repository.Ensure(ctx, row.Origin); err != nil {
		return db.Project{}, err
	}
	branch, err := repository.DefaultBranch(ctx)
	if err != nil {
		return db.Project{}, err
	}
	commit, err := repository.Fetch(ctx, branch)
	if err != nil {
		return db.Project{}, err
	}
	files, err := repository.Files(ctx, commit)
	if err != nil {
		return db.Project{}, err
	}
	read, err := survey.Read(ctx, commit, files)
	if err != nil {
		return db.Project{}, err
	}
	stored, err := json.Marshal(read)
	if err != nil {
		return db.Project{}, fmt.Errorf("store the survey: %w", err)
	}

	if row.SurveyedAt.IsZero() {
		subjects, err := repository.Subjects(ctx, commit, subjectsRead)
		if err != nil {
			return db.Project{}, err
		}
		convention := title.Detect(subjects)
		if err := c.db.SetProjectTitle(ctx, row.ID, string(convention.Kind), convention.Prefixes); err != nil {
			return db.Project{}, err
		}
	}
	if err := c.db.SetProjectSurvey(ctx, row.ID, db.ProjectSurvey{DefaultBranch: branch, Survey: stored, At: c.now()}); err != nil {
		return db.Project{}, err
	}
	return c.db.Project(ctx, row.ID)
}

// Projects returns every registered project, by name.
func (c *Core) Projects(ctx context.Context) ([]Project, error) {
	rows, err := c.db.Projects(ctx)
	if err != nil {
		return nil, err
	}
	projects := make([]Project, 0, len(rows))
	for _, row := range rows {
		p, err := view(row)
		if err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	return projects, nil
}

// Project returns the project that goes by a name, or by the owner/name of
// its repository.
func (c *Core) Project(ctx context.Context, name string) (Project, error) {
	row, err := c.find(ctx, name)
	if err != nil {
		return Project{}, err
	}
	return view(row)
}

// RefreshProject fetches the default branch of origin into the app's clone
// and surveys it again. It also repairs a project whose clone is missing.
func (c *Core) RefreshProject(ctx context.Context, name string) (Project, error) {
	row, err := c.find(ctx, name)
	if err != nil {
		return Project{}, err
	}
	surveyed, err := c.readRepository(ctx, row)
	if err != nil {
		return Project{}, err
	}
	return view(surveyed)
}

// SetProjectMission stores the mission text of a project.
func (c *Core) SetProjectMission(ctx context.Context, name, mission string) (Project, error) {
	row, err := c.find(ctx, name)
	if err != nil {
		return Project{}, err
	}
	mission, err = checkedMission(mission)
	if err != nil {
		return Project{}, err
	}
	if err := c.db.SetProjectMission(ctx, row.ID, mission); err != nil {
		return Project{}, err
	}
	return c.reread(ctx, row.ID)
}

// SetProjectTitle stores the pull request title convention of a project.
func (c *Core) SetProjectTitle(ctx context.Context, name string, convention title.Convention) (Project, error) {
	row, err := c.find(ctx, name)
	if err != nil {
		return Project{}, err
	}
	checked, err := convention.Checked()
	if err != nil {
		return Project{}, err
	}
	if err := c.db.SetProjectTitle(ctx, row.ID, string(checked.Kind), checked.Prefixes); err != nil {
		return Project{}, err
	}
	return c.reread(ctx, row.ID)
}

// Removal is what a person decides when removing a project.
type Removal struct {
	// WithOpenTasks removes the project even though it has open tasks, which
	// are deleted with it.
	WithOpenTasks bool
}

// Removed is what removing a project deleted.
type Removed struct {
	Project Project `json:"project"`
	// Tasks is how many tasks were deleted with the project.
	Tasks int `json:"tasks"`
}

// OpenTasksError is returned when a project is removed while it has open
// tasks and the person did not say that they go with it.
type OpenTasksError struct {
	Project string
	Open    int
}

func (e *OpenTasksError) Error() string {
	if e.Open == 1 {
		return fmt.Sprintf("%s has 1 open task, which would be deleted with it", e.Project)
	}
	return fmt.Sprintf("%s has %d open tasks, which would be deleted with it", e.Project, e.Open)
}

// RemoveProject forgets a project and deletes the app's clone of it and its
// tasks. The person's checkout and the repository on GitHub are not touched.
//
// A project with open tasks is removed only when the person said so, because
// the tasks are theirs and are deleted with it.
//
// The clone goes first. If it cannot be deleted the project stays registered,
// so the folder still has an owner and the removal can be tried again.
func (c *Core) RemoveProject(ctx context.Context, name string, removal Removal) (Removed, error) {
	row, err := c.find(ctx, name)
	if err != nil {
		return Removed{}, err
	}
	counts, err := c.db.CountTasks(ctx, row.ID)
	if err != nil {
		return Removed{}, err
	}
	if counts.Open > 0 && !removal.WithOpenTasks {
		return Removed{}, &OpenTasksError{Project: row.Name, Open: counts.Open}
	}
	if err := c.cloneOf(row.ID).Remove(); err != nil {
		return Removed{}, err
	}
	if removal.WithOpenTasks {
		err = c.db.DeleteProject(ctx, row.ID)
	} else {
		// The count above is a moment old. The condition is checked again in
		// the statement that deletes, so a task the other program added in
		// between is not deleted unseen.
		err = c.db.DeleteProjectWithoutOpenTasks(ctx, row.ID)
		if errors.Is(err, db.ErrHasOpenTasks) {
			return Removed{}, fmt.Errorf("a task was added to %s while it was being removed, so it is still registered: refresh it to fetch its clone again", row.Name)
		}
	}
	if err != nil {
		return Removed{}, err
	}
	p, err := view(row)
	if err != nil {
		return Removed{}, err
	}
	tasks := counts.Open
	for _, n := range counts.Closed {
		tasks += n
	}
	return Removed{Project: p, Tasks: tasks}, nil
}

func (c *Core) reread(ctx context.Context, id int64) (Project, error) {
	row, err := c.db.Project(ctx, id)
	if err != nil {
		return Project{}, err
	}
	return view(row)
}

// find returns the project that goes by a name. The owner/name of the
// repository works too, in any case, as GitHub reads it.
func (c *Core) find(ctx context.Context, name string) (db.Project, error) {
	rows, err := c.db.Projects(ctx)
	if err != nil {
		return db.Project{}, err
	}
	for _, row := range rows {
		if row.Name == name {
			return row, nil
		}
	}
	for _, row := range rows {
		if strings.EqualFold(row.Repo, name) {
			return row, nil
		}
	}
	return db.Project{}, fmt.Errorf("%w named %q", ErrNoSuchProject, name)
}

func view(row db.Project) (Project, error) {
	p := Project{
		ID: row.ID, Name: row.Name, Host: row.Host, Repo: row.Repo, Origin: row.Origin, Checkout: row.Checkout,
		DefaultBranch: row.DefaultBranch, Mission: row.Mission,
		Title:      title.Convention{Kind: title.Kind(row.TitleKind), Prefixes: row.TitlePrefixes},
		SurveyedAt: row.SurveyedAt, CreatedAt: row.CreatedAt, PlanPatterns: planPatterns(row),
	}
	stored, ok, err := survey.Stored(row.Survey)
	if err != nil {
		return Project{}, fmt.Errorf("project %s: %w", row.Name, err)
	}
	if ok {
		p.Survey = &stored
	}
	return p, nil
}
