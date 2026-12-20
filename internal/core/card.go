package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// StartNotice is what a person is told when they start a task. Both programs
// show it, word for word, where a task is started.
var StartNotice = []string{
	"The agents of the roles of this card run as you, with their permission checks bypassed, in a worktree alamino makes under its own folder.",
	"They can read the files the recipe copies there from your checkout, which can hold secrets: the same exposure as an agent working in your own checkout.",
	"alamino pushes the card's branch and opens its pull request only when you ask it to, and merges it only when you approve it.",
}

// Starting is what a person is shown before they start a task: the packs
// this program carries, by name, the one a task starts with when none is
// chosen, and the notice.
type Starting struct {
	Packs       []string `json:"packs"`
	DefaultPack string   `json:"defaultPack"`
	Notice      []string `json:"notice"`
}

// Starting returns what a person is shown before they start a task.
func (c *Core) Starting() (Starting, error) {
	library, err := c.packs()
	if err != nil {
		return Starting{}, err
	}
	return Starting{Packs: library.Names(), DefaultPack: DefaultPack, Notice: slices.Clone(StartNotice)}, nil
}

// Card is the card of a started task as the runner of cards knows it: where
// its worktree is, which program runs it, its preparation, and its turn.
// Nothing in it is decided here: where the task stands, what failed, what
// waits on the person and every control are in its status.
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
	facts, err := c.factsOf(ctx, row, project, packName)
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

