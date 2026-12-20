package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"github.com/mika-rafie/alamino/internal/clone"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/scm"
	"github.com/mika-rafie/alamino/internal/status"
)

// Update is what an update of a card from its base did.
type Update struct {
	// PullRequest is the pull request of the card once the update ended.
	PullRequest PullRequest `json:"pullRequest"`
	// Merged is the commit of the default branch the update merged, and
	// UpToDate says the card's branch had it already, so nothing was
	// merged.
	Merged   string `json:"merged"`
	UpToDate bool   `json:"upToDate"`
	// BroughtUpToDate says the branch had the default branch already, from
	// an earlier update that merged it, and the pull request, which did not
	// show that merge, was brought up to date with it.
	BroughtUpToDate bool `json:"broughtUpToDate"`
	// Made is the merge commit of a clean merge, which the pull request
	// shows once it was tested, measured and pushed.
	Made string `json:"made"`
	// Conflicts are the files a merge left in conflict in the card's
	// worktree, and Role the role of the pack it gave the card to.
	Conflicts []string `json:"conflicts"`
	Role      string   `json:"role"`
	// Undid says what the update undid before it merged, or is empty
	// (undoStray).
	Undid string `json:"undid"`
}

// SentBack is what a send back did.
type SentBack struct {
	// PullRequest is the pull request of the card once it was sent back.
	PullRequest PullRequest `json:"pullRequest"`
	// Undid says what the send back undid first, or is empty (undoStray).
	Undid string `json:"undid"`
	// FoundPosted says the comment was on the pull request already, from an
	// earlier try that gh did not confirm, so it was not posted again.
	FoundPosted bool `json:"foundPosted"`
}

// SendBack gives the card of an open pull request back to its pack with a
// person's comment: the comment is posted on the pull request, then
// delivered to the entry role of the pack, and the card goes down the whole
// pack again on the same branch while the pull request stays open. Once it
// went down its pack again, Open brings the pull request up to date, and
// Approve waits until then.
//
// It is refused when the status disables Send back. The comment reaches gh
// on its standard input and the role as data, never as a command.
func (c *Core) SendBack(ctx context.Context, taskID int64, comment string) (SentBack, error) {
	text, err := checkedBlock("the comment", comment, maxBodyLength)
	if err != nil {
		return SentBack{}, err
	}
	if text == "" {
		return SentBack{}, errors.New("the comment is empty: say what the roles are to change")
	}
	var sent SentBack
	if err := c.underAskedLock(ctx, taskID, status.SendBack, func(e cardEnd) (err error) {
		if sent.Undid, err = c.undoStray(ctx, e); err != nil {
			return err
		}
		host, err := c.hostOf(e.project)
		if err != nil {
			return err
		}
		// The comment goes first: a person who sees it on GitHub knows why
		// the card goes down its pack again, and a comment gh refused gives
		// nothing back. The try is recorded before it is posted, with the
		// comments of that text the person had then, so a comment of the
		// same text they wrote themselves stays theirs, and one more since
		// the first try is the one an earlier try posted, which is not
		// posted twice.
		same, err := sameComments(ctx, host, e.pr.Number, text)
		if err != nil {
			return err
		}
		seen, err := c.db.SendBackTried(ctx, e.card.ID, text, same)
		if err != nil {
			return err
		}
		sent.FoundPosted = same > seen
		if !sent.FoundPosted {
			if err := host.Comment(ctx, e.pr.Number, text); err != nil {
				return fmt.Errorf("gh did not confirm the comment on pull request #%d, so the card was not sent back, and sending it back again posts the comment only if it is not there: %w", e.pr.Number, err)
			}
		}
		engine, err := c.Handoffs()
		if err != nil {
			return err
		}
		if err := engine.SendBack(ctx, e.card.ID, text, e.work.Head); err != nil {
			return fmt.Errorf("the comment was posted on pull request #%d, and sending the card back failed: %w", e.pr.Number, err)
		}
		return nil
	}); err != nil {
		return SentBack{}, err
	}
	sent.PullRequest, err = c.PullRequest(ctx, taskID)
	return sent, err
}

