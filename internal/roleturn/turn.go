package roleturn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/agent"
	"github.com/mika-rafie/alamino/internal/agentcfg"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/procreap"
	"github.com/mika-rafie/alamino/internal/runenv"
)

// QuestionFileEnv names, in the environment of the agent and of every
// command it runs, the file in which the run leaves a question for the
// person. A helper command the agent calls writes the question there, and
// the run then ends as Asked.
const QuestionFileEnv = "ALAMINO_QUESTION_FILE"

// maxQuestionBytes bounds the question a run hands on. A longer one is cut.
const maxQuestionBytes = 64 << 10

// Request is one call of the runner: a role's agent, the prompt to send, and
// where and how long it may run.
type Request struct {
	// ID names the turn: its live log and its question file are named after
	// it. The caller keeps it with its record of the run. A second call of
	// the same run, the audit step or the answer to a question, may give
	// the same ID once the first call returned, and its log writes on.
	ID string
	// Worktree is the card's worktree, under the home's cards folder. The
	// agent runs there, and nothing else of the program may run there until
	// Run returns, because the run ends by stopping every process left in
	// it.
	Worktree string
	// Agent is the role's agent and its settings.
	Agent Agent
	// Prompt is what the agent is sent, on standard input or as an
	// argument as its adapter does, never through a shell. The caller
	// assembles it.
	Prompt string
	// PathDirs are the folders put first on the PATH of the agent and of
	// every command it runs, in their order: the helper commands, and the
	// commands of the quality tools. At least one is given.
	PathDirs []string
	// Env are more variables for the agent and its commands, for the helper
	// commands to read. PATH and QuestionFileEnv are the runner's own.
	Env map[string]string
	// MaxWallTime is how long the agent may run. A run that passes it is
	// stopped and ends TimedOut. DefaultMaxWallTime when it is not above
	// zero.
	MaxWallTime time.Duration
	// Resume continues a session of an earlier call. Nil starts a new
	// session.
	Resume *Resume
	// OnState is told when the turn is queued, with its reason, when it
	// starts running, and as its agent prints. It is called from the
	// goroutine of Run and must not block.
	OnState func(Turn)
}

// Resume is a call that continues an earlier one of the same run: the audit
// step, or the answer to a question.
type Resume struct {
	// SessionID is the session the earlier call reported. Empty starts a
	// new run with FreshPrompt, which is how a retry starts over.
	SessionID string
	// SessionTokens is what the earlier call reported as SessionTokens, so
	// this call can tell its own tokens apart from the session's.
	SessionTokens agent.TokenUsage
	// FreshPrompt is the prompt of a new run, sent in the place of
	// Request.Prompt when the agent cannot resume a session or no session
	// is known: the framing with the inbound item, and for an answer the
	// question and the answer.
	FreshPrompt string
}

// Kind is how a turn ended.
type Kind string

const (
	// Ended is a run whose agent finished its turn.
	Ended Kind = "ended"
	// Asked is a run whose agent finished its turn with a question for the
	// person, left in the file QuestionFileEnv names.
	Asked Kind = "asked"
	// Failed is a run that could not start, or whose agent ended with an
	// error.
	Failed Kind = "failed"
	// TimedOut is a run stopped because it passed its maximum wall time. It
	// is a failure.
	TimedOut Kind = "timed-out"
	// Stopped is a run stopped by its caller, queued or running.
	Stopped Kind = "stopped"
)

// IsFailure reports whether a run of this kind failed, which a timed out run
// did.
func (k Kind) IsFailure() bool { return k == Failed || k == TimedOut }

// Outcome is how a turn ended. It holds nothing the agent said but the
// question it asked: what the agent printed is in the live log only.
type Outcome struct {
	Kind Kind
	// Reason says why a run failed, timed out or was stopped, in the
	// runner's words.
	Reason string
	// Question is the question the agent left, as text from outside: shown
	// as text and never as markup.
	Question string
	// SessionID is the session to resume this run in, empty when the agent
	// reported none.
	SessionID string
	// Resumed is a call that continued the session it was given.
	Resumed bool
	// Fresh is a call given a session to resume that started a new run
	// with Resume.FreshPrompt, because the agent cannot resume or no
	// session was known.
	Fresh bool
	// Tokens is what this call spent, and SessionTokens what the session
	// spent so far, this call with it. TokensReported is false when the
	// agent reported none, which means unknown and not zero.
	Tokens         agent.TokenUsage
	SessionTokens  agent.TokenUsage
	TokensReported bool
	// Queued is how long the turn waited for a slot, and WallTime how long
	// its agent ran.
	Queued   time.Duration
	WallTime time.Duration
	// Log is the live log of the run.
	Log string
}

