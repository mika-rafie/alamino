// Package agentsession finds the sessions that coding agents (Claude Code,
// Codex and GitHub Copilot) ran on this machine, from the files the agents
// keep of them.
//
// It reads what a session says about itself and nothing of what was said in
// it: which agent, in which folders, on which branch, from when to when, and
// where its file is. No function of this package returns a turn of a
// session, and a Session has no field to hold one.
//
// The package opens files and runs nothing. Which project a folder belongs to
// is the caller's question.
package agentsession

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"sort"
	"time"

	"github.com/mika-rafie/alamino/internal/runenv"
)

// Session is one session of one agent.
type Session struct {
	// Agent is the name of the reader that found it, such as "claude".
	Agent string
	// ID is the name the agent gives the session.
	ID string
	// Path is the file the agent keeps the session in. It is a pointer for a
	// person to follow, and may be empty when the agent recorded none.
	Path string
	// Places is where the session worked, in the order it first got there.
	// The first one holds the folder the session was started in.
	Places []Place
	// StartedAt is zero when the agent recorded no start.
	StartedAt    time.Time
	LastActivity time.Time
}

// Place is a folder a session worked in and the branch the agent recorded
// while it was there.
type Place struct {
	Folder string
	// Branch is the branch of the repository the session was started in, or
	// empty when the agent recorded none. An agent records the branch of the
	// place it was started in, wherever it goes afterwards, so for a folder
	// of another repository the branch says nothing about that folder.
	Branch string
	// From and To are the first and the last moment the agent recorded this
	// folder with this branch. They are zero when it recorded no moment.
	From, To time.Time
}

// Options says where to look and how far back.
type Options struct {
	// Homes is where the agents keep their files. Nil means the default
	// places under the home folder. A reader never asks the environment.
	Homes *runenv.TranscriptHomes
	// HomeDir stands in for the home folder of the person. Empty means the
	// one the system gives.
	HomeDir string
	// Since is the earliest last activity of a session that is returned.
	// Zero means every session.
	Since time.Time
}

// Reader finds the sessions of one agent.
type Reader interface {
	// Name is the name of the agent, as stored and as printed.
	Name() string
	// Recent returns the sessions that were active since opts.Since. An agent
	// that is not installed has none, which is not an error.
	Recent(ctx context.Context, opts Options) ([]Session, error)
}

// Readers returns a reader for every agent this package knows.
func Readers() []Reader {
	return []Reader{claudeReader{}, codexReader{}, copilotReader{}}
}

// Problem is why the sessions of one agent could not be read.
type Problem struct {
	// Agent is the name of the reader.
	Agent string
	Err   error
}

// Recent returns the sessions every reader finds, the last active first. One
// agent whose files cannot be read does not hide the sessions of the others:
// its problem is returned next to what the others found. The error is for a
// caller that stopped waiting.
func Recent(ctx context.Context, readers []Reader, opts Options) (all []Session, problems []Problem, err error) {
	for _, reader := range readers {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		found, err := reader.Recent(ctx, opts)
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			problems = append(problems, Problem{Agent: reader.Name(), Err: err})
		}
		all = append(all, found...)
	}
	sort.SliceStable(all, func(i, j int) bool {
		if !all[i].LastActivity.Equal(all[j].LastActivity) {
			return all[i].LastActivity.After(all[j].LastActivity)
		}
		if all[i].Agent != all[j].Agent {
			return all[i].Agent < all[j].Agent
		}
		return all[i].ID < all[j].ID
	})
	return all, problems, nil
}

func homeDir(opts Options) (string, error) {
	if opts.HomeDir != "" {
		return opts.HomeDir, nil
	}
	return os.UserHomeDir()
}

// maxLine is the longest line of a session file that is looked at. A longer
// one is passed over, so that one runaway record cannot take the memory of
// the program. It is a variable for the tests only.
var maxLine = 64 << 20

// eachLine calls visit with every line of a file that is not longer than
// maxLine, without its line break, until visit says it has seen enough. The
// line is only valid during the call.
func eachLine(ctx context.Context, path string, visit func(line []byte) (more bool)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	reader := bufio.NewReaderSize(file, 256<<10)
	var long []byte
	for n := 0; ; n++ {
		if n%256 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		chunk, err := reader.ReadSlice('\n')
		switch {
		case err == nil || errors.Is(err, io.EOF):
			line := chunk
			if long != nil {
				line = append(long, chunk...)
				long = nil
			}
			if len(line) <= maxLine {
				if line = trimLineBreak(line); len(line) > 0 && !visit(line) {
					return nil
				}
			}
			if err != nil {
				return nil
			}
		case errors.Is(err, bufio.ErrBufferFull):
			// The line is longer than the buffer: keep what was read and go
			// on, unless it has outgrown what a line may be.
			if long = append(long, chunk...); len(long) > maxLine {
				long = nil
				if err := skipLine(reader); err != nil {
					if errors.Is(err, io.EOF) {
						return nil
					}
					return err
				}
			}
		default:
			return err
		}
	}
}

// skipLine reads to the end of the line the reader is in.
func skipLine(reader *bufio.Reader) error {
	for {
		_, err := reader.ReadSlice('\n')
		if !errors.Is(err, bufio.ErrBufferFull) {
			return err
		}
	}
}

func trimLineBreak(line []byte) []byte {
	for len(line) > 0 && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r') {
		line = line[:len(line)-1]
	}
	return line
}

// parseTime reads a moment the way the agents write one.
func parseTime(text string) time.Time {
	if text == "" {
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}
	}
	return at.UTC()
}

// branchName is a branch as an agent recorded it, or empty when what it
// recorded names no branch: nothing, or the HEAD of a folder that is on no
// branch or in no repository.
func branchName(recorded string) string {
	if recorded == "HEAD" {
		return ""
	}
	return recorded
}
