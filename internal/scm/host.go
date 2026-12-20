package scm

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
)

// ExtractHost returns the lowercased host (without any port) from a git
// remote URL. It handles both scp-like syntax (git@host:group/project) and
// URL forms (https://host/group/project, ssh://git@host:22/group/project).
// It returns "" when no host can be determined.
func ExtractHost(remote string) string {
	s := strings.TrimSpace(remote)
	if s == "" {
		return ""
	}
	if i := strings.Index(s, "://"); i >= 0 {
		// URL form: scheme://[user@]host[:port]/path. Split off the path at the
		// first '/' before scanning for userinfo, so a '@' inside the path
		// (e.g. .../group@prod/repo.git) cannot be mistaken for a "user@" prefix.
		s = s[i+3:]
		if slash := strings.Index(s, "/"); slash >= 0 {
			s = s[:slash]
		}
		if at := strings.LastIndex(s, "@"); at >= 0 {
			s = s[at+1:]
		}
		return strings.ToLower(stripPort(s))
	}
	// No scheme. scp-like syntax is [user@]host:path; the first ':' separates
	// the host from the path. Split off the path first, then strip any userinfo
	// prefix from the host segment only, so a '@' in the path (e.g.
	// git@host:group@prod/repo.git) cannot collapse host extraction.
	if c := strings.Index(s, ":"); c >= 0 {
		s = s[:c]
	} else if slash := strings.Index(s, "/"); slash >= 0 {
		s = s[:slash]
	}
	if at := strings.LastIndex(s, "@"); at >= 0 {
		s = s[at+1:]
	}
	return strings.ToLower(s)
}

// stripPort removes a trailing :port from a host, leaving bare hosts and
// bracketed IPv6 literals intact.
func stripPort(host string) string {
	if strings.HasPrefix(host, "[") {
		// IPv6 literal: [::1]:22 -> [::1]
		if end := strings.Index(host, "]"); end >= 0 {
			return host[:end+1]
		}
		return host
	}
	if c := strings.LastIndex(host, ":"); c >= 0 {
		port := host[c+1:]
		if port != "" && strings.IndexFunc(port, func(r rune) bool { return r < '0' || r > '9' }) < 0 {
			return host[:c]
		}
	}
	return host
}

// PRState is where a pull request is in its life.
type PRState string

const (
	PRStateOpen   PRState = "OPEN"
	PRStateMerged PRState = "MERGED"
	PRStateClosed PRState = "CLOSED"
)

// MergeableState says whether a pull request can be merged as it is.
type MergeableState string

const (
	MergeableOK       MergeableState = "MERGEABLE"
	MergeableConflict MergeableState = "CONFLICTING"
	// MergeablePending is a state GitHub has not worked out yet. It does so
	// after a read asks, so a later read has it.
	MergeablePending MergeableState = "PENDING"
	// MergeableBehind is a pull request without conflicts that GitHub still
	// refuses to merge, because its base requires branches to be up to date.
	MergeableBehind MergeableState = "BEHIND"
)

// Conflict reports whether the pull request conflicts with its base.
func (s MergeableState) Conflict() bool { return s == MergeableConflict }

// Behind reports whether the pull request must be brought up to date with
// its base before GitHub merges it.
func (s MergeableState) Behind() bool { return s == MergeableBehind }

// Resolved reports whether GitHub has worked the state out.
func (s MergeableState) Resolved() bool {
	return s == MergeableOK || s == MergeableBehind || s == MergeableConflict
}

// NewPR is a pull request to open: from the branch Head into the branch Base
// of the same repository.
type NewPR struct {
	Title string
	Body  string
	Base  string
	Head  string
}

// PullRequest is what GitHub says of one pull request, read at one moment.
type PullRequest struct {
	Number int
	URL    string
	State  PRState
	Title  string
	Body   string
	// Base is the branch the pull request merges into, and Head the branch
	// it merges from, at the commit HeadCommit.
	Base       string
	Head       string
	HeadCommit string
	Mergeable  MergeableState
	// MergeCommit is the commit a merge made on the base, once merged.
	MergeCommit string
	// Files are the paths the pull request changes, as GitHub lists them.
	// GitHub lists no more than 3000, and ChangedFiles counts them all.
	Files        []string
	ChangedFiles int
}

// Approved is a merge a person approved: of one pull request, at the head
// commit and into the base branch they were shown.
type Approved struct {
	Number int
	Head   string
	Base   string
	// Subject is the subject of the squash commit, as the person was shown
	// it. When it is empty GitHub writes its own, which for a pull request
	// of one commit is the subject of that commit and not its title.
	Subject string
}

// CheckBucket is the outcome of a check, in the buckets gh uses.
type CheckBucket string

const (
	CheckBucketPass    CheckBucket = "pass"
	CheckBucketFail    CheckBucket = "fail"
	CheckBucketPending CheckBucket = "pending"
	CheckBucketCancel  CheckBucket = "cancel"
	CheckBucketSkip    CheckBucket = "skipping"
)

