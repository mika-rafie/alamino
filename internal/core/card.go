package core

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/handoff"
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
// open, by the number of the task.
type started map[int64]*status.CardFacts

// started reads what is recorded of the card of every started task that is
// open. A task that is not in it stands where its closing says: it was not
// started, or it is closed and its card has ended.
func (c *Core) started(ctx context.Context) (started, error) {
	cards, err := c.db.Cards(ctx)
	if err != nil || len(cards) == 0 {
		return started{}, err
	}
	engine, err := c.Handoffs()
	if err != nil {
		return nil, err
	}
	all := make(started, len(cards))
	for _, card := range cards {
		if all[card.TaskID], err = cardFacts(ctx, engine, card); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// cardOf reads what is recorded of the card of one task, and returns nil
// for a task that was not started or that is closed.
func (c *Core) cardOf(ctx context.Context, task db.Task) (*status.CardFacts, error) {
	if task.ClosedAs != "" {
		return nil, nil
	}
	card, err := c.db.CardOfTask(ctx, task.ID)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	engine, err := c.Handoffs()
	if err != nil {
		return nil, err
	}
	return cardFacts(ctx, engine, card)
}

// cardFacts reads what the status of a card is derived from: what the
// handoff engine recorded of it, in one reading, as plain facts. It decides
// nothing.
//
// Run and PullRequest are left as they are, which says that no turn runs, is
// queued or failed, and that the card has no pull request: nothing records a
// turn or a pull request yet. The change that runs cards sets Run here, and
// the change that ends them sets PullRequest.
func cardFacts(ctx context.Context, engine *handoff.Engine, card db.Card) (*status.CardFacts, error) {
	recorded, err := engine.Facts(ctx, card.ID)
	if err != nil {
		return nil, err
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
	return facts, nil
}

// packsOf returns the packs the cards of some tasks go down, each once, in
// the order of their names, with their roles in order.
func (s started) packsOf(tasks []db.Task) []status.PackRoles {
	var packs []status.PackRoles
	for _, task := range tasks {
		card := s[task.ID]
		if card == nil || slices.ContainsFunc(packs, func(p status.PackRoles) bool { return p.Name == card.Pack }) {
			continue
		}
		pack := status.PackRoles{Name: card.Pack}
		for _, role := range card.Roles {
			pack.Roles = append(pack.Roles, role.Name)
		}
		packs = append(packs, pack)
	}
	slices.SortFunc(packs, func(a, b status.PackRoles) int { return strings.Compare(a.Name, b.Name) })
	return packs
}

// attention lists what waits on the person in the bands of a board: for
// each started task, what its status says waits.
func attention(bands []ProjectBoard) []Attention {
	list := []Attention{}
	for _, band := range bands {
		for _, task := range band.Cards {
			for _, wait := range task.Status.Waits {
				list = append(list, Attention{Project: band.Name, Task: task.ID, Title: task.Title, Wait: wait})
			}
		}
	}
	return list
}
