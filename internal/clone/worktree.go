package clone

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mika-rafie/alamino/internal/atomicfile"
	"github.com/mika-rafie/alamino/internal/git"
)

// Head returns the commit a branch of origin was at when it was last
// fetched. Nothing is fetched.
func (c Clone) Head(ctx context.Context, branch string) (string, error) {
	if branch == "" {
		return "", errors.New("the clone was asked for the commit of no branch")
	}
	commit, err := git.ResolveRef(ctx, c.dir, "refs/remotes/"+remote+"/"+branch)
	if err != nil {
		return "", fmt.Errorf("read the commit %s was fetched at: %w", branch, err)
	}
	return commit, nil
}

// AddWorktree checks a commit out into a folder that does not exist yet: a
// working tree of the clone. It is on no branch, so nothing done in it moves
// a branch of the clone.
func (c Clone) AddWorktree(ctx context.Context, dir, commit string) error {
	if !isObjectID(commit) {
		return fmt.Errorf("%q is not the id of a commit", commit)
	}
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("the folder of a working tree is given whole, and %q is not", dir)
	}
	if _, err := git.RunBare(ctx, c.dir, "worktree", "add", "--quiet", "--detach", dir, commit); err != nil {
		return fmt.Errorf("check %s out into a working tree: %w", commit, err)
	}
	return nil
}

// RemoveWorktree deletes a working tree of the clone with everything in it,
// tracked or not, and makes the clone forget it. A folder that is gone
// already is only forgotten.
func (c Clone) RemoveWorktree(ctx context.Context, dir string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("the folder of a working tree is given whole, and %q is not", dir)
	}
	// A process stopped in it can hold a file of it for a moment, which
	// Windows refuses to remove until it lets go.
	if err := atomicfile.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove the working tree: %w", err)
	}
	// The clone forgets every working tree whose folder is gone.
	if _, err := git.RunBare(ctx, c.dir, "worktree", "prune"); err != nil {
		return fmt.Errorf("forget the working tree: %w", err)
	}
	return nil
}

// toolState is the folders the quality tools write in a working tree, as
// lines of an exclude file, each tied to where they write it so that a
// folder of the project with the same name is still seen: their scores
// under .metrics at the top, the coverage reports of crapper, the backups of
// mutator and its workers under target at the top, and the cover profile
// crapper has go test write in the folder of each Go module.
var toolState = []string{
	"/.metrics/",
	"/target/coverage/",
	"/target/mutator-backup/",
	"/target/mutation-workers/",
	"**/target/coverage/go/",
}

// roleScratch is where a role of a card writes the drafts and the questions
// it gives its helper commands: tmp at the top of the working tree, as the
// role files say.
var roleScratch = []string{
	"/tmp/",
}

// SetExcluded makes git pass over the given files in every working tree of
// the clone, in place of the ones given before. Each is an exact path from
// the top of the repository, with slashes.
//
// They are the files a recipe copies into a working tree. Git does not show
// them as new and does not add them, so a copy does not end up in a commit
// by an "add everything". Git also passes over what the quality tools write,
// and the drafts a role writes for its helper commands, in every list.
func (c Clone) SetExcluded(files []string) error {
	var b strings.Builder
	b.WriteString("# Written by alamino: what the quality tools write in a working tree.\n")
	for _, folder := range toolState {
		b.WriteString(folder + "\n")
	}
	b.WriteString("# Written by alamino: what a role writes for its helper commands.\n")
	for _, folder := range roleScratch {
		b.WriteString(folder + "\n")
	}
	b.WriteString("# The files a recipe copies into a working tree.\n")
	for _, file := range files {
		if file == "" || strings.ContainsAny(file, "\n\r\x00") {
			return fmt.Errorf("%q cannot be a file git passes over", file)
		}
		b.WriteString(excludeLine(file))
		b.WriteByte('\n')
	}
	info := filepath.Join(c.dir, "info")
	if err := os.MkdirAll(info, 0o700); err != nil {
		return fmt.Errorf("write what git passes over: %w", err)
	}
	// Written whole next to the file and moved over it, so git never reads
	// half a list.
	next := filepath.Join(info, "exclude.next")
	if err := os.WriteFile(next, []byte(b.String()), 0o600); err != nil {
		return fmt.Errorf("write what git passes over: %w", err)
	}
	if err := atomicfile.Replace(next, filepath.Join(info, "exclude")); err != nil {
		return fmt.Errorf("write what git passes over: %w", err)
	}
	return nil
}