var (
	turnID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	envKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// errWallTime is the cause a run's context ends with when it passes its
// maximum wall time.
var errWallTime = errors.New("the run passed its maximum wall time")

// Run runs one turn of a role and returns how it ended. It waits for a slot
// when the most role runs at one time are going on, and it ends as Stopped
// when ctx ends, queued or running. Before it returns, every process the run
// left in the worktree is stopped.
//
// An error means the request was wrong or the home could not be written,
// and no agent ran. A run that could not start for a reason the person can
// fix, such as an agent program that is not installed, is an Outcome of kind
// Failed.
func (r *Runner) Run(ctx context.Context, req Request) (Outcome, error) {
	if err := r.check(&req); err != nil {
		return Outcome{}, err
	}
	t, err := r.claim(req)
	if err != nil {
		return Outcome{}, err
	}
	queuedAt := time.Now()
	if err := r.acquire(ctx, t); err != nil {
		r.release(t, false)
		return Outcome{Kind: Stopped, Reason: "the run was stopped before it started", Queued: time.Since(queuedAt)}, nil
	}
	defer r.release(t, true)
	queued := time.Since(queuedAt)
	out, err := r.run(ctx, req, t)
	out.Queued = queued
	return out, err
}

// check refuses a request the runner cannot run, and fills its defaults.
func (r *Runner) check(req *Request) error {
	switch {
	case !turnID.MatchString(req.ID):
		return fmt.Errorf("roleturn: %q cannot name a turn", req.ID)
	case req.Worktree == "" || !filepath.IsAbs(req.Worktree):
		return fmt.Errorf("roleturn: the worktree %q is not an absolute path", req.Worktree)
	case !paths.Contains(r.home.CardsDir(), req.Worktree) || paths.Canonical(req.Worktree) == paths.Canonical(r.home.CardsDir()):
		return fmt.Errorf("roleturn: the worktree %s is not a card's worktree under %s", req.Worktree, r.home.CardsDir())
	case len(req.PathDirs) == 0:
		return errors.New("roleturn: no folder is given to put first on the PATH")
	case req.Prompt == "":
		return errors.New("roleturn: the prompt is empty")
	case req.Resume != nil && req.Resume.FreshPrompt == "":
		return errors.New("roleturn: a resume gives no prompt for a new run")
	}
	for _, dir := range req.PathDirs {
		switch {
		case !filepath.IsAbs(dir):
			return fmt.Errorf("roleturn: the folder %q to put on the PATH is not an absolute path", dir)
		case strings.ContainsRune(dir, os.PathListSeparator):
			return fmt.Errorf("roleturn: the folder %q to put on the PATH holds the PATH separator", dir)
		}
	}
	for _, dir := range append([]string{req.Worktree}, req.PathDirs...) {
		info, err := os.Stat(dir)
		if err != nil {
			return fmt.Errorf("roleturn: %w", err)
		}
		if !info.IsDir() {
			return fmt.Errorf("roleturn: %s is not a folder", dir)
		}
	}
	for key := range req.Env {
		switch {
		case !envKey.MatchString(key):
			return fmt.Errorf("roleturn: %q cannot name a variable", key)
		case strings.EqualFold(key, "PATH") || strings.EqualFold(key, QuestionFileEnv):
			return fmt.Errorf("roleturn: the variable %s is the runner's own", key)
		}
	}
	if err := req.Agent.check(); err != nil {
		return fmt.Errorf("roleturn: %w", err)
	}
	if req.MaxWallTime <= 0 {
		req.MaxWallTime = DefaultMaxWallTime
	}
	return nil
}

// call is what one call sends the agent, decided from the request and what
// the agent can do.
type call struct {
	prompt  string
	session *agent.SessionRef
	resumed bool
	fresh   bool
	prior   agent.TokenUsage
	reason  string
}

func plan(req Request, resumes bool) call {
	switch {
	case req.Resume == nil && resumes:
		return call{prompt: req.Prompt, session: &agent.SessionRef{Agent: string(req.Agent.Name)}, reason: "a new session"}
	case req.Resume == nil:
		return call{prompt: req.Prompt, reason: "a new run, the agent keeps no session"}
	case !resumes:
		return call{prompt: req.Resume.FreshPrompt, fresh: true, reason: "a new run in the place of a resume, the agent cannot resume a session"}
	case req.Resume.SessionID == "":
		return call{prompt: req.Resume.FreshPrompt, fresh: true, session: &agent.SessionRef{Agent: string(req.Agent.Name)}, reason: "a new session in the place of a resume, no session is known"}
	}
	return call{
		prompt:  req.Prompt,
		session: &agent.SessionRef{ID: req.Resume.SessionID, Agent: string(req.Agent.Name)},
		resumed: true,
		prior:   req.Resume.SessionTokens,
		reason:  "resuming the session " + req.Resume.SessionID,
	}
}

func (r *Runner) run(ctx context.Context, req Request, t *turnState) (Outcome, error) {
	logPath := r.home.TurnLog(req.ID)
	log, err := openLog(logPath)
	if err != nil {
		return Outcome{}, fmt.Errorf("roleturn: open the log of the turn: %w", err)
	}
	defer log.Close()
	question := r.home.TurnQuestion(req.ID)
	if err := os.MkdirAll(r.home.TurnsDir(), 0o700); err != nil {
		return Outcome{}, fmt.Errorf("roleturn: %w", err)
	}
	if err := os.Remove(question); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Outcome{}, fmt.Errorf("roleturn: empty the question file: %w", err)
	}
	defer os.Remove(question)

	out := Outcome{Log: logPath}
	a, c, err := r.start(req, question)
	if err != nil {
		log.Event("could not start %s: %v", req.Agent.Name, err)
		out.Kind, out.Reason = Failed, startReason(req.Agent, err)
		log.End(out)
		return out, nil
	}
	defer a.Close()
	out.Resumed, out.Fresh = c.resumed, c.fresh
	log.Begin(req, c)

	deadline := time.Now().Add(req.MaxWallTime)
	runCtx, cancel := context.WithDeadlineCause(ctx, deadline, errWallTime)
	defer cancel()
	r.update(t, func(turn *Turn) { turn.Deadline = deadline })

	started := time.Now()
	res, runErr := a.Run(runCtx, agent.RunOpts{
		Prompt:          c.prompt,
		CWD:             req.Worktree,
		Session:         c.session,
		ConfiguredModel: req.Agent.Model,
		OnChunk:         log.Chunk,
		OnLifecycle: func(e agent.LifecycleEvent) {
			if e.Phase == agent.LifecyclePhaseActivity {
				r.update(t, func(turn *Turn) { turn.LastActivity = time.Now() })
				return
			}
			log.Lifecycle(e)
		},
	})
	out.WallTime = time.Since(started)
	// Every process the run left in the worktree goes before the run is
	// told ended: one that left its process group is found by the folder it
	// stands in. On Windows the job object of the agent already took them.
	procreap.SweepRunWorktree("", "roleturn", req.ID, req.Worktree, "role run ended")

	tokens(&out, res, c)
	if res != nil && res.SessionID != "" {
		out.SessionID = res.SessionID
	} else if c.resumed {
		out.SessionID = c.session.ID
	}
	switch {
	case errors.Is(context.Cause(runCtx), errWallTime) && ctx.Err() == nil:
		out.Kind = TimedOut
		out.Reason = fmt.Sprintf("the run passed its maximum wall time of %s and was stopped", req.MaxWallTime)
	case ctx.Err() != nil:
		out.Kind, out.Reason = Stopped, "the run was stopped"
	case runErr != nil:
		log.Event("the agent ended with an error: %v", runErr)
		out.Kind, out.Reason = Failed, failureReason(runErr)
	default:
		out.Kind = Ended
	}
	if q, err := readQuestion(question); err != nil {
		log.Event("the question file could not be read: %v", err)
	} else if q != "" {
		out.Question = q
		if out.Kind == Ended {
			out.Kind = Asked
		}
	}
	log.End(out)
	return out, nil
}