// UpdateFromBase brings the default branch into the card of an open pull
// request. It fetches the default branch from origin, and merges it into
// the card's branch when the branch does not have it yet.
//
// A clean merge is made in the app's clone, recorded, and the card's
// worktree moved to it; then the pull request is brought up to date: the
// merge is tested and measured, pushed, and the pull request shows it. A
// merge that conflicts is left in progress in the card's worktree and given
// to the role of the pack that writes the change, and the card goes down
// the pack again from that role.
//
// It is refused when the status disables Update from base, so while the
// card's worktree holds a merge in progress or a change no role committed,
// and when the default branch has a file the worktree holds untracked,
// which a merge would write over.
//
// progress is told how it goes, as an opening's is: Begun once the update
// is noted, then the measurements and the push of bringing the pull request
// up to date. The update is noted as an opening of this program, so its
// status says so and StopOpening stops it, as a stop of ctx and closing the
// core do. A stop is let in only where it leaves nothing half done: before
// the merge, when nothing was merged, and while the pull request is brought
// up to date, when the merge is recorded and the branch at it, so Open
// brings the pull request up to date as it does after a send back. The
// merge, its record and the move of the worktree, or the conflict and the
// return that gives it to a role, are never cut in between.
func (c *Core) UpdateFromBase(ctx context.Context, taskID int64, progress OpenProgress) (Update, error) {
	// Close waits for the answer, which is read once the update ended.
	answered := func() {}
	defer func() { answered() }()
	var done Update
	if err := c.underAskedLock(ctx, taskID, status.UpdateFromBase, func(e cardEnd) (err error) {
		run, end, finished, err := c.startOpening(ctx, e.card.ID, true)
		if err != nil {
			return err
		}
		answered = finished
		// The update has ended before its answer is read, so the answer says
		// so: what the stop left, from what update answered, and the error
		// of a step that went wrong meanwhile, which is not the stop.
		defer func() {
			if err != nil && run.Err() != nil && !errors.As(err, new(*stopped)) {
				what := fmt.Sprintf("updating task %d from its base was stopped, and nothing was merged", taskID)
				if done.Made != "" {
					what = fmt.Sprintf("updating task %d from its base was stopped once the default branch was merged as %s, and the pull request was not brought up to date", taskID, short(done.Made))
				}
				if !errors.Is(err, run.Err()) {
					what += ": " + err.Error()
				}
				err = &stopped{what: what, stop: errors.Join(run.Err(), err)}
			}
			end()
		}()
		if progress.Begun != nil {
			progress.Begun()
		}
		done, err = c.update(run, e, progress)
		return err
	}); err != nil {
		return Update{}, err
	}
	var err error
	done.PullRequest, err = c.PullRequest(ctx, taskID)
	return done, err
}

// update brings the default branch into the card of an open pull request,
// with its lock held, in the context of its opening (UpdateFromBase). An
// error once the merge is recorded is answered with what was merged, and
// one before it with no merge made (Made is empty): a merge commit that is
// not recorded is on no branch.
func (c *Core) update(ctx context.Context, e cardEnd, progress OpenProgress) (done Update, err error) {
	taskID := e.task.ID
	project, card, head := e.project, *e.card, e.work.Head
	repo := c.cloneOf(project.ID)
	merged, err := repo.Fetch(ctx, project.DefaultBranch)
	if err != nil {
		return Update{}, err
	}
	done.Merged, done.Conflicts = merged, []string{}
	if done.UpToDate, err = repo.IsAncestor(ctx, merged, head); err != nil {
		return Update{}, err
	}
	if done.UpToDate {
		// An earlier update merged it and stopped before the pull request
		// showed the merge, at its push or at gh: nothing is merged again,
		// and the pull request is brought up to date with the merge.
		if e.pr.ShownCommit == head {
			return done, nil
		}
		done.BroughtUpToDate = true
		return done, c.upToDate(ctx, e, progress, fmt.Sprintf("the branch had the default branch at %s already", short(merged)))
	}
	engine, err := c.Handoffs()
	if err != nil {
		return Update{}, err
	}
	// What changes the worktree of the card or what is recorded of it runs
	// to its end once it began, whatever stops the update: a stop is let in
	// between those steps only.
	kept := context.WithoutCancel(ctx)
	// A worktree that is gone is made again on the card's branch, as a turn
	// does: no role runs now, and the merge is made in it.
	if err := engine.EnsureWorktree(kept, card); err != nil {
		return Update{}, err
	}
	if done.Undid, err = c.undoStray(kept, e); err != nil {
		return Update{}, err
	}
	dir := c.home.CardDir(strconv.FormatInt(card.ID, 10))
	// What the stray merge hid is the worktree's own again.
	if w, err := repo.WorkState(ctx, dir); err != nil {
		return Update{}, err
	} else if len(w.Changed) > 0 {
		e.facts.Changed = w.Changed[0]
		return Update{}, e.allows(status.UpdateFromBase)
	}
	if file, err := overwritten(ctx, repo, dir, head, merged); err != nil || file != "" {
		if err == nil {
			err = fmt.Errorf("the default branch at %s has %s, which the worktree of task %d holds as a file no role committed, so it is not merged: send the card back, and a role commits or removes it", short(merged), file, taskID)
		}
		return Update{}, err
	}
	// The recipe runs on the merge before it is pushed, and copies no file
	// git tracks there.
	if file, err := trackedCopy(ctx, repo, merged, e.recipe.Recipe.Copy); err != nil || file != "" {
		if err == nil {
			err = fmt.Errorf("the default branch at %s has %s, a file the recipe copies, so the recipe cannot run on the merge and nothing was merged: take the file out of the recipe and confirm it again", short(merged), file)
		}
		return Update{}, err
	}
	tree, err := repo.MergeTree(ctx, head, merged)
	if err != nil {
		return Update{}, err
	}
	// The last moment a stop leaves nothing merged.
	if err := ctx.Err(); err != nil {
		return Update{}, err
	}
	message := fmt.Sprintf("Merge %s into %s", project.DefaultBranch, card.Branch)
	if tree == "" {
		return c.conflicted(kept, e, engine, dir, merged, message, done)
	}
	made, err := repo.CommitMerge(kept, tree, head, merged, message)
	if err != nil {
		return Update{}, err
	}
	// The merge is pushed once it is tested, so it is refused as a branch
	// that adds a copied file is, before it is recorded or the branch moves:
	// a merge recorded and refused afterwards would leave a card whose pull
	// request could neither be brought up to date nor approved.
	if e.facts.Copied, err = copiedIn(kept, repo, merged, made, e.recipe.Recipe.Copy); err != nil {
		return Update{}, err
	}
	if err := e.allows(status.UpdateFromBase); err != nil {
		return Update{}, err
	}
	// The merge is recorded before the branch moves: a branch at a commit
	// no role audited is never taken for a card that went down its pack.
	if err := engine.Updated(kept, card.ID, head, merged, made); err != nil {
		return Update{}, err
	}
	// From here the merge is the card's, and every answer says it.
	done.Made = made
	if c.updated != nil {
		c.updated(card.ID)
	}
	if err := repo.FastForward(kept, dir, made); err != nil {
		return done, err
	}
	// What was merged is answered with the error too, which says it once
	// the update was stopped.
	return done, c.upToDate(ctx, e, progress, "the default branch was merged as "+short(done.Made))
}

