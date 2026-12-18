package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mika-rafie/alamino/internal/agentsession"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/git"
)

// Session is a stretch of work an agent did in a project on one branch,
// outside the app. It says where and when, and points at the file the agent
// keeps of it. It holds nothing of what was said.
type Session struct {
	ID      int64  `json:"id"`
	Project string `json:"project"`
	// Agent is the name of the agent, such as "claude".
	Agent string `json:"agent"`
	// SessionID is the name the agent gives the session.
	SessionID string `json:"sessionId"`
	// Branch is empty when the agent recorded none.
	Branch string `json:"branch"`
	// Folder is the folder of the project the session was first in.
	Folder string `json:"folder"`
	// File is the file the agent keeps the session in, or empty.
	File string `json:"file"`
	// StartedAt is nil when the agent recorded no start.
	StartedAt    *time.Time `json:"startedAt"`
	LastActivity time.Time  `json:"lastActivity"`
}

// CapturedWork is the sessions of a project on one branch, taken together.
type CapturedWork struct {
	// Branch is empty for the sessions whose agent recorded none.
	Branch   string   `json:"branch"`
	Agents   []string `json:"agents"`
	Sessions int      `json:"sessions"`
	// StartedAt is the earliest start any of the sessions recorded, or nil.
	StartedAt    *time.Time `json:"startedAt"`
	LastActivity time.Time  `json:"lastActivity"`
	// File is the file of the session that was last active, or empty.
	File string `json:"file"`
}

// Capture is what a look at the sessions of the agents found.
type Capture struct {
	// Since is how far back the look went.
	Since time.Time `json:"since"`
	// Found is how many sessions the agents kept since then.
	Found int `json:"found"`
	// Kept is how many of them worked in a registered project.
	Kept int `json:"kept"`
	// New is how many stretches of work were stored for the first time. A
	// session that worked on two branches is two.
	New int `json:"new"`
	// Problems is the agents whose sessions could not be read.
	Problems []CaptureProblem `json:"problems"`
}

// CaptureProblem is why the sessions of one agent could not be read.
type CaptureProblem struct {
	Agent   string `json:"agent"`
	Problem string `json:"problem"`
}

// SessionQuery says which sessions are asked for.
type SessionQuery struct {
	// Project is the name of a project, or empty for every project.
	Project string
	// Limit is how many are returned at most, the last active first. Zero
	// means every one.
	Limit int
}

// SessionList is stored sessions, the last active first.
type SessionList struct {
	Sessions []Session `json:"sessions"`
	// More is how many older sessions are not listed.
	More int `json:"more"`
}

// SessionsListed is how many sessions a list holds, the last active first,
// unless it is asked for every one. The command and the window list as many.
const SessionsListed = 50

// SessionWindow is how far back a capture looks when it is not told.
const SessionWindow = 7 * 24 * time.Hour

// MaxSessionWindow is the furthest back a capture can be told to look.
const MaxSessionWindow = 10 * 365 * 24 * time.Hour

// capturedShown is how many branches of captured work a band of the board
// lists.
const capturedShown = 10

// The longest folder, branch and session name that is kept. A session file
// is written by another program, and what it holds is not believed blindly.
const (
	maxFolderLength    = 4096
	maxBranchLength    = 255
	maxSessionIDLength = 255
)

// CaptureSessions looks at the sessions the agents kept in a length of time
// up to now, and stores the ones that worked in a registered project. A
// length of zero means SessionWindow.
//
// The session files are only read, and so is every folder a session worked
// in. Where a session ran and when is stored, with the path of its file. What
// was said in it is neither decoded nor stored.
func (c *Core) CaptureSessions(ctx context.Context, back time.Duration) (Capture, error) {
	switch {
	case back == 0:
		back = SessionWindow
	case back < 0 || back > MaxSessionWindow:
		return Capture{}, fmt.Errorf("a capture looks back up to %d days, not %s", int(MaxSessionWindow/(24*time.Hour)), back)
	}
	capture := Capture{Since: c.now().Add(-back), Problems: []CaptureProblem{}}
	projects, err := c.db.Projects(ctx)
	if err != nil {
		return Capture{}, err
	}

	options := c.sessions
	options.Since = capture.Since
	found, problems, err := agentsession.Recent(ctx, c.readers, options)
	if err != nil {
		return Capture{}, err
	}
	// The agents that could be read still count.
	for _, problem := range problems {
		capture.Problems = append(capture.Problems, CaptureProblem{Agent: problem.Agent, Problem: problem.Err.Error()})
	}
	capture.Found = len(found)

	where := newWhereabouts(projects, c.home.Root())
	var seen []db.SeenSession
	for _, session := range found {
		if err := ctx.Err(); err != nil {
			return Capture{}, err
		}
		stretches := where.stretches(ctx, session)
		if len(stretches) > 0 {
			capture.Kept++
		}
		seen = append(seen, stretches...)
	}
	if capture.New, err = c.db.StoreSessions(ctx, seen, c.now()); err != nil {
		return Capture{}, err
	}
	return capture, nil
}

