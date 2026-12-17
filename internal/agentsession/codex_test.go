package agentsession

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/runenv"
)

// codexIndexFile writes an index of Codex with the statements given.
func codexIndexFile(t *testing.T, file string, statements ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	index, err := sql.Open("sqlite", sqliteAddress(file, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer index.Close()
	for _, statement := range statements {
		if _, err := index.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

const codexTable = `CREATE TABLE threads (
	id TEXT PRIMARY KEY, rollout_path TEXT NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
	cwd TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', first_user_message TEXT NOT NULL DEFAULT '', git_branch TEXT)`

func TestTheSessionsOfCodexAreFoundInItsIndex(t *testing.T) {
	home := t.TempDir()
	codexHome := filepath.Join(home, ".codex")
	shop := filepath.Join(home, "code", "shop")
	elsewhere := filepath.Join(home, "rollouts", "b.jsonl")
	noon := at("2026-03-06T12:00:00Z")
	insert := `INSERT INTO threads (id, rollout_path, created_at, updated_at, cwd, title, first_user_message, git_branch) VALUES `
	codexIndexFile(t, filepath.Join(codexHome, "state_5.sqlite"), codexTable,
		insert+`('a', 'sessions/2026/a.jsonl', `+unix(noon.Add(-time.Hour))+`, `+unix(noon)+`, '`+shop+`', '`+said+`', '`+said+`', 'cart')`,
		insert+`('b', '`+elsewhere+`', `+unix(noon.Add(-3*time.Hour))+`, `+unix(noon.Add(-2*time.Hour))+`, '`+shop+`', '', '', NULL)`,
		insert+`('c', '', `+unix(noon.Add(-9*time.Hour))+`, `+unix(noon.Add(-8*time.Hour))+`, '`+shop+`', '', '', 'HEAD')`,
		insert+`('no-folder', '', 1, `+unix(noon)+`, '', '', '', 'main')`,
	)
	// An older index, and files that are no index, are left alone.
	codexIndexFile(t, filepath.Join(codexHome, "state_4.sqlite"), codexTable,
		insert+`('old', '', 1, `+unix(noon)+`, '`+shop+`', '', '', 'main')`)
	writeFile(t, noon, "x", codexHome, "state_latest.sqlite")
	writeFile(t, noon, "x", codexHome, "logs_2.sqlite")

	got, err := codexReader{}.Recent(ctx, Options{HomeDir: home})
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	session := func(id, file, branch string, from, to time.Time) Session {
		return Session{
			Agent: "codex", ID: id, Path: file, StartedAt: from, LastActivity: to,
			Places: []Place{{Folder: shop, Branch: branch, From: from, To: to}},
		}
	}
	want := []Session{
		session("a", filepath.Join(codexHome, "sessions/2026/a.jsonl"), "cart", noon.Add(-time.Hour), noon),
		session("b", elsewhere, "", noon.Add(-3*time.Hour), noon.Add(-2*time.Hour)),
		session("c", "", "", noon.Add(-9*time.Hour), noon.Add(-8*time.Hour)),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the sessions are\n%+v\nwant\n%+v", got, want)
	}
	silent(t, got)

	recent, err := codexReader{}.Recent(ctx, Options{HomeDir: home, Since: noon.Add(-2 * time.Hour)})
	if err != nil || len(recent) != 2 || recent[0].ID != "a" || recent[1].ID != "b" {
		t.Errorf("since two hours before noon: %+v, %v, want a and b", recent, err)
	}

	// The home the caller names is the one read, whatever it is named with:
	// characters an address reads as its own are part of the name here.
	name := "codex #1 at 100%41"
	if runtime.GOOS != "windows" {
		// Windows allows no question mark in a name.
		name += " or ?"
	}
	named := filepath.Join(t.TempDir(), name)
	codexIndexFile(t, filepath.Join(named, "state_7.sqlite"), codexTable,
		insert+`('named', '', 1, 2, '`+shop+`', '', '', 'main')`)
	got, err = codexReader{}.Recent(ctx, Options{HomeDir: home, Homes: &runenv.TranscriptHomes{ClaudeConfigDir: named, CodexHome: named}})
	if err != nil || len(got) != 1 || got[0].ID != "named" {
		t.Errorf("with a home named: %+v, %v, want the session of its index", got, err)
	}
}

// unix is a moment as Codex writes one in its index.
func unix(moment time.Time) string {
	return strconv.FormatInt(moment.Unix(), 10)
}

// Codex changes the layout of its index from one version to the next. An
// index this reader cannot describe holds no session, and is no error.
func TestAnIndexOfCodexLaidOutAnotherWayHoldsNoSessionOrNoBranch(t *testing.T) {
	shop := "/code/shop"
	for name, tc := range map[string]struct {
		statements []string
		want       []string
	}{
		"no branch and no file": {
			[]string{
				`CREATE TABLE threads (id TEXT, cwd TEXT, created_at INTEGER, updated_at INTEGER)`,
				`INSERT INTO threads VALUES ('plain', '` + shop + `', 1, 2)`,
			},
			[]string{"plain in /code/shop on  kept in "},
		},
		"no folder":      {[]string{`CREATE TABLE threads (id TEXT, created_at INTEGER, updated_at INTEGER)`}, nil},
		"no such table":  {[]string{`CREATE TABLE sessions (id TEXT)`}, nil},
		"an empty index": {nil, nil},
	} {
		home := t.TempDir()
		codexIndexFile(t, filepath.Join(home, ".codex", "state_9.sqlite"), append([]string{`PRAGMA user_version = 9`}, tc.statements...)...)
		got, err := codexReader{}.Recent(ctx, Options{HomeDir: home})
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		var described []string
		for _, session := range got {
			described = append(described, session.ID+" in "+session.Places[0].Folder+" on "+session.Places[0].Branch+" kept in "+session.Path)
		}
		if !reflect.DeepEqual(described, tc.want) {
			t.Errorf("%s: the sessions are %q, want %q", name, described, tc.want)
		}
	}
}

func TestAHomeOfCodexThatIsNoIndexIsAnError(t *testing.T) {
	home := t.TempDir()
	index := writeFile(t, time.Now(), "this is no database, however it is named", home, ".codex", "state_5.sqlite")
	// The problem names the file, so that a person knows which one it is.
	if got, err := (codexReader{}).Recent(ctx, Options{HomeDir: home}); err == nil || !strings.Contains(err.Error(), index) {
		t.Errorf("an index that is no database was read as %+v, %v, want a problem that names %s", got, err, index)
	}
	if _, err := (codexReader{}).Recent(ctx, Options{Homes: &runenv.TranscriptHomes{ClaudeConfigDir: home, CodexHome: "relative"}}); err == nil {
		t.Error("a home that is not an absolute path was read")
	}
}
