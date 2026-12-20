// Package handoff is the handoff engine: how a card goes down the roles of
// its pack, as swarm-forge's handoff protocol specifies it, with one
// worktree per card.
//
// A card is a task started with a pack. It has a branch of the app's clone
// and one worktree under the home, and its roles run in that worktree one
// after the other. What they send each other is stored in the database: a
// handoff, and an inbox item for each role it reaches. A role takes its next
// item with ready_for_next.sh, ends it with done_with_current.sh, and hands
// its committed work on with swarm_handoff.sh, through the audit gate. Those
// helper commands are the alamino program (WriteShims).
//
// One worktree per card changes three things from swarm-forge. Receiving a
// handoff merges nothing: the commit handed off is already in the worktree,
// and receiving checks that it is. A merge-only copy (a copy back by the
// propagation of the sender, and every handoff of the last role, which is
// the terminal broadcast) is stored delivered and completed, and no role
// runs for it. A batch never spans cards, since a role's inbox is the
// card's.
package handoff

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/clone"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/git"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/paths"
)

// Engine moves the cards of the app's home down their packs.
type Engine struct {
	db    *db.DB
	home  *paths.Paths
	packs *pack.Library
	now   func() time.Time
}

// New returns the engine of a home, whose cards go down the packs of a
// library.
func New(database *db.DB, home *paths.Paths, packs *pack.Library, now func() time.Time) *Engine {
	return &Engine{db: database, home: home, packs: packs, now: now}
}

// Refusal is a helper command that changed nothing, with what the role
// reads to put it right.
type Refusal struct {
	// Code is the exit code of the helper: 2 for work in a state the helper
	// will not guess about, and 1 for anything else.
	Code int
	// Lines are what the role reads.
	Lines []string
}

func (r *Refusal) Error() string { return strings.Join(r.Lines, "\n") }

func refuse(code int, format string, args ...any) *Refusal {
	return &Refusal{Code: code, Lines: strings.Split(fmt.Sprintf(format, args...), "\n")}
}

// Seat is a role of a card, as a helper command acts for it.
type Seat struct {
	Card db.Card
	Pack *pack.Pack
	// Role is the role. It is the zero Role for a seat of the card only.
	Role pack.Role
	// Dir is the card's worktree.
	Dir string
}

// CardDir is the worktree of a card.
func (e *Engine) CardDir(cardID int64) string {
	return e.home.CardDir(strconv.FormatInt(cardID, 10))
}

// SeatAt finds the card whose worktree holds a folder, and the role a
// helper command acts for there: the role named, or when none is, the role
// that has work in process on the card. A role is named by SWARMFORGE_ROLE,
// as the role files say.
func (e *Engine) SeatAt(ctx context.Context, dir, role string) (Seat, error) {
	seat, err := e.CardAt(ctx, dir)
	if err != nil {
		return Seat{}, err
	}
	if role == "" {
		r, err := e.db.CardRecords(ctx, seat.Card.ID)
		if err != nil {
			return Seat{}, err
		}
		for _, item := range r.Items {
			if item.InProcess() {
				role = item.Role
				break
			}
		}
		if role == "" {
			return Seat{}, refuse(1, "Set SWARMFORGE_ROLE: no role of this card has work in process.")
		}
	}
	found, ok := seat.Pack.Role(role)
	if !ok {
		return Seat{}, refuse(1, "Unknown role: %s", role)
	}
	seat.Role = found
	return seat, nil
}

