package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/agentsession"
	"github.com/mika-rafie/alamino/internal/gittest"
)

// said stands for what was said in a session. Every session file of a test
// holds it, and nothing the app stores or returns may.
const said = "TEXT-OF-A-TURN-NOBODY-MAY-KEEP"

func when(clock string) time.Time {
	moment, err := time.Parse(time.RFC3339Nano, clock)
	if err != nil {
		panic(err)
	}
	return moment.UTC()
}

// turn is a record of a session file of Claude Code: where the agent was, the
// branch its file names there, and when.
type turn struct {
	folder, branch, at string
}

// sessionFile writes a file an agent keeps a session in, last changed at a
// moment, under the home the agents of a test's core keep theirs in.
func sessionFile(t *testing.T, c *Core, changed time.Time, lines []any, path ...string) string {
	t.Helper()
	var content bytes.Buffer
	for _, line := range lines {
		written, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		content.Write(written)
		content.WriteByte('\n')
	}
	file := filepath.Join(append([]string{c.sessions.HomeDir}, path...)...)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, content.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, changed, changed); err != nil {
		t.Fatal(err)
	}
	return file
}

// claudeSession writes a session of Claude Code, last changed at its last
// turn, and returns its file.
func claudeSession(t *testing.T, c *Core, id string, turns ...turn) string {
	t.Helper()
	var lines []any
	for _, turn := range turns {
		lines = append(lines, map[string]any{
			"type": "user", "cwd": turn.folder, "gitBranch": turn.branch, "timestamp": turn.at,
			"message": map[string]any{"role": "user", "content": said},
		})
	}
	return sessionFile(t, c, when(turns[len(turns)-1].at), lines, ".claude", "projects", "-a-place", id+".jsonl")
}

// copilotSession writes a session of Copilot that was started in a folder
// and last changed at a moment, and returns its file.
func copilotSession(t *testing.T, c *Core, id, folder, branch, started, changed string) string {
	t.Helper()
	return sessionFile(t, c, when(changed), []any{
		map[string]any{"type": "session.start", "data": map[string]any{
			"startTime": started, "context": map[string]any{"cwd": folder, "branch": branch},
		}},
		map[string]any{"type": "user.message", "data": map[string]any{"content": said}},
	}, ".copilot", "session-state", id, "events.jsonl")
}

// fakeReader is an agent that found what a test says it found.
type fakeReader struct {
	name     string
	sessions []agentsession.Session
	err      error
}

func (f fakeReader) Name() string { return f.name }

func (f fakeReader) Recent(context.Context, agentsession.Options) ([]agentsession.Session, error) {
	return f.sessions, f.err
}

// in is a session an agent found in one place.
func in(agent, id, folder, branch string, last time.Time) agentsession.Session {
	return agentsession.Session{
		Agent: agent, ID: id, StartedAt: last, LastActivity: last,
		Places: []agentsession.Place{{Folder: folder, Branch: branch, From: last, To: last}},
	}
}

func capture(t *testing.T, c *Core) Capture {
	t.Helper()
	found, err := c.CaptureSessions(ctx, 0)
	if err != nil {
		t.Fatalf("CaptureSessions: %v", err)
	}
	return found
}

func sessions(t *testing.T, c *Core, q SessionQuery) []Session {
	t.Helper()
	list, err := c.Sessions(ctx, q)
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	return list.Sessions
}

// sameJSON compares two values as the window receives them.
func sameJSON(t *testing.T, what string, got, want any) {
	t.Helper()
	text := func(v any) string {
		written, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		return string(written)
	}
	if got, want := text(got), text(want); got != want {
		t.Errorf("%s is\n%s\nwant\n%s", what, got, want)
	}
}

// branches names each stored session as project, agent, session and branch.
func branches(list []Session) []string {
	names := []string{}
	for _, session := range list {
		names = append(names, fmt.Sprintf("%s %s %s %q", session.Project, session.Agent, session.SessionID, session.Branch))
	}
	return names
}

