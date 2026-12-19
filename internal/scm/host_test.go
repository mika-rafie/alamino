package scm

import "testing"

func TestExtractHost(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		remote string
		want   string
	}{
		{"https with .git", "https://github.com/user/repo.git", "github.com"},
		{"scp ssh", "git@github.com:user/repo.git", "github.com"},
		{"https self-hosted", "https://gitlab.example.com/group/repo.git", "gitlab.example.com"},
		{"scp ssh nested path", "git@gitlab.example.com:group/sub/repo.git", "gitlab.example.com"},
		{"ssh url with port", "ssh://git@code.example.com:2222/group/repo.git", "code.example.com"},
		{"https userinfo and port", "https://user:token@code.example.com:8443/group/repo.git", "code.example.com"},
		{"git protocol", "git://code.example.com/group/repo.git", "code.example.com"},
		{"mixed case lowercased", "https://CODE.Example.COM/group/repo", "code.example.com"},
		{"ipv6 literal with port", "ssh://git@[::1]:22/group/repo.git", "[::1]"},
		// A '@' inside the path must not be mistaken for a "user@" userinfo
		// prefix: host extraction has to split off the path first.
		{"at-sign in path https", "https://code.example.com/group@prod/repo.git", "code.example.com"},
		{"at-sign in path scp", "git@code.example.com:group@prod/repo.git", "code.example.com"},
		{"at-sign in path with userinfo", "https://user:token@code.example.com/group@prod/repo.git", "code.example.com"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExtractHost(tt.remote); got != tt.want {
				t.Errorf("ExtractHost(%q) = %q, want %q", tt.remote, got, tt.want)
			}
		})
	}
}

func TestRepoPathPreservesNestedNamespace(t *testing.T) {
	t.Parallel()
	tests := []struct {
		remote string
		want   string
	}{
		{"https://gitlab.example.com/group/_git/project.git", "group/_git/project"},
	}
	for _, tt := range tests {
		if got := RepoPath(tt.remote); got != tt.want {
			t.Errorf("RepoPath(%q) = %q, want %q", tt.remote, got, tt.want)
		}
	}
}

func TestCheckBucketHelpers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		check       Check
		wantFailing bool
		wantPending bool
	}{
		{"pass", Check{Bucket: CheckBucketPass}, false, false},
		{"fail", Check{Bucket: CheckBucketFail}, true, false},
		{"pending", Check{Bucket: CheckBucketPending}, false, true},
		{"cancel", Check{Bucket: CheckBucketCancel}, false, false},
		{"skip", Check{Bucket: CheckBucketSkip}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.check.Failing(); got != tt.wantFailing {
				t.Errorf("Failing() = %v, want %v", got, tt.wantFailing)
			}
			if got := tt.check.Pending(); got != tt.wantPending {
				t.Errorf("Pending() = %v, want %v", got, tt.wantPending)
			}
		})
	}
}

func TestMergeableStateHelpers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		state        MergeableState
		wantConflict bool
		wantResolved bool
	}{
		{MergeableOK, false, true},
		{MergeableConflict, true, true},
		{MergeableBehind, false, true},
		{MergeablePending, false, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.state), func(t *testing.T) {
			if got := tt.state.Conflict(); got != tt.wantConflict {
				t.Errorf("Conflict() = %v, want %v", got, tt.wantConflict)
			}
			if got := tt.state.Resolved(); got != tt.wantResolved {
				t.Errorf("Resolved() = %v, want %v", got, tt.wantResolved)
			}
		})
	}
}
