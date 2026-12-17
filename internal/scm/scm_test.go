package scm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDetectProvider(t *testing.T) {
	// Point the gh config at an empty temp dir so a real CLI install on the
	// host cannot influence the host-based assertions below.
	t.Setenv("GH_CONFIG_DIR", t.TempDir())

	tests := []struct {
		url  string
		want Provider
	}{
		{"https://github.com/user/repo.git", ProviderGitHub},
		{"git@github.com:user/repo.git", ProviderGitHub},
		{"https://gitlab.com/user/repo.git", ProviderUnknown},
		{"https://codeberg.org/user/github.com.git", ProviderUnknown},
		{"https://example.com/user/repo.git", ProviderUnknown},
		{"https://github.com.example.org/user/repo.git", ProviderUnknown},
		{"https://notgithub.com/user/repo.git", ProviderUnknown},
		{"https://api.github.com/user/repo.git", ProviderGitHub},
	}

	for _, tt := range tests {
		if got := DetectProvider(tt.url); got != tt.want {
			t.Errorf("DetectProvider(%q) = %q, want %q", tt.url, got, tt.want)
		}
	}
}

func TestDetectProviderDoesNotGuessFromAnUnresolvedAlias(t *testing.T) {
	t.Setenv("GH_CONFIG_DIR", t.TempDir())

	got := detectProvider(context.Background(), "git@github.com-work:owner/repo.git", func(context.Context, string) (string, error) {
		return "", errors.New("ssh is not available")
	})
	if got != ProviderUnknown {
		t.Fatalf("detectProvider() = %q, want %q: a name that only looks like GitHub must not be treated as GitHub", got, ProviderUnknown)
	}
}