func TestSessionsAreCapturedOnceHoweverOftenTheAgentsAreLookedAt(t *testing.T) {
	c, _ := newCore(t)
	dir := t.TempDir()
	project(t, c, "shop", dir)
	first := claudeSession(t, c, "0a1b",
		turn{dir, "main", "2026-05-05T09:00:00Z"},
		turn{filepath.Join(dir, "web"), "main", "2026-05-05T09:30:00.5Z"})
	second := claudeSession(t, c, "2c3d", turn{dir, "cart", "2026-05-04T10:00:00Z"})

	sameJSON(t, "the first capture", capture(t, c),
		Capture{Since: clock.Add(-SessionWindow), Found: 2, Kept: 2, New: 2, Problems: []CaptureProblem{}})
	stored := sessions(t, c, SessionQuery{})
	started, last := when("2026-05-05T09:00:00Z"), when("2026-05-05T09:30:00.5Z")
	older := when("2026-05-04T10:00:00Z")
	sameJSON(t, "what is stored", stored, []Session{
		{ID: stored[0].ID, Project: "shop", Agent: "claude", SessionID: "0a1b", Branch: "main", Folder: dir, File: first, StartedAt: &started, LastActivity: last},
		{ID: stored[1].ID, Project: "shop", Agent: "claude", SessionID: "2c3d", Branch: "cart", Folder: dir, File: second, StartedAt: &older, LastActivity: older},
	})
	if stored[0].ID == 0 || stored[0].ID == stored[1].ID {
		t.Errorf("the sessions are numbered %d and %d", stored[0].ID, stored[1].ID)
	}

	sameJSON(t, "the second capture", capture(t, c),
		Capture{Since: clock.Add(-SessionWindow), Found: 2, Kept: 2, New: 0, Problems: []CaptureProblem{}})
	sameJSON(t, "what is stored after the second capture", sessions(t, c, SessionQuery{}), stored)

	// A session that went on is the same session, with a later last moment.
	claudeSession(t, c, "0a1b",
		turn{dir, "main", "2026-05-05T09:00:00Z"},
		turn{filepath.Join(dir, "web"), "main", "2026-05-05T09:30:00.5Z"},
		turn{dir, "main", "2026-05-06T06:00:00Z"})
	if found := capture(t, c); found.New != 0 || found.Kept != 2 {
		t.Errorf("a session that went on: %+v, want nothing new", found)
	}
	stored[0].LastActivity = when("2026-05-06T06:00:00Z")
	sameJSON(t, "what is stored after the session went on", sessions(t, c, SessionQuery{}), stored)
}

func TestASessionIsAStretchOfWorkPerBranch(t *testing.T) {
	c, _ := newCore(t)
	dir := t.TempDir()
	web := filepath.Join(dir, "web")
	project(t, c, "shop", dir)
	file := claudeSession(t, c, "0a1b",
		turn{web, "main", "2026-05-05T09:00:00Z"},
		turn{dir, "main", "2026-05-05T09:10:00Z"},
		turn{dir, "cart", "2026-05-05T10:00:00Z"},
		turn{web, "cart", "2026-05-05T10:30:00Z"},
		// On no branch at all.
		turn{dir, "HEAD", "2026-05-05T11:00:00Z"},
		turn{dir, "main", "2026-05-05T11:30:00Z"})

	if found := capture(t, c); found.Found != 1 || found.Kept != 1 || found.New != 3 {
		t.Errorf("the capture is %+v, want one session kept as three stretches", found)
	}
	stored := sessions(t, c, SessionQuery{})
	if len(stored) != 3 {
		t.Fatalf("%d sessions are stored, want 3: %+v", len(stored), stored)
	}
	mainFrom, cartFrom, noneFrom := when("2026-05-05T09:00:00Z"), when("2026-05-05T10:00:00Z"), when("2026-05-05T11:00:00Z")
	sameJSON(t, "what is stored", stored, []Session{
		{ID: stored[0].ID, Project: "shop", Agent: "claude", SessionID: "0a1b", Branch: "main", Folder: web, File: file, StartedAt: &mainFrom, LastActivity: when("2026-05-05T11:30:00Z")},
		{ID: stored[1].ID, Project: "shop", Agent: "claude", SessionID: "0a1b", Branch: "", Folder: dir, File: file, StartedAt: &noneFrom, LastActivity: noneFrom},
		{ID: stored[2].ID, Project: "shop", Agent: "claude", SessionID: "0a1b", Branch: "cart", Folder: dir, File: file, StartedAt: &cartFrom, LastActivity: when("2026-05-05T10:30:00Z")},
	})
}

