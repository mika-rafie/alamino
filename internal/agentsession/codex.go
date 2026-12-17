package agentsession

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the driver that reads the index Codex keeps
)

// CodexName is the name Codex goes by.
const CodexName = "codex"

// maxCodexSessions bounds what one look at the index of Codex returns.
const maxCodexSessions = 500

// codexReader finds the sessions of Codex, which keeps an index of them in a
// SQLite file named state_<version>.sqlite in its home: one row per session,
// with the folder it was started in, the branch seen there, and the path of
// the file that holds the session. Only the index is opened, and read-only.
type codexReader struct{}

func (codexReader) Name() string { return CodexName }

func (codexReader) Recent(ctx context.Context, opts Options) ([]Session, error) {
	if err := opts.Homes.ValidateCodex(); err != nil {
		return nil, err
	}
	var codexHome string
	if opts.Homes != nil {
		codexHome = opts.Homes.CodexHome
	} else {
		home, err := homeDir(opts)
		if err != nil {
			return nil, err
		}
		codexHome = filepath.Join(home, ".codex")
	}
	index, err := codexIndex(codexHome)
	if err != nil || index == "" {
		return nil, err
	}

	db, err := sql.Open("sqlite", readOnlyAddress(index))
	if err != nil {
		return nil, fmt.Errorf("open the index of sessions: %w", err)
	}
	defer db.Close()

	columns, err := codexColumns(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("read the index of sessions: %w", err)
	}
	// An index from another version of Codex may not be laid out this way.
	// It then holds no session this reader can describe.
	for _, needed := range []string{"id", "cwd", "created_at", "updated_at"} {
		if !columns[needed] {
			return nil, nil
		}
	}
	optional := func(column string) string {
		if columns[column] {
			return "COALESCE(" + column + ", '')"
		}
		return "''"
	}
	rows, err := db.QueryContext(ctx,
		`SELECT id, cwd, created_at, updated_at, `+optional("rollout_path")+`, `+optional("git_branch")+`
		 FROM threads WHERE updated_at >= ? ORDER BY updated_at DESC, id LIMIT ?`,
		opts.Since.Unix(), maxCodexSessions)
	if err != nil {
		return nil, fmt.Errorf("read the index of sessions: %w", err)
	}
	defer rows.Close()

	var found []Session
	for rows.Next() {
		var (
			id, cwd, file, branch string
			created, updated      int64
		)
		if err := rows.Scan(&id, &cwd, &created, &updated, &file, &branch); err != nil {
			return nil, fmt.Errorf("read the index of sessions: %w", err)
		}
		if id == "" || cwd == "" {
			continue
		}
		if file != "" && !filepath.IsAbs(file) {
			file = filepath.Join(codexHome, file)
		}
		started, last := time.Unix(created, 0).UTC(), time.Unix(updated, 0).UTC()
		found = append(found, Session{
			Agent: CodexName, ID: id, Path: file, StartedAt: started, LastActivity: last,
			Places: []Place{{Folder: cwd, Branch: branchName(branch), From: started, To: last}},
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the index of sessions: %w", err)
	}
	return found, nil
}

// readOnlyAddress is the address of a SQLite file that is only read.
func readOnlyAddress(path string) string {
	options := url.Values{}
	options.Set("mode", "ro")
	options.Set("_pragma", "busy_timeout(2000)")
	return sqliteAddress(path, options)
}

// sqliteAddress is the address of a SQLite file. The path is given as an
// address so that a folder with a question mark in its name is not read as
// options.
func sqliteAddress(path string, options url.Values) string {
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed // C:/Users/... becomes /C:/Users/...
	}
	address := url.URL{Scheme: "file", Path: slashed, RawQuery: options.Encode()}
	return address.String()
}

// codexColumns returns the columns of the table of sessions, or none when
// the index has no such table.
func codexColumns(ctx context.Context, db *sql.DB) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info('threads')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		columns[name] = true
	}
	return columns, rows.Err()
}

// codexIndex returns the index of the newest version in the home of Codex, or
// an empty path when there is none.
func codexIndex(codexHome string) (string, error) {
	entries, err := os.ReadDir(codexHome)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("list the home of Codex: %w", err)
	}
	type candidate struct {
		name    string
		version int
	}
	var candidates []candidate
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, "state_") || !strings.HasSuffix(name, ".sqlite") {
			continue
		}
		version, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "state_"), ".sqlite"))
		if err != nil {
			continue
		}
		candidates = append(candidates, candidate{name, version})
	}
	if len(candidates) == 0 {
		return "", nil
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].version > candidates[j].version })
	return filepath.Join(codexHome, candidates[0].name), nil
}
