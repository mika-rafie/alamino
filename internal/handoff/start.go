package handoff

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/git"
	"github.com/mika-rafie/alamino/internal/paths"
)

// ErrNoPack is returned when a card is started with a pack the program does
// not carry.
var ErrNoPack = errors.New("no such pack")

// Start starts a card of an open task with a pack: it fetches the default
// branch of the project's origin into the app's clone, records the card on a
// branch of its own made from that commit, with the task waiting for the
// pack's entry role, and checks the branch out into the card's worktree.
//
// The card is recorded before its worktree is made, so a program that stops
// in between leaves a card whose worktree EnsureWorktree makes, and never a
// worktree no card owns.
func (e *Engine) Start(ctx context.Context, taskID int64, packName string) (db.Card, error) {
	p, ok := e.packs.Pack(packName)
	if !ok {
		return db.Card{}, fmt.Errorf("%w: %q", ErrNoPack, packName)
	}
	task, err := e.db.Task(ctx, taskID)
	if err != nil {
		return db.Card{}, err
	}
	if _, err := e.db.CardOfTask(ctx, task.ID); err == nil {
		return db.Card{}, db.ErrCardExists
	} else if !errors.Is(err, db.ErrNotFound) {
		return db.Card{}, err
	}
	project, err := e.db.Project(ctx, task.ProjectID)
	if err != nil {
		return db.Card{}, err
	}
	if project.DefaultBranch == "" {
		return db.Card{}, fmt.Errorf("the default branch of %s is not known yet: refresh the project", project.Name)
	}
	repo := e.cloneOf(task)
	base, err := repo.Fetch(ctx, project.DefaultBranch)
	if err != nil {
		return db.Card{}, err
	}
	branch := BranchName(task)
	if _, err := repo.BranchHead(ctx, branch); err == nil {
		return db.Card{}, fmt.Errorf("the app's clone of %s has a branch %s already, which no card owns", project.Name, branch)
	}
	card, err := e.db.StartCard(ctx, db.NewCard{
		TaskID: task.ID, Pack: p.Name(), Branch: branch, BaseCommit: base, Entry: p.Entry().Name, At: e.now(),
	})
	if err != nil {
		return db.Card{}, err
	}
	return card, e.EnsureWorktree(ctx, card)
}

// BranchName is the branch of the card of a task in the app's clone: the
// number of the task and the words of its title.
func BranchName(task db.Task) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(task.Title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			if b.Len() >= maxSlug {
				break
			}
			continue
		}
		dash = true
	}
	name := "alamino/" + strconv.FormatInt(task.ID, 10)
	if b.Len() > 0 {
		name += "-" + strings.TrimSuffix(b.String(), "-")
	}
	return name
}

// maxSlug bounds the words of a title in a branch name.
const maxSlug = 40

// EnsureWorktree makes the worktree of a card when it is missing, on the
// card's branch where the branch is. A folder left there that is not the
// card's worktree is removed first: the home is the app's own.
//
// It holds the lock of the card while it looks and makes, so the program
// that starts a card and the one that runs the cards never make the worktree
// both, and neither removes what the other is making.
func (e *Engine) EnsureWorktree(ctx context.Context, card db.Card) (err error) {
	dir := e.CardDir(card.ID)
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return fmt.Errorf("make the folder of the cards: %w", err)
	}
	lock, err := filelock.Wait(ctx, e.home.CardLock(strconv.FormatInt(card.ID, 10)))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Unlock()) }()
	if isWorktree(ctx, dir) {
		return nil
	}
	task, err := e.db.Task(ctx, card.TaskID)
	if err != nil {
		return err
	}
	repo := e.cloneOf(task)
	// What is left there goes, and the clone forgets a worktree whose
	// folder is gone, or it would refuse to make it again.
	if err := repo.RemoveWorktree(ctx, dir); err != nil {
		return err
	}
	return repo.AddBranchWorktree(ctx, dir, card.Branch, card.BaseCommit)
}

// isWorktree says a folder is the top of a working tree.
func isWorktree(ctx context.Context, dir string) bool {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return false
	}
	top, err := git.Run(ctx, dir, "rev-parse", "--show-toplevel")
	return err == nil && paths.Canonical(filepath.FromSlash(top)) == paths.Canonical(dir)
}
