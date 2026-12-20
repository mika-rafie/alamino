package core

import (
	"context"
	"errors"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/status"
)

// Attention is one thing that waits on the person, with the task it is
// about: a question a role asked, a card that cannot go on by itself, or a
// pull request that can be approved.
type Attention struct {
	// Project is the name of the project of the task.
	Project string `json:"project"`
	// Task is the number of the task, and Title its title.
	Task  int64  `json:"task"`
	Title string `json:"title"`
	// Wait is what waits, as the status of the task says it.
	Wait status.Wait `json:"wait"`
}

// started is what is recorded of the cards of the started tasks that are
// open, and of the closed tasks whose pull request was merged, by the number
// of the task.
type started map[int64]*status.CardFacts

// started reads what is recorded of the card of every started task that is
// open in a project, or in every project for 0, and of every closed task of
// it whose pull request was merged. A task that is not in it stands where
// its closing says: it was not started, or it is closed and its card ended
// without a merge.
//
// Of a merged card of a closed task only its pack and its pull request are
// read, all of them in one query, so a closed task costs no read of its own.
// A card whose records cannot be read is in it as unreadable, so one card
// never keeps a board, a list of tasks or a plan from being read.
func (c *Core) started(ctx context.Context, project int64) (started, error) {
	cards, err := c.db.OpenCards(ctx, project)
	if err != nil {
		return nil, err
	}
	merged, err := c.db.MergedCards(ctx, project)
	if err != nil {
		return nil, err
	}
	all := make(started, len(cards)+len(merged))
	for task, card := range merged {
		all[task] = mergedFacts(card)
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

// mergedFacts is what is read of the card of a closed task whose pull
// request was merged: its card has ended, and the merge is all its status
// says more than its closing.
func mergedFacts(card db.MergedCard) *status.CardFacts {
	return &status.CardFacts{Pack: card.Pack, PullRequest: status.PullRequestFacts{State: status.PullRequestMerged, Number: card.Number}}
}

// cardOf reads what is recorded of the card of one task, and returns nil
// for a task that was not started, or that is closed without a merged pull
// request.
func (c *Core) cardOf(ctx context.Context, task db.Task) (*status.CardFacts, error) {
	if task.ClosedAs != "" {
		merged, err := c.db.MergedCards(ctx, task.ProjectID)
		if err != nil {
			return nil, err
		}
		if card, ok := merged[task.ID]; ok {
			return mergedFacts(card), nil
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
// of packs and one look at the branches of each clone for a whole read.
type cardReader struct {
	core   *Core
	engine *handoff.Reader
	packs  *pack.Library
}

func (c *Core) cardReader() (cardReader, error) {
	packs, err := c.packs()
	if err != nil {
		return cardReader{}, err
	}
	return cardReader{core: c, engine: handoff.New(c.db, c.home, packs, c.now).Reader(), packs: packs}, nil
}

// facts reads what the status of a card is derived from: what the handoff
// engine recorded of it, in one reading, as plain facts. It decides
// nothing. A card whose records cannot be read is unreadable, with why, and
// with the roles of its pack when this program carries it.
//
// Run is left as it is, which says that no turn runs, is queued or failed:
// nothing records a turn yet, and the change that runs cards sets it here.
// PullRequest is read from the records of the end of the card
// (pullRequestSummary).
func (r cardReader) facts(ctx context.Context, card db.Card) *status.CardFacts {
	recorded, err := r.engine.Facts(ctx, card.ID)
	if err != nil {
		facts := &status.CardFacts{Pack: card.Pack, Unreadable: err.Error()}
		if p, carried := r.packs.Pack(card.Pack); carried {
			for _, role := range p.RoleNames() {
				facts.Roles = append(facts.Roles, status.RoleFacts{Name: role})
			}
		}
		return facts
	}
	facts := &status.CardFacts{Pack: card.Pack, FullyRun: recorded.FullyRun}
	for _, role := range recorded.Roles {
		facts.Roles = append(facts.Roles, status.RoleFacts{Name: role.Name, HandedOn: recorded.HandedOn(role.Name)})
	}
	if turn, has := recorded.Next(); has {
		facts.Next = turn.Role
	}
	for _, asked := range recorded.Unanswered() {
		facts.Questions = append(facts.Questions, status.Question{ID: asked.ID, Role: asked.Role, Text: asked.Text})
	}
	pr, err := r.core.pullRequestSummary(ctx, card, recorded)
	if err != nil {
		facts.Unreadable = err.Error()
		return facts
	}
	facts.PullRequest = pr
	return facts
}

// of returns what is recorded of the cards of some tasks, in their order,
// leaving out the tasks that have none.
func (s started) of(tasks []db.Task) []status.CardFacts {
	var cards []status.CardFacts
	for _, task := range tasks {
		if card := s[task.ID]; card != nil {
			cards = append(cards, *card)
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
			for _, wait := range statusOf(row, card).Waits {
				list = append(list, Attention{Project: project.Name, Task: row.ID, Title: row.Title, Wait: wait})
			}
		}
	}
	return list, nil
}