// start makes the agent of a turn and decides what the call sends it.
func (r *Runner) start(req Request, questionFile string) (agent.Agent, call, error) {
	args, err := req.Agent.args(req.Worktree)
	if err != nil {
		return nil, call{}, err
	}
	program, err := r.program(req.Agent)
	if err != nil {
		return nil, call{}, err
	}
	env := map[string]string{
		"PATH":          strings.Join(append(slices.Clone(req.PathDirs), os.Getenv("PATH")), string(os.PathListSeparator)),
		QuestionFileEnv: questionFile,
	}
	for key, value := range req.Env {
		env[key] = value
	}
	a, err := agent.NewWithOptions(req.Agent.Name, program, args, agent.Options{
		Environment: runenv.Overlay{Set: env},
		Profile:     agentcfg.Profile{Model: req.Agent.Model, Effort: req.Agent.Effort},
	})
	if err != nil {
		return nil, call{}, err
	}
	return a, plan(req, agent.SupportsSessionResume(a)), nil
}

// program finds the program an agent is started as.
func (r *Runner) program(a Agent) (string, error) {
	if program, ok := r.programs[a.Name]; ok {
		return program, nil
	}
	return exec.LookPath(Program(a.Name))
}

// startReason says why a run could not start, in words the person can act
// on.
func startReason(a Agent, err error) string {
	var provider *providerError
	switch {
	case errors.As(err, &provider):
		return provider.reason
	case errors.Is(err, exec.ErrNotFound):
		return fmt.Sprintf("the program %s of the agent %s is not found on the PATH", Program(a.Name), a.Name)
	}
	return fmt.Sprintf("the agent %s could not be started, which the log of the run says more about", a.Name)
}

