package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type fallbackAgent struct {
	agents []Agent
}

// NewFallback returns an Agent that tries each agent in order when an
// invocation fails because the current agent process is unavailable (it could
// not start, its server could not start, or it exited). Any other failure is
// returned as it is. A nil result means no agent was given; a single agent is
// returned unwrapped.
func NewFallback(agents []Agent) Agent {
	if len(agents) == 0 {
		return nil
	}
	if len(agents) == 1 {
		return agents[0]
	}
	copied := make([]Agent, len(agents))
	copy(copied, agents)
	return &fallbackAgent{agents: copied}
}

func (a *fallbackAgent) Name() string {
	if len(a.agents) == 0 {
		return ""
	}
	return a.agents[0].Name()
}

func (a *fallbackAgent) SupportsSessionResume() bool {
	for _, current := range a.agents {
		if SupportsSessionResume(current) {
			return true
		}
	}
	return false
}

func (a *fallbackAgent) SupportsSessionProvider(provider string) bool {
	for _, current := range a.agents {
		if SupportsSessionProvider(current, provider) {
			return true
		}
	}
	return false
}

func (a *fallbackAgent) ReportsAgentAttempts() bool { return true }

// SuppressesProjectInstructions fails closed over the whole fallback set: the
// wrapper may invoke any member, so it reports true only if EVERY member
// suppresses the repository's instruction files.
func (a *fallbackAgent) SuppressesProjectInstructions() bool {
	if len(a.agents) == 0 {
		return false
	}
	for _, current := range a.agents {
		if !SuppressesProjectInstructions(current) {
			return false
		}
	}
	return true
}

func (a *fallbackAgent) Run(ctx context.Context, opts RunOpts) (result *Result, err error) {
	var schemaErr error
	defer func() {
		if err != nil && schemaErr != nil && !errors.Is(err, schemaErr) {
			err = errors.Join(schemaErr, err)
		}
	}()
	candidates := a.agents
	var sessionAgent Agent
	if opts.Session != nil && opts.Session.ID != "" && opts.Session.Agent != "" {
		for _, current := range a.agents {
			if SupportsSessionProvider(current, opts.Session.Agent) {
				sessionAgent = current
				break
			}
		}
		if sessionAgent == nil {
			return nil, fmt.Errorf("session provider %q is not configured", opts.Session.Agent)
		}
		// Only the provider that minted the session can resume it, so it is
		// the only candidate.
		candidates = []Agent{sessionAgent}
	}
	var lastErr error
	for i, current := range candidates {
		if cause := context.Cause(ctx); cause != nil {
			return nil, cause
		}
		currentOpts := opts
		if currentOpts.Session != nil {
			if currentOpts.Session.ID != "" {
				if current != sessionAgent {
					// A session with no named provider cannot be matched
					// to an agent, so the agent starts a fresh one.
					if SupportsSessionResume(current) {
						currentOpts.Session = &SessionRef{}
					} else {
						currentOpts.Session = nil
					}
					currentOpts.SessionFallback = false
				}
			} else if !SupportsSessionResume(current) {
				currentOpts.Session = nil
				currentOpts.SessionFallback = false
			}
		}
		startedAt := time.Now()
		result, err := current.Run(ctx, currentOpts)
		if err != nil {
			if result == nil {
				result = &Result{}
			}
			if result.ResumeRetryable == nil {
				retryable := currentOpts.Session != nil && currentOpts.Session.ID != ""
				result.ResumeRetryable = &retryable
			}
		}
		if !ReportsAgentAttempts(current) {
			emitAgentAttempt(currentOpts, current.Name(), result, err, startedAt, time.Now())
		}
		if err == nil {
			if result != nil && result.Provider == "" {
				result.Provider = current.Name()
			}
			return result, nil
		}
		lastErr = err
		var inc *codexSchemaIncompatibility
		if schemaErr == nil && errors.As(err, &inc) {
			schemaErr = err
		}
		// A fallback is another attempt inside this invocation's existing
		// bounded context, not a fresh timeout policy. Once that context has
		// expired or been cancelled, the next candidate cannot start
		// meaningfully. Preserve the current adapter's report for the caller's
		// timeout diagnostic, but do not announce or instrument an attempt that
		// will inherit an already-dead context.
		if context.Cause(ctx) != nil || opencodeReplayUnsafe(err) {
			return result, err
		}
		if i == len(candidates)-1 {
			return result, err
		}
		if isAgentUnavailableError(err) {
			next := candidates[i+1]
			emitAgentFallback(opts, current.Name(), next.Name(), err)
			continue
		}
		return result, err
	}
	return nil, lastErr
}

func (a *fallbackAgent) Close() error {
	var errs []string
	for _, ag := range a.agents {
		if err := ag.Close(); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", ag.Name(), err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("close fallback agents: %s", strings.Join(errs, "; "))
	}
	return nil
}

func isAgentUnavailableError(err error) bool {
	if err == nil || IsStructuredOutputRejected(err) {
		return false
	}
	var incompatibility *codexSchemaIncompatibility
	if errors.As(err, &incompatibility) {
		return true
	}
	msg := strings.ToLower(err.Error())
	unavailable := []string{
		" start:",
		"start server ",
		" server: start server ",
		" exited:",
		" reported exit code ",
	}
	for _, needle := range unavailable {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func fallbackReason(err error) string {
	if err == nil {
		return "unknown error"
	}
	text := strings.Join(strings.Fields(err.Error()), " ")
	const max = 160
	if len([]rune(text)) <= max {
		return text
	}
	runes := []rune(text)
	return string(runes[:max]) + "..."
}
