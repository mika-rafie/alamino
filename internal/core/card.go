package core

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/status"
	"github.com/mika-rafie/alamino/internal/survey"
)

// DefaultPack is the pack a task starts with when none is named.
const DefaultPack = "two-pack"

// Card is the card of a started task: where it stands in its pack, as plain
// facts. Nothing in it is decided here: each fact is read from the records,
// and the controls of the task are in its status.
type Card struct {
	// Pack is the pack the card goes down, and Branch its branch in the
	// app's clone.
	Pack      string    `json:"pack"`
	Branch    string    `json:"branch"`
	StartedAt time.Time `json:"startedAt"`
	// Worktree is the folder the roles of the card work in, under the home.
	Worktree string `json:"worktree"`
	// Runner says which program runs the cards now: "here", "elsewhere", or
	// "" when none does, and nothing of a card moves until one does.
	Runner Where `json:"runner"`
	// Preparation is the last preparation of the worktree with the
	// confirmed recipe, and nil before the first.
	Preparation *Preparation `json:"preparation"`
	// Turn is the turn of a role that goes on now, queued or running, and
	// nil when none does.
	Turn *CardTurn `json:"turn"`
	// Next is the turn that runs next, once a program runs the cards and,
	// when the cap of turns at one time is reached, a slot is free. It is nil
	// when none can run now.
	Next *NextTurn `json:"next"`
	// Failed is the step that failed and waits for a retry, and nil when
	// none did.
	Failed *FailedStep `json:"failed"`
	// Question is the question a role asked that waits for an answer, and
	// nil when none does.
	Question *CardQuestion `json:"question"`
	// FullyRun says the card went down the whole pack: the last role's
	// handoff is recorded and is the head of the card's branch.
	FullyRun bool `json:"fullyRun"`
}

// Where says which program does something: this one, another alamino
// program, or none.
type Where string

const (
	Nowhere   Where = ""
	Here      Where = "here"
	Elsewhere Where = "elsewhere"
)

// Preparation is the last preparation of the worktree of a card.
type Preparation struct {
	// State is "going", "passed" or "failed".
	State string `json:"state"`
	// Reason says why it failed, in the program's words.
	Reason    string     `json:"reason"`
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt"`
	// Log is the owner-only file that holds what the commands printed.
	Log string `json:"log"`
}

// CardTurn is a turn of a role that goes on.
type CardTurn struct {
	Role string `json:"role"`
	// Step is why the call was made: "work", "audit", "answer",
	// "continue", "resume" or "retry".
	Step string `json:"step"`
	// Queued says the turn waits for a slot, because the cap of turns at
	// one time is reached, and Reason says so with the cap. A turn neither
	// queued nor started is being given its item.
	Queued bool      `json:"queued"`
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
}

// NextTurn is the turn that runs next.
type NextTurn struct {
	Role string `json:"role"`
	Step string `json:"step"`
}

// FailedStep is a step of a card that failed.
type FailedStep struct {
	// Role is the role whose turn failed, and empty when the preparation of
	// the worktree failed.
	Role   string `json:"role"`
	Reason string `json:"reason"`
}

// CardQuestion is a question a role asked the person. Its text is the
// role's, which is text from outside.
type CardQuestion struct {
	ID      int64     `json:"id"`
	Role    string    `json:"role"`
	Text    string    `json:"text"`
	AskedAt time.Time `json:"askedAt"`
}

// library is the packs this program carries.
func (c *Core) library() (*pack.Library, error) {
	if c.packs != nil {
		return c.packs, nil
	}
	return pack.Builtin()
}

// StartTask starts an open task with a pack, the default pack when none is
// named: it becomes a card on a branch of the app's clone, made from a fresh
// fetch of the default branch, with a worktree under the home. The program
// that runs the cards then makes the worktree ready with the confirmed
// recipe and runs the roles of the pack in it.
func (c *Core) StartTask(ctx context.Context, id int64, packName string) (Task, error) {
	if packName == "" {
		packName = DefaultPack
	}
	row, err := c.taskRow(ctx, id)
	if err != nil {
		return Task{}, err
	}
	project, err := c.db.Project(ctx, row.ProjectID)
	if err != nil {
		return Task{}, err
	}
	start, err := c.startFacts(ctx, project, packName)
	if err != nil {
		return Task{}, err
	}
	facts, _, err := c.taskFacts(ctx, row, start)
	if err != nil {
		return Task{}, err
	}
	if err := allowedBy(row, facts, status.Start); err != nil {
		return Task{}, err
	}
	e, err := c.Handoffs()
	if err != nil {
		return Task{}, err
	}
	if _, err := e.Start(ctx, row.ID, packName); err != nil {
		if errors.Is(err, db.ErrCardExists) || errors.Is(err, db.ErrNotOpen) {
			// The other program started or closed it in between: the answer
			// is the one a person would have got a moment later.
			if again := c.allowed(ctx, row.ID, status.Start); again != nil {
				return Task{}, again
			}
		}
		return Task{}, err
	}
	return c.Task(ctx, id)
}