// AnswerTask gives the answer of the person to the first question a role
// of a started task asked that has no answer. The role is resumed with it in the same session, or,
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
	// The answer is recorded at once, even while the turn that asked still
	// runs: the role is given it at its next turn.
	read, err := c.cardOfTask(ctx, id)
	if err != nil {
		return Task{}, err
	}
	asked := read.facts.Unanswered()
	if len(asked) == 0 {
		return Task{}, fmt.Errorf("the question of task %d was answered by another program", id)
	}
	e, err := c.Handoffs()
	if err != nil {
		return Task{}, err
	}
	if err := e.Answer(ctx, asked[0].ID, text); errors.Is(err, db.ErrAnswered) {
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
	case step.kind != atFailed && runFacts(step, Nowhere).Failure() == nil:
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
	project, err := c.db.Project(ctx, row.ProjectID)
	if err != nil {
		return err
	}
	facts, err := c.factsOf(ctx, row, project, DefaultPack)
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

// factsOf reads what the status of a task is derived from, with a pack
// asked for: what is recorded of the card of a started task that is open,
// and what starting it needs for one that is not started.
func (c *Core) factsOf(ctx context.Context, row db.Task, project db.Project, packName string) (status.Facts, error) {
	facts := status.Facts{Closed: status.Closing(row.ClosedAs)}
	card, err := c.cardOf(ctx, row)
	if err != nil {
		return status.Facts{}, err
	}
	if card != nil {
		facts.Card = card.facts
		return facts, nil
	}
	if row.ClosedAs == "" {
		if facts.Start, err = c.startFacts(ctx, project, packName); err != nil {
			return status.Facts{}, err
		}
	}
	return facts, nil
}

// startsOf remembers what starting a task with the default pack needs, per
// project, while one answer is put together.
type startsOf struct {
	c  *Core
	by map[int64]status.StartFacts
}

func (c *Core) starts() *startsOf { return &startsOf{c: c, by: map[int64]status.StartFacts{}} }

// of returns what starting an open task with no card needs, and nothing
// for any other task.
func (s *startsOf) of(ctx context.Context, row db.Task, card *taskCard) (status.StartFacts, error) {
	if row.ClosedAs != "" || card != nil {
		return status.StartFacts{}, nil
	}
	if facts, ok := s.by[row.ProjectID]; ok {
		return facts, nil
	}
	project, err := s.c.db.Project(ctx, row.ProjectID)
	if err != nil {
		return status.StartFacts{}, err
	}
	facts, err := s.c.startFacts(ctx, project, DefaultPack)
	if err != nil {
		return status.StartFacts{}, err
	}
	s.by[row.ProjectID] = facts
	return facts, nil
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
	return c.readCard(ctx, e.Reader(), card)
}

// readCard reads everything recorded of a card, from one reading of its
// handoff records.
func (c *Core) readCard(ctx context.Context, rd *handoff.Reader, card db.Card) (cardRead, error) {
	r := cardRead{card: card}
	var err error
	if r.facts, err = rd.Facts(ctx, card.ID); err != nil {
		return cardRead{}, err
	}
	r.next, r.hasNext = r.facts.Next()
	if r.turns, err = c.db.RoleTurns(ctx, card.ID); err != nil {
		return cardRead{}, err
	}
	if r.setup, err = c.cardSetup(ctx, card.ID); err != nil {
		return cardRead{}, err
	}
	return r, nil
}

// cardSetup reads the last preparation of the worktree of a card, and nil
// before the first.
func (c *Core) cardSetup(ctx context.Context, cardID int64) (*db.CardSetup, error) {
	setup, err := c.db.CardSetup(ctx, cardID)
	switch {
	case err == nil:
		return &setup, nil
	case errors.Is(err, db.ErrNotFound):
		return nil, nil
	}
	return nil, err
}

// startFacts reads what starting a task of a project with a pack needs. A
// survey or a recipe the project stored that cannot be read is said in
// Unreadable, so it keeps only the tasks of that project from starting and
// every list of tasks still reads.
func (c *Core) startFacts(ctx context.Context, project db.Project, packName string) (status.StartFacts, error) {
	lib, err := c.packs()
	if err != nil {
		return status.StartFacts{}, err
	}
	_, carried := lib.Pack(packName)
	start := status.StartFacts{Pack: packName, PackCarried: carried, DefaultBranchKnown: project.DefaultBranch != ""}
	_, surveyed, err := survey.Stored(project.Survey)
	if err != nil {
		start.Unreadable = fmt.Sprintf("The structure of this project as it was stored cannot be read (%v): refresh the project first.", err)
		return start, nil
	}
	start.Surveyed = surveyed
	stored, err := c.storedRecipe(ctx, project)
	var unreadable *unreadableError
	if errors.As(err, &unreadable) {
		start.Unreadable = fmt.Sprintf("The recipe of this project as it was stored cannot be read (%v): change the recipe and confirm it again.", unreadable)
		return start, nil
	}
	if err != nil {
		return status.StartFacts{}, err
	}
	start.RecipeConfirmed = stored != nil && stored.Status.State == status.RecipeConfirmed
	return start, nil
}

// Attention is one thing that waits on the person, with the task it is
// about: a question a role asked, a card that cannot go on by itself, or a
// pull request that can be approved or updated.
type Attention struct {
	// Project is the name of the project of the task.
	Project string `json:"project"`
	// Task is the number of the task, and Title its title.
	Task  int64  `json:"task"`
	Title string `json:"title"`
	// Wait is what waits, as the status of the task says it.
	Wait status.Wait `json:"wait"`
}

// taskCard is what is recorded of the card of a started task that is open:
// the facts its status is derived from, and the card as it is shown.
type taskCard struct {
	facts *status.CardFacts
	view  *Card
}

// statusFacts returns the facts of the card, and nil for no card.
func (t *taskCard) statusFacts() *status.CardFacts {
	if t == nil {
		return nil
	}
	return t.facts
}

// started is what is recorded of the cards of the started tasks that are
// open, and of the closed tasks whose pull request was merged or closed, by
// the number of the task.
type started map[int64]*taskCard

// started reads what is recorded of the card of every started task that is
// open in a project, or in every project for 0, and of every closed task of
// it whose pull request was merged or closed. A task that is not in it
// stands where its closing says: it was not started, or it is closed and its
// card ended with no pull request.
//
// Of the card of a closed task only its pack and its pull request are read,
// all of them in one query, so a closed task costs no read of its own.
// A card whose records cannot be read is in it as unreadable, so one card
// never keeps a board, a list of tasks or a plan from being read.
func (c *Core) started(ctx context.Context, project int64) (started, error) {
	cards, err := c.db.OpenCards(ctx, project)
	if err != nil {
		return nil, err
	}
	ended, err := c.db.EndedCards(ctx, project)
	if err != nil {
		return nil, err
	}
	all := make(started, len(cards)+len(ended))
	for task, card := range ended {
		// The card ended: its worktree is gone, and it shows only its pack
		// and its pull request.
		all[task] = &taskCard{facts: endedFacts(card)}
	}
	if len(cards) == 0 {
		return all, nil
	}
	r, err := c.cardReader()
	if err != nil {
		return nil, err
	}
	for _, card := range cards {
		all[card.TaskID] = r.facts(ctx, card)
	}
	return all, nil
}

// endedFacts is what is read of the card of a closed task whose pull
// request was merged or closed: its card has ended, and what became of its
// pull request is all its status says more than its closing.
func endedFacts(card db.EndedCard) *status.CardFacts {
	state := status.PullRequestClosed
	if card.Merged {
		state = status.PullRequestMerged
	}
	return &status.CardFacts{Pack: card.Pack, PullRequest: status.PullRequestFacts{State: state, Number: card.Number}}
}

// cardOf reads what is recorded of the card of one task, and returns nil
// for a task that was not started, or that is closed with no pull request
// merged or closed.
func (c *Core) cardOf(ctx context.Context, task db.Task) (*taskCard, error) {
	if task.ClosedAs != "" {
		ended, err := c.db.EndedCards(ctx, task.ProjectID)
		if err != nil {
			return nil, err
		}
		if card, ok := ended[task.ID]; ok {
			return &taskCard{facts: endedFacts(card)}, nil
		}
		return nil, nil
	}
	card, err := c.db.CardOfTask(ctx, task.ID)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r, err := c.cardReader()
	if err != nil {
		return nil, err
	}
	return r.facts(ctx, card), nil
}

// cardReader reads the facts of cards, with one handoff engine, one library
// of packs, one look at the branches of each clone and one look at which
// program runs the cards, for a whole read.
type cardReader struct {
	core   *Core
	engine *handoff.Reader
	packs  *pack.Library
	runner Where
}

func (c *Core) cardReader() (cardReader, error) {
	packs, err := c.packs()
	if err != nil {
		return cardReader{}, err
	}
	return cardReader{core: c, engine: handoff.New(c.db, c.home, packs, c.now).Reader(), packs: packs, runner: c.cardsRunBy()}, nil
}

// facts reads what the status of a card is derived from: what the handoff
// engine recorded of it, in one reading, and what the runner of cards
// recorded of its turns and its preparation, as plain facts. It decides
// nothing but what the records say runs next (stepOf). A card whose records
// cannot be read is unreadable, with why, and with the roles of its pack
// when this program carries it.
//
// PullRequest is read from the records of the end of the card
// (pullRequestSummary).
func (r cardReader) facts(ctx context.Context, card db.Card) *taskCard {
	read, err := r.core.readCard(ctx, r.engine, card)
	if err != nil {
		facts := &status.CardFacts{Pack: card.Pack, Unreadable: err.Error()}
		if p, carried := r.packs.Pack(card.Pack); carried {
			for _, role := range p.RoleNames() {
				facts.Roles = append(facts.Roles, status.RoleFacts{Name: role})
			}
		}
		return &taskCard{facts: facts, view: r.core.cardBase(card, r.runner)}
	}
	recorded := read.facts
	facts := &status.CardFacts{Pack: card.Pack, FullyRun: recorded.FullyRun}
	for _, role := range recorded.Roles {
		facts.Roles = append(facts.Roles, status.RoleFacts{Name: role.Name, HandedOn: recorded.HandedOn(role.Name)})
	}
	if read.hasNext {
		facts.Next = read.next.Role
	}
	for _, asked := range recorded.Unanswered() {
		facts.Questions = append(facts.Questions, status.Question{ID: asked.ID, Role: asked.Role, Text: asked.Text})
	}
	step := stepOf(read, false)
	facts.Run = runFacts(step, r.runner)
	view := r.core.cardView(read, step, r.runner)
	pr, err := r.core.pullRequestSummary(ctx, read)
	if err != nil {
		facts.Unreadable = err.Error()
		return &taskCard{facts: facts, view: view}
	}
	facts.PullRequest = pr
	return &taskCard{facts: facts, view: view}
}

// runFacts says what the runner of cards knows of a card, from what its
// records say it is at and which program runs the cards.
//
// A turn or a preparation recorded as going on runs where the cards are
// run, unless the runner said the turn waits for a slot. One recorded going
// on, or waiting, while no program runs the cards was left by a program
// that stopped, and runs nowhere until one does.
func runFacts(step cardStep, runner Where) status.RunFacts {
	var run status.RunFacts
	switch step.kind {
	case atGoing:
		if t := step.going; t != nil && t.StartedAt.IsZero() && t.Reason != "" {
			if runner != Nowhere {
				run.Queued = t.Reason
			}
			break
		}
		switch runner {
		case Here:
			run.Running = status.RunningHere
		case Elsewhere:
			run.Running = status.RunningElsewhere
		}
	case atTurn:
		if automatic(step.step) {
			run.Resumes = &status.Resumes{Role: step.role, Count: step.resumes, Bound: maxAutomatic}
		}
	case atFailed:
		if step.prepare {
			run.Preparation = step.reason
			break
		}
		run.Failed = &status.FailedTurn{Role: step.role, Reason: step.reason}
	}
	return run
}

// cardBase is what a card shows before anything of its records is read.
func (c *Core) cardBase(card db.Card, runner Where) *Card {
	return &Card{
		Pack: card.Pack, Branch: card.Branch, StartedAt: card.StartedAt,
		Worktree: c.home.CardDir(strconv.FormatInt(card.ID, 10)), Runner: runner,
	}
}

// of returns what is recorded of the cards of some tasks, in their order,
// leaving out the tasks that have none.
func (s started) of(tasks []db.Task) []status.CardFacts {
	var cards []status.CardFacts
	for _, task := range tasks {
		if card := s[task.ID]; card != nil {
			cards = append(cards, *card.facts)
		}
	}
	return cards
}

// attention lists what waits on the person in every project, whichever
// projects a board shows: for each started task, project after project in
// the order of the board, what its status says waits.
func (c *Core) attention(ctx context.Context, cards started) ([]Attention, error) {
	list := []Attention{}
	if len(cards) == 0 {
		return list, nil
	}
	projects, err := c.db.Projects(ctx)
	if err != nil {
		return nil, err
	}
	open, err := c.db.OpenTasks(ctx, 0)
	if err != nil {
		return nil, err
	}
	for _, project := range projects {
		for _, row := range open {
			card := cards[row.ID]
			if row.ProjectID != project.ID || card == nil {
				continue
			}
			for _, wait := range statusOf(row, card.facts, status.StartFacts{}).Waits {
				list = append(list, Attention{Project: project.Name, Task: row.ID, Title: row.Title, Wait: wait})
			}
		}
	}
	return list, nil
}

// cardView writes what is recorded of a card as the command prints it and
// the window draws it.
func (c *Core) cardView(r cardRead, step cardStep, runner Where) *Card {
	view := c.cardBase(r.card, runner)
	id := strconv.FormatInt(r.card.ID, 10)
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
	if lib, err := c.packs(); err == nil {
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
