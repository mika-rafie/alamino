package db

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

var worked = time.Date(2026, 3, 6, 9, 0, 0, 250_000_000, time.UTC)

// seen is a session of claude in a project, found on a branch.
func seen(projectID int64, id, branch string, last time.Time) SeenSession {
	return SeenSession{
		ProjectID: projectID, Agent: "claude", ExternalID: id, Branch: branch,
		Path: "/home/me/.claude/projects/-work-widgets/" + id + ".jsonl", Folder: "/work/widgets",
		StartedAt: last.Add(-time.Hour), LastActivity: last,
	}
}

func storeSessions(t *testing.T, d *DB, at time.Time, sessions ...SeenSession) int {
	t.Helper()
	added, err := d.StoreSessions(context.Background(), sessions, at)
	if err != nil {
		t.Fatalf("StoreSessions: %v", err)
	}
	return added
}

func sessionsOf(t *testing.T, d *DB, projectID int64, limit int) []Session {
	t.Helper()
	sessions, _, err := d.Sessions(context.Background(), projectID, limit)
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	return sessions
}

func sessionNames(sessions []Session) []string {
	names := []string{}
	for _, s := range sessions {
		names = append(names, s.Agent+"/"+s.ExternalID+"@"+s.Branch)
	}
	return names
}

func TestSessionsAreStoredAndReadBackTheLastActiveFirst(t *testing.T) {
	d, p := withProject(t)
	found := worked.Add(time.Hour)
	headless := seen(p.ID, "b", "", worked.Add(-time.Minute))
	headless.Path, headless.StartedAt = "", time.Time{}
	if added := storeSessions(t, d, found, seen(p.ID, "a", "cart", worked), headless, seen(p.ID, "c", "main", worked.Add(time.Minute))); added != 3 {
		t.Errorf("%d sessions were new, want 3", added)
	}

	got := sessionsOf(t, d, p.ID, 0)
	if want := []string{"claude/c@main", "claude/a@cart", "claude/b@"}; !reflect.DeepEqual(sessionNames(got), want) {
		t.Fatalf("the sessions are %q, want %q", sessionNames(got), want)
	}
	want := Session{
		ID: got[1].ID, ProjectID: p.ID, Agent: "claude", ExternalID: "a", Branch: "cart",
		Path: "/home/me/.claude/projects/-work-widgets/a.jsonl", Folder: "/work/widgets",
		StartedAt: worked.Add(-time.Hour), LastActivity: worked, SeenAt: found,
	}
	if !reflect.DeepEqual(got[1], want) {
		t.Errorf("the session reads\n%+v\nwant\n%+v", got[1], want)
	}
	if b := got[2]; b.Path != "" || !b.StartedAt.IsZero() || b.Branch != "" {
		t.Errorf("the session with no file, no start and no branch reads %+v", b)
	}
	limited, total, err := d.Sessions(context.Background(), p.ID, 2)
	if err != nil || len(limited) != 2 || limited[0].ExternalID != "c" || total != 3 {
		t.Errorf("the two last active are %q of %d, %v, want two of 3", sessionNames(limited), total, err)
	}
	if _, total, err := d.Sessions(context.Background(), 0, 1); err != nil || total != 3 {
		t.Errorf("every project has %d sessions, %v, want 3", total, err)
	}
	if _, total, err := d.Sessions(context.Background(), p.ID+1, 0); err != nil || total != 0 {
		t.Errorf("another project has %d sessions, %v, want none", total, err)
	}
	if none := sessionsOf(t, d, p.ID+1, 0); none == nil || len(none) != 0 {
		t.Errorf("the sessions of another project are %+v, want an empty list", none)
	}
}

func TestASessionFoundTwiceIsStoredOnce(t *testing.T) {
	d, p := withProject(t)
	first := worked.Add(time.Hour)
	storeSessions(t, d, first, seen(p.ID, "a", "cart", worked), seen(p.ID, "b", "main", worked))
	rows := func() map[string]Session {
		t.Helper()
		byName := map[string]Session{}
		for _, s := range sessionsOf(t, d, p.ID, 0) {
			byName[s.ExternalID] = s
		}
		return byName
	}
	before := rows()

	// The same sessions are found again, one of them longer and moved.
	longer := seen(p.ID, "a", "cart", worked.Add(30*time.Minute))
	longer.Path, longer.Folder, longer.StartedAt = "/elsewhere/a.jsonl", "/work/widgets/web", worked.Add(-2*time.Hour)
	second := first.Add(time.Hour)
	if added := storeSessions(t, d, second, longer, seen(p.ID, "b", "main", worked)); added != 0 {
		t.Errorf("%d sessions were new on the second finding, want 0", added)
	}

	after := rows()
	if len(after) != 2 {
		t.Fatalf("%d sessions are stored after two findings, want 2: %+v", len(after), after)
	}
	want := Session{
		ID: before["a"].ID, ProjectID: p.ID, Agent: "claude", ExternalID: "a", Branch: "cart",
		Path: "/elsewhere/a.jsonl", Folder: "/work/widgets/web",
		StartedAt: worked.Add(-2 * time.Hour), LastActivity: worked.Add(30 * time.Minute), SeenAt: second,
	}
	if !reflect.DeepEqual(after["a"], want) {
		t.Errorf("the session found again reads\n%+v\nwant\n%+v", after["a"], want)
	}
	if b := after["b"]; b.ID != before["b"].ID || !b.SeenAt.Equal(second) || !b.LastActivity.Equal(worked) {
		t.Errorf("the unchanged session reads %+v, want the same row seen at %s", b, second)
	}
}

