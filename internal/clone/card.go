package clone

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mika-rafie/alamino/internal/git"
	"github.com/mika-rafie/alamino/internal/safepath"
)

// archive is where the last commit of a card's branch is kept once the
// branch is gone: the tag archive/<branch> of the clone.
const archive = "archive/"

// ArchiveTag is the tag of the clone that keeps the last commit of a branch
// that was removed.
func ArchiveTag(branch string) string { return archive + branch }

// FileChange is one file a diff changes, as git diff --numstat counts it.
type FileChange struct {
	// Path is the file, from the top of the repository.
	Path string
	// Added and Deleted count its lines. Binary is true when git counts
	// none, because the file is not text.
	Added   int
	Deleted int
	Binary  bool
}

// Push sends a commit of the clone to origin as a branch there, with the
// credentials git finds itself. Nothing is forced: a branch origin has at
// another commit that is not behind this one is left as it is, and the push
// fails.
//
// What git says when it fails can name folders of this machine, so the
// error has the home folder taken out, as it has the credentials of an
// address.
func (c Clone) Push(ctx context.Context, branch, commit string) error {
	if err := checkBranchName(ctx, branch); err != nil {
		return err
	}
	if !isObjectID(commit) {
		return fmt.Errorf("%q is not the id of a commit", commit)
	}
	err := git.PushCommit(ctx, c.dir, remote, commit, "refs/heads/"+branch, "", false)
	if err == nil {
		return nil
	}
	said := errors.New(safepath.RedactText(err.Error()))
	if stop := ctx.Err(); stop != nil {
		return fmt.Errorf("push the branch %s to origin: %w: %w", branch, stop, said)
	}
	return fmt.Errorf("push the branch %s to origin: %w", branch, said)
}

// Diff returns the files that differ between two commits, each with the
// lines added and deleted, in the order git gives them. A file that was
// moved is one file removed and one added.
func (c Clone) Diff(ctx context.Context, base, head string) ([]FileChange, error) {
	if err := checkCommits(base, head); err != nil {
		return nil, err
	}
	out, err := git.RunRaw(ctx, c.dir, "diff", "--numstat", "-z", "--no-renames", "--no-ext-diff", base, head)
	if err != nil {
		return nil, fmt.Errorf("compare %s with %s: %w", head, base, err)
	}
	changes := []FileChange{}
	for _, record := range strings.Split(string(out), "\x00") {
		if record == "" {
			continue
		}
		fields := strings.SplitN(record, "\t", 3)
		if len(fields) != 3 || fields[2] == "" {
			return nil, fmt.Errorf("compare %s with %s: git counted %q", head, base, record)
		}
		change := FileChange{Path: fields[2]}
		if fields[0] == "-" && fields[1] == "-" {
			change.Binary = true
		} else {
			added, errAdded := strconv.Atoi(fields[0])
			deleted, errDeleted := strconv.Atoi(fields[1])
			if errAdded != nil || errDeleted != nil {
				return nil, fmt.Errorf("compare %s with %s: git counted %q", head, base, record)
			}
			change.Added, change.Deleted = added, deleted
		}
		changes = append(changes, change)
	}
	return changes, nil
}

// Between returns the files that differ between two commits, from the top
// of the repository.
func (c Clone) Between(ctx context.Context, from, to string) ([]string, error) {
	if err := checkCommits(from, to); err != nil {
		return nil, err
	}
	out, err := git.RunRaw(ctx, c.dir, "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", from, to)
	if err != nil {
		return nil, fmt.Errorf("compare %s with %s: %w", to, from, err)
	}
	return names(out), nil
}

// ChangedSince returns the files that differ between the commit two
// histories last had in common and to: what the history of to changed
// since it parted from that of from, from the top of the repository.
func (c Clone) ChangedSince(ctx context.Context, from, to string) ([]string, error) {
	if err := checkCommits(from, to); err != nil {
		return nil, err
	}
	out, err := git.RunRaw(ctx, c.dir, "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", from+"..."+to)
	if err != nil {
		return nil, fmt.Errorf("list what %s changed since %s: %w", to, from, err)
	}
	return names(out), nil
}

