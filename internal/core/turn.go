package core

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/mika-rafie/alamino/internal/agent"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/roleprompt"
	"github.com/mika-rafie/alamino/internal/roleturn"
	"github.com/mika-rafie/alamino/internal/survey"
	"github.com/mika-rafie/alamino/internal/types"
)

// roleVariable names the role a helper command acts for, as the role files
// say.
const roleVariable = "SWARMFORGE_ROLE"

// runTurn runs one turn of a role of a card, the one its records say runs
// next. The turn is recorded before anything else, queued; then the role is
// given its item with Receive, so its own ready_for_next.sh in the run
// gives the same item again; then the agent runs with the prompt of the
// step, and the turn is recorded as it ended. Nothing the agent said is
// stored. What the role did is read from its records by the next stepOf. A
// card whose task was closed meanwhile runs no turn.
func (c *Core) runTurn(ctx context.Context, r *cardRunner, read cardRead, step cardStep) error {
	card := read.card
	lib, err := c.packs()
	if err != nil {
		return err
	}
	p, ok := lib.Pack(card.Pack)
	if !ok {
		return fmt.Errorf("card %d goes down the pack %q, which this program does not carry", card.ID, card.Pack)
	}
	role, ok := p.Role(step.role)
	if !ok {
		return fmt.Errorf("card %d: the pack %s has no role %s", card.ID, p.Name(), step.role)
	}
	a, agentErr := roleturn.ForRole(role, r.opts.DefaultAgent)
	name := string(role.Agent)
	if agentErr == nil {
		name = string(a.Name)
	}
	var question int64
	if step.question != nil {
		question = step.question.ID
	}
	run := fmt.Sprintf("card-%d-item-%d", card.ID, step.item)
	id, err := c.db.AddRoleTurn(ctx, db.NewRoleTurn{
		CardID: card.ID, Role: role.Name, ItemID: step.item, Step: step.step, QuestionID: question,
		Agent: name, Model: a.Model, Effort: string(a.Effort), Run: run, QueuedAt: c.now(),
	})
	if errors.Is(err, db.ErrNotOpen) {
		// The task of the card was closed since its records were read: a
		// card that ended runs no turn.
		return nil
	}
	if err != nil {
		return err
	}
	// From here on what goes wrong is the turn's: it ends failed with the
	// reason, and waits for a retry.
	fail := func(reason string) error {
		return c.db.EndRoleTurn(context.WithoutCancel(ctx), id, db.TurnEnd{Kind: string(roleturn.Failed), Reason: reason, At: c.now()})
	}
	if agentErr != nil {
		return fail(agentErr.Error())
	}
	if step.clear {
		if _, err := c.stopIn(r.engine.CardDir(card.ID)); err != nil {
			return stoppedTurn(ctx, c, id, func() error { return fail(notCleared("turn", err)) })
		}
	}
	if err := r.engine.EnsureWorktree(ctx, card); err != nil {
		return stoppedTurn(ctx, c, id, func() error { return fail(fmt.Sprintf("The worktree of the card cannot be made: %v", err)) })
	}
	seat := handoff.Seat{Card: card, Pack: p, Role: role, Dir: r.engine.CardDir(card.ID)}
	received, err := r.engine.Receive(ctx, seat)
	var refusal *handoff.Refusal
	switch {
	case errors.As(err, &refusal):
		return fail("ready_for_next.sh refused to give the role its item: " + joinedLines(refusal.Lines))
	case err != nil:
		return stoppedTurn(ctx, c, id, func() error { return fail(fmt.Sprintf("The item could not be given to the role: %v", err)) })
	case len(received.Items) == 0:
		return fail("No item waited for the role.")
	}
	prompt, resume, err := c.promptOf(ctx, p, read, step, received, a.Name)
	if err != nil {
		return fail(err.Error())
	}

	var once sync.Once
	out, err := r.runner.Run(ctx, roleturn.Request{
		ID: run, Worktree: seat.Dir, Agent: a, Prompt: prompt, Resume: resume,
		PathDirs: r.pathDirs, Env: map[string]string{roleVariable: role.Name}, MaxWallTime: r.opts.MaxWallTime,
		OnState: func(t roleturn.Turn) {
			switch t.State {
			case roleturn.Queued:
				_ = c.db.QueueRoleTurn(context.WithoutCancel(ctx), id, t.Reason)
			case roleturn.Running:
				once.Do(func() { _ = c.db.StartRoleTurn(context.WithoutCancel(ctx), id, c.now()) })
			}
		},
	})
	if err != nil {
		return fail(fmt.Sprintf("The turn could not be run: %v", err))
	}
	return c.db.EndRoleTurn(context.WithoutCancel(ctx), id, db.TurnEnd{
		Kind: string(out.Kind), Reason: out.Reason, Session: out.SessionID, Resumed: out.Resumed, Fresh: out.Fresh,
		Tokens: tokensOf(out.Tokens), SessionTokens: tokensOf(out.SessionTokens), TokensReported: out.TokensReported,
		Wall: out.WallTime, Queued: out.Queued, At: c.now(),
	})
}

