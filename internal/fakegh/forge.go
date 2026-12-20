// Package fakegh is the repository on GitHub that the fake gh of
// cmd/fakeagent stands in for, and what a test uses to put that fake first
// on the PATH, to set the repository up and to read what was asked of it.
//
// The repository lives in a JSON file (Forge), which the fake reads and
// writes on every call, so a pull request created by one call is there for
// the next. A test changes the file to do what a person or GitHub would do
// on the site: push to a branch, close a pull request, finish a check.
package fakegh

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/mika-rafie/alamino/internal/atomicfile"
)

// Forge is one repository on GitHub.
type Forge struct {
	// Host is the GitHub host the repository is on, such as github.com.
	Host string `json:"host"`
	// Repo is the repository as owner/name. A call that names another one
	// is answered as GitHub answers for a repository that does not exist.
	Repo string `json:"repo"`
	// Git is a git repository on this machine that stands in for the one on
	// GitHub, or empty. With one, the branches are the ones it holds, an
	// open pull request is at the commit its branch is at there, and a merge
	// makes its commit there, so what a test pushes with git is on the
	// forge at once.
	Git string `json:"git,omitempty"`
	// Branches maps a branch to the commit at its head.
	Branches map[string]string `json:"branches"`
	PRs      []*PR             `json:"prs"`
	// Checks maps a commit to the checks GitHub reports on it, and Runs to
	// the workflow runs started for it.
	Checks map[string][]Check       `json:"checks"`
	Runs   map[string][]WorkflowRun `json:"runs"`
	// Fail makes a command, given by its first two words such as
	// "pr merge", fail and print the text on its standard error.
	Fail map[string]string `json:"fail,omitempty"`
	// Prints makes a command, given by its first two words, do what it
	// does and print the text instead of what it prints, as a gh whose
	// answer changed would.
	Prints map[string]string `json:"prints,omitempty"`
	// Waits makes a command, given by its first two words, wait until the
	// file named exists before it reads the forge, as a GitHub that answers
	// slowly would, so a test can act while a caller waits on it. The call
	// is logged before it waits.
	Waits map[string]string `json:"waits,omitempty"`
}

// PR is one pull request.
type PR struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Base   string `json:"base"`
	Head   string `json:"head"`
	// HeadCommit is the head of the pull request. Push moves it while the
	// pull request is open.
	HeadCommit string `json:"head_commit"`
	// State is OPEN, CLOSED or MERGED.
	State string `json:"state"`
	// Mergeable is MERGEABLE, CONFLICTING or UNKNOWN, and MergeState is
	// GitHub's mergeStateStatus, such as CLEAN or BEHIND. Empty reads as
	// MERGEABLE and CLEAN.
	Mergeable   string `json:"mergeable,omitempty"`
	MergeState  string `json:"merge_state,omitempty"`
	MergeCommit string `json:"merge_commit,omitempty"`
	// MergeSubject is the subject of the commit a merge made.
	MergeSubject string   `json:"merge_subject,omitempty"`
	Files        []string `json:"files,omitempty"`
	Comments     []string `json:"comments,omitempty"`
	// CrossRepository marks a pull request whose head is in a fork.
	CrossRepository bool `json:"cross_repository,omitempty"`
	// PushBeforeMerge is a commit pushed to the head branch just before a
	// merge reaches GitHub, as a push from elsewhere can be.
	PushBeforeMerge string `json:"push_before_merge,omitempty"`
	// MergeQueue makes a merge join the base's merge queue and merge
	// nothing yet, as gh does for a base that has one.
	MergeQueue bool `json:"merge_queue,omitempty"`
}

// Check is one check GitHub reports on a commit: a check run, or a commit
// status when Status is true.
type Check struct {
	Name string `json:"name"`
	// Status marks a commit status, whose outcome is State (SUCCESS,
	// PENDING, FAILURE or ERROR). A check run has a Status of its own
	// (QUEUED, IN_PROGRESS, COMPLETED) and, once completed, a Conclusion.
	Status      bool   `json:"status,omitempty"`
	State       string `json:"state,omitempty"`
	RunStatus   string `json:"run_status,omitempty"`
	Conclusion  string `json:"conclusion,omitempty"`
	StartedAt   string `json:"started_at,omitempty"`
	CompletedAt string `json:"completed_at,omitempty"`
	Link        string `json:"link,omitempty"`
	App         string `json:"app,omitempty"`
}

// WorkflowRun is one workflow run.
type WorkflowRun struct {
	ID         int64  `json:"id"`
	WorkflowID int64  `json:"workflow_id"`
	Name       string `json:"name"`
	Title      string `json:"title"`
	Event      string `json:"event"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion,omitempty"`
	StartedAt  string `json:"started_at,omitempty"`
}

// PR returns the pull request with a number, or nil.
func (f *Forge) PR(number int) *PR {
	for _, pr := range f.PRs {
		if pr.Number == number {
			return pr
		}
	}
	return nil
}

// Push moves a branch to a commit, and with it the head of every open pull
// request from that branch, as a push to GitHub does.
func (f *Forge) Push(branch, commit string) {
	if f.Branches == nil {
		f.Branches = map[string]string{}
	}
	f.Branches[branch] = commit
	for _, pr := range f.PRs {
		if pr.State == "OPEN" && pr.Head == branch {
			pr.HeadCommit = commit
		}
	}
}

// URL is the address of a pull request of the repository.
func (f *Forge) URL(number int) string {
	return fmt.Sprintf("https://%s/%s/pull/%d", f.Host, f.Repo, number)
}

// RunURL is the address of a workflow run of the repository.
func (f *Forge) RunURL(id int64) string {
	return fmt.Sprintf("https://%s/%s/actions/runs/%d", f.Host, f.Repo, id)
}

// Commit makes a commit id from a text, so a test names commits by what they
// stand for and the fake makes merge commits that are the same every run.
func Commit(text string) string {
	sum := sha1.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

// Load reads a forge from its file.
func Load(path string) (*Forge, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f Forge
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("read the forge %s: %w", path, err)
	}
	if f.Branches == nil {
		f.Branches = map[string]string{}
	}
	if f.Checks == nil {
		f.Checks = map[string][]Check{}
	}
	if f.Runs == nil {
		f.Runs = map[string][]WorkflowRun{}
	}
	if f.Git != "" {
		if err := f.syncGit(); err != nil {
			return nil, fmt.Errorf("read the repository of the forge: %w", err)
		}
	}
	return &f, nil
}

// Save writes a forge to its file, whole or not at all.
func (f *Forge) Save(path string) error {
	sort.Slice(f.PRs, func(i, j int) bool { return f.PRs[i].Number < f.PRs[j].Number })
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return atomicfile.Replace(tmp, path)
}
