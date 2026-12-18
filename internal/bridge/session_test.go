package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/core"
)

// The window captures the sessions as the command does, and lists what was
// stored as the command lists it, because both call the same functions.
func TestTheWindowCapturesAndListsTheSessionsTheCommandDoes(t *testing.T) {
	agents := useHome(t)
	checkout := shopCheckout(t)
	command(t, "project", "add", checkout)
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()

	none, err := service.Sessions(ctx, "", false)
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	sameAsPrinted(t, "no session", none, command(t, "session", "list", "--json"))
	if text, _ := json.Marshal(none); string(text) != `{"sessions":[],"more":0}` {
		t.Errorf("no session is written as %s, want an empty list the window can loop over", text)
	}

	file := claudeSessionNamed(t, agents, "0a1b", checkout, "cart", time.Hour)
	claudeSessionNamed(t, agents, "2c3d", t.TempDir(), "main", time.Hour)
	captured, err := service.CaptureSessions(ctx)
	if err != nil {
		t.Fatalf("CaptureSessions: %v", err)
	}
	if captured.Found != 2 || captured.Kept != 1 || captured.New != 1 || captured.Problems == nil || len(captured.Problems) != 0 {
		t.Errorf("the capture is %+v, want two sessions found, one kept and new, and an empty list of problems", captured)
	}
	if ago := time.Since(captured.Since); ago < core.SessionWindow || ago > core.SessionWindow+time.Minute {
		t.Errorf("the capture looked back %s, want the %s the command looks back", ago, core.SessionWindow)
	}

	// The command then finds nothing new, and neither does the window.
	var again core.Capture
	if err := json.Unmarshal([]byte(command(t, "session", "capture", "--json")), &again); err != nil {
		t.Fatal(err)
	}
	if again.New != 0 {
		t.Errorf("the command stored %d sessions the window had stored", again.New)
	}
	if again, err := service.CaptureSessions(ctx); err != nil || again.New != 0 || again.Kept != 1 {
		t.Errorf("a second capture of the window is %+v, %v, want the one session kept and none new", again, err)
	}

	listed, err := service.Sessions(ctx, "", false)
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	sameAsPrinted(t, "the sessions", listed, command(t, "session", "list", "--json"))
	if len(listed.Sessions) != 1 || listed.Sessions[0].Branch != "cart" || listed.Sessions[0].File != file {
		t.Fatalf("the window lists %+v, want the session on cart", listed)
	}
	ofShop, err := service.Sessions(ctx, "shop", true)
	if err != nil {
		t.Fatalf("Sessions(shop): %v", err)
	}
	sameAsPrinted(t, "the sessions of shop", ofShop, command(t, "session", "list", "--project", "shop", "--all", "--json"))
	if _, err := service.Sessions(ctx, "blog", false); !errors.Is(err, core.ErrNoSuchProject) {
		t.Errorf("Sessions of a project that does not exist returned %v", err)
	}

	// Nothing of what was said reaches the window.
	for what, answer := range map[string]any{"the capture": captured, "the list": listed} {
		text, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(text), said) {
			t.Errorf("%s holds what was said in the session:\n%s", what, text)
		}
	}
}

// The window lists as many sessions as the command prints, and every one
// when it asks for all.
func TestTheWindowListsTheOlderSessionsOnlyWhenAskedForAll(t *testing.T) {
	agents := useHome(t)
	checkout := shopCheckout(t)
	command(t, "project", "add", checkout)
	for i := range core.SessionsListed + 2 {
		claudeSessionNamed(t, agents, fmt.Sprintf("s%02d", i), checkout, fmt.Sprintf("branch-%02d", i), time.Duration(i+1)*time.Minute)
	}
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()
	if _, err := service.CaptureSessions(ctx); err != nil {
		t.Fatal(err)
	}

	some, err := service.Sessions(ctx, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(some.Sessions) != core.SessionsListed || some.More != 2 {
		t.Errorf("the window lists %d sessions and %d more, want %d and 2", len(some.Sessions), some.More, core.SessionsListed)
	}
	sameAsPrinted(t, "the last sessions", some, command(t, "session", "list", "--json"))

	all, err := service.Sessions(ctx, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Sessions) != core.SessionsListed+2 || all.More != 0 {
		t.Errorf("asked for all, the window lists %d sessions and %d more", len(all.Sessions), all.More)
	}
	sameAsPrinted(t, "every session", all, command(t, "session", "list", "--all", "--json"))
}

// An agent whose sessions cannot be read is a problem the capture tells of,
// and not an error, so the sessions of the others are still stored.
func TestTheWindowIsToldOfAnAgentThatCannotBeRead(t *testing.T) {
	agents := useHome(t)
	checkout := shopCheckout(t)
	command(t, "project", "add", checkout)
	claudeSessionNamed(t, agents, "0a1b", checkout, "cart", time.Hour)
	// The index Codex keeps its sessions in, which is no database here.
	index := filepath.Join(agents, ".codex", "state_5.sqlite")
	if err := os.MkdirAll(filepath.Dir(index), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(index, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()

	captured, err := service.CaptureSessions(ctx)
	if err != nil {
		t.Fatalf("CaptureSessions: %v, want the problem in its answer", err)
	}
	if len(captured.Problems) != 1 || captured.Problems[0].Agent != "codex" || !strings.Contains(captured.Problems[0].Problem, "state_5.sqlite") {
		t.Errorf("the problems of the capture are %+v, want one that says why codex was not read", captured.Problems)
	}
	if captured.New != 1 {
		t.Errorf("the capture stored %d sessions, want the one of claude", captured.New)
	}
}