// Sessions returns the stored sessions, the last active first.
func (c *Core) Sessions(ctx context.Context, q SessionQuery) (SessionList, error) {
	rows, err := c.projectRows(ctx, q.Project)
	if err != nil {
		return SessionList{}, err
	}
	names := map[int64]string{}
	for _, row := range rows {
		names[row.ID] = row.Name
	}
	var projectID int64
	if q.Project != "" {
		projectID = rows[0].ID
	}
	stored, total, err := c.db.Sessions(ctx, projectID, q.Limit)
	if err != nil {
		return SessionList{}, err
	}
	sessions := make([]Session, 0, len(stored))
	for _, row := range stored {
		sessions = append(sessions, Session{
			ID: row.ID, Project: names[row.ProjectID], Agent: row.Agent, SessionID: row.ExternalID,
			Branch: row.Branch, Folder: row.Folder, File: row.Path,
			StartedAt: moment(row.StartedAt), LastActivity: row.LastActivity,
		})
	}
	return SessionList{Sessions: sessions, More: max(0, total-len(sessions))}, nil
}

// capturedWork returns the branches of a project that agents last worked on,
// and how many older ones are not listed.
func (c *Core) capturedWork(ctx context.Context, project db.Project) (work []CapturedWork, more int, err error) {
	rows, branches, err := c.db.SessionWork(ctx, project.ID, capturedShown)
	if err != nil {
		return nil, 0, err
	}
	work = make([]CapturedWork, 0, len(rows))
	for _, row := range rows {
		work = append(work, CapturedWork{
			Branch: row.Branch, Agents: row.Agents, Sessions: row.Sessions,
			StartedAt: moment(row.StartedAt), LastActivity: row.LastActivity, File: row.Path,
		})
	}
	return work, max(0, branches-len(rows)), nil
}

// whereabouts answers which registered project a folder belongs to, and
// remembers its answers for the length of one capture.
type whereabouts struct {
	projects []db.Project
	// checkouts is the folder of each project as the file system knows it, or
	// nil for a checkout that is not there.
	checkouts []os.FileInfo
	home      string
	homeInfo  os.FileInfo
	// folders remembers the answer for a folder a session worked in, dirs
	// the answer of inside for a folder, and roots the answer for the top of
	// a repository.
	folders map[string]int64
	dirs    map[string]int64
	roots   map[string]int64
}

// underHome is the answer of inside for a folder under the app's home.
const underHome = -1

func newWhereabouts(projects []db.Project, home string) *whereabouts {
	w := &whereabouts{
		projects: projects, checkouts: make([]os.FileInfo, len(projects)), home: filepath.Clean(home),
		folders: map[string]int64{}, dirs: map[string]int64{}, roots: map[string]int64{},
	}
	for i, project := range projects {
		w.checkouts[i], _ = os.Stat(project.Checkout)
	}
	w.homeInfo, _ = os.Stat(home)
	return w
}