func TestDetectProvider_SSHHostAlias(t *testing.T) {
	t.Setenv("GH_CONFIG_DIR", t.TempDir())

	tests := []struct {
		name     string
		url      string
		hostname string
		want     Provider
	}{
		{
			name:     "GitHub scp remote",
			url:      "git@github-personal:owner/repo.git",
			hostname: "github.com",
			want:     ProviderGitHub,
		},
		{
			name:     "GitHub SSH URL",
			url:      "ssh://git@github-work/owner/repo.git",
			hostname: "github.com",
			want:     ProviderGitHub,
		},
		{
			name:     "alias named after another host",
			url:      "git@forgejo-github:owner/repo.git",
			hostname: "github.com",
			want:     ProviderGitHub,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectProvider(context.Background(), tt.url, func(context.Context, string) (string, error) {
				return tt.hostname, nil
			})
			if got != tt.want {
				t.Fatalf("detectProvider(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}
}

func TestResolveHost_SSHConfigLookup(t *testing.T) {
	t.Run("canonical hostname", func(t *testing.T) {
		got := resolveHost(context.Background(), "git@github-personal:owner/repo.git", func(_ context.Context, alias string) (string, error) {
			if alias != "github-personal" {
				t.Fatalf("alias = %q, want github-personal", alias)
			}
			return "GitHub.COM", nil
		})
		if got != "github.com" {
			t.Fatalf("resolveHost() = %q, want github.com", got)
		}
	})

	t.Run("lookup failure preserves alias", func(t *testing.T) {
		got := resolveHost(context.Background(), "git@github-personal:owner/repo.git", func(context.Context, string) (string, error) {
			return "", errors.New("ssh unavailable")
		})
		if got != "github-personal" {
			t.Fatalf("resolveHost() = %q, want github-personal", got)
		}
	})

	t.Run("HTTPS does not invoke SSH", func(t *testing.T) {
		got := resolveHost(context.Background(), "https://code.example.com/owner/repo.git", func(context.Context, string) (string, error) {
			t.Fatal("SSH lookup invoked for HTTPS remote")
			return "", nil
		})
		if got != "code.example.com" {
			t.Fatalf("resolveHost() = %q, want code.example.com", got)
		}
	})

	t.Run("Windows path does not invoke SSH", func(t *testing.T) {
		got := resolveHost(context.Background(), `C:\repo`, func(context.Context, string) (string, error) {
			t.Fatal("SSH lookup invoked for Windows path")
			return "", nil
		})
		if got != "c" {
			t.Fatalf("resolveHost() = %q, want c", got)
		}
	})
}

func TestResolveHost_CanonicalSSHEndpoints(t *testing.T) {
	tests := []struct {
		name   string
		remote string
		lookup string
		want   string
	}{
		{"github ssh-over-https", "git@github.com:owner/repo.git", "ssh.github.com", "github.com"},
		{"github ssh-over-https mixed case", "git@github.com:owner/repo.git", "SSH.GitHub.COM", "github.com"},
		{"github ssh-over-https with port", "git@github.com:owner/repo.git", "ssh.github.com:443", "github.com"},
		{"alias to github ssh-over-https", "git@work:owner/repo.git", "ssh.github.com", "github.com"},
		{"ghe alias", "git@ghe:org/repo.git", "ghe.example.com", "ghe.example.com"},
		{"self-hosted gitlab alias", "git@gitlab-self:group/repo.git", "gitlab.example.com", "gitlab.example.com"},
		{"unrecognized lookup", "git@mirror:owner/repo.git", "git.example.com", "git.example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveHost(context.Background(), tt.remote, func(context.Context, string) (string, error) {
				return tt.lookup, nil
			})
			if got != tt.want {
				t.Fatalf("resolveHost() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDetectProvider_CanonicalSSHEndpoints(t *testing.T) {
	t.Setenv("GH_CONFIG_DIR", t.TempDir())

	t.Run("ssh.github.com", func(t *testing.T) {
		got := detectProvider(context.Background(), "git@github.com:owner/repo.git", func(context.Context, string) (string, error) {
			return "ssh.github.com", nil
		})
		if got != ProviderGitHub {
			t.Fatalf("detectProvider() = %q, want %q", got, ProviderGitHub)
		}
	})

	t.Run("ghe alias", func(t *testing.T) {
		got := detectProvider(context.Background(), "git@ghe:org/repo.git", func(context.Context, string) (string, error) {
			return "ghe.example.com", nil
		})
		if got != ProviderUnknown {
			t.Fatalf("detectProvider() = %q, want %q", got, ProviderUnknown)
		}
	})
}

// writeGhConfig writes a synthetic gh hosts.yml into a temp dir and points
// GH_CONFIG_DIR at it. The host names are placeholders only.
func writeGhConfig(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hosts.yml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_CONFIG_DIR", dir)
}

func TestDetectProvider_GHEViaGhConfig(t *testing.T) {
	writeGhConfig(t, `bbgithub.dev.bloomberg.com:
    user: someuser
    oauth_token: xxx
    git_protocol: ssh
`)

	cases := []string{
		"git@bbgithub.dev.bloomberg.com:org/repo.git",
		"https://bbgithub.dev.bloomberg.com/org/repo.git",
		"ssh://git@bbgithub.dev.bloomberg.com/org/repo.git",
	}
	for _, url := range cases {
		if got := DetectProvider(url); got != ProviderGitHub {
			t.Errorf("DetectProvider(%q) = %q, want %q", url, got, ProviderGitHub)
		}
	}

	// A host not in the config still resolves to unknown.
	if got := DetectProvider("https://other.example.org/org/repo.git"); got != ProviderUnknown {
		t.Errorf("DetectProvider(unconfigured GHE host) = %q, want %q", got, ProviderUnknown)
	}
}

func TestDetectProvider_GhConfigMissingFailsClosed(t *testing.T) {
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	if got := DetectProvider("https://ghe.example.com/org/repo.git"); got != ProviderUnknown {
		t.Errorf("DetectProvider(no gh config) = %q, want %q", got, ProviderUnknown)
	}
}

func TestDetectProvider_GhConfigMalformedFailsClosed(t *testing.T) {
	writeGhConfig(t, "this: is: not: valid: yaml: ::::\n\t- broken")
	if got := DetectProvider("https://ghe.example.com/org/repo.git"); got != ProviderUnknown {
		t.Errorf("DetectProvider(malformed gh config) = %q, want %q", got, ProviderUnknown)
	}
}
