package agentsession

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/runenv"
)

// record is a line of a Claude Code session file. Every one of them says
// something, which no reader may return.
func record(t *testing.T, kind, cwd, branch, clock string) string {
	t.Helper()
	line := map[string]any{
		"type": kind, "sessionId": "s1", "uuid": clock,
		"message": map[string]any{"role": kind, "content": []any{
			map[string]any{"type": "text", "text": said},
			// A tool is given a folder of its own, which is not where the
			// agent is.
			map[string]any{"type": "tool_use", "name": "Bash", "input": map[string]any{"command": said, "cwd": "/a/folder/of/a/tool", "gitBranch": "of-a-tool"}},
		}},
	}
	for key, value := range map[string]string{"cwd": cwd, "gitBranch": branch, "timestamp": clock} {
		if value != "" {
			line[key] = value
		}
	}
	written, err := json.Marshal(line)
	if err != nil {
		t.Fatal(err)
	}
	return string(written)
}

func TestASessionOfClaudeCodeIsFoundWithEveryPlaceItWorkedIn(t *testing.T) {
	home := t.TempDir()
	shop := filepath.Join(home, "code", "shop")
	web := filepath.Join(shop, "web")
	gears := filepath.Join(home, "code", "gears")
	changed := at("2026-03-06T12:00:00Z")
	file := writeFile(t, changed, strings.Join([]string{
		`{"type":"summary","summary":"` + said + `"}`,
		record(t, "user", shop, "main", "2026-03-06T09:00:00.250Z"),
		record(t, "assistant", shop, "main", "2026-03-06T09:05:00Z"),
		`not a record at all: ` + said,
		record(t, "assistant", web, "main", "2026-03-06T09:10:00Z"),
		// The branch of the place the session was started in changes, and the
		// session goes to another repository while that branch is recorded.
		record(t, "user", shop, "cart", "2026-03-06T10:00:00Z"),
		record(t, "assistant", gears, "cart", "2026-03-06T10:30:00Z"),
		record(t, "assistant", shop, "HEAD", "2026-03-06T11:00:00Z"),
		record(t, "user", shop, "main", "2026-03-06T11:30:00Z"),
		record(t, "attachment", "", "", "2026-03-06T11:45:00Z"),
	}, "\n")+"\n", home, ".claude", "projects", "-code-shop", "0a1b.jsonl")
	// What Claude Code keeps next to a session is not a session.
	writeFile(t, changed, record(t, "user", gears, "main", "2026-03-06T09:00:00Z")+"\n", home, ".claude", "projects", "-code-shop", "0a1b", "subagents", "agent-1.jsonl")
	writeFile(t, changed, said, home, ".claude", "projects", "-code-shop", "notes.txt")
	writeFile(t, changed, said, home, ".claude", "projects", "stray.jsonl")
	writeFile(t, changed, `{"type":"summary","summary":"no folder anywhere"}`+"\n", home, ".claude", "projects", "-code-shop", "empty.jsonl")

	got, err := claudeReader{}.Recent(ctx, Options{HomeDir: home})
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	want := []Session{{
		Agent: "claude", ID: "0a1b", Path: file,
		StartedAt: at("2026-03-06T09:00:00.25Z"), LastActivity: changed,
		Places: []Place{
			{Folder: shop, Branch: "main", From: at("2026-03-06T09:00:00.25Z"), To: at("2026-03-06T11:30:00Z")},
			{Folder: web, Branch: "main", From: at("2026-03-06T09:10:00Z"), To: at("2026-03-06T09:10:00Z")},
			{Folder: shop, Branch: "cart", From: at("2026-03-06T10:00:00Z"), To: at("2026-03-06T10:00:00Z")},
			{Folder: gears, Branch: "cart", From: at("2026-03-06T10:30:00Z"), To: at("2026-03-06T10:30:00Z")},
			{Folder: shop, Branch: "", From: at("2026-03-06T11:00:00Z"), To: at("2026-03-06T11:00:00Z")},
		},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the sessions are\n%+v\nwant\n%+v", got, want)
	}
	silent(t, got)
}

func TestOnlyTheSessionsOfClaudeCodeActiveSinceAMomentAreRead(t *testing.T) {
	home := t.TempDir()
	noon := at("2026-03-06T12:00:00Z")
	line := record(t, "user", "/code/shop", "main", "2026-03-01T09:00:00Z") + "\n"
	writeFile(t, noon.Add(-time.Minute), line, home, ".claude", "projects", "-code-shop", "before.jsonl")
	writeFile(t, noon, line, home, ".claude", "projects", "-code-shop", "at.jsonl")
	writeFile(t, noon.Add(time.Minute), line, home, ".claude", "projects", "-code-gears", "after.jsonl")

	ids := func(since time.Time) []string {
		t.Helper()
		got, err := claudeReader{}.Recent(ctx, Options{HomeDir: home, Since: since})
		if err != nil {
			t.Fatalf("Recent: %v", err)
		}
		var ids []string
		for _, session := range got {
			ids = append(ids, session.ID)
		}
		return ids
	}
	if got, want := ids(noon), []string{"after", "at"}; !reflect.DeepEqual(got, want) {
		t.Errorf("since noon: %q, want %q", got, want)
	}
	if got, want := ids(time.Time{}), []string{"after", "at", "before"}; !reflect.DeepEqual(got, want) {
		t.Errorf("since ever: %q, want %q", got, want)
	}
}

// The folder Claude Code is told to keep its files in is the caller's to
// name. A reader does not ask the environment, so that the program that
// reads cannot be pointed at another account by a variable.
func TestTheSessionsOfClaudeCodeAreReadFromTheHomeTheCallerNames(t *testing.T) {
	home, elsewhere := t.TempDir(), t.TempDir()
	line := record(t, "user", "/code/shop", "main", "2026-03-06T09:00:00Z") + "\n"
	writeFile(t, time.Now(), line, home, ".claude", "projects", "-code-shop", "default.jsonl")
	writeFile(t, time.Now(), line, elsewhere, "projects", "-code-shop", "named.jsonl")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(t.TempDir(), "of-the-environment"))

	got, err := claudeReader{}.Recent(ctx, Options{HomeDir: home})
	if err != nil || len(got) != 1 || got[0].ID != "default" {
		t.Errorf("with no home named: %+v, %v, want the session under the home folder", got, err)
	}
	got, err = claudeReader{}.Recent(ctx, Options{HomeDir: home, Homes: &runenv.TranscriptHomes{ClaudeConfigDir: elsewhere, CodexHome: elsewhere}})
	if err != nil || len(got) != 1 || got[0].ID != "named" {
		t.Errorf("with a home named: %+v, %v, want the session under it", got, err)
	}
	if _, err := (claudeReader{}).Recent(ctx, Options{Homes: &runenv.TranscriptHomes{ClaudeConfigDir: "relative", CodexHome: elsewhere}}); err == nil {
		t.Error("a home that is not an absolute path was read")
	}
}
