package db

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Session is a stretch of work an agent did in a project on one branch.
type Session struct {
	ID        int64
	ProjectID int64
	// Agent is the name of the agent, and ExternalID the name the agent
	// gives the session.
	Agent      string
	ExternalID string
	// Branch is empty when the agent recorded none.
	Branch string
	// Path is the file the agent keeps the session in, or empty.
	Path string
	// Folder is the folder of the project the session was first in.
	Folder string
	// StartedAt is zero when the agent recorded no start.
	StartedAt    time.Time
	LastActivity time.Time
	// SeenAt is when the session was last found.
	SeenAt time.Time
}

// SeenSession is a session as it was just found.
type SeenSession struct {
	ProjectID    int64
	Agent        string
	ExternalID   string
	Branch       string
	Path         string
	Folder       string
	StartedAt    time.Time
	LastActivity time.Time
}

// SessionWork is the sessions of a project on one branch, taken together.
type SessionWork struct {
	Branch string
	// Sessions is how many sessions worked on the branch.
	Sessions int
	// Agents is the agents that did, in the order of their names.
	Agents []string
	// StartedAt is the earliest start any of them recorded, or zero.
	StartedAt    time.Time
	LastActivity time.Time
	// Path is the file of the session that was last active.
	Path string
}

const sessionColumns = `id, project_id, agent, external_id, branch, path, folder, started_at, last_activity, seen_at`

func scanSession(row scanner) (Session, error) {
	var (
		s                   Session
		started, last, seen string
	)
	if err := row.Scan(&s.ID, &s.ProjectID, &s.Agent, &s.ExternalID, &s.Branch, &s.Path, &s.Folder, &started, &last, &seen); err != nil {
		return Session{}, fmt.Errorf("read session: %w", err)
	}
	var err error
	if s.StartedAt, err = parseTime(started); err != nil {
		return Session{}, err
	}
	if s.LastActivity, err = parseTime(last); err != nil {
		return Session{}, err
	}
	if s.SeenAt, err = parseTime(seen); err != nil {
		return Session{}, err
	}
	return s, nil
}

// StoreSessions stores the sessions that were just found, all or none. One
// that is stored already is brought up to date in its row, so a session found
// twice is stored once. It returns how many were new.
func (d *DB) StoreSessions(ctx context.Context, seen []SeenSession, at time.Time) (added int, err error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store sessions: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	count := func() (n int, err error) {
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM session`).Scan(&n)
		return n, err
	}
	before, err := count()
	if err != nil {
		return 0, fmt.Errorf("store sessions: %w", err)
	}
	for _, s := range seen {
		if _, err = tx.ExecContext(ctx,
			`INSERT INTO session (project_id, agent, external_id, branch, path, folder, started_at, last_activity, seen_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT (project_id, agent, external_id, branch) DO UPDATE SET
				path = excluded.path, folder = excluded.folder, started_at = excluded.started_at,
				last_activity = excluded.last_activity, seen_at = excluded.seen_at`,
			s.ProjectID, s.Agent, s.ExternalID, s.Branch, s.Path, s.Folder,
			timeText(s.StartedAt), timeText(s.LastActivity), timeText(at)); err != nil {
			return 0, fmt.Errorf("store the session %s of %s: %w", s.ExternalID, s.Agent, err)
		}
	}
	after, err := count()
	if err != nil {
		return 0, fmt.Errorf("store sessions: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return 0, fmt.Errorf("store sessions: %w", err)
	}
	return after - before, nil
}

// Sessions returns the sessions of a project, the last active first, and how
// many there are in all. A project id of 0 means every project, and a limit
// of 0 means no limit.
func (d *DB) Sessions(ctx context.Context, projectID int64, limit int) (sessions []Session, total int, err error) {
	if limit <= 0 {
		limit = -1
	}
	if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM session WHERE (?1 = 0 OR project_id = ?1)`, projectID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count sessions: %w", err)
	}
	rows, err := d.sql.QueryContext(ctx,
		`SELECT `+sessionColumns+` FROM session WHERE (?1 = 0 OR project_id = ?1)
		 ORDER BY last_activity DESC, id DESC LIMIT ?2`, projectID, limit)
	if err != nil {
		return nil, 0, fmt.Errorf("read sessions: %w", err)
	}
	defer rows.Close()
	sessions = []Session{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, 0, err
		}
		sessions = append(sessions, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("read sessions: %w", err)
	}
	return sessions, total, nil
}

// SessionWork returns the sessions of a project branch by branch, the branch
// that was last worked on first, and how many branches there are in all. A
// limit of 0 means no limit.
func (d *DB) SessionWork(ctx context.Context, projectID int64, limit int) (work []SessionWork, branches int, err error) {
	if limit <= 0 {
		limit = -1
	}
	if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(DISTINCT branch) FROM session WHERE project_id = ?`, projectID).Scan(&branches); err != nil {
		return nil, 0, fmt.Errorf("count the branches of sessions: %w", err)
	}
	rows, err := d.sql.QueryContext(ctx,
		`WITH work AS (
			SELECT branch, COUNT(*) AS sessions, MIN(NULLIF(started_at, '')) AS started,
			       MAX(last_activity) AS last, GROUP_CONCAT(DISTINCT agent) AS agents
			FROM session WHERE project_id = ?1 GROUP BY branch
		 )
		 SELECT work.branch, work.sessions, COALESCE(work.started, ''), work.last, work.agents,
		        (SELECT path FROM session
		         WHERE project_id = ?1 AND branch = work.branch
		         ORDER BY last_activity DESC, id DESC LIMIT 1)
		 FROM work ORDER BY work.last DESC, work.branch LIMIT ?2`, projectID, limit)
	if err != nil {
		return nil, 0, fmt.Errorf("read the sessions by branch: %w", err)
	}
	defer rows.Close()
	work = []SessionWork{}
	for rows.Next() {
		var (
			w                     SessionWork
			started, last, agents string
		)
		if err := rows.Scan(&w.Branch, &w.Sessions, &started, &last, &agents, &w.Path); err != nil {
			return nil, 0, fmt.Errorf("read the sessions by branch: %w", err)
		}
		if w.StartedAt, err = parseTime(started); err != nil {
			return nil, 0, err
		}
		if w.LastActivity, err = parseTime(last); err != nil {
			return nil, 0, err
		}
		w.Agents = strings.Split(agents, ",")
		sort.Strings(w.Agents)
		work = append(work, w)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("read the sessions by branch: %w", err)
	}
	return work, branches, nil
}