// An agent names the branch of the place a session was started in, in every
// record, wherever the session went.
func TestTheBranchOfAnotherPlaceIsNotTakenForTheBranchOfAProject(t *testing.T) {
	c, _ := newCore(t)
	above := t.TempDir()
	shopDir := filepath.Join(above, "shop")
	if err := os.Mkdir(shopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gearsDir := t.TempDir()
	project(t, c, "shop", shopDir)
	project(t, c, "gears", gearsDir)
	// Started in the folder above the checkout, which is no repository.
	claudeSession(t, c, "above",
		turn{above, "HEAD", "2026-05-05T09:00:00Z"},
		turn{shopDir, "HEAD", "2026-05-05T09:30:00Z"})
	// Started in one project on its branch, and went to work in the other.
	claudeSession(t, c, "visitor",
		turn{gearsDir, "teeth", "2026-05-04T09:00:00Z"},
		turn{shopDir, "teeth", "2026-05-04T09:30:00Z"},
		turn{gearsDir, "teeth", "2026-05-04T10:00:00Z"})

	if found := capture(t, c); found.Found != 2 || found.Kept != 2 || found.New != 3 {
		t.Errorf("the capture is %+v, want two sessions kept as three stretches", found)
	}
	got := branches(sessions(t, c, SessionQuery{}))
	want := []string{`shop claude above ""`, `gears claude visitor "teeth"`, `shop claude visitor ""`}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the stored sessions are %q, want %q", got, want)
	}
	visit := sessions(t, c, SessionQuery{Project: "shop"})[1]
	if from, to := when("2026-05-04T09:30:00Z"), when("2026-05-04T09:30:00Z"); visit.StartedAt == nil || !visit.StartedAt.Equal(from) || !visit.LastActivity.Equal(to) || visit.Folder != shopDir {
		t.Errorf("the visit to the other project is %+v, want the moments it was there", visit)
	}
}

func TestAWorktreeAndAnotherCloneOfARepositoryBelongToItsProject(t *testing.T) {
	c, _ := newCore(t)
	github := gittest.NewGitHub(t)
	repo := gittest.NewRepo(t)
	repo.Write("api/app/main.py", "print('hello')\n")
	repo.Commit("api: say hello")
	checkout := github.Checkout("acme/shop", repo)
	project(t, c, "shop", checkout.Dir)

	worktree := filepath.Join(t.TempDir(), "worktree")
	checkout.Git("worktree", "add", "--quiet", "-b", "side", worktree)
	second := github.Checkout("acme/shop", repo)
	fork := github.Checkout("someone/shop", repo)
	unpublished := gittest.NewRepo(t)
	plain := t.TempDir()
	before := snapshot(t, checkout.Dir)

	day := "2026-05-05T"
	claudeSession(t, c, "worktree", turn{filepath.Join(worktree, "api"), "side", day + "09:00:00Z"})
	claudeSession(t, c, "second-clone", turn{second.Dir, "main", day + "10:00:00Z"})
	// A folder of the checkout that was deleted since is still its folder.
	claudeSession(t, c, "deleted-below", turn{filepath.Join(checkout.Dir, "was", "here"), "main", day + "11:00:00Z"})
	claudeSession(t, c, "fork", turn{fork.Dir, "main", day + "12:00:00Z"})
	claudeSession(t, c, "unpublished", turn{unpublished.Dir, "main", day + "13:00:00Z"})
	claudeSession(t, c, "plain", turn{plain, "HEAD", day + "14:00:00Z"})
	claudeSession(t, c, "deleted-elsewhere", turn{filepath.Join(plain, "was", "here"), "main", day + "15:00:00Z"})

	if found := capture(t, c); found.Found != 7 || found.Kept != 3 || found.New != 3 || len(found.Problems) != 0 {
		t.Errorf("the capture is %+v, want three of seven sessions kept", found)
	}
	got := branches(sessions(t, c, SessionQuery{}))
	want := []string{`shop claude deleted-below "main"`, `shop claude second-clone "main"`, `shop claude worktree "side"`}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the stored sessions are %q, want %q", got, want)
	}
	sameSnapshot(t, "after a capture", before, snapshot(t, checkout.Dir))
}