// What makes a session one row is its project, its agent, the name the agent
// gives it, and the branch.
func TestASessionIsARowPerProjectAgentAndBranch(t *testing.T) {
	d, p := withProject(t)
	other := widgets()
	other.Name, other.Repo = "gears", "acme/gears"
	gears, err := d.CreateProject(context.Background(), other)
	if err != nil {
		t.Fatal(err)
	}
	byCodex := seen(p.ID, "a", "cart", worked)
	byCodex.Agent = "codex"
	if added := storeSessions(t, d, worked,
		seen(p.ID, "a", "cart", worked), seen(p.ID, "a", "main", worked), byCodex, seen(gears.ID, "a", "cart", worked),
	); added != 4 {
		t.Errorf("%d sessions were new, want 4", added)
	}
	if every := sessionsOf(t, d, 0, 0); len(every) != 4 {
		t.Errorf("every project together has %d sessions, want 4", len(every))
	}
	if theirs := sessionsOf(t, d, gears.ID, 0); len(theirs) != 1 || theirs[0].ProjectID != gears.ID {
		t.Errorf("the sessions of the other project are %+v", theirs)
	}
}

func TestTheSessionsOfAProjectAreTakenTogetherBranchByBranch(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	if work, branches, err := d.SessionWork(ctx, p.ID, 0); err != nil || work == nil || len(work) != 0 || branches != 0 {
		t.Errorf("the work of a project with no session = %+v, %d, %v", work, branches, err)
	}

	byCodex := seen(p.ID, "x", "cart", worked.Add(2*time.Hour))
	byCodex.Agent, byCodex.Path = "codex", "/home/me/.codex/sessions/x.jsonl"
	headless := seen(p.ID, "h", "", worked.Add(-24*time.Hour))
	headless.StartedAt = time.Time{}
	storeSessions(t, d, worked,
		seen(p.ID, "a", "cart", worked), seen(p.ID, "b", "cart", worked.Add(time.Hour)), byCodex,
		seen(p.ID, "a", "main", worked.Add(3*time.Hour)), headless,
	)

	work, branches, err := d.SessionWork(ctx, p.ID, 0)
	if err != nil {
		t.Fatalf("SessionWork: %v", err)
	}
	want := []SessionWork{
		{Branch: "main", Sessions: 1, Agents: []string{"claude"}, StartedAt: worked.Add(2 * time.Hour), LastActivity: worked.Add(3 * time.Hour),
			Path: "/home/me/.claude/projects/-work-widgets/a.jsonl"},
		{Branch: "cart", Sessions: 3, Agents: []string{"claude", "codex"}, StartedAt: worked.Add(-time.Hour), LastActivity: worked.Add(2 * time.Hour),
			Path: "/home/me/.codex/sessions/x.jsonl"},
		{Branch: "", Sessions: 1, Agents: []string{"claude"}, LastActivity: worked.Add(-24 * time.Hour),
			Path: "/home/me/.claude/projects/-work-widgets/h.jsonl"},
	}
	if !reflect.DeepEqual(work, want) || branches != 3 {
		t.Errorf("the work is\n%+v\nof %d branches, want\n%+v\nof 3", work, branches, want)
	}

	limited, branches, err := d.SessionWork(ctx, p.ID, 2)
	if err != nil || len(limited) != 2 || limited[1].Branch != "cart" || branches != 3 {
		t.Errorf("the two branches last worked on = %+v of %d, %v", limited, branches, err)
	}
}

func TestSessionsAreStoredAllOrNone(t *testing.T) {
	d, p := withProject(t)
	_, err := d.StoreSessions(context.Background(), []SeenSession{seen(p.ID, "a", "cart", worked), seen(999, "b", "cart", worked)}, worked)
	if err == nil {
		t.Fatal("a session of a project nobody has was stored")
	}
	if left := sessionsOf(t, d, 0, 0); len(left) != 0 {
		t.Errorf("the refused storing left %q", sessionNames(left))
	}
}

func TestTheSessionsOfARemovedProjectGoWithIt(t *testing.T) {
	d, p := withProject(t)
	storeSessions(t, d, worked, seen(p.ID, "a", "cart", worked))
	if err := d.DeleteProject(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	if left := sessionsOf(t, d, 0, 0); len(left) != 0 {
		t.Errorf("the sessions of a removed project are still stored: %q", sessionNames(left))
	}
}

func TestADatabaseFromBeforeSessionsKeepsItsRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")
	ctx := context.Background()
	old, err := open(path, migrations[:3])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.CreateProject(ctx, widgets()); err != nil {
		t.Fatal(err)
	}
	if err := old.StorePlans(ctx, 1, []ReadPlan{shopPlan()}, read); err != nil {
		t.Fatal(err)
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	if version, err := d.SchemaVersion(); err != nil || version != len(migrations) {
		t.Errorf("the schema is at step %d, %v, want %d", version, err, len(migrations))
	}
	if items := itemsOf(t, d, 1); len(items) != 3 {
		t.Errorf("%d sections are left after the update, want 3", len(items))
	}
	if added := storeSessions(t, d, worked, seen(1, "a", "cart", worked)); added != 1 {
		t.Errorf("%d sessions were stored in the updated database, want 1", added)
	}
}