// upToDate brings the pull request of an updated card up to date with the
// head of its branch, read again, as the status enables Open once the
// update is no longer counted (bringUpToDate). what says what the update
// did, for an error, and for a stop, after which Open brings the pull
// request up to date.
func (c *Core) upToDate(ctx context.Context, e cardEnd, progress OpenProgress, what string) error {
	e, err := c.cardEnd(context.WithoutCancel(ctx), e.task.ID)
	if err != nil {
		return err
	}
	// The update holds the lock of the pull request and is noted as this
	// program's opening: neither holds back what it does itself.
	e.facts.Updating, e.facts.Opening, e.facts.FromBase = false, false, false
	if err := e.allows(status.OpenPullRequest); err != nil {
		return fmt.Errorf("%s, and the pull request was not brought up to date: %w", what, err)
	}
	if err := c.bringUpToDate(ctx, e, progress); err != nil {
		if ctx.Err() != nil && !errors.As(err, new(*stopped)) {
			err = &stopped{what: fmt.Sprintf("bringing the pull request of task %d up to date was stopped", e.task.ID), stop: ctx.Err()}
		}
		return fmt.Errorf("%s, and the pull request was not brought up to date: %w", what, err)
	}
	return nil
}

// sameComments counts the comments of a text on a pull request that the
// person gh is signed in as made.
func sameComments(ctx context.Context, host scm.Host, number int, text string) (int, error) {
	comments, err := host.Comments(ctx, number)
	if err != nil {
		return 0, err
	}
	same := 0
	for _, body := range comments {
		if strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n")) == strings.TrimSpace(text) {
			same++
		}
	}
	return same, nil
}

// undoStray aborts a merge in progress in the worktree of a card that no
// return covers, and says what it undid, or returns empty when there is
// none. Such a merge was left by a conflicting update that stopped after
// it merged and before it recorded the return: nothing gave it to a role,
// so it is undone before the card is updated or sent back.
//
// The merge is made before the return is recorded, and undone when the
// recording fails (conflicted): a return recorded first, with no merge
// after it, would give a role a conflict its worktree does not hold, and a
// return is never taken back, while a merge nothing recorded is told from
// one that was by the records alone (covered), and undone.
func (c *Core) undoStray(ctx context.Context, e cardEnd) (string, error) {
	w, err := c.worktreeState(ctx, e.project.ID, *e.work)
	if err != nil || w.MergeHead == "" || covered(*e.work, w.MergeHead) {
		return "", err
	}
	if err := c.cloneOf(e.project.ID).AbortMerge(ctx, c.home.CardDir(strconv.FormatInt(e.card.ID, 10))); err != nil {
		return "", err
	}
	return fmt.Sprintf("An update that stopped had left its merge of %s in progress in the worktree of task %d, which nothing recorded, and it was undone.", short(w.MergeHead), e.task.ID), nil
}

