package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/core"
)

// said stands for what was said in a session. Every session file of a test
// holds it, and no command may print it.
const said = "TEXT-OF-A-TURN-NOBODY-MAY-KEEP"

// agentFile writes a file an agent keeps a session in, last changed some time
// ago, under the home useHome gave the agents.
func agentFile(t *testing.T, ago time.Duration, lines []any, path ...string) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	var content bytes.Buffer
	for _, line := range lines {
		written, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		content.Write(written)
		content.WriteByte('\n')
	}
	file := filepath.Join(append([]string{home}, path...)...)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, content.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	changed := time.Now().Add(-ago)
	if err := os.Chtimes(file, changed, changed); err != nil {
		t.Fatal(err)
	}
	return file
}

// claudeSession writes a session of Claude Code that worked in a folder on a
// branch, some time ago.
func claudeSession(t *testing.T, id, folder, branch string, ago time.Duration) string {
	t.Helper()
	at := time.Now().Add(-ago).UTC().Format(time.RFC3339)
	return agentFile(t, ago, []any{map[string]any{
		"type": "user", "cwd": folder, "gitBranch": branch, "timestamp": at,
		"message": map[string]any{"role": "user", "content": said},
	}}, ".claude", "projects", "-a-place", id+".jsonl")
}

// copilotSession writes a session of Copilot that was started in a folder on
// a branch, some time ago.
func copilotSession(t *testing.T, id, folder, branch string, ago time.Duration) string {
	t.Helper()
	at := time.Now().Add(-ago).UTC().Format(time.RFC3339)
	return agentFile(t, ago, []any{
		map[string]any{"type": "session.start", "data": map[string]any{
			"startTime": at, "context": map[string]any{"cwd": folder, "branch": branch},
		}},
		map[string]any{"type": "user.message", "data": map[string]any{"content": said}},
	}, ".copilot", "session-state", id, "events.jsonl")
}