// AnswerTask gives the answer of the person to the question a role of a
// started task asked. The role is resumed with it in the same session, or,
// for an agent that cannot resume, a new run of its item starts with the
// question and the answer.
func (c *Core) AnswerTask(ctx context.Context, id int64, answer string) (Task, error) {
	text, err := checkedBlock("an answer", answer, maxBodyLength)
	if err != nil {
		return Task{}, err
	}
	if text == "" {
		return Task{}, errors.New("an answer says something")
	}
	if err := c.allowed(ctx, id, status.Answer); err != nil {
		return Task{}, err
	}
	read, err := c.cardOfTask(ctx, id)
	if err != nil {
		return Task{}, err
	}
	step := stepOf(read, false)
	if step.kind != atQuestion {
		return Task{}, fmt.Errorf("task %d was changed by another program: try again", id)
	}
	e, err := c.Handoffs()
	if err != nil {
		return Task{}, err
	}
	if err := e.Answer(ctx, step.question.ID, text); errors.Is(err, db.ErrAnswered) {
		return Task{}, fmt.Errorf("the question of task %d was answered by another program", id)
	} else if err != nil {
		return Task{}, err
	}
	return c.Task(ctx, id)
}

// RetryTask asks for the step of a started task that failed to run again:
// the preparation of its worktree, or the turn of a role, which runs anew
// in a new session from what the failed run committed.
func (c *Core) RetryTask(ctx context.Context, id int64) (Task, error) {
	if err := c.allowed(ctx, id, status.Retry); err != nil {
		return Task{}, err
	}
	read, err := c.cardOfTask(ctx, id)
	if err != nil {
		return Task{}, err
	}
	step := stepOf(read, false)
	switch {
	case step.kind != atFailed:
		err = db.ErrNotRetried
	case step.prepare:
		err = c.db.RetryCardSetup(ctx, read.card.ID, c.now())
	default:
		mine := itemTurns(read.turns, step.item)
		err = c.db.RetryRoleTurn(ctx, mine[len(mine)-1].ID, c.now())
	}
	if errors.Is(err, db.ErrNotRetried) {
		return Task{}, fmt.Errorf("task %d was changed by another program: try again", id)
	}
	if err != nil {
		return Task{}, err
	}
	return c.Task(ctx, id)
}

// allowed returns nil when the status of a task, as it is now, has the
// control of an action enabled, and the refusal otherwise.
func (c *Core) allowed(ctx context.Context, id int64, action status.Action) error {
	row, err := c.taskRow(ctx, id)
	if err != nil {
		return err
	}
	facts, _, err := c.factsOf(ctx, row)
	if err != nil {
		return err
	}
	return allowedBy(row, facts, action)
}

// allowedBy returns nil when the status a task's facts give has the control
// of an action enabled, and the refusal otherwise.
func allowedBy(row db.Task, facts status.Facts, action status.Action) error {
	control, known := status.Of(facts).Control(action)
	if !known {
		return fmt.Errorf("%q is not something that can be done with a task", action)
	}
	if !control.Enabled {
		return &Refusal{Subject: fmt.Sprintf("task %d", row.ID), Control: control}
	}
	return nil
}

// factsOf reads what the status of a task is derived from, with the default
// pack asked for.
func (c *Core) factsOf(ctx context.Context, row db.Task) (status.Facts, *Card, error) {
	project, err := c.db.Project(ctx, row.ProjectID)
	if err != nil {
		return status.Facts{}, nil, err
	}
	start, err := c.startFacts(ctx, project, DefaultPack)
	if err != nil {
		return status.Facts{}, nil, err
	}
	return c.taskFacts(ctx, row, start)
}

// startFacts reads what starting a task of a project with a pack needs.
func (c *Core) startFacts(ctx context.Context, project db.Project, packName string) (status.StartFacts, error) {
	lib, err := c.library()
	if err != nil {
		return status.StartFacts{}, err
	}
	_, carried := lib.Pack(packName)
	_, surveyed, err := survey.Stored(project.Survey)
	if err != nil {
		return status.StartFacts{}, fmt.Errorf("project %s: %w", project.Name, err)
	}
	stored, err := c.storedRecipe(ctx, project)
	if err != nil {
		return status.StartFacts{}, err
	}
	return status.StartFacts{
		Pack: packName, PackCarried: carried, Surveyed: surveyed,
		DefaultBranchKnown: project.DefaultBranch != "",
		RecipeConfirmed:    stored != nil && stored.Status.State == status.RecipeConfirmed,
	}, nil
}

