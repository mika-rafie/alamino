// Package clone is the app's own copy of a project's repository: a bare
// repository under the app's home, fetched from origin with the person's own
// git credentials.
//
// The app reads a project here and, in later phases, works here: card
// worktrees, card branches and archive tags all live in the clone. The
// person's checkout is never fetched into, written to or read through this
// package.
package clone

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mika-rafie/alamino/internal/git"
)

// remote is the one remote of a clone.
const remote = "origin"

// Clone is the app's bare repository for one project. The zero value is not
// usable: get one from At.
type Clone struct {
	dir string
}

// At returns the clone kept in a folder. Nothing is created until Ensure.
func At(dir string) Clone {
	return Clone{dir: dir}
}

// Dir is the folder of the clone.
func (c Clone) Dir() string { return c.dir }

// Ensure creates the bare repository when it is missing and points its origin
// at an address. It can be called again at any time: an existing clone keeps
// what it has fetched, and a folder that holds something else is refused.
//
// The hooks of the clone are its own, so nothing a tool writes into the
// shared config from a worktree can make git run a hook of the project.
func (c Clone) Ensure(ctx context.Context, origin string) error {
	if origin == "" {
		return errors.New("the clone has no origin to fetch from")
	}
	if err := os.MkdirAll(filepath.Dir(c.dir), 0o700); err != nil {
		return fmt.Errorf("create the folder of the clone: %w", err)
	}
	if err := git.InitBare(ctx, c.dir); err != nil {
		return fmt.Errorf("create the clone: %w", err)
	}
	if err := git.EnsureRemote(ctx, c.dir, remote, origin); err != nil {
		return fmt.Errorf("point the clone at its origin: %w", err)
	}
	if err := git.IsolateHooksPath(ctx, c.dir); err != nil {
		return fmt.Errorf("keep the hooks of the clone its own: %w", err)
	}
	for _, setting := range foreground {
		if _, err := git.RunBare(ctx, c.dir, "config", setting[0], setting[1]); err != nil {
			return fmt.Errorf("keep the tidying of the clone in the foreground: %w", err)
		}
	}
	return nil
}

// foreground is the settings that keep git's own tidying of the clone inside
// the command that caused it.
//
// After a fetch git packs a repository when it has grown enough, and recent
// versions do that in a process that goes on after the command has returned.
// Nothing the app starts may outlive what started it: such a process would
// still be writing into the clone while the app reads it or deletes it. With
// these two settings the tidying still happens, before the command returns.
// The first is read by every version of git, the second by the ones that
// have it.
var foreground = [][2]string{
	{"gc.autoDetach", "false"},
	{"maintenance.autoDetach", "false"},
}

// DefaultBranch asks origin which branch is its default.
func (c Clone) DefaultBranch(ctx context.Context) (string, error) {
	out, err := git.RunBare(ctx, c.dir, "ls-remote", "--symref", remote, "HEAD")
	if err != nil {
		return "", fmt.Errorf("ask origin for its default branch: %w", err)
	}
	// The answer starts with "ref: refs/heads/<branch>\tHEAD".
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(line, "ref: refs/heads/"); ok {
			if branch, _, _ := strings.Cut(rest, "\t"); branch != "" {
				return branch, nil
			}
		}
	}
	return "", errors.New("origin names no default branch: a repository with no commit cannot be registered")
}

// Fetch brings a branch of origin into the clone and returns the commit it
// is at. Only that branch is fetched, and no tag.
func (c Clone) Fetch(ctx context.Context, branch string) (string, error) {
	if err := git.FetchRemoteBranch(ctx, c.dir, remote, branch); err != nil {
		return "", fmt.Errorf("fetch %s from origin: %w", branch, err)
	}
	commit, err := git.ResolveRef(ctx, c.dir, "refs/remotes/"+remote+"/"+branch)
	if err != nil {
		return "", fmt.Errorf("read what was fetched: %w", err)
	}
	return commit, nil
}

// Files returns the files of one commit. Nothing is checked out: the content
// of a file is read from the repository when it is asked for, so ctx must
// stay alive for as long as the files are read.
//
// Symbolic links and submodules are left out. A link would have to be
// followed to mean anything, and nothing read here follows one.
func (c Clone) Files(ctx context.Context, commit string) (fs.FS, error) {
	if !isObjectID(commit) {
		return nil, fmt.Errorf("%q is not the id of a commit", commit)
	}
	listing, err := git.RunRaw(ctx, c.dir, "ls-tree", "-r", "-l", "-z", "--full-tree", commit)
	if err != nil {
		return nil, fmt.Errorf("list the files of %s: %w", commit, err)
	}
	return newTree(ctx, c.dir, listing)
}

// Subjects returns the subjects of the most recent commits that lead to a
// commit, newest first, leaving merges out.
func (c Clone) Subjects(ctx context.Context, commit string, limit int) ([]string, error) {
	if !isObjectID(commit) {
		return nil, fmt.Errorf("%q is not the id of a commit", commit)
	}
	out, err := git.RunBare(ctx, c.dir, "log", "--no-merges", "--format=%s", "-n", strconv.Itoa(limit), commit)
	if err != nil {
		return nil, fmt.Errorf("read the history of %s: %w", commit, err)
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// Changed returns the files a commit added or changed against its first
// parent, or every file of a commit with no parent, from the top of the
// repository. A file it removed is not one.
func (c Clone) Changed(ctx context.Context, commit string) ([]string, error) {
	if !isObjectID(commit) {
		return nil, fmt.Errorf("%q is not the id of a commit", commit)
	}
	out, err := git.RunRaw(ctx, c.dir, "diff-tree", "-r", "-z", "--no-commit-id", "--name-only", "--root",
		"--diff-merges=first-parent", "--diff-filter=d", "--no-renames", commit)
	if err != nil {
		return nil, fmt.Errorf("list what %s changed: %w", commit, err)
	}
	files := []string{}
	for _, name := range strings.Split(string(out), "\x00") {
		if name != "" {
			files = append(files, name)
		}
	}
	return files, nil
}

// Remove deletes the clone and everything in it.
func (c Clone) Remove() error {
	if c.dir == "" {
		return errors.New("the clone has no folder")
	}
	if err := os.RemoveAll(c.dir); err != nil {
		return fmt.Errorf("remove the clone: %w", err)
	}
	return nil
}

// isObjectID reports whether a text is a full object id: 40 hexadecimal
// digits, or 64 in a SHA-256 repository. An id never starts with a dash, so
// it cannot be taken for an option by git.
func isObjectID(text string) bool {
	if len(text) != 40 && len(text) != 64 {
		return false
	}
	for _, c := range text {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Address returns a remote address with any password or token taken out, so
// that neither the database nor the clone's config ever holds one. The clone
// then fetches with the credentials git finds itself: an SSH key or a
// credential helper.
//
// In an http address the whole login goes, because a token is often written
// in the place of the user name. An ssh address keeps its user and loses a
// password. Anything else, such as git@github.com:owner/name.git or a path,
// holds no secret and comes back unchanged.
func Address(raw string) string {
	raw = strings.TrimSpace(raw)
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User == nil {
		return raw
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		parsed.User = nil
	default:
		parsed.User = url.User(parsed.User.Username())
	}
	return parsed.String()
}
