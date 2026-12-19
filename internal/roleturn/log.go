package roleturn

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mika-rafie/alamino/internal/agent"
	"github.com/mika-rafie/alamino/internal/logstore"
)

// logPolicy bounds the live log of one run. A run that prints more keeps
// its latest output and one older file.
var logPolicy = logstore.Policy{MaxBytes: 8 << 20, Backups: 1}

// turnLog is the live log of a run: what the agent printed as it worked,
// between lines of the runner's own, which start with "[alamino]". It is
// readable by its owner only, and it is the one place the agent's output
// goes.
type turnLog struct {
	mu      sync.Mutex
	w       *logstore.RotatingWriter
	midLine bool
}

func openLog(path string) (*turnLog, error) {
	w, err := logstore.Open(path, logPolicy)
	if err != nil {
		return nil, err
	}
	return &turnLog{w: w}, nil
}

func (l *turnLog) Close() error { return l.w.Close() }

// Chunk writes what the agent printed, as it came.
func (l *turnLog) Chunk(text string) {
	if text == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.w.Write([]byte(text))
	l.midLine = !strings.HasSuffix(text, "\n")
}

// Event writes a line of the runner's own, on a line of its own.
func (l *turnLog) Event(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var b strings.Builder
	if l.midLine {
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "[alamino] %s ", time.Now().Format(time.RFC3339))
	fmt.Fprintf(&b, format, args...)
	b.WriteByte('\n')
	_, _ = l.w.Write([]byte(b.String()))
	l.midLine = false
}

// Begin writes what the call runs.
func (l *turnLog) Begin(req Request, c call) {
	a := req.Agent
	model, effort := a.Model, string(a.Effort)
	if model == "" {
		model = "the agent's own"
	}
	if effort == "" {
		effort = "the agent's own"
	}
	l.Event("turn %s: %s, model %s, effort %s, %s, at most %s", req.ID, a.Name, model, effort, c.reason, req.MaxWallTime)
}

// Lifecycle writes what the adapter tells of the agent's process: its start,
// its exit, a retry or a fallback.
func (l *turnLog) Lifecycle(e agent.LifecycleEvent) {
	if e.Message != "" {
		l.Event("%s", e.Message)
		return
	}
	l.Event("%s: %s", e.Agent, e.Phase)
}

// End writes how the call ended.
func (l *turnLog) End(out Outcome) {
	var b strings.Builder
	b.WriteString(string(out.Kind))
	if out.Reason != "" {
		b.WriteString(": " + out.Reason)
	}
	if out.Question != "" {
		b.WriteString(", with a question")
	}
	if out.TokensReported {
		fmt.Fprintf(&b, ", tokens in %d out %d", out.Tokens.InputTokens, out.Tokens.OutputTokens)
	}
	fmt.Fprintf(&b, ", wall time %s", out.WallTime.Round(time.Millisecond))
	l.Event("%s", b.String())
}