// CheckKind tells a check run from a commit status.
type CheckKind string

const (
	CheckKindRun    CheckKind = "run"
	CheckKindStatus CheckKind = "status"
)

// Check is one check GitHub reports on a commit.
type Check struct {
	Name   string
	Kind   CheckKind
	Bucket CheckBucket
	// State is GitHub's own word for the outcome (SUCCESS, FAILURE,
	// TIMED_OUT, IN_PROGRESS and so on), which a bucket gathers several of.
	State string
	// Link is GitHub's page of the check, or empty.
	Link string
	// App is the slug of the GitHub App that reported a check run, such as
	// github-actions, or empty.
	App string
	// WorkflowID is the workflow a check of GitHub Actions came from, or 0.
	WorkflowID  int64
	StartedAt   time.Time
	CompletedAt time.Time
}

// Failing reports whether the check failed.
func (c Check) Failing() bool { return c.Bucket == CheckBucketFail }

// Pending reports whether the check is queued or running.
func (c Check) Pending() bool { return c.Bucket == CheckBucketPending }

// WorkflowRun is one run of a workflow of GitHub Actions.
type WorkflowRun struct {
	ID         int64
	WorkflowID int64
	// Name is the workflow's name, and Title what the run shows, such as
	// the subject of the commit.
	Name  string
	Title string
	// Event is what started the run, such as push or pull_request.
	Event string
	// Status is queued, in_progress, completed and the like, and Conclusion
	// is set once the run is completed. Bucket gathers both.
	Status     string
	Conclusion string
	Bucket     CheckBucket
	Commit     string
	URL        string
	StartedAt  time.Time
}

var (
	// ErrHeadChanged refuses a merge because the head of the pull request
	// is no longer the commit that was approved.
	ErrHeadChanged = errors.New("the head of the pull request is not the commit that was approved")
	// ErrBaseChanged refuses a merge because the pull request now merges
	// into another branch than the one that was approved.
	ErrBaseChanged = errors.New("the pull request merges into another branch than the one that was approved")
	// ErrNotOpen refuses a merge of a pull request that is closed or merged.
	ErrNotOpen = errors.New("the pull request is not open")
	// ErrConflict refuses a merge of a pull request that conflicts with its
	// base.
	ErrConflict = errors.New("the pull request conflicts with its base")
	// ErrNotMerged says GitHub took a merge without making it, as it does
	// for a base with a merge queue.
	ErrNotMerged = errors.New("GitHub took the merge but did not merge the pull request")
)

// Host is a repository on GitHub, as the programs reach it. It is bound to
// one repository when it is made, so no call can name another.
type Host interface {
	// Available returns nil when GitHub can be asked, and says why not
	// otherwise: no gh, or no login for the host.
	Available(ctx context.Context) error
	// CreatePR opens a pull request and returns its number.
	CreatePR(ctx context.Context, pr NewPR) (int, error)
	// OpenPR returns the number of the open pull request from a branch, and
	// false when there is none.
	OpenPR(ctx context.Context, head string) (int, bool, error)
	// PR reads a pull request.
	PR(ctx context.Context, number int) (PullRequest, error)
	// Checks reads the checks GitHub reports on a commit, with the latest
	// run of a check that ran more than once.
	Checks(ctx context.Context, commit string) ([]Check, error)
	// EditPR writes the title and the text of a pull request again.
	EditPR(ctx context.Context, number int, title, body string) error
	// Comment comments on a pull request.
	Comment(ctx context.Context, number int, body string) error
	// Comments returns the text of each comment on a pull request that the
	// person gh is signed in as wrote, oldest first.
	Comments(ctx context.Context, number int) ([]string, error)
	// Merge squashes an approved pull request into its base, under the
	// subject that was approved, and deletes its branch, and returns the
	// commit the merge made. It refuses with
	// ErrHeadChanged, ErrBaseChanged, ErrNotOpen or ErrConflict, and merges
	// nothing then.
	Merge(ctx context.Context, approved Approved) (string, error)
	// WorkflowRuns lists the workflow runs started for a commit.
	WorkflowRuns(ctx context.Context, commit string) ([]WorkflowRun, error)
}

// RepoPath extracts a repository path from a git remote or web URL. Nested
// namespaces are preserved.
func RepoPath(remoteURL string) string {
	raw := strings.TrimSpace(remoteURL)
	if raw == "" {
		return ""
	}

	switch {
	case strings.Contains(raw, "://"):
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return ""
		}
		raw = u.Path
	case strings.Contains(raw, ":"):
		colon := strings.IndexByte(raw, ':')
		if colon <= 0 || strings.Contains(raw[:colon], "/") {
			return ""
		}
		raw = raw[colon+1:]
	}

	parts := strings.Split(strings.Trim(raw, "/"), "/")
	clean := parts[:0]
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			clean = append(clean, part)
		}
	}
	parts = clean
	if len(parts) == 0 {
		return ""
	}

	parts[len(parts)-1] = strings.TrimSuffix(parts[len(parts)-1], ".git")
	return strings.Join(parts, "/")
}