// Touched returns every file that a commit of head's history that is not in
// base's added, changed or removed, each once. A file a commit added and a
// later one removed is among them: it is in what a push of head sends,
// though the diff of the two commits does not show it. A merge commit
// counts for the files it changed against all of its parents, what it
// wrote itself, and not for what one of its sides brought in. The commits
// of the history of each commit of not are left out too.
func (c Clone) Touched(ctx context.Context, base, head string, not ...string) ([]string, error) {
	if err := checkCommits(append([]string{base, head}, not...)...); err != nil {
		return nil, err
	}
	// -c names, for a merge, the files it changed against every one of its
	// parents: what the merge wrote itself, such as a resolution. What one
	// side brought in is that side's, and its own commits name it when they
	// are in the range: a merge of the default branch brings in commits that
	// are on origin already, and that base, the commit of the default
	// branch the card is counted from, leaves out.
	args := append([]string{"log", "--format=", "--name-only", "-z", "--no-renames", "--no-ext-diff", "-c", base + ".." + head}, excluded(not)...)
	out, err := git.RunRaw(ctx, c.dir, args...)
	if err != nil {
		return nil, fmt.Errorf("list what the commits from %s to %s changed: %w", base, head, err)
	}
	return once(names(out)), nil
}

// once returns the names with each one kept once, in their order.
func once(list []string) []string {
	seen := map[string]bool{}
	files := []string{}
	for _, name := range list {
		if !seen[name] {
			seen[name] = true
			files = append(files, name)
		}
	}
	return files
}

// Commits returns the ids of the commits of head's history that are not in
// base's, nor in the history of a commit of not, the newest first.
func (c Clone) Commits(ctx context.Context, base, head string, not ...string) ([]string, error) {
	if err := checkCommits(append([]string{base, head}, not...)...); err != nil {
		return nil, err
	}
	out, err := git.RunBare(ctx, c.dir, append([]string{"rev-list", base + ".." + head}, excluded(not)...)...)
	if err != nil {
		return nil, fmt.Errorf("list the commits from %s to %s: %w", base, head, err)
	}
	ids := strings.Fields(out)
	if err := checkCommits(ids...); err != nil {
		return nil, fmt.Errorf("list the commits from %s to %s: %w", base, head, err)
	}
	return ids, nil
}

// TouchedBy returns every file the commits added, changed or removed, each
// once, as Touched names them: a merge commit counts for what it wrote
// itself.
func (c Clone) TouchedBy(ctx context.Context, commits ...string) ([]string, error) {
	if len(commits) == 0 {
		return []string{}, nil
	}
	if err := checkCommits(commits...); err != nil {
		return nil, err
	}
	args := append([]string{"log", "--no-walk=unsorted", "--format=", "--name-only", "-z", "--no-renames", "--no-ext-diff", "-c"}, commits...)
	out, err := git.RunRaw(ctx, c.dir, args...)
	if err != nil {
		return nil, fmt.Errorf("list what %d commits changed: %w", len(commits), err)
	}
	return once(names(out)), nil
}

// excluded are the arguments that leave the history of commits out of a
// range of git log or git rev-list.
func excluded(commits []string) []string {
	args := make([]string, 0, len(commits))
	for _, commit := range commits {
		args = append(args, "^"+commit)
	}
	return args
}

// names reads a list git wrote with -z. A name is never empty, and git
// writes an empty one between the commits of a log.
func names(out []byte) []string {
	list := []string{}
	for _, name := range strings.Split(string(out), "\x00") {
		if name = strings.TrimPrefix(name, "\n"); name != "" {
			list = append(list, name)
		}
	}
	return list
}

func checkCommits(commits ...string) error {
	for _, commit := range commits {
		if !isObjectID(commit) {
			return fmt.Errorf("%q is not the id of a commit", commit)
		}
	}
	return nil
}