// excludeLine writes an exact path as a line of an exclude file. The leading
// slash ties it to the top of the repository, and every character git would
// read as part of a pattern is written as itself.
func excludeLine(file string) string {
	var b strings.Builder
	b.WriteByte('/')
	for _, r := range file {
		if strings.ContainsRune(`\*?[]!#`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	line := b.String()
	// Git drops the spaces at the end of a line unless each is escaped.
	trimmed := strings.TrimRight(line, " ")
	return trimmed + strings.Repeat(`\ `, len(line)-len(trimmed))
}

// AddBranchWorktree checks a branch of the clone out into a folder that does
// not exist yet. A branch the clone does not have is made first, at the
// commit given; a branch it has is checked out where it is, so a working
// tree that went missing comes back with what was committed in it.
func (c Clone) AddBranchWorktree(ctx context.Context, dir, branch, commit string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("the folder of a working tree is given whole, and %q is not", dir)
	}
	if err := checkBranchName(ctx, branch); err != nil {
		return err
	}
	_, has, err := git.ExactRefTarget(ctx, c.dir, "refs/heads/"+branch)
	if err != nil {
		return fmt.Errorf("look for the branch %s: %w", branch, err)
	}
	args := []string{"worktree", "add", "--quiet", dir, branch}
	if !has {
		if !isObjectID(commit) {
			return fmt.Errorf("%q is not the id of a commit", commit)
		}
		args = []string{"worktree", "add", "--quiet", "--no-track", "-b", branch, dir, commit}
	}
	if _, err := git.RunBare(ctx, c.dir, args...); err != nil {
		return fmt.Errorf("check the branch %s out into a working tree: %w", branch, err)
	}
	return nil
}

// BranchHead returns the commit a branch of the clone is at.
func (c Clone) BranchHead(ctx context.Context, branch string) (string, error) {
	if err := checkBranchName(ctx, branch); err != nil {
		return "", err
	}
	commit, err := git.ResolveRef(ctx, c.dir, "refs/heads/"+branch)
	if err != nil {
		return "", fmt.Errorf("read the commit of the branch %s: %w", branch, err)
	}
	return commit, nil
}

// BranchHeads returns the commit each branch of the clone is at, by the
// name of the branch, from one look at its branches.
func (c Clone) BranchHeads(ctx context.Context) (map[string]string, error) {
	out, err := git.Run(ctx, c.dir, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads/")
	if err != nil {
		return nil, fmt.Errorf("read the branches of the clone: %w", err)
	}
	heads := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		name, commit, ok := strings.Cut(strings.TrimSpace(line), " ")
		if branch, isBranch := strings.CutPrefix(name, "refs/heads/"); ok && isBranch {
			heads[branch] = commit
		}
	}
	return heads, nil
}

// checkBranchName refuses a name git would not take for a branch, or would
// read as an option.
func checkBranchName(ctx context.Context, branch string) error {
	if branch == "" || strings.HasPrefix(branch, "-") {
		return fmt.Errorf("%q is not the name of a branch", branch)
	}
	if _, err := git.Run(ctx, "", "check-ref-format", "--branch", branch); err != nil {
		if ctx.Err() != nil {
			// git was stopped, and said nothing of the name.
			return ctx.Err()
		}
		return fmt.Errorf("%q is not the name of a branch", branch)
	}
	return nil
}
