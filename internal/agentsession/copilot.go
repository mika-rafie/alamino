package agentsession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// CopilotName is the name GitHub Copilot goes by.
const CopilotName = "copilot"

// copilotReader finds the sessions of the GitHub Copilot command, which keeps
// each one in a folder of its own under ~/.copilot/session-state, as a file
// of events named events.jsonl. The event that starts a session says where it
// was started and on which branch.
type copilotReader struct{}

func (copilotReader) Name() string { return CopilotName }

func (copilotReader) Recent(ctx context.Context, opts Options) ([]Session, error) {
	home, err := homeDir(opts)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(home, ".copilot", "session-state")
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("list the sessions: %w", err)
	}

	var found []Session
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() {
			continue
		}
		file := filepath.Join(root, entry.Name(), "events.jsonl")
		info, err := os.Stat(file)
		if err != nil || !info.Mode().IsRegular() || info.ModTime().Before(opts.Since) {
			continue
		}
		session := Session{Agent: CopilotName, ID: entry.Name(), Path: file, LastActivity: info.ModTime().UTC()}
		if err := readCopilot(ctx, &session); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		if len(session.Places) > 0 {
			found = append(found, session)
		}
	}
	return found, nil
}

// readCopilot fills in what the event that starts a session says. Only the
// type of an event and the context of that one event are read, and the
// reading stops there.
func readCopilot(ctx context.Context, session *Session) error {
	return eachLine(ctx, session.Path, func(line []byte) bool {
		var event struct {
			Type string `json:"type"`
			Data struct {
				StartTime string `json:"startTime"`
				Context   struct {
					CWD    string `json:"cwd"`
					Branch string `json:"branch"`
				} `json:"context"`
			} `json:"data"`
		}
		if err := json.Unmarshal(line, &event); err != nil || event.Type != "session.start" || event.Data.Context.CWD == "" {
			return true
		}
		session.StartedAt = parseTime(event.Data.StartTime)
		session.Places = []Place{{
			Folder: event.Data.Context.CWD, Branch: branchName(event.Data.Context.Branch),
			From: session.StartedAt, To: session.LastActivity,
		}}
		return false
	})
}