// taskFacts reads what the status of a task is derived from, with what a
// start needs given, and the card of a started task.
func (c *Core) taskFacts(ctx context.Context, row db.Task, start status.StartFacts) (status.Facts, *Card, error) {
	facts := status.Facts{Closed: status.Closing(row.ClosedAs), Start: start}
	if row.ClosedAs != "" {
		return facts, nil, nil
	}
	read, err := c.cardOfTask(ctx, row.ID)
	if errors.Is(err, db.ErrNotFound) {
		return facts, nil, nil
	}
	if err != nil {
		return status.Facts{}, nil, err
	}
	step := stepOf(read, false)
	facts.Card = &status.CardFacts{Pack: read.card.Pack, Failed: step.kind == atFailed, Asking: step.kind == atQuestion}
	return facts, c.cardView(read, step), nil
}

// cardOfTask reads everything recorded of the card of a task, or returns
// db.ErrNotFound for a task that was not started.
func (c *Core) cardOfTask(ctx context.Context, taskID int64) (cardRead, error) {
	card, err := c.db.CardOfTask(ctx, taskID)
	if err != nil {
		return cardRead{}, err
	}
	e, err := c.Handoffs()
	if err != nil {
		return cardRead{}, err
	}
	return c.readCard(ctx, e, card)
}

// readCard reads everything recorded of a card.
func (c *Core) readCard(ctx context.Context, e *handoff.Engine, card db.Card) (cardRead, error) {
	r := cardRead{card: card}
	var err error
	if r.facts, err = e.Facts(ctx, card.ID); err != nil {
		return cardRead{}, err
	}
	if r.next, r.hasNext, err = e.Next(ctx, card.ID); err != nil {
		return cardRead{}, err
	}
	if r.turns, err = c.db.RoleTurns(ctx, card.ID); err != nil {
		return cardRead{}, err
	}
	setup, err := c.db.CardSetup(ctx, card.ID)
	switch {
	case err == nil:
		r.setup = &setup
	case !errors.Is(err, db.ErrNotFound):
		return cardRead{}, err
	}
	return r, nil
}

// cardView writes what is recorded of a card as the command prints it and
// the window draws it.
func (c *Core) cardView(r cardRead, step cardStep) *Card {
	id := strconv.FormatInt(r.card.ID, 10)
	view := &Card{
		Pack: r.card.Pack, Branch: r.card.Branch, StartedAt: r.card.StartedAt,
		Worktree: c.home.CardDir(id), Runner: c.cardsRunBy(), FullyRun: r.facts.FullyRun,
	}
	if s := r.setup; s != nil {
		p := &Preparation{StartedAt: s.StartedAt, EndedAt: moment(s.EndedAt), Reason: s.Reason, Log: c.home.CardSetupLog(id)}
		switch {
		case s.Going():
			p.State = "going"
		case s.Passed:
			p.State = "passed"
		default:
			p.State = "failed"
		}
		view.Preparation = p
	}
	switch step.kind {
	case atGoing:
		if t := step.going; t != nil {
			// A turn whose agent has not started is queued once the runner
			// said why it waits, and is being given its item until then.
			turn := &CardTurn{Role: t.Role, Step: t.Step, Since: t.QueuedAt}
			switch {
			case !t.StartedAt.IsZero():
				turn.Since = t.StartedAt
			case t.Reason != "":
				turn.Queued, turn.Reason = true, t.Reason
			}
			view.Turn = turn
		}
	case atTurn:
		view.Next = &NextTurn{Role: step.role, Step: step.step}
	case atFailed:
		view.Failed = &FailedStep{Role: step.role, Reason: step.reason}
	case atQuestion:
		view.Question = &CardQuestion{ID: step.question.ID, Role: step.role, Text: step.question.Text, AskedAt: step.question.AskedAt}
	}
	return view
}

