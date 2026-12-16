package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/mika-rafie/alamino/internal/runenv"
)

// CommitIdentity is the effective author and committer identity of one
// checkout, as Git resolves it there. Capturing it lets commits made later
// from another directory or environment carry the same identity.
// Dates are deliberately not captured: each new commit gets its creation time.
type CommitIdentity struct {
	AuthorName     string `json:"author_name"`
	AuthorEmail    string `json:"author_email"`
	CommitterName  string `json:"committer_name"`
	CommitterEmail string `json:"committer_email"`
}

// Validate refuses an identity with an empty field or with a character that
// cannot appear in a Git identity.
func (i CommitIdentity) Validate() error {
	for _, value := range []string{i.AuthorName, i.AuthorEmail, i.CommitterName, i.CommitterEmail} {
		if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\x00\r\n<>") {
			return fmt.Errorf("commit identity is incomplete or invalid")
		}
	}
	return nil
}

// CaptureCommitIdentity honors config includes, worktree config, and explicit
// author/committer environment overrides, but refuses Git's guessed identity.
func CaptureCommitIdentity(ctx context.Context, dir string) (CommitIdentity, error) {
	var identity CommitIdentity
	for _, role := range []struct {
		variable    string
		name, email *string
	}{
		{"GIT_AUTHOR_IDENT", &identity.AuthorName, &identity.AuthorEmail},
		{"GIT_COMMITTER_IDENT", &identity.CommitterName, &identity.CommitterEmail},
	} {
		out, err := Run(ctx, dir, "-c", "user.useConfigOnly=true", "var", role.variable)
		if err != nil {
			return identity, fmt.Errorf("resolve %s: %w", role.variable, err)
		}
		start, end := strings.LastIndex(out, " <"), strings.LastIndex(out, "> ")
		if start <= 0 || end <= start+2 {
			return identity, fmt.Errorf("cannot parse %s", role.variable)
		}
		*role.name, *role.email = out[:start], out[start+2:end]
	}
	return identity, identity.Validate()
}

// Environment returns the overlay that makes Git use this identity for both
// roles and drops any inherited author or committer date.
func (i CommitIdentity) Environment() runenv.Overlay {
	return runenv.Overlay{Set: map[string]string{
		"GIT_AUTHOR_NAME": i.AuthorName, "GIT_AUTHOR_EMAIL": i.AuthorEmail,
		"GIT_COMMITTER_NAME": i.CommitterName, "GIT_COMMITTER_EMAIL": i.CommitterEmail,
	}, Unset: []string{"GIT_AUTHOR_DATE", "GIT_COMMITTER_DATE"}}
}

type commitIdentityContextKey struct{}

// WithCommitIdentity stores identity in ctx by value. Git commands this
// package runs with that ctx commit with it (see ApplyCommitIdentity).
func WithCommitIdentity(ctx context.Context, identity CommitIdentity) context.Context {
	return context.WithValue(ctx, commitIdentityContextKey{}, identity)
}

// CommitIdentityFromContext returns the identity WithCommitIdentity stored.
func CommitIdentityFromContext(ctx context.Context) (CommitIdentity, bool) {
	if ctx == nil {
		return CommitIdentity{}, false
	}
	identity, ok := ctx.Value(commitIdentityContextKey{}).(CommitIdentity)
	return identity, ok
}

// ApplyCommitIdentity applies the identity stored in ctx, if any, to the
// environment base.
func ApplyCommitIdentity(ctx context.Context, base []string) []string {
	if identity, ok := CommitIdentityFromContext(ctx); ok {
		return identity.Environment().Apply(base)
	}
	return base
}
