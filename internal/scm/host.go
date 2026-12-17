package scm

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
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

// ExtractPRNumber returns the trailing numeric segment from a PR URL, such as
// the N in GitHub's /owner/repo/pull/N.
func ExtractPRNumber(prURL string) (string, error) {
	trimmed := strings.TrimRight(prURL, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) == 0 {
		return "", fmt.Errorf("invalid PR URL: %s", prURL)
	}
	num := parts[len(parts)-1]
	if num == "" {
		return "", fmt.Errorf("invalid PR URL: %s", prURL)
	}
	if _, err := strconv.Atoi(num); err != nil {
		return "", fmt.Errorf("invalid PR number %q in URL: %s", num, prURL)
	}
	return num, nil
}

// PR identifies a pull request on a provider.
type PR struct {
	Number string
	URL    string
	// HeadSHA is the commit the caller expects the PR head to be. A non-empty
	// value scopes check discovery to the PR's exact head commit: providers
	// that expose CI outside the PR check rollup include those runs, and report
	// the head they actually read in ObservedHeadSHA.
	HeadSHA string
	// ObservedHeadSHA is set by head-reporting adapters only after obtaining
	// provider evidence during GetChecks, even if a later discovery read fails.
	// It must never be copied from the requested HeadSHA on a failed lookup.
	// Callers clear it before each read; an empty value supplies no observation.
	ObservedHeadSHA string
	// BaseBranch is the provider's actual target branch for this PR. It is
	// authoritative once a PR exists.
	BaseBranch string
}

// PRContent is the title + body for creating or updating a PR.
type PRContent struct {
	Title string
	Body  string
}

// PRState is the normalized lifecycle state of a PR.
type PRState string

const (
	PRStateOpen   PRState = "OPEN"
	PRStateMerged PRState = "MERGED"
	PRStateClosed PRState = "CLOSED"
)

// MergeableState is the normalized merge-conflict status of a PR.
type MergeableState string

const (
	MergeableOK       MergeableState = "MERGEABLE"
	MergeableConflict MergeableState = "CONFLICTING"
	MergeablePending  MergeableState = "PENDING"
	MergeableUnknown  MergeableState = "UNKNOWN"
	// MergeableBehind is a conflict-free PR the provider still refuses to merge
	// because its base requires branches to be up to date (GitHub's
	// mergeStateStatus BEHIND).
	MergeableBehind MergeableState = "BEHIND"
)

// Conflict reports whether the state indicates a known merge conflict.
func (s MergeableState) Conflict() bool { return s == MergeableConflict }

// Behind reports whether the PR must be brought up to date with its base
// before the provider will merge it.
func (s MergeableState) Behind() bool { return s == MergeableBehind }

// Resolved reports whether the state is final (MERGEABLE, BEHIND or CONFLICTING).
func (s MergeableState) Resolved() bool {
	return s == MergeableOK || s == MergeableBehind || s == MergeableConflict
}

// CheckBucket is the normalized outcome of a CI check.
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

// Check is a single CI check result on a PR.
type Check struct {
	Name       string
	ProviderID string `json:"provider_id,omitempty"`
	Bucket     CheckBucket
	Kind       CheckKind
	// State is the provider's own outcome string for the check (GitHub
	// conclusions such as FAILURE, TIMED_OUT, CANCELLED). Buckets collapse
	// several outcomes into one value, so callers that must tell an
	// infrastructure outcome from a real job failure read this. Empty when the
	// provider reported no state.
	State       string
	CompletedAt time.Time // zero when unknown; used to detect CI re-runs between polls
	// StartedAt is when this specific check run began. It is the ordering key
	// backends use to collapse superseded same-name check runs (e.g. a raw
	// commit rollup that keeps every run a commit ever had) down to the
	// latest one; zero when the provider did not report it.
	StartedAt time.Time
	// WorkflowID identifies the provider workflow that emitted the check. It
	// distinguishes independent same-name workflows while allowing reruns of
	// one workflow to use latest-wins ordering. Zero when unavailable.
	WorkflowID int64
	// Link is the provider's details URL for this check. It may identify an
	// individual job or a provider-side workflow run. Empty when the provider
	// reported no link.
	Link string
	// AwaitingApproval marks a check the provider is holding until a human
	// approves it - GitHub holds a first-time contributor's workflows that
	// way, concluding the run action_required without running a single job.
	// Nothing about the commit produced it and no rerun can clear it, so it
	// is a wait on a maintainer rather than a verdict on the code: such a
	// check is reported pending, never failing, so a caller waits for the
	// approval instead of treating work that never ran as a failure.
	AwaitingApproval bool
	// App identifies the provider application that published the check, when
	// the provider reports one: on GitHub it is the check suite's app slug
	// ("github-actions" for every Actions job). It is structural provider
	// identity, never a check name, so a caller can tell a third-party app's
	// check from the repository's own CI without matching names. Empty when
	// unknown.
	App string
	// AppID is the app's immutable numeric identity on the provider, when
	// available.
	AppID int64
}