// RoleTurn is one call of the agent of a role on a card, as the command
// prints it. It holds nothing the agent said.
type RoleTurn struct {
	ID   int64  `json:"id"`
	Role string `json:"role"`
	// Item is the inbox item the role worked on, and Step why the call was
	// made.
	Item int64  `json:"item"`
	Step string `json:"step"`
	// Agent, Model and Effort are the agent as it was resolved for the
	// call.
	Agent  string `json:"agent"`
	Model  string `json:"model"`
	Effort string `json:"effort"`
	// Session is the session of the call, Resumed says it continued one,
	// and Fresh that it was a new run in the place of a resume.
	Session string `json:"session"`
	Resumed bool   `json:"resumed"`
	Fresh   bool   `json:"fresh"`
	// QueuedAt is when the call was asked for, StartedAt when its agent
	// started and EndedAt when it ended. The last two are null until then.
	QueuedAt  time.Time  `json:"queuedAt"`
	StartedAt *time.Time `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt"`
	// Kind is how it ended: "ended", "failed", "timed-out" or "stopped",
	// and empty while it goes on. Reason is the runner's reason for one
	// that did not end well, or why a queued one waits.
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	// Tokens is what the call spent, and null when the agent reported none,
	// which means unknown and not zero.
	Tokens *Tokens `json:"tokens"`
	// WallMillis is how long the agent ran, and QueuedMillis how long the
	// call waited for a slot.
	WallMillis   int64 `json:"wallMillis"`
	QueuedMillis int64 `json:"queuedMillis"`
	// Log is the live log of the call, which holds what the agent printed.
	Log string `json:"log"`
}

// Tokens is what one or more calls of an agent spent.
type Tokens struct {
	Input         int64 `json:"input"`
	Output        int64 `json:"output"`
	CacheRead     int64 `json:"cacheRead"`
	CacheCreation int64 `json:"cacheCreation"`
	Reasoning     int64 `json:"reasoning"`
}

// RoleSum is what the calls of one role of a card came to.
type RoleSum struct {
	Role   string `json:"role"`
	Agent  string `json:"agent"`
	Calls  int    `json:"calls"`
	Tokens Tokens `json:"tokens"`
	// Unreported counts the calls that reported no tokens, so a sum with
	// some is a lower bound.
	Unreported   int   `json:"unreported"`
	WallMillis   int64 `json:"wallMillis"`
	QueuedMillis int64 `json:"queuedMillis"`
}

// CardTurns is every call of the roles of a started task, and their sums per
// role.
type CardTurns struct {
	Task  int64      `json:"task"`
	Pack  string     `json:"pack"`
	Turns []RoleTurn `json:"turns"`
	Roles []RoleSum  `json:"roles"`
}

// TurnsOfTask returns every call of the roles of a started task, in the
// order they were asked for, and their sums per role in the order of the
// pack.
func (c *Core) TurnsOfTask(ctx context.Context, id int64) (CardTurns, error) {
	if _, err := c.taskRow(ctx, id); err != nil {
		return CardTurns{}, err
	}
	card, err := c.db.CardOfTask(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return CardTurns{}, fmt.Errorf("task %d was not started, so no role ran for it", id)
	}
	if err != nil {
		return CardTurns{}, err
	}
	rows, err := c.db.RoleTurns(ctx, card.ID)
	if err != nil {
		return CardTurns{}, err
	}
	out := CardTurns{Task: id, Pack: card.Pack, Turns: make([]RoleTurn, 0, len(rows)), Roles: []RoleSum{}}
	for _, t := range rows {
		turn := RoleTurn{
			ID: t.ID, Role: t.Role, Item: t.ItemID, Step: t.Step, Agent: t.Agent, Model: t.Model, Effort: t.Effort,
			Session: t.Session, Resumed: t.Resumed, Fresh: t.Fresh, QueuedAt: t.QueuedAt,
			StartedAt: moment(t.StartedAt), EndedAt: moment(t.EndedAt), Kind: t.Kind, Reason: t.Reason,
			WallMillis: t.Wall.Milliseconds(), QueuedMillis: t.Queued.Milliseconds(), Log: c.home.TurnLog(t.Run),
		}
		if t.TokensReported {
			tokens := tokensView(t.Tokens)
			turn.Tokens = &tokens
		}
		out.Turns = append(out.Turns, turn)
	}
	sums := db.SumByRole(rows)
	order := sums
	if lib, err := c.library(); err == nil {
		if p, ok := lib.Pack(card.Pack); ok {
			order = nil
			for _, role := range p.Roles() {
				for _, s := range sums {
					if s.Role == role.Name {
						order = append(order, s)
					}
				}
			}
		}
	}
	for _, s := range order {
		out.Roles = append(out.Roles, RoleSum{
			Role: s.Role, Agent: s.Agent, Calls: s.Calls, Tokens: tokensView(s.Tokens), Unreported: s.Unreported,
			WallMillis: s.Wall.Milliseconds(), QueuedMillis: s.Queued.Milliseconds(),
		})
	}
	return out, nil
}

func tokensView(t db.Tokens) Tokens {
	return Tokens{Input: t.Input, Output: t.Output, CacheRead: t.CacheRead, CacheCreation: t.CacheCreation, Reasoning: t.Reasoning}
}

// joinedLines writes the lines of a refusal of a helper command on one line.
func joinedLines(lines []string) string {
	return strings.Join(lines, " ")
}