// notCleared is why a turn or a preparation did not start in the worktree
// of a card: what ran there before could not be stopped, and two agents, or
// an agent and an install, never work in one worktree at once. It waits for
// a retry, which tries again.
func notCleared(what string, err error) string {
	return fmt.Sprintf("The %s did not start, because what ran before it in the card's worktree could not be stopped, and nothing runs there twice at once: %v", what, err)
}

// stoppedTurn records a turn that could not start as stopped when the run of
// the cards was stopped, so it runs again, and as failed otherwise.
func stoppedTurn(ctx context.Context, c *Core, id int64, failed func() error) error {
	if ctx.Err() == nil {
		return failed()
	}
	return c.db.EndRoleTurn(context.WithoutCancel(ctx), id, db.TurnEnd{
		Kind: string(roleturn.Stopped), Reason: "the turn was stopped before it started", At: c.now(),
	})
}

// promptOf writes what a turn sends its agent for its step: the whole text
// of a new run for the first run of an item and for a retry, and for a
// resume the words that say what it is resumed for, with the whole text of
// a new run for an agent that cannot resume the session.
func (c *Core) promptOf(ctx context.Context, p *pack.Pack, read cardRead, step cardStep, received handoff.Received, agentName types.AgentName) (string, *roleturn.Resume, error) {
	task, err := c.db.Task(ctx, read.card.TaskID)
	if err != nil {
		return "", nil, err
	}
	project, err := c.db.Project(ctx, task.ProjectID)
	if err != nil {
		return "", nil, err
	}
	surveyed, ok, err := survey.Stored(project.Survey)
	if err != nil {
		return "", nil, err
	}
	if !ok {
		return "", nil, fmt.Errorf("the structure of %s was not read, which the article of a role is written from: refresh the project, then retry", project.Name)
	}
	article, err := roleprompt.ProjectPrompt(p, surveyed, qualitytools.Tools)
	if err != nil {
		return "", nil, err
	}
	// An item that gives the card back after its pull request was opened
	// says so, with the person's comment of a send back.
	var returned *roleprompt.Return
	if ret := received.Items[0].Return; ret != nil {
		returned = &roleprompt.Return{Comment: ret.Comment, Merged: ret.Merged}
	}
	whole := func(again bool, asked *roleprompt.Clarification) (string, error) {
		return roleprompt.Assemble(roleprompt.Run{
			Pack: p, Role: step.role, Project: article, Base: read.facts.Base(), Item: received.Text(),
			Again: again, Asked: asked, Return: returned,
		})
	}
	switch step.step {
	case stepWork:
		text, err := whole(false, nil)
		return text, nil, err
	case stepRetry:
		text, err := whole(true, nil)
		return text, nil, err
	}
	resume := &roleturn.Resume{}
	if s := step.session; s != nil && s.Agent == string(agentName) {
		resume.SessionID = s.Session
		resume.SessionTokens = usageOf(s.SessionTokens)
	}
	var prompt string
	switch step.step {
	case stepAnswer:
		asked := roleprompt.Clarification{Question: step.question.Text, Answer: step.question.Answer}
		if prompt, err = roleprompt.Answered(asked); err != nil {
			return "", nil, err
		}
		resume.FreshPrompt, err = whole(false, &asked)
	case stepAudit:
		prompt = roleprompt.AuditStep()
		resume.FreshPrompt, err = whole(true, nil)
	case stepContinue:
		prompt = roleprompt.Unfinished()
		resume.FreshPrompt, err = whole(true, nil)
	case stepResume:
		prompt = roleprompt.Interrupted()
		resume.FreshPrompt, err = whole(true, nil)
	default:
		return "", nil, fmt.Errorf("a turn of the step %q is not one alamino runs", step.step)
	}
	return prompt, resume, err
}

func tokensOf(u agent.TokenUsage) db.Tokens {
	return db.Tokens{
		Input: int64(u.InputTokens), Output: int64(u.OutputTokens), CacheRead: int64(u.CacheReadTokens),
		CacheCreation: int64(u.CacheCreationTokens), Reasoning: int64(u.ReasoningTokens),
	}
}

func usageOf(t db.Tokens) agent.TokenUsage {
	return agent.TokenUsage{
		InputTokens: int(t.Input), OutputTokens: int(t.Output), CacheReadTokens: int(t.CacheRead),
		CacheCreationTokens: int(t.CacheCreation), ReasoningTokens: int(t.Reasoning),
	}
}
