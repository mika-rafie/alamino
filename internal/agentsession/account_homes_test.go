package agentsession

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/runenv"
)

// Every transcript and SQLite row is invented, including the competing account.
func writeAccountTranscript(t *testing.T, backend, root, repo, text string) {
	t.Helper()
	if backend == "claude" {
		dir := filepath.Join(root, "projects", claudeProjectDirName(repo))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		line := `{"type":"user","cwd":` + jsonString(t, repo) + `,"timestamp":"2026-04-18T02:15:37Z","uuid":"same-message","message":{"role":"user","content":` + jsonString(t, text) + `}}`
		if err := os.WriteFile(filepath.Join(dir, "same-session.jsonl"), []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Join(root, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	rollout := `{"type":"event_msg","payload":{"type":"user_message","message":` + jsonString(t, text) + `}}`
	if err := os.WriteFile(filepath.Join(root, "sessions", "same-session.jsonl"), []byte(rollout+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := sql.Open("sqlite", filepath.Join(root, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`CREATE TABLE threads (id TEXT PRIMARY KEY, cwd TEXT, created_at INTEGER, updated_at INTEGER, rollout_path TEXT)`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	if _, err := d.Exec(`INSERT INTO threads VALUES (?, ?, ?, ?, ?)`, "same-session", repo, now, now, filepath.Join("sessions", "same-session.jsonl")); err != nil {
		t.Fatal(err)
	}
}

// firstMessage discovers the sessions of one account and returns the text of
// the first message of the first one, so a test can tell the accounts apart.
func firstMessage(t *testing.T, reader Reader, opts DiscoverOpts) (string, int, error) {
	t.Helper()
	sessions, err := reader.Discover(context.Background(), opts)
	if err != nil || len(sessions) == 0 {
		return "", len(sessions), err
	}
	if err := reader.Load(context.Background(), sessions[0]); err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(sessions[0].Messages) == 0 {
		t.Fatalf("session %q has no messages", sessions[0].SessionID)
	}
	return sessions[0].Messages[0].Text, len(sessions), nil
}

func TestReadersUseTheSelectedAccountHome(t *testing.T) {
	for _, backend := range []string{"claude", "codex"} {
		t.Run(backend, func(t *testing.T) {
			home, repo := t.TempDir(), t.TempDir()
			defaultRoot := filepath.Join(home, "."+backend)
			selectedRoot := filepath.Join(t.TempDir(), "selected account with spaces")
			processRoot := filepath.Join(t.TempDir(), "process account")
			writeAccountTranscript(t, backend, defaultRoot, repo, "default account: edit internal/foo.go")
			writeAccountTranscript(t, backend, selectedRoot, repo, "selected account: edit internal/foo.go")
			writeAccountTranscript(t, backend, processRoot, repo, "process account: edit internal/foo.go")
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			// The process environment never selects the account: only the
			// caller's TranscriptHomes does.
			t.Setenv("CLAUDE_CONFIG_DIR", processRoot)
			t.Setenv("CODEX_HOME", processRoot)
			reader := NewClaudeReader()
			if backend == "codex" {
				reader = NewCodexReader()
			}
			opts := func(root string) DiscoverOpts {
				o := DiscoverOpts{
					HomeDir: home, OriginCWD: repo,
					WindowStart: time.Now().Add(-time.Hour), WindowEnd: time.Now().Add(time.Hour),
				}
				if root != "" {
					o.TranscriptHomes = &runenv.TranscriptHomes{ClaudeConfigDir: root, CodexHome: root}
				}
				return o
			}
			for _, tc := range []struct{ root, want string }{
				{"", "default account"}, {selectedRoot, "selected account"}, {processRoot, "process account"}, {selectedRoot, "selected account"},
			} {
				got, _, err := firstMessage(t, reader, opts(tc.root))
				if err != nil || !strings.HasPrefix(got, tc.want+":") {
					t.Errorf("root %q: got %q, err %v, want %s", tc.root, got, err, tc.want)
				}
			}
			for _, root := range []string{"", ".codex-work", "~/account", "invalid\x00account"} {
				homes := &runenv.TranscriptHomes{ClaudeConfigDir: root, CodexHome: root}
				sessions, err := reader.Discover(context.Background(), DiscoverOpts{HomeDir: home, OriginCWD: repo, TranscriptHomes: homes})
				if len(sessions) != 0 || err == nil || !strings.Contains(err.Error(), "transcript home must be an absolute path") {
					t.Errorf("invalid home %q: sessions %+v, error %v, want no sessions and diagnostic", root, sessions, err)
				}
			}
			if _, n, _ := firstMessage(t, reader, opts(filepath.Join(t.TempDir(), "missing"))); n != 0 {
				t.Errorf("missing selected home: got %d sessions, want none", n)
			}
			if runtime.GOOS != "windows" {
				locked := filepath.Join(t.TempDir(), "unreadable")
				writeAccountTranscript(t, backend, locked, repo, "unreadable account: edit internal/foo.go")
				if err := os.Chmod(locked, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
				if _, err := os.ReadDir(locked); err == nil {
					t.Fatal("unreadable-home proof requires an unprivileged test user")
				}
				if _, n, _ := firstMessage(t, reader, opts(locked)); n != 0 {
					t.Errorf("unreadable selected home: got %d sessions, want none", n)
				}
			}
		})
	}
}