func TestWhatRunsUnderTheHomeOfTheAppIsNotCaptured(t *testing.T) {
	c, home := newCore(t)
	project(t, c, "shop", t.TempDir())
	// The same repository twice: once in a folder of the app, once elsewhere.
	clone := func(dir string) string {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		gittest.Run(t, dir, "init", "--quiet")
		gittest.Run(t, dir, "remote", "add", "origin", "https://github.com/acme/shop.git")
		return dir
	}
	inside := clone(filepath.Join(home.Root(), "cards", "7", "worktree"))
	outside := clone(filepath.Join(t.TempDir(), "shop"))
	claudeSession(t, c, "of-the-app", turn{inside, "card-7", "2026-05-05T09:00:00Z"})
	claudeSession(t, c, "of-the-person", turn{outside, "main", "2026-05-05T10:00:00Z"})

	if found := capture(t, c); found.Found != 2 || found.Kept != 1 || found.New != 1 {
		t.Errorf("the capture is %+v, want one of two sessions kept", found)
	}
	if got, want := branches(sessions(t, c, SessionQuery{})), []string{`shop claude of-the-person "main"`}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the stored sessions are %q, want %q", got, want)
	}
}

// A session file is written by another program. A name in it that is too
// long, is not text, or holds a character a terminal would obey is not kept.
func TestWhatASessionFileClaimsIsNotBelievedBlindly(t *testing.T) {
	c, _ := newCore(t)
	dir := t.TempDir()
	project(t, c, "shop", dir)
	last := when("2026-05-05T09:00:00Z")
	earlier, later := last.Add(-time.Hour), last.Add(time.Hour)
	odd := in("claude", "odd", dir, "fine", last)
	odd.Path = filepath.Join(dir, "a\x07file")
	odd.Places = append(odd.Places,
		agentsession.Place{Folder: dir + "\nsecond line", Branch: "not-kept", From: later, To: later},
		agentsession.Place{Folder: dir, Branch: "\x1b[31mred", From: earlier, To: earlier},
		agentsession.Place{Folder: dir, Branch: strings.Repeat("b", maxBranchLength+1), From: earlier, To: earlier},
		agentsession.Place{Folder: filepath.Join(dir, strings.Repeat("a", maxFolderLength)), Branch: "not-kept", From: later, To: later},
	)
	longest := in("claude", strings.Repeat("i", maxSessionIDLength), dir, strings.Repeat("b", maxBranchLength), later)
	nowhere := in("claude", "nowhere", dir, "main", last)
	nowhere.Places = nil
	c.readers = []agentsession.Reader{fakeReader{name: "claude", sessions: []agentsession.Session{
		odd,
		longest,
		in("claude", "bad\x00name", dir, "main", last),
		in("claude", "not\xff\xfetext", dir, "main", last),
		in("claude", strings.Repeat("i", maxSessionIDLength+1), dir, "main", last),
		in("claude", "", dir, "main", last),
		in("claude", "relative", "shop", "main", last),
		in("claude", "started-oddly", dir+"\x00", "main", last),
		nowhere,
	}}}

	if found := capture(t, c); found.Found != 9 || found.Kept != 2 || found.New != 3 {
		t.Errorf("the capture is %+v, want two of nine sessions kept as three stretches", found)
	}
	stored := sessions(t, c, SessionQuery{})
	sameJSON(t, "what is stored", stored, []Session{
		{ID: stored[0].ID, Project: "shop", Agent: "claude", SessionID: strings.Repeat("i", maxSessionIDLength), Branch: strings.Repeat("b", maxBranchLength), Folder: dir, StartedAt: &later, LastActivity: later},
		{ID: stored[1].ID, Project: "shop", Agent: "claude", SessionID: "odd", Branch: "fine", Folder: dir, StartedAt: &last, LastActivity: last},
		{ID: stored[2].ID, Project: "shop", Agent: "claude", SessionID: "odd", Branch: "", Folder: dir, StartedAt: &earlier, LastActivity: earlier},
	})
}