// Archive keeps the commit a branch of the clone is at under the tag
// archive/<branch>, and returns that commit. It can be asked again: a
// branch that is gone already is archived when its tag is there, and ok is
// false when neither the branch nor the tag is.
//
// A tag that holds an earlier commit of the branch moves to where the
// branch is now. One that holds a commit the branch does not is left, and
// that is an error, since moving it would drop a commit nothing else keeps.
func (c Clone) Archive(ctx context.Context, branch string) (commit string, ok bool, err error) {
	if err := checkBranchName(ctx, branch); err != nil {
		return "", false, err
	}
	tag := "refs/tags/" + ArchiveTag(branch)
	if _, err := git.Run(ctx, "", "check-ref-format", tag); err != nil {
		return "", false, fmt.Errorf("%q cannot be the name of a tag", ArchiveTag(branch))
	}
	head, has, err := git.ExactRefTarget(ctx, c.dir, "refs/heads/"+branch)
	if err != nil {
		return "", false, fmt.Errorf("look for the branch %s: %w", branch, err)
	}
	kept, tagged, err := git.ExactRefTarget(ctx, c.dir, tag)
	if err != nil {
		return "", false, fmt.Errorf("look for the tag %s: %w", ArchiveTag(branch), err)
	}
	switch {
	case !has:
		return kept, tagged, nil
	case tagged && kept == head:
		return head, true, nil
	case tagged:
		if _, err := git.RunBare(ctx, c.dir, "merge-base", "--is-ancestor", kept, head); err != nil {
			return "", false, fmt.Errorf("the tag %s keeps %s, which the branch %s at %s does not hold: neither is moved", ArchiveTag(branch), kept, branch, head)
		}
	}
	// The old value makes git change the tag only from what was just read:
	// from nothing when there was none.
	if _, err := git.RunBare(ctx, c.dir, "update-ref", tag, head, kept); err != nil {
		return "", false, fmt.Errorf("keep %s under the tag %s: %w", head, ArchiveTag(branch), err)
	}
	return head, true, nil
}

// DeleteBranch deletes a branch of the clone whose commit the tag
// archive/<branch> keeps, and what the clone noted of the same branch on
// origin when it was pushed. A branch that is gone already is left gone,
// and a branch at a commit its tag does not keep is refused, so no commit
// is left that nothing names.
func (c Clone) DeleteBranch(ctx context.Context, branch string) error {
	if err := checkBranchName(ctx, branch); err != nil {
		return err
	}
	head, has, err := git.ExactRefTarget(ctx, c.dir, "refs/heads/"+branch)
	if err != nil {
		return fmt.Errorf("look for the branch %s: %w", branch, err)
	}
	if has {
		kept, tagged, err := git.ExactRefTarget(ctx, c.dir, "refs/tags/"+ArchiveTag(branch))
		if err != nil {
			return fmt.Errorf("look for the tag %s: %w", ArchiveTag(branch), err)
		}
		if !tagged || kept != head {
			return fmt.Errorf("the branch %s is at %s, which the tag %s does not keep, so it is not deleted", branch, head, ArchiveTag(branch))
		}
		// The old value makes git delete the branch only where it was read.
		if _, err := git.RunBare(ctx, c.dir, "update-ref", "-d", "refs/heads/"+branch, head); err != nil {
			return fmt.Errorf("delete the branch %s: %w", branch, err)
		}
	}
	noted := "refs/remotes/" + remote + "/" + branch
	if at, has, err := git.ExactRefTarget(ctx, c.dir, noted); err != nil {
		return fmt.Errorf("look for what was pushed of %s: %w", branch, err)
	} else if has {
		if _, err := git.RunBare(ctx, c.dir, "update-ref", "-d", noted, at); err != nil {
			return fmt.Errorf("forget what was pushed of %s: %w", branch, err)
		}
	}
	return nil
}
