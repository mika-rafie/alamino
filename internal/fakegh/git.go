package fakegh

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// A forge that names a repository in Git answers for what that repository
// holds: a branch is on GitHub when it is a branch there, a pull request is
// at the commit its branch is at, and a merge makes a commit there. So a
// test of code that pushes with git and asks with gh needs to tell the fake
// nothing in between, as GitHub needs no telling.

// gitDir is the folder git keeps a repository in: the folder itself for a
// bare one, and .git in it otherwise.
func gitDir(repo string) string {
	if info, err := os.Stat(filepath.Join(repo, ".git")); err == nil && info.IsDir() {
		return filepath.Join(repo, ".git")
	}
	return repo
}

func gitIn(repo string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"--git-dir=" + gitDir(repo)}, args...)...)
	// The merge commit needs an author, and the test's git has none.
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=GitHub", "GIT_AUTHOR_EMAIL=noreply@github.invalid",
		"GIT_COMMITTER_NAME=GitHub", "GIT_COMMITTER_EMAIL=noreply@github.invalid")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// syncGit reads the branches of the repository, and moves each open pull
// request to the commit its branch is at, as a push to GitHub does.
func (f *Forge) syncGit() error {
	out, err := gitIn(f.Git, "for-each-ref", "--format=%(objectname) %(refname)", "refs/heads")
	if err != nil {
		return err
	}
	f.Branches = map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		commit, ref, ok := strings.Cut(line, " ")
		if branch, isBranch := strings.CutPrefix(ref, "refs/heads/"); ok && isBranch {
			f.Branches[branch] = commit
		}
	}
	for _, pr := range f.PRs {
		if head, ok := f.Branches[pr.Head]; ok && pr.State == "OPEN" {
			pr.HeadCommit = head
		}
	}
	return nil
}

// squash makes the commit a squash merge makes on the base of a pull
// request, moves the base to it, and deletes the head branch when asked.
func (f *Forge) squash(pr *PR, subject string, deleteBranch bool) (string, error) {
	base := f.Branches[pr.Base]
	tree, err := gitIn(f.Git, "rev-parse", "--verify", pr.HeadCommit+"^{tree}")
	if err != nil {
		return "", err
	}
	if _, err := gitIn(f.Git, "merge-base", "--is-ancestor", base, pr.HeadCommit); err != nil {
		// The base moved since the branch left it: the tree is the merge of
		// the two.
		out, err := gitIn(f.Git, "merge-tree", "--write-tree", base, pr.HeadCommit)
		if err != nil {
			return "", err
		}
		tree, _, _ = strings.Cut(out, "\n")
	}
	commit, err := gitIn(f.Git, "commit-tree", tree, "-p", base, "-m", subject)
	if err != nil {
		return "", err
	}
	if _, err := gitIn(f.Git, "update-ref", "refs/heads/"+pr.Base, commit, base); err != nil {
		return "", err
	}
	if deleteBranch {
		if _, err := gitIn(f.Git, "update-ref", "-d", "refs/heads/"+pr.Head); err != nil {
			return "", err
		}
	}
	return commit, nil
}
