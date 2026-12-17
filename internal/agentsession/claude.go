package agentsession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ClaudeName is the name Claude Code goes by.
const ClaudeName = "claude"

// claudeReader finds the sessions of Claude Code, which keeps each one in a
// file of lines under projects/ in its configuration folder: one folder per
// place a session was started in, one .jsonl file per session.
type claudeReader struct{}

func (claudeReader) Name() string { return ClaudeName }

func (claudeReader) Recent(ctx context.Context, opts Options) ([]Session, error) {
	if err := opts.Homes.ValidateClaude(); err != nil {
		return nil, err
	}
	var configDir string
	if opts.Homes != nil {
		configDir = opts.Homes.ClaudeConfigDir
	} else {
		home, err := homeDir(opts)
		if err != nil {
			return nil, err
		}
		configDir = filepath.Join(home, ".claude")
	}
	root := filepath.Join(configDir, "projects")
	places, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("list the sessions: %w", err)
	}

	var found []Session
	for _, place := range places {
		if !place.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, place.Name()))
		if err != nil {
			continue
		}
		for _, file := range files {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if file.IsDir() || !strings.HasSuffix(file.Name(), ".jsonl") {
				continue
			}
			info, err := file.Info()
			if err != nil || !info.Mode().IsRegular() || info.ModTime().Before(opts.Since) {
				continue
			}
			session := Session{
				Agent:        ClaudeName,
				ID:           strings.TrimSuffix(file.Name(), ".jsonl"),
				Path:         filepath.Join(root, place.Name(), file.Name()),
				LastActivity: info.ModTime().UTC(),
			}
			if err := readClaude(ctx, &session); err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				continue
			}
			if len(session.Places) > 0 {
				found = append(found, session)
			}
		}
	}
	return found, nil
}

// readClaude fills in what the records of a session file say about the
// session. Every record carries the folder the agent was in and the branch
// of the place it was started in, and both change while a session lasts: one
// that was started above a repository still worked inside it, and one
// session can see several branches.
//
// Only three fields of a record are read. The decoder passes over the rest,
// the message with them, and keeps none of it.
func readClaude(ctx context.Context, session *Session) error {
	type key struct{ folder, branch string }
	at := map[key]int{}
	return eachLine(ctx, session.Path, func(line []byte) bool {
		var record struct {
			CWD       string `json:"cwd"`
			GitBranch string `json:"gitBranch"`
			Timestamp string `json:"timestamp"`
		}
		if err := json.Unmarshal(line, &record); err != nil {
			return true
		}
		moment := parseTime(record.Timestamp)
		if session.StartedAt.IsZero() {
			session.StartedAt = moment
		}
		if record.CWD == "" {
			return true
		}
		place := key{record.CWD, branchName(record.GitBranch)}
		i, seen := at[place]
		if !seen {
			i = len(session.Places)
			at[place] = i
			session.Places = append(session.Places, Place{Folder: place.folder, Branch: place.branch, From: moment})
		}
		if !moment.IsZero() {
			if session.Places[i].From.IsZero() {
				session.Places[i].From = moment
			}
			session.Places[i].To = moment
		}
		return true
	})
}