// failureReason says why an agent ended with an error. The error itself can
// quote what the agent printed, so it goes to the log only.
func failureReason(err error) string {
	switch {
	case agent.IsUsageLimitReached(err):
		return "the agent reached its usage limit"
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		return "the agent's program could not be started"
	}
	return "the agent ended with an error, which the log of the run holds"
}

// tokens fills what the call spent and what its session spent so far.
func tokens(out *Outcome, res *agent.Result, c call) {
	if res == nil || !res.UsageReported {
		out.SessionTokens = c.prior
		return
	}
	out.TokensReported = true
	if !res.SessionUsageCumulative {
		out.Tokens = res.Usage
		out.SessionTokens = c.prior
		out.SessionTokens.Add(res.Usage)
		return
	}
	// The agent counts the whole session, so this call is the difference.
	out.SessionTokens = res.Usage
	out.Tokens = res.Usage
	prior := c.prior
	out.Tokens.InputTokens = agent.PerRoundTokens(res.Usage.InputTokens, prior.InputTokens, true)
	out.Tokens.OutputTokens = agent.PerRoundTokens(res.Usage.OutputTokens, prior.OutputTokens, true)
	out.Tokens.CacheReadTokens = agent.PerRoundTokens(res.Usage.CacheReadTokens, prior.CacheReadTokens, true)
	out.Tokens.CacheCreationTokens = agent.PerRoundTokens(res.Usage.CacheCreationTokens, prior.CacheCreationTokens, true)
	out.Tokens.ReasoningTokens = agent.PerRoundTokens(res.Usage.ReasoningTokens, prior.ReasoningTokens, true)
}

// readQuestion reads the question a run left, or nothing when it left none.
func readQuestion(path string) (string, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxQuestionBytes+1))
	if err != nil {
		return "", err
	}
	cut := len(data) > maxQuestionBytes
	if cut {
		data = data[:maxQuestionBytes]
	}
	question := strings.TrimSpace(strings.ToValidUTF8(string(data), "\uFFFD"))
	if cut && question != "" {
		question += " [cut]"
	}
	return question, nil
}
