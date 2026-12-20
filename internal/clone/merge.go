package clone

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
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
// same commit.
func (c Clone) IsAncestor(ctx context.Context, ancestor, of string) (bool, error) {
	if err := checkCommits(ancestor, of); err != nil {
		return false, err
	}
	_, err := git.RunBare(ctx, c.dir, "merge-base", "--is-ancestor", ancestor, of)
	if exitedWith(err, 1) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("compare %s with %s: %w", ancestor, of, err)
	}
	return true, nil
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

// Settled says a working tree of the clone has no merge in progress and
// nothing that is not committed: no change and no file git does not ignore
// that is not tracked.
func (c Clone) Settled(ctx context.Context, dir string) (bool, error) {
	merging, err := c.Merging(ctx, dir)
	if err != nil || merging {
		return false, err
	}
	out, err := git.Run(ctx, dir, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return false, fmt.Errorf("read the state of the working tree: %w", err)
	}
	return out == "", nil
}

// Merging says a merge is in progress in a working tree of the clone.
func (c Clone) Merging(ctx context.Context, dir string) (bool, error) {
	_, err := git.Run(ctx, dir, "rev-parse", "--quiet", "--verify", "MERGE_HEAD")
	if exitedWith(err, 1) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for a merge in progress: %w", err)
	}
	return true, nil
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