func TestAnAgentThatCannotBeReadIsAProblemAndTheOthersStillCount(t *testing.T) {
	c, _ := newCore(t)
	dir := t.TempDir()
	project(t, c, "shop", dir)
	c.readers = []agentsession.Reader{
		fakeReader{name: "codex", err: errors.New("its index cannot be opened")},
		fakeReader{name: "claude", sessions: []agentsession.Session{in("claude", "0a1b", dir, "main", when("2026-05-05T09:00:00Z"))}},
		fakeReader{name: "copilot", err: errors.New("first line\nsecond line")},
	}

	sameJSON(t, "the capture", capture(t, c), Capture{
		Since: clock.Add(-SessionWindow), Found: 1, Kept: 1, New: 1,
		Problems: []CaptureProblem{{Agent: "codex", Problem: "its index cannot be opened"}, {Agent: "copilot", Problem: "first line\nsecond line"}},
	})
	if got, want := branches(sessions(t, c, SessionQuery{})), []string{`shop claude 0a1b "main"`}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the stored sessions are %q, want %q", got, want)
	}
}

func TestACaptureLooksAWeekBackUnlessItIsToldHowFar(t *testing.T) {
	c, _ := newCore(t)
	dir := t.TempDir()
	project(t, c, "shop", dir)
	claudeSession(t, c, "last-week", turn{dir, "main", clock.Add(-SessionWindow - time.Hour).Format(time.RFC3339)})
	claudeSession(t, c, "this-week", turn{dir, "main", clock.Add(-SessionWindow + time.Hour).Format(time.RFC3339)})

	if found := capture(t, c); !found.Since.Equal(clock.Add(-SessionWindow)) || found.Found != 1 || found.New != 1 {
		t.Errorf("the capture is %+v, want the one session of the last week", found)
	}
	month := 30 * 24 * time.Hour
	found, err := c.CaptureSessions(ctx, month)
	if err != nil {
		t.Fatalf("CaptureSessions: %v", err)
	}
	if !found.Since.Equal(clock.Add(-month)) || found.Found != 2 || found.Kept != 2 || found.New != 1 {
		t.Errorf("the capture of a month is %+v, want two sessions of which one is new", found)
	}
	// What was stored stays, however short the next look is.
	if found, err := c.CaptureSessions(ctx, time.Minute); err != nil || found.Found != 0 || found.New != 0 {
		t.Errorf("the capture of a minute is %+v, %v", found, err)
	}
	for name, back := range map[string]time.Duration{"a time to come": -time.Hour, "longer than ten years": MaxSessionWindow + time.Hour} {
		if _, err := c.CaptureSessions(ctx, back); err == nil || !strings.Contains(err.Error(), "looks back up to 3650 days") {
			t.Errorf("%s: %v, want a refusal that says how far back a capture looks", name, err)
		}
	}
	if got, want := branches(sessions(t, c, SessionQuery{})), []string{`shop claude this-week "main"`, `shop claude last-week "main"`}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the stored sessions are %q, want %q", got, want)
	}
}

