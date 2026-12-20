package clone

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/mika-rafie/alamino/internal/git"
)

// A card is brought up to date with the default branch by a merge, never by
// a rebase: its branch is on origin under an open pull request, and a push
// is never forced (Push). The merge is worked out in the clone first
// (MergeTree), so a clean one is made and recorded before the card's
// worktree moves, and only a conflict is left in the worktree for a role to
// resolve. Both need git 2.38 or later.

// IsAncestor says whether a commit is an ancestor of another one, or the
// same commit. A commit the clone does not have is no ancestor of one it
// has; any other failure of git is an error.
func (c Clone) IsAncestor(ctx context.Context, ancestor, of string) (bool, error) {
	if err := checkCommits(ancestor, of); err != nil {
		return false, err
	}
	_, err := git.RunBare(ctx, c.dir, "merge-base", "--is-ancestor", ancestor, of)
	if exitedWith(err, 1) {
		return false, nil
	}
	if err != nil {
		// A commit the clone does not have, which git pruned once nothing
		// held it, is no ancestor of one it has.
		if has, hasErr := c.hasCommit(ctx, of); hasErr == nil && has {
			if has, hasErr := c.hasCommit(ctx, ancestor); hasErr == nil && !has {
				return false, nil
			}
		}
		return false, fmt.Errorf("compare %s with %s: %w", ancestor, of, err)
	}
	return true, nil
}

// hasCommit says the clone has a commit.
func (c Clone) hasCommit(ctx context.Context, commit string) (bool, error) {
	_, err := git.RunBare(ctx, c.dir, "cat-file", "-e", commit+"^{commit}")
	if exitedWith(err, 1) || exitedWith(err, 128) {
		return false, nil
	}
	return err == nil, err
}

// MergeTree merges the commit theirs into ours without moving a branch or
// touching a working tree, and returns the tree of the merge, or empty when
// the two conflict.
func (c Clone) MergeTree(ctx context.Context, ours, theirs string) (string, error) {
	if err := checkCommits(ours, theirs); err != nil {
		return "", err
	}
	out, err := git.RunBare(ctx, c.dir, "merge-tree", "--write-tree", "--no-messages", ours, theirs)
	if exitedWith(err, 1) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("merge %s into %s: %w", theirs, ours, err)
	}
	tree, _, _ := strings.Cut(out, "\n")
	if !isObjectID(tree) {
		return "", fmt.Errorf("git merge-tree printed %q, which is not the id of a tree", tree)
	}
	return tree, nil
}

// CommitMerge makes the merge commit of a tree MergeTree gave, with ours
// and theirs as its parents, under the identity git finds for the person,
// and returns it. No branch moves.
func (c Clone) CommitMerge(ctx context.Context, tree, ours, theirs, message string) (string, error) {
	if !isObjectID(tree) {
		return "", fmt.Errorf("%q is not the id of a tree", tree)
	}
	if err := checkCommits(ours, theirs); err != nil {
		return "", err
	}
	out, err := git.RunBare(ctx, c.dir, "commit-tree", tree, "-p", ours, "-p", theirs, "-m", message)
	if err != nil {
		return "", fmt.Errorf("make the merge commit: %w", err)
	}
	if !isObjectID(out) {
		return "", fmt.Errorf("git commit-tree printed %q, which is not the id of a commit", out)
	}
	return out, nil
}

// WorkState is what a working tree of the clone holds besides its commit.
type WorkState struct {
	// MergeHead is the commit a merge in progress merges, and empty when no
	// merge is in progress.
	MergeHead string
	// Changed are the tracked files with changes that are not committed,
	// staged or not, and Untracked the files git neither tracks nor ignores,
	// each sorted.
	Changed   []string
	Untracked []string
}

// WorkState reads what a working tree of the clone holds besides its
// commit. It takes no lock, so a role that commits in the working tree at
// the same time is not refused for it.
func (c Clone) WorkState(ctx context.Context, dir string) (WorkState, error) {
	var w WorkState
	head, err := git.Run(ctx, dir, "rev-parse", "--quiet", "--verify", "MERGE_HEAD")
	switch {
	case exitedWith(err, 1):
	case err != nil:
		return WorkState{}, fmt.Errorf("look for a merge in progress: %w", err)
	case !isObjectID(head):
		return WorkState{}, fmt.Errorf("git rev-parse printed %q, which is not the id of a commit", head)
	default:
		w.MergeHead = head
	}
	out, err := git.RunRaw(ctx, dir, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames")
	if err != nil {
		return WorkState{}, fmt.Errorf("read the state of the working tree: %w", err)
	}
	w.Changed, w.Untracked = []string{}, []string{}
	for _, entry := range names(out) {
		if len(entry) < 4 {
			return WorkState{}, fmt.Errorf("git status printed %q, which is not the state of a file", entry)
		}
		if code, file := entry[:2], entry[3:]; code == "??" {
			w.Untracked = append(w.Untracked, file)
		} else {
			w.Changed = append(w.Changed, file)
		}
	}
	slices.Sort(w.Changed)
	slices.Sort(w.Untracked)
	return w, nil
}

// Merging says a merge is in progress in a working tree of the clone.
func (c Clone) Merging(ctx context.Context, dir string) (bool, error) {
	w, err := c.WorkState(ctx, dir)
	return w.MergeHead != "", err
}

// FastForward moves the branch a working tree of the clone has checked out
// to a commit that descends from it, and the files with it.
func (c Clone) FastForward(ctx context.Context, dir, commit string) error {
	if err := checkCommits(commit); err != nil {
		return err
	}
	if _, err := git.Run(ctx, dir, "merge", "--ff-only", "--quiet", commit); err != nil {
		return fmt.Errorf("move the working tree to %s: %w", commit, err)
	}
	return nil
}

// MergeInto merges a commit into the branch a working tree of the clone has
// checked out, under the identity git finds for the person, and returns the
// files that conflict. The merge is left in progress and not committed,
// with its message and the conflicts in the files, for someone to resolve
// and commit, or to abort.
func (c Clone) MergeInto(ctx context.Context, dir, commit, message string) ([]string, error) {
	if err := checkCommits(commit); err != nil {
		return nil, err
	}
	_, err := git.Run(ctx, dir, "merge", "--no-ff", "--no-commit", "--quiet", "-m", message, commit)
	if err != nil && !exitedWith(err, 1) {
		return nil, fmt.Errorf("merge %s into the working tree: %w", commit, err)
	}
	if merging, mergingErr := c.Merging(ctx, dir); mergingErr != nil || !merging {
		return nil, errors.Join(fmt.Errorf("the merge of %s into the working tree left no merge in progress", commit), err, mergingErr)
	}
	out, err := git.RunRaw(ctx, dir, "diff", "--name-only", "-z", "--diff-filter=U")
	if err != nil {
		return nil, fmt.Errorf("list the files that conflict: %w", err)
	}
	return names(out), nil
}

// AbortMerge ends a merge in progress in a working tree of the clone, and
// puts its files back as they were before it.
func (c Clone) AbortMerge(ctx context.Context, dir string) error {
	if _, err := git.Run(ctx, dir, "merge", "--abort"); err != nil {
		return fmt.Errorf("abort the merge in the working tree: %w", err)
	}
	return nil
}

// exitedWith says git ran and ended with a status, which some commands use
// for an answer rather than a failure.
func exitedWith(err error, status int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == status
}
