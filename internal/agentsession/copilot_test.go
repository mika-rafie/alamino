package agentsession

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func copilotStart(t *testing.T, cwd, branch, clock string) string {
	t.Helper()
	written, err := json.Marshal(map[string]any{
		"type": "session.start",
		"data": map[string]any{
			"sessionId": "s1", "startTime": clock, "selectedModel": "a-model",
			"context": map[string]any{"cwd": cwd, "branch": branch, "gitRoot": cwd, "repository": "acme/shop"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(written)
}

func TestASessionOfCopilotIsFoundWithWhereItWasStarted(t *testing.T) {
	home := t.TempDir()
	shop := filepath.Join(home, "code", "shop")
	changed := at("2026-03-06T12:00:00Z")
	turn := `{"type":"user.message","data":{"content":"` + said + `","context":{"cwd":"/somewhere/else","branch":"other"}}}`
	file := writeFile(t, changed, strings.Join([]string{
		`{"type":"session.info","data":{"message":"` + said + `"}}`,
		copilotStart(t, shop, "cart", "2026-03-06T09:00:00.5Z"),
		turn,
		// A second start does not move the session.
		copilotStart(t, "/somewhere/else", "other", "2026-03-06T10:00:00Z"),
	}, "\n")+"\n", home, ".copilot", "session-state", "0a1b", "events.jsonl")
	// A folder with no start, and one with no events, are not sessions.
	writeFile(t, changed, turn+"\n", home, ".copilot", "session-state", "no-start", "events.jsonl")
	writeFile(t, changed, said, home, ".copilot", "session-state", "no-events", "plan.md")
	writeFile(t, changed, said, home, ".copilot", "session-state", "stray.lock")
	// No branch, as in a folder that is on none.
	headless := writeFile(t, changed.Add(time.Hour), copilotStart(t, shop, "HEAD", "")+"\n", home, ".copilot", "session-state", "9z", "events.jsonl")

	got, err := copilotReader{}.Recent(ctx, Options{HomeDir: home})
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	started := at("2026-03-06T09:00:00.5Z")
	want := []Session{
		{
			Agent: "copilot", ID: "0a1b", Path: file, StartedAt: started, LastActivity: changed,
			Places: []Place{{Folder: shop, Branch: "cart", From: started, To: changed}},
		},
		{
			Agent: "copilot", ID: "9z", Path: headless, LastActivity: changed.Add(time.Hour),
			Places: []Place{{Folder: shop, To: changed.Add(time.Hour)}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the sessions are\n%+v\nwant\n%+v", got, want)
	}
	silent(t, got)

	recent, err := copilotReader{}.Recent(ctx, Options{HomeDir: home, Since: changed.Add(time.Minute)})
	if err != nil || len(recent) != 1 || recent[0].ID != "9z" {
		t.Errorf("since a minute past noon: %+v, %v, want the later session only", recent, err)
	}
}