func TestNothingOfWhatWasSaidInASessionIsStoredOrReturned(t *testing.T) {
	c, home := newCore(t)
	dir := t.TempDir()
	project(t, c, "shop", dir)
	claudeSession(t, c, "0a1b", turn{dir, "main", "2026-05-05T09:00:00Z"})
	copilotSession(t, c, "4e5f", dir, "main", "2026-05-05T10:00:00Z", "2026-05-05T10:30:00Z")

	found := capture(t, c)
	if found.Kept != 2 {
		t.Fatalf("the capture is %+v, want both sessions kept", found)
	}
	board, err := c.Board(ctx, "")
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	for what, value := range map[string]any{"the capture": found, "the sessions": sessions(t, c, SessionQuery{}), "the board": board} {
		if text, err := jsonText(value); err != nil || strings.Contains(text, said) {
			t.Errorf("%s holds what was said in a session: %s, %v", what, text, err)
		}
	}
	// Every file the app keeps. The database is closed first, so that what
	// was written is all in its file and no part of it is still held open.
	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	files := 0
	err = filepath.WalkDir(home.Root(), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files++
		if bytes.Contains(content, []byte(said)) {
			t.Errorf("%s holds what was said in a session", path)
		}
		return nil
	})
	if err != nil || files == 0 {
		t.Fatalf("read %d files of the home: %v", files, err)
	}
}