// CardAt finds the card whose worktree holds a folder.
func (e *Engine) CardAt(ctx context.Context, dir string) (Seat, error) {
	notCard := refuse(1, "Run this in the worktree of a card: %s is not one.", dir)
	rel, err := filepath.Rel(paths.Canonical(e.home.CardsDir()), paths.Canonical(dir))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return Seat{}, notCard
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	id, err := strconv.ParseInt(first, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != first {
		return Seat{}, notCard
	}
	card, err := e.db.Card(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return Seat{}, notCard
	}
	if err != nil {
		return Seat{}, err
	}
	p, err := e.pack(card)
	if err != nil {
		return Seat{}, err
	}
	return Seat{Card: card, Pack: p, Dir: e.CardDir(card.ID)}, nil
}

func (e *Engine) pack(card db.Card) (*pack.Pack, error) {
	p, ok := e.packs.Pack(card.Pack)
	if !ok {
		return nil, fmt.Errorf("card %d goes down the pack %q, which this program does not carry", card.ID, card.Pack)
	}
	return p, nil
}

// Item is an inbox item as its role reads it.
type Item struct {
	// ID is the number of the inbox item.
	ID int64
	// From is the role that sent it, and empty for the task the app gives.
	From string
	// Type is db.HandoffTask, db.HandoffGit or db.HandoffNote.
	Type     string
	Priority int
	// TaskName is the title of the card's task.
	TaskName string
	// Commit is the full id of the commit of a git_handoff.
	Commit string
	// Payload is what the role is asked to do.
	Payload string
	// Return is the return the item gives the card back with, a send back
	// or an update from base that conflicts, and nil for any other item.
	Return *db.Return
}

// shortCommit is how a commit is written to a role: its first ten
// characters, as swarm-forge writes a handoff's commit.
func shortCommit(commit string) string {
	if len(commit) > 10 {
		return commit[:10]
	}
	return commit
}

// payload is what a role is asked to do by a handoff, and by the return it
// gives the card back with, when it is one. It is made when it is read, from
// what was stored.
func payload(h db.Handoff, task db.Task, ret *db.Return) string {
	const reread = "Re-read your role and constitution.\n\n"
	switch h.Type {
	case db.HandoffGit:
		return reread + "merge_and_process.sh " + h.Sender + " " + shortCommit(h.Commit) + "\n"
	case db.HandoffNote:
		return reread + h.Message + "\n"
	}
	text := reread
	switch {
	case ret == nil:
	case ret.Kind == db.ReturnSendBack:
		text += "The person sent this card back from its pull request, with the comment below.\n" +
			"The card goes down the pack again from you, on the same branch, and its pull request stays open.\n\n" +
			"The comment:\n" + withEnd(ret.Comment) + "\nThe task:\n"
	default:
		text += "The app merged commit " + shortCommit(ret.Merged) + " of the default branch into the card's branch, and the merge conflicts.\n" +
			"The conflict is left in this worktree: resolve it, commit the merge, and hand the card on.\n" +
			"The card goes down the pack again from you, on the same branch, and its pull request stays open.\n" +
			"If git status shows no merge in progress, run git merge " + ret.Merged + " first.\n\nThe task:\n"
	}
	text += task.Title + "\n"
	if task.Body != "" {
		text += "\n" + task.Body + "\n"
	}
	return text
}

// withEnd ends a text with a line feed.
func withEnd(text string) string {
	if strings.HasSuffix(text, "\n") {
		return text
	}
	return text + "\n"
}

func itemOf(r db.CardRecords, item db.InboxItem) Item {
	h, _ := r.Handoff(item.HandoffID)
	var ret *db.Return
	if h.Type == db.HandoffTask {
		if found, ok := r.ReturnOf(h.ID); ok {
			ret = &found
		}
	}
	return Item{
		ID: item.ID, From: h.Sender, Type: h.Type, Priority: h.Priority,
		TaskName: r.Task.Title, Commit: h.Commit, Payload: payload(h, r.Task, ret), Return: ret,
	}
}

// inProcess returns the items of the card in process, of one role or of
// every role when role is empty.
func inProcess(r db.CardRecords, role string) []db.InboxItem {
	var items []db.InboxItem
	for _, item := range r.Items {
		if item.InProcess() && (role == "" || item.Role == role) {
			items = append(items, item)
		}
	}
	return items
}

// waiting returns the items of a role that wait, in the order the role
// takes them: by priority, then in the order they were sent.
func waiting(r db.CardRecords, role string) []db.InboxItem {
	var items []db.InboxItem
	for _, item := range r.Items {
		if item.Waiting() && (role == "" || item.Role == role) {
			items = append(items, item)
		}
	}
	priority := func(item db.InboxItem) int {
		h, _ := r.Handoff(item.HandoffID)
		return h.Priority
	}
	slices.SortStableFunc(items, func(a, b db.InboxItem) int {
		if pa, pb := priority(a), priority(b); pa != pb {
			return pa - pb
		}
		return int(a.HandoffID - b.HandoffID)
	})
	return items
}

func ids(items []db.InboxItem) []int64 {
	list := make([]int64, len(items))
	for i, item := range items {
		list[i] = item.ID
	}
	return list
}

// head is the commit the worktree of a card is at.
func head(ctx context.Context, dir string) (string, error) {
	commit, err := git.Run(ctx, dir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", fmt.Errorf("read the commit of the card's worktree: %w", err)
	}
	return commit, nil
}

// holds says whether the history of the worktree's HEAD holds a commit.
func holds(ctx context.Context, dir, commit string) bool {
	_, err := git.Run(ctx, dir, "merge-base", "--is-ancestor", commit, "HEAD")
	return err == nil
}

// checkHeld refuses an item whose commit the worktree does not hold. With
// one worktree per card, the commit a role handed off is already there, so
// receiving it merges nothing and checks that it is.
func checkHeld(ctx context.Context, dir string, r db.CardRecords, items []db.InboxItem) error {
	for _, item := range items {
		h, _ := r.Handoff(item.HandoffID)
		if h.Type == db.HandoffGit && !holds(ctx, dir, h.Commit) {
			return refuse(1, "The worktree does not hold %s, which %s handed off: its history was changed after the handoff.", shortCommit(h.Commit), h.Sender)
		}
	}
	return nil
}

// Received is what ready_for_next.sh gives a role.
type Received struct {
	// Items are the items the role works on now, in order. There is none
	// when nothing waits for the role.
	Items []Item
	// Batch says the role receives in batch mode, so the items are one
	// batch.
	Batch bool
	// Resumed says the items were in process already.
	Resumed bool
}

// Receive gives a role of a card its work: what it has in process, or else
// the first item that waits for it, by priority, or in batch mode every item
// that waits at that priority. It refuses while another role of the card
// has work in process, since they share the worktree.
func (e *Engine) Receive(ctx context.Context, s Seat) (Received, error) {
	at, err := head(ctx, s.Dir)
	if err != nil {
		return Received{}, err
	}
	batch := s.Role.Receive == pack.ReceiveBatch
	out := Received{Batch: batch}
	err = e.db.ChangeCard(ctx, s.Card.ID, func(r db.CardRecords, c *db.CardChange) error {
		for _, item := range inProcess(r, "") {
			if item.Role != s.Role.Name {
				return refuse(2, "BUSY: %s is working on this card, in the same worktree. Run ready_for_next.sh once it is done.", item.Role)
			}
		}
		mine := inProcess(r, s.Role.Name)
		if len(mine) > 0 {
			if !batch && len(mine) > 1 {
				return refuse(2, "AMBIGUOUS_TASK_STATE: %d items are in process for %s, which receives one at a time.", len(mine), s.Role.Name)
			}
			if err := checkHeld(ctx, s.Dir, r, mine); err != nil {
				return err
			}
			out.Resumed = true
			out.Items = items(r, mine)
			return nil
		}
		next := waiting(r, s.Role.Name)
		if len(next) == 0 {
			return nil
		}
		take := next[:1]
		if batch {
			first, _ := r.Handoff(next[0].HandoffID)
			take = slices.DeleteFunc(slices.Clone(next), func(item db.InboxItem) bool {
				h, _ := r.Handoff(item.HandoffID)
				return h.Priority != first.Priority
			})
		}
		if err := checkHeld(ctx, s.Dir, r, take); err != nil {
			return err
		}
		if err := c.Dequeue(ids(take), at, e.now()); err != nil {
			return err
		}
		out.Items = items(r, take)
		return nil
	})
	if err != nil {
		return Received{}, err
	}
	return out, nil
}

func items(r db.CardRecords, list []db.InboxItem) []Item {
	out := make([]Item, len(list))
	for i, item := range list {
		out[i] = itemOf(r, item)
	}
	return out
}

// Completed is what done_with_current.sh tells a role.
type Completed struct {
	// Items are the numbers of the items completed.
	Items []int64
	// Batch says they were one batch.
	Batch bool
	// MailWaiting says more items wait for the role.
	MailWaiting bool
}

// Done completes the work a role has in process: its item, or its batch.
// It takes nothing new: ready_for_next.sh does.
func (e *Engine) Done(ctx context.Context, s Seat) (Completed, error) {
	var out Completed
	err := e.db.ChangeCard(ctx, s.Card.ID, func(r db.CardRecords, c *db.CardChange) (err error) {
		out, err = e.complete(r, c, s.Role)
		return err
	})
	return out, err
}

func (e *Engine) complete(r db.CardRecords, c *db.CardChange, role pack.Role) (Completed, error) {
	batch := role.Receive == pack.ReceiveBatch
	mine := inProcess(r, role.Name)
	switch {
	case len(mine) == 0 && batch:
		return Completed{}, refuse(1, "NO_CURRENT_BATCH")
	case len(mine) == 0:
		return Completed{}, refuse(1, "NO_CURRENT_TASK")
	case !batch && len(mine) > 1:
		return Completed{}, refuse(2, "AMBIGUOUS_TASK_STATE: %d items are in process for %s, which receives one at a time.", len(mine), role.Name)
	}
	if err := c.Complete(ids(mine), e.now()); err != nil {
		return Completed{}, err
	}
	return Completed{Items: ids(mine), Batch: batch, MailWaiting: len(waiting(r, role.Name)) > 0}, nil
}

// Merged checks that the worktree of a card holds a commit a role handed
// off, which is what merge_and_process.sh does with one worktree per card:
// there is nothing to merge. It returns the commit as a role writes it.
func (e *Engine) Merged(ctx context.Context, s Seat, sender, commit string) (string, error) {
	if _, ok := s.Pack.Role(sender); !ok {
		return "", refuse(1, "Unknown role: %s", sender)
	}
	if commit == "" || strings.HasPrefix(commit, "-") {
		return "", refuse(1, "%q is not a commit.", commit)
	}
	full, err := git.Run(ctx, s.Dir, "rev-parse", "--verify", "--quiet", commit+"^{commit}")
	if err != nil {
		return "", refuse(1, "%s is not a commit of this card's worktree.", commit)
	}
	if !holds(ctx, s.Dir, full) {
		return "", refuse(1, "The worktree does not hold %s, which %s handed off: its history was changed after the handoff.", shortCommit(full), sender)
	}
	return shortCommit(full), nil
}

// readSmall reads a file a role wrote for a helper command, which is short
// text.
func readSmall(path, what string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, refuse(1, "%s not found: %s", what, path)
	}
	if info.Size() > maxFile {
		return nil, refuse(1, "%s is longer than %d bytes: %s", what, maxFile, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return data, nil
}

// maxFile bounds a draft or a question a role writes.
const maxFile = 64 << 10

// cloneOf is the app's clone of the project of a card's task.
func (e *Engine) cloneOf(task db.Task) clone.Clone {
	return clone.At(e.home.CloneDir(strconv.FormatInt(task.ProjectID, 10)))
}