// stretches turns a session into what is stored of it: one stretch of work
// per project it worked in and per branch it recorded there.
//
// An agent records the branch of the place a session was started in. So the
// branch is kept for the project of that place, and for another project the
// session went to, the branch is not known.
func (w *whereabouts) stretches(ctx context.Context, session agentsession.Session) []db.SeenSession {
	id, ok := kept(session.ID, maxSessionIDLength)
	if !ok || id == "" || len(session.Places) == 0 {
		return nil
	}
	file, ok := kept(session.Path, maxFolderLength)
	if !ok {
		file = ""
	}
	type key struct {
		project int64
		branch  string
	}
	var (
		stretches []db.SeenSession
		at        = map[key]int{}
		// started is the project of the place the session was started in.
		started int64
	)
	if folder, ok := kept(session.Places[0].Folder, maxFolderLength); ok {
		started = w.projectOf(ctx, folder)
	}
	for _, place := range session.Places {
		folder, ok := kept(place.Folder, maxFolderLength)
		if !ok {
			continue
		}
		project := w.projectOf(ctx, folder)
		if project == 0 {
			continue
		}
		var branch string
		if project == started {
			if branch, ok = kept(place.Branch, maxBranchLength); !ok {
				branch = ""
			}
		}
		i, known := at[key{project, branch}]
		if !known {
			i = len(stretches)
			at[key{project, branch}] = i
			stretches = append(stretches, db.SeenSession{
				ProjectID: project, Agent: session.Agent, ExternalID: id, Branch: branch, Path: file, Folder: folder,
			})
		}
		stretch := &stretches[i]
		if !place.From.IsZero() && (stretch.StartedAt.IsZero() || place.From.Before(stretch.StartedAt)) {
			stretch.StartedAt = place.From
		}
		if place.To.After(stretch.LastActivity) {
			stretch.LastActivity = place.To
		}
	}
	for i := range stretches {
		// An agent that recorded no moment for a place still recorded when
		// the session started and when its file last changed.
		if stretches[i].StartedAt.IsZero() {
			stretches[i].StartedAt = session.StartedAt
		}
		if stretches[i].LastActivity.IsZero() {
			stretches[i].LastActivity = session.LastActivity
		}
	}
	return stretches
}

// kept returns a text from a session file as it is stored, or false for one
// that is not kept: too long, not text, or with a character that is no part
// of a name.
func kept(text string, most int) (string, bool) {
	if len(text) > most || !utf8.ValidString(text) || strings.ContainsFunc(text, unicode.IsControl) {
		return "", false
	}
	return text, true
}

// projectOf returns the id of the registered project a folder belongs to, or
// zero when it belongs to none.
func (w *whereabouts) projectOf(ctx context.Context, folder string) int64 {
	if id, known := w.folders[folder]; known {
		return id
	}
	id := w.find(ctx, folder)
	w.folders[folder] = id
	return id
}

func (w *whereabouts) find(ctx context.Context, folder string) int64 {
	if !filepath.IsAbs(folder) {
		return 0
	}
	folder = filepath.Clean(folder)
	switch id := w.inside(folder); {
	case id > 0:
		return id
	case id == underHome:
		// What runs under the app's home is the app's own work.
		return 0
	}

	// A folder elsewhere: another working tree of a registered checkout, or
	// another clone of a registered repository. This asks git, so the folder
	// has to be there still.
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return 0
	}
	root, err := git.FindMainRepoRoot(folder)
	if err != nil {
		return 0
	}
	if id, known := w.roots[root]; known {
		return id
	}
	id := w.findRoot(ctx, root)
	w.roots[root] = id
	return id
}

// inside returns the project whose checkout is a folder or holds it, zero
// for none, and underHome for a folder under the app's home. It goes by the
// folders above the folder and asks nothing of git, so it still answers for
// a folder that was deleted since.
func (w *whereabouts) inside(dir string) int64 {
	if id, known := w.dirs[dir]; known {
		return id
	}
	id := w.at(dir)
	if id == 0 {
		if parent := filepath.Dir(dir); parent != dir {
			id = w.inside(parent)
		}
	}
	w.dirs[dir] = id
	return id
}

// at returns the project whose checkout a folder is, underHome for the
// app's home, and zero for any other folder. A folder is another one by its
// name, or as the file system knows it when both are there, so that a link
// or another spelling of the path is the same folder.
func (w *whereabouts) at(dir string) int64 {
	info, err := os.Stat(dir)
	if err != nil {
		info = nil
	}
	same := func(other string, otherInfo os.FileInfo) bool {
		return dir == other || (info != nil && otherInfo != nil && os.SameFile(info, otherInfo))
	}
	if same(w.home, w.homeInfo) {
		return underHome
	}
	for i, project := range w.projects {
		if same(filepath.Clean(project.Checkout), w.checkouts[i]) {
			return project.ID
		}
	}
	return 0
}

// findRoot returns the project of the top of a repository that is not inside
// a registered checkout: the project whose checkout it is a working tree of,
// or the one whose repository it is another clone of.
func (w *whereabouts) findRoot(ctx context.Context, root string) int64 {
	if id := w.at(filepath.Clean(root)); id > 0 {
		return id
	}
	read, err := readRepositoryAt(ctx, root)
	if err != nil {
		return 0
	}
	for _, project := range w.projects {
		if strings.EqualFold(project.Host, read.host) && strings.EqualFold(project.Repo, read.repo) {
			return project.ID
		}
	}
	return 0
}