func TestTheBoardShowsTheWorkOfTheAgentsBranchByBranch(t *testing.T) {
	c, _ := newCore(t)
	dir := t.TempDir()
	project(t, c, "shop", dir)
	project(t, c, "gears", t.TempDir())
	claudeSession(t, c, "0a1b", turn{dir, "cart", "2026-05-05T09:00:00Z"}, turn{dir, "cart", "2026-05-05T09:30:00Z"})
	latest := copilotSession(t, c, "4e5f", dir, "cart", "2026-05-05T10:00:00Z", "2026-05-05T12:00:00Z")
	// A session whose agent recorded no start.
	headless := copilotSession(t, c, "6a7b", dir, "HEAD", "", "2026-05-04T08:00:00Z")
	capture(t, c)

	board, err := c.Board(ctx, "")
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	if len(board.Projects) != 2 || board.Projects[0].Name != "gears" || board.Projects[1].Name != "shop" {
		t.Fatalf("the board is of %+v, want gears and shop", board.Projects)
	}
	started := when("2026-05-05T09:00:00Z")
	sameJSON(t, "the captured work of shop", board.Projects[1].Captured, []CapturedWork{
		{Branch: "cart", Agents: []string{"claude", "copilot"}, Sessions: 2, StartedAt: &started, LastActivity: when("2026-05-05T12:00:00Z"), File: latest},
		{Branch: "", Agents: []string{"copilot"}, Sessions: 1, LastActivity: when("2026-05-04T08:00:00Z"), File: headless},
	})
	if more := board.Projects[1].CapturedMore; more != 0 {
		t.Errorf("%d more branches are announced, want none", more)
	}
	// A project no agent worked in has an empty list, which is not null.
	if text, err := jsonText(board.Projects[0].Captured); err != nil || text != "[]" {
		t.Errorf("the captured work of a project without any is %s, %v", text, err)
	}

	// What the window receives of one branch.
	text, err := json.MarshalIndent(board.Projects[1].Captured[1], "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	file, _ := json.Marshal(headless)
	if want := `{
  "branch": "",
  "agents": [
    "copilot"
  ],
  "sessions": 1,
  "startedAt": null,
  "lastActivity": "2026-05-04T08:00:00Z",
  "file": ` + string(file) + `
}`; string(text) != want {
		t.Errorf("a branch of captured work is\n%s\nwant\n%s", text, want)
	}
}

func TestTheBoardListsTheBranchesLastWorkedOnAndCountsTheRest(t *testing.T) {
	c, _ := newCore(t)
	dir := t.TempDir()
	project(t, c, "shop", dir)
	var found []agentsession.Session
	for i := range capturedShown + 2 {
		last := when("2026-05-05T09:00:00Z").Add(time.Duration(i) * time.Minute)
		found = append(found, in("claude", fmt.Sprintf("s%02d", i), dir, fmt.Sprintf("branch-%02d", i), last))
	}
	c.readers = []agentsession.Reader{fakeReader{name: "claude", sessions: found}}
	capture(t, c)

	board, err := c.Board(ctx, "shop")
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	band := board.Projects[0]
	if len(band.Captured) != capturedShown || band.CapturedMore != 2 {
		t.Fatalf("%d branches are listed and %d more announced, want %d and 2", len(band.Captured), band.CapturedMore, capturedShown)
	}
	if first, last := band.Captured[0].Branch, band.Captured[capturedShown-1].Branch; first != "branch-11" || last != "branch-02" {
		t.Errorf("the branches listed go from %s to %s, want from branch-11 to branch-02", first, last)
	}
}

func TestSessionsAreListedForOneProjectAndUpToANumber(t *testing.T) {
	c, _ := newCore(t)
	shopDir, gearsDir := t.TempDir(), t.TempDir()
	project(t, c, "shop", shopDir)
	project(t, c, "gears", gearsDir)

	// Nothing captured yet is an empty list, which is not null.
	none, err := c.Sessions(ctx, SessionQuery{})
	if text, _ := jsonText(none); err != nil || text != `{"sessions":[],"more":0}` {
		t.Errorf("the sessions before any capture are %s, %v", text, err)
	}
	claudeSession(t, c, "0a1b", turn{shopDir, "main", "2026-05-05T09:00:00Z"})
	claudeSession(t, c, "2c3d", turn{gearsDir, "teeth", "2026-05-05T10:00:00Z"})
	claudeSession(t, c, "4e5f", turn{shopDir, "cart", "2026-05-05T11:00:00Z"})
	capture(t, c)

	for name, check := range map[string]struct {
		query SessionQuery
		want  []string
	}{
		"every project":             {SessionQuery{}, []string{`shop claude 4e5f "cart"`, `gears claude 2c3d "teeth"`, `shop claude 0a1b "main"`}},
		"one project":               {SessionQuery{Project: "shop"}, []string{`shop claude 4e5f "cart"`, `shop claude 0a1b "main"`}},
		"the last two":              {SessionQuery{Limit: 2}, []string{`shop claude 4e5f "cart"`, `gears claude 2c3d "teeth"`}},
		"the last one of a project": {SessionQuery{Project: "shop", Limit: 1}, []string{`shop claude 4e5f "cart"`}},
	} {
		if got := branches(sessions(t, c, check.query)); fmt.Sprint(got) != fmt.Sprint(check.want) {
			t.Errorf("%s: the sessions are %q, want %q", name, got, check.want)
		}
	}
	for name, check := range map[string]struct {
		query SessionQuery
		more  int
	}{
		"every one": {SessionQuery{}, 0}, "the last two": {SessionQuery{Limit: 2}, 1}, "more than there are": {SessionQuery{Limit: 9}, 0},
		"the last one of a project": {SessionQuery{Project: "shop", Limit: 1}, 1}, "a project": {SessionQuery{Project: "gears"}, 0},
	} {
		if list, err := c.Sessions(ctx, check.query); err != nil || list.More != check.more {
			t.Errorf("%s: %d more sessions are announced, %v, want %d", name, list.More, err, check.more)
		}
	}
	if _, err := c.Sessions(ctx, SessionQuery{Project: "no-such-project"}); !errors.Is(err, ErrNoSuchProject) {
		t.Errorf("the sessions of a project that is not registered: %v, want ErrNoSuchProject", err)
	}
}