// placeless replaces the moments a command printed and the home of the
// agents, which change from run to run, and writes a path of that home with
// slashes on every system.
func placeless(t *testing.T, printed string) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(timeless(printed), "\n") {
		if before, path, found := strings.Cut(line, home); found {
			line = before + "HOME" + filepath.ToSlash(path)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func TestSessionsAreCapturedListedAndShownInTheStatus(t *testing.T) {
	checkout := registered(t)

	same(t, "an empty list", ok(t, "session", "list"),
		"No session is stored. alamino session capture looks at what the agents kept.\n")
	same(t, "a capture of nothing", timeless(ok(t, "session", "capture")), `Sessions the agents kept since WHEN
  found                      0
  in a registered project    0
  stored for the first time  0
`)

	claudeSession(t, "0a1b", filepath.Join(checkout.Dir, "api"), "cart", 3*time.Hour)
	copilotSession(t, "4e5f", checkout.Dir, "cart", time.Hour)
	claudeSession(t, "6a7b", checkout.Dir, "HEAD", 26*time.Hour)
	claudeSession(t, "elsewhere", t.TempDir(), "main", 2*time.Hour)
	// Kept by the agent for longer than a capture looks back.
	claudeSession(t, "last-month", checkout.Dir, "old", 30*24*time.Hour)

	same(t, "the first capture", timeless(ok(t, "session", "capture")), `Sessions the agents kept since WHEN
  found                      4
  in a registered project    3
  stored for the first time  3
alamino session list shows them, and alamino status shows them branch by branch.
`)
	same(t, "the second capture", timeless(ok(t, "session", "capture")), `Sessions the agents kept since WHEN
  found                      4
  in a registered project    3
  stored for the first time  0
alamino session list shows them, and alamino status shows them branch by branch.
`)

	list := `ID  PROJECT  AGENT    BRANCH  STARTED           LAST ACTIVE       FILE
1   shop     copilot  cart    WHEN  WHEN  HOME/.copilot/session-state/4e5f/events.jsonl
2   shop     claude   cart    WHEN  WHEN  HOME/.claude/projects/-a-place/0a1b.jsonl
3   shop     claude   -       WHEN  WHEN  HOME/.claude/projects/-a-place/6a7b.jsonl
`
	same(t, "session list", placeless(t, ok(t, "session", "list")), list)
	same(t, "session list of the project", placeless(t, ok(t, "session", "list", "--project", "acme/shop", "--all")), list)
	same(t, "status", placeless(t, ok(t, "status")), `shop  acme/shop
  No task. Add one with alamino task add --project shop.
  Captured agent work
    BRANCH  AGENTS           SESSIONS  LAST ACTIVE       LAST SESSION FILE
    cart    claude, copilot  2         WHEN  HOME/.copilot/session-state/4e5f/events.jsonl
    -       claude           1         WHEN  HOME/.claude/projects/-a-place/6a7b.jsonl
`)

	// The captured work comes under the tasks of the project.
	ok(t, "task", "add", "--project", "shop", "Show the total in the cart")
	same(t, "status with a task", placeless(t, ok(t, "status")), `shop  acme/shop
  ID  LANE     STATUS   YOU CAN     TASK
  1   Backlog  Backlog  done, drop  Show the total in the cart
  Captured agent work
    BRANCH  AGENTS           SESSIONS  LAST ACTIVE       LAST SESSION FILE
    cart    claude, copilot  2         WHEN  HOME/.copilot/session-state/4e5f/events.jsonl
    -       claude           1         WHEN  HOME/.claude/projects/-a-place/6a7b.jsonl
`)

	// A longer look finds the older session, and stores that one only.
	same(t, "a capture of two months", timeless(ok(t, "session", "capture", "--days", "60")), `Sessions the agents kept since WHEN
  found                      5
  in a registered project    4
  stored for the first time  1
alamino session list shows them, and alamino status shows them branch by branch.
`)
}

func TestTheSessionCommandsPrintJSONWhenAsked(t *testing.T) {
	checkout := registered(t)
	file := claudeSession(t, "0a1b", checkout.Dir, "cart", time.Hour)

	var found core.Capture
	if err := json.Unmarshal([]byte(ok(t, "session", "capture", "--json")), &found); err != nil {
		t.Fatalf("the capture is not JSON: %v", err)
	}
	if found.Found != 1 || found.Kept != 1 || found.New != 1 || found.Problems == nil || len(found.Problems) != 0 {
		t.Errorf("the capture is %+v, want one session found, kept and new, and an empty list of problems", found)
	}
	if ago := time.Since(found.Since); ago < core.SessionWindow || ago > core.SessionWindow+time.Minute {
		t.Errorf("the capture looked back %s, want %s", ago, core.SessionWindow)
	}

	var list core.SessionList
	if err := json.Unmarshal([]byte(ok(t, "session", "list", "--json")), &list); err != nil {
		t.Fatalf("the list is not JSON: %v", err)
	}
	if len(list.Sessions) != 1 || list.More != 0 {
		t.Fatalf("the list is %+v, want the one session", list)
	}
	if s := list.Sessions[0]; s.Project != "shop" || s.Agent != "claude" || s.SessionID != "0a1b" || s.Branch != "cart" || s.Folder != checkout.Dir || s.File != file || s.StartedAt == nil {
		t.Errorf("the session is %+v", s)
	}

	var board core.Board
	if err := json.Unmarshal([]byte(ok(t, "status", "--json")), &board); err != nil {
		t.Fatalf("the board is not JSON: %v", err)
	}
	if work := board.Projects[0].Captured; len(work) != 1 || work[0].Branch != "cart" || work[0].Sessions != 1 || work[0].File != file {
		t.Errorf("the captured work of the board is %+v", work)
	}
}

func TestAListOfSessionsLeavesOutTheOlderOnesUnlessAskedForAll(t *testing.T) {
	checkout := registered(t)
	// More sessions than a list prints, on more branches than the status
	// prints.
	for i := range core.SessionsListed + 2 {
		claudeSession(t, fmt.Sprintf("s%02d", i), checkout.Dir, fmt.Sprintf("branch-%02d", i%12), time.Duration(i+1)*time.Minute)
	}
	ok(t, "session", "capture")

	lines := func(printed string) []string {
		return strings.Split(strings.TrimSuffix(printed, "\n"), "\n")
	}
	listed := lines(ok(t, "session", "list"))
	if len(listed) != 1+core.SessionsListed+1 || !strings.Contains(listed[1], " branch-00 ") {
		t.Fatalf("session list prints %d lines, the first session being %q", len(listed), listed[1])
	}
	same(t, "the last line of the list", listed[len(listed)-1], "2 older sessions not listed: alamino session list --all")
	ofProject := lines(ok(t, "session", "list", "--project", "shop"))
	same(t, "the last line of the list of a project", ofProject[len(ofProject)-1], "2 older sessions not listed: alamino session list --all --project shop")
	if all := lines(ok(t, "session", "list", "--all")); len(all) != 1+core.SessionsListed+2 || !strings.Contains(all[len(all)-1], " branch-03 ") {
		t.Errorf("session list --all prints %d lines, the last being %q", len(all), all[len(all)-1])
	}

	board := lines(ok(t, "status"))
	if len(board) != 2+1+1+10+1 {
		t.Fatalf("status prints %d lines:\n%s", len(board), strings.Join(board, "\n"))
	}
	same(t, "the last line of the status", board[len(board)-1], "    2 older branches not listed: alamino session list --all --project shop")
}

func TestACaptureSaysWhyNothingWasKept(t *testing.T) {
	useHome(t)
	claudeSession(t, "0a1b", t.TempDir(), "main", time.Hour)

	same(t, "a capture with no project", timeless(ok(t, "session", "capture")), `Sessions the agents kept since WHEN
  found                      1
  in a registered project    0
  stored for the first time  0
None of them worked in a registered project: alamino project list shows the projects.
`)
	same(t, "the list", ok(t, "session", "list"), "No session is stored. alamino session capture looks at what the agents kept.\n")
	same(t, "the status", ok(t, "status"), "No project is registered. Run alamino project add inside a checkout.\n")
}

func TestAnAgentThatCannotBeReadFailsTheCaptureAfterTheOthersWereStored(t *testing.T) {
	checkout := registered(t)
	claudeSession(t, "0a1b", checkout.Dir, "cart", time.Hour)
	// The index Codex keeps its sessions in, which is no database here.
	index := agentFile(t, time.Hour, []any{"not a database"}, ".codex", "state_5.sqlite")

	code, stdout, stderr := run(t, "session", "capture")
	if code != 1 {
		t.Errorf("the capture ended with %d, want 1", code)
	}
	printed := timeless(stdout)
	head, problem, found := strings.Cut(printed, "Not read\n  codex  ")
	if !found || !strings.Contains(problem, filepath.Base(index)) {
		t.Fatalf("the capture prints\n%s\nwant a part that says why codex was not read", printed)
	}
	same(t, "what the capture found", head, `Sessions the agents kept since WHEN
  found                      1
  in a registered project    1
  stored for the first time  1
`)
	same(t, "the error", stderr, "alamino: the sessions of codex were not read\n")
	if listed := ok(t, "session", "list"); !strings.Contains(listed, " claude ") {
		t.Errorf("the session of the agent that could be read is not stored:\n%s", listed)
	}

	// As JSON the problem is in what is printed, and the command still fails.
	code, stdout, stderr = run(t, "session", "capture", "--json")
	var capture core.Capture
	if err := json.Unmarshal([]byte(stdout), &capture); err != nil {
		t.Fatalf("the capture is not JSON: %v\n%s", err, stdout)
	}
	if code != 1 || stderr != "alamino: the sessions of codex were not read\n" || len(capture.Problems) != 1 || capture.Problems[0].Agent != "codex" || capture.Problems[0].Problem == "" {
		t.Errorf("the capture as JSON: code %d, stderr %q, problems %+v", code, stderr, capture.Problems)
	}
}

func TestWhatCannotBeAskedOfTheSessionCommandsIsSaidOnce(t *testing.T) {
	registered(t)
	for name, check := range map[string]struct {
		args []string
		want string
	}{
		"no day at all":            {[]string{"session", "capture", "--days", "0"}, "alamino: --days takes a number of days from 1 to 3650, not 0\n"},
		"days to come":             {[]string{"session", "capture", "--days", "-3"}, "alamino: --days takes a number of days from 1 to 3650, not -3\n"},
		"more days than are kept":  {[]string{"session", "capture", "--days", "3651"}, "alamino: --days takes a number of days from 1 to 3650, not 3651\n"},
		"the sessions of nobody":   {[]string{"session", "list", "--project", "nope"}, "alamino: no such project named \"nope\"\n"},
		"a capture of one project": {[]string{"session", "capture", "shop"}, "alamino: unknown command \"shop\" for \"alamino session capture\"\n"},
	} {
		same(t, name, refused(t, check.args...), check.want)
	}
	// Ten years is the most.
	ok(t, "session", "capture", "--days", "3650")
}

// A session file is written by another program, and a branch can be named
// anything. What a command prints of it is text.
func TestWhatASessionFileNamesIsPrintedAsTextAndDoesNothing(t *testing.T) {
	checkout := registered(t)
	t.Chdir(t.TempDir())
	branch := "<b>$(touch owned)</b>;`touch owned`\u202egnp"
	claudeSession(t, "0a1b", checkout.Dir, branch, time.Hour)
	// A name a terminal would obey is not kept at all.
	claudeSession(t, "2c3d", checkout.Dir, "\x1b]0;owned\x07", 2*time.Hour)
	ok(t, "session", "capture")

	shown := "<b>$(touch owned)</b>;`touch owned`\\u202egnp"
	for name, printed := range map[string]string{
		"session list": ok(t, "session", "list"),
		"status":       ok(t, "status"),
	} {
		if !strings.Contains(printed, " "+shown+" ") {
			t.Errorf("%s does not print the branch as it was written:\n%q", name, printed)
		}
		if strings.ContainsAny(printed, "\x1b\x07\u202e") || strings.Contains(printed, said) {
			t.Errorf("%s prints something a terminal obeys, or what was said in a session:\n%q", name, printed)
		}
	}
	var list core.SessionList
	if err := json.Unmarshal([]byte(ok(t, "session", "list", "--json")), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Sessions) != 2 || list.Sessions[0].Branch != branch || list.Sessions[1].Branch != "" {
		t.Errorf("the sessions are stored as %+v, want the first branch as written and the second not kept", list.Sessions)
	}
	if _, err := os.Stat("owned"); !os.IsNotExist(err) {
		t.Errorf("printing made a file in the folder the command ran in: %v", err)
	}
}