// Failing reports whether the check is in a failed bucket.
func (c Check) Failing() bool { return c.Bucket == CheckBucketFail }

// Pending reports whether the check is still running or queued.
func (c Check) Pending() bool { return c.Bucket == CheckBucketPending }

// HeldForHuman reports whether the provider is holding the check on a person -
// a maintainer approval - so it will not progress on its own no matter how
// long a caller waits.
func (c Check) HeldForHuman() bool { return c.AwaitingApproval }

// Capabilities declares which optional Host methods return meaningful data.
// Callers must consult Capabilities before invoking optional methods.
type Capabilities struct {
	MergeableState bool
}

var (
	// ErrUnsupported is returned by optional Host methods that the provider
	// cannot fulfil. Callers should gate calls on Capabilities rather than
	// relying on this error, but implementations return it as a fallback.
	ErrUnsupported = errors.New("operation not supported by this provider")
	// ErrHeadChanged rejects results for a different PR head than the one the
	// caller expects. It prevents a late status or a concurrent push from
	// proving the wrong commit.
	ErrHeadChanged = errors.New("pull request head changed")
)

// PRContentReader is an optional interface for hosts that can read the current
// title and raw body of an existing PR. Readers must distinguish an explicitly
// empty body from missing, null, or malformed content and reject the latter,
// so a caller never replaces author text after an incomplete read.
type PRContentReader interface {
	GetPRContent(ctx context.Context, pr *PR) (PRContent, error)
}

// Host is the provider-agnostic interface to a PR-hosting service.
// Transport (CLI vs HTTP API) is an implementation detail.
type Host interface {
	Provider() Provider
	Capabilities() Capabilities

	// Available returns nil when the host is ready to use, or a descriptive
	// error explaining why it is not (missing CLI, unauthenticated, etc).
	Available(ctx context.Context) error

	// FindPR returns the open PR for the source branch, or nil only when a
	// successfully decoded and validated PR listing contains no matching PR. It
	// returns an error for lookup, response-decoding, or validation failures
	// (including empty, malformed, null, or incoherent payloads) so callers do
	// not create a duplicate PR after an indeterminate lookup.
	FindPR(ctx context.Context, branch, base string) (*PR, error)
	CreatePR(ctx context.Context, branch, base string, content PRContent) (*PR, error)
	UpdatePR(ctx context.Context, pr *PR, content PRContent) (*PR, error)

	GetPRState(ctx context.Context, pr *PR) (PRState, error)
	GetChecks(ctx context.Context, pr *PR) ([]Check, error)

	// GetMergeableState is optional; implementations without Capabilities().MergeableState
	// must return ErrUnsupported. Callers should consult Capabilities first.
	GetMergeableState(ctx context.Context, pr *PR) (MergeableState, error)
}

// PRBaseBranchReader is implemented by providers that can read the target
// branch of an existing PR by its durable identity.
type PRBaseBranchReader interface {
	GetPRBaseBranch(ctx context.Context, pr *PR) (string, error)
}

// PRHeadVerifier proves from a fresh provider read that the exact review object
// is open in the configured repository and has the configured source repository,
// owner, branch and pushed head.
type PRHeadVerifier interface {
	VerifyPRHead(ctx context.Context, pr *PR, branch, pushedHead string) error
}

// PRHeadChangedError carries the live head a PRHeadVerifier read when it is not
// the pushed head. It unwraps to ErrHeadChanged.
type PRHeadChangedError struct {
	HeadSHA string
}

func (e *PRHeadChangedError) Error() string {
	return fmt.Sprintf("%s: live head %q", ErrHeadChanged, e.HeadSHA)
}

func (e *PRHeadChangedError) Unwrap() error { return ErrHeadChanged }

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