// trackedCopy returns the first file the recipe copies that git tracks at a
// commit, or empty.
func trackedCopy(ctx context.Context, repo clone.Clone, commit string, copied []string) (string, error) {
	if len(copied) == 0 {
		return "", nil
	}
	files, err := repo.Files(ctx, commit)
	if err != nil {
		return "", err
	}
	for _, file := range copied {
		if _, err := fs.Stat(files, file); err == nil {
			return file, nil
		}
	}
	return "", nil
}

// overwritten returns the first file of the worktree of a card that git
// neither tracks nor ignores and that a merge of merged into head would
// write: one the default branch added, changed or removed since head parted from
// it, or one in a folder where it did, or a folder where it did. git
// refuses such a merge. Every other such file stays as it is through a
// merge, such as one the card removed and the default branch left alone.
func overwritten(ctx context.Context, repo clone.Clone, dir, head, merged string) (string, error) {
	w, err := repo.WorkState(ctx, dir)
	if err != nil || len(w.Untracked) == 0 {
		return "", err
	}
	written, err := repo.ChangedSince(ctx, head, merged)
	if err != nil {
		return "", err
	}
	for _, file := range w.Untracked {
		for _, path := range written {
			if file == path || strings.HasPrefix(file, path+"/") || strings.HasPrefix(path, file+"/") {
				return file, nil
			}
		}
	}
	return "", nil
}

// conflicted leaves a merge of the default branch at merged in progress in
// the worktree of a card, and gives the card to the role of its pack that
// writes the change. A card that cannot be given has its merge aborted.
func (c *Core) conflicted(ctx context.Context, e cardEnd, engine *handoff.Engine, dir, merged, message string, done Update) (Update, error) {
	library, err := c.packs()
	if err != nil {
		return Update{}, err
	}
	p, ok := library.Pack(e.card.Pack)
	if !ok {
		return Update{}, fmt.Errorf("%w: %q", handoff.ErrNoPack, e.card.Pack)
	}
	repo := c.cloneOf(e.project.ID)
	conflicts, err := repo.MergeInto(ctx, dir, merged, message)
	if err != nil {
		return Update{}, err
	}
	if len(conflicts) == 0 {
		// The worktree merged what the clone could not: a merge that does
		// not conflict is made in the clone, so this one is undone.
		return Update{}, errors.Join(
			fmt.Errorf("the merge of %s conflicted in the clone and not in the worktree of task %d, so it was undone", short(merged), e.task.ID),
			repo.AbortMerge(ctx, dir))
	}
	if err := engine.Conflicted(ctx, e.card.ID, e.work.Head, merged); err != nil {
		return Update{}, errors.Join(err, repo.AbortMerge(ctx, dir))
	}
	done.Conflicts, done.Role = conflicts, p.Author().Name
	return done, nil
}

// bringUpToDate brings the open pull request of a card up to date with the
// head of its branch, once the card went down its pack again or was updated
// from its base: it runs the recipe on the head and measures it, and writes
// the title and the text of the pull request again, as Open does
// (measuredText), pushes the head to the card's branch, which only moves
// forward, writes the title and the text on GitHub, and records that the
// pull request shows the head. The caller holds the lock of the pull
// request, and the status enabled Open. progress is told how it goes, as
// an opening's is.
//
// What the text says (the tests, the scores, the risk and the pipeline) is
// of the head the pull request shows, before Approve. A push whose text
// could not be written is not recorded, so Open brings the pull request up
// to date again.
func (c *Core) bringUpToDate(ctx context.Context, e cardEnd, progress OpenProgress) error {
	project, card, head := e.project, *e.card, e.work.Head
	composed, after, err := c.measuredText(ctx, e, progress.Measure, fmt.Sprintf("bringing the pull request of task %d up to date", e.task.ID))
	if err != nil {
		return err
	}
	if progress.Pushing != nil {
		progress.Pushing(card.Branch)
	}
	if err := c.cloneOf(project.ID).Push(ctx, card.Branch, head); err != nil {
		return err
	}
	host, err := c.hostOf(project)
	if err != nil {
		return err
	}
	if err := host.EditPR(ctx, e.pr.Number, composed.Title, composed.Body); err != nil {
		return fmt.Errorf("pull request #%d was pushed to %s, and writing its title and text again failed, so it is not taken as up to date: %w", e.pr.Number, short(head), err)
	}
	// GitHub shows the head and its text now, so it is recorded whatever
	// stops the opening now.
	if err := c.db.ShowPullRequestAt(context.WithoutCancel(ctx), card.ID, head, after.ID, c.now()); err != nil {
		return fmt.Errorf("pull request #%d was pushed to %s, and recording it failed: %w", e.pr.Number, short(head), err)
	}
	return nil
}
