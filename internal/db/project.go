package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrNotFound is returned when the row asked for does not exist.
var ErrNotFound = errors.New("not found")

// Project is one row of the project table.
type Project struct {
	ID   int64
	Name string
	// Host and Repo name the repository on GitHub: "github.com" and
	// "owner/name".
	Host string
	Repo string
	// Origin is the address the app's clone fetches from. It never holds a
	// password or a token.
	Origin string
	// Checkout is the person's own folder. The app only reads it.
	Checkout      string
	DefaultBranch string
	Mission       string
	TitleKind     string
	TitlePrefixes []string
	// Survey is the JSON text of the structure survey, empty until the first
	// survey is stored.
	Survey     []byte
	SurveyedAt time.Time
	CreatedAt  time.Time
	// PlanPatterns is the names a plan file goes by in this project. Empty
	// means the names the program looks for by default.
	PlanPatterns []string
}

// NewProject is what a project is registered with. The rest arrives with its
// first survey.
type NewProject struct {
	Name      string
	Host      string
	Repo      string
	Origin    string
	Checkout  string
	Mission   string
	CreatedAt time.Time
}

const projectColumns = `id, name, host, repo, origin, checkout, default_branch, mission, title_kind, title_prefixes, survey, surveyed_at, created_at, plan_patterns`

type scanner interface {
	Scan(dest ...any) error
}

func scanProject(row scanner) (Project, error) {
	var (
		p                       Project
		prefixes, survey, plans string
		surveyedAt, createdAt   string
	)
	err := row.Scan(&p.ID, &p.Name, &p.Host, &p.Repo, &p.Origin, &p.Checkout, &p.DefaultBranch, &p.Mission,
		&p.TitleKind, &prefixes, &survey, &surveyedAt, &createdAt, &plans)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, fmt.Errorf("read project: %w", err)
	}
	if err := json.Unmarshal([]byte(prefixes), &p.TitlePrefixes); err != nil {
		return Project{}, fmt.Errorf("read project %d: its title prefixes are not a list: %w", p.ID, err)
	}
	if err := json.Unmarshal([]byte(plans), &p.PlanPatterns); err != nil {
		return Project{}, fmt.Errorf("read project %d: its plan patterns are not a list: %w", p.ID, err)
	}
	p.Survey = []byte(survey)
	if p.SurveyedAt, err = parseTime(surveyedAt); err != nil {
		return Project{}, err
	}
	if p.CreatedAt, err = parseTime(createdAt); err != nil {
		return Project{}, err
	}
	return p, nil
}

// CreateProject stores a new project and returns it with its id.
func (d *DB) CreateProject(ctx context.Context, n NewProject) (Project, error) {
	result, err := d.sql.ExecContext(ctx,
		`INSERT INTO project (name, host, repo, origin, checkout, mission, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		n.Name, n.Host, n.Repo, n.Origin, n.Checkout, n.Mission, timeText(n.CreatedAt))
	if err != nil {
		return Project{}, fmt.Errorf("store project %s: %w", n.Name, err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Project{}, fmt.Errorf("store project %s: %w", n.Name, err)
	}
	return d.Project(ctx, id)
}

// Project returns the project with this id, or ErrNotFound.
func (d *DB) Project(ctx context.Context, id int64) (Project, error) {
	return scanProject(d.sql.QueryRowContext(ctx, `SELECT `+projectColumns+` FROM project WHERE id = ?`, id))
}

// Projects returns every project, by name.
func (d *DB) Projects(ctx context.Context) ([]Project, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+projectColumns+` FROM project ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, fmt.Errorf("read projects: %w", err)
	}
	defer rows.Close()
	var projects []Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read projects: %w", err)
	}
	return projects, nil
}

// ProjectSurvey is what one survey of a project's repository found.
type ProjectSurvey struct {
	DefaultBranch string
	Survey        []byte
	At            time.Time
}

// SetProjectSurvey stores a survey, replacing the one before it.
func (d *DB) SetProjectSurvey(ctx context.Context, id int64, s ProjectSurvey) error {
	return d.changeProject(ctx, id,
		`UPDATE project SET default_branch = ?, survey = ?, surveyed_at = ? WHERE id = ?`,
		s.DefaultBranch, string(s.Survey), timeText(s.At), id)
}

// SetProjectTitle stores the project's pull request title convention.
func (d *DB) SetProjectTitle(ctx context.Context, id int64, kind string, prefixes []string) error {
	if prefixes == nil {
		prefixes = []string{}
	}
	list, err := json.Marshal(prefixes)
	if err != nil {
		return fmt.Errorf("store the title convention of project %d: %w", id, err)
	}
	return d.changeProject(ctx, id, `UPDATE project SET title_kind = ?, title_prefixes = ? WHERE id = ?`, kind, string(list), id)
}

// SetProjectPlanPatterns stores the names a plan file goes by in the project.
// An empty list means the names the program looks for by default.
func (d *DB) SetProjectPlanPatterns(ctx context.Context, id int64, patterns []string) error {
	if patterns == nil {
		patterns = []string{}
	}
	list, err := json.Marshal(patterns)
	if err != nil {
		return fmt.Errorf("store the plan patterns of project %d: %w", id, err)
	}
	return d.changeProject(ctx, id, `UPDATE project SET plan_patterns = ? WHERE id = ?`, string(list), id)
}

// SetProjectMission stores the project's mission text.
func (d *DB) SetProjectMission(ctx context.Context, id int64, mission string) error {
	return d.changeProject(ctx, id, `UPDATE project SET mission = ? WHERE id = ?`, mission, id)
}

// DeleteProject removes a project and every row that belongs to it.
func (d *DB) DeleteProject(ctx context.Context, id int64) error {
	return d.changeProject(ctx, id, `DELETE FROM project WHERE id = ?`, id)
}

// changeProject runs a statement that must change exactly the one project.
func (d *DB) changeProject(ctx context.Context, id int64, statement string, args ...any) error {
	result, err := d.sql.ExecContext(ctx, statement, args...)
	if err != nil {
		return fmt.Errorf("change project %d: %w", id, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("change project %d: %w", id, err)
	}
	if changed == 0 {
		return ErrNotFound
	}
	return nil
}
