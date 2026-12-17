package scm

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/shellenv"
	"github.com/mika-rafie/alamino/internal/winproc"
	"gopkg.in/yaml.v3"
)

// Provider names the service that hosts a repository's pull requests.
type Provider string

const (
	ProviderGitHub  Provider = "github"
	ProviderUnknown Provider = "unknown"
)

type sshHostnameLookup func(context.Context, string) (string, error)

// DetectProvider identifies the SCM provider for remoteURL. SSH host aliases
// are resolved through the user's SSH configuration before detection falls
// back to ProviderUnknown.
func DetectProvider(remoteURL string) Provider {
	return DetectProviderContext(context.Background(), remoteURL)
}

// DetectProviderContext is DetectProvider with caller-controlled cancellation.
func DetectProviderContext(ctx context.Context, remoteURL string) Provider {
	return detectProvider(ctx, remoteURL, lookupSSHHostname)
}

func detectProvider(ctx context.Context, remoteURL string, lookup sshHostnameLookup) Provider {
	host := resolveHost(ctx, remoteURL, lookup)
	if host == "" {
		return ProviderUnknown
	}
	if host == "github.com" || strings.HasSuffix(host, ".github.com") {
		return ProviderGitHub
	}
	// GitHub Enterprise is self-hosted at an arbitrary hostname with no
	// distinguishing substring: consult the gh CLI's own hosts config. If the
	// remote's host is one gh is configured to talk to, treat it as GitHub.
	if ghKnowsHost(host) {
		return ProviderGitHub
	}
	// A host that only looks like GitHub, such as github.com.example.org or an
	// SSH alias the SSH configuration did not resolve, is not GitHub: the gh
	// CLI acts with the user's login, so the host is matched, never guessed.
	return ProviderUnknown
}

// ResolveHost returns the canonical host for a remote. For SSH remotes it
// honors HostName mappings from the user's SSH configuration while preserving
// the original remote URL for all Git operations. The SSH-over-HTTPS endpoint
// ssh.github.com is returned as github.com.
func ResolveHost(ctx context.Context, remote string) string {
	return resolveHost(ctx, remote, lookupSSHHostname)
}

func resolveHost(ctx context.Context, remote string, lookup sshHostnameLookup) string {
	host := ExtractHost(remote)
	if host == "" || !isSSHRemote(remote) || lookup == nil {
		return host
	}

	resolved, err := lookup(ctx, host)
	if err != nil {
		return host
	}
	resolved = strings.ToLower(strings.TrimSpace(stripPort(resolved)))
	if resolved == "" {
		return host
	}
	return canonicalProviderHost(resolved)
}

// canonicalProviderHost maps GitHub's SSH-over-HTTPS endpoint back to the host
// its API client and credential store use. Any other hostname, including
// GitHub Enterprise, is unchanged.
func canonicalProviderHost(host string) string {
	if host == "ssh.github.com" {
		return "github.com"
	}
	return host
}

func isSSHRemote(remote string) bool {
	remote = strings.TrimSpace(remote)
	lower := strings.ToLower(remote)
	if strings.HasPrefix(lower, "ssh://") {
		return true
	}
	if strings.Contains(remote, "://") {
		return false
	}
	colon := strings.IndexByte(remote, ':')
	if colon <= 0 {
		return false
	}
	if colon == 1 && len(remote) >= 3 && ((remote[0] >= 'a' && remote[0] <= 'z') || (remote[0] >= 'A' && remote[0] <= 'Z')) && (remote[2] == '/' || remote[2] == '\\') {
		return false
	}
	slash := strings.IndexAny(remote, `/\\`)
	return slash < 0 || colon < slash
}

func lookupSSHHostname(ctx context.Context, alias string) (string, error) {
	lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	cmd := exec.CommandContext(lookupCtx, "ssh", "-G", "--", alias)
	shellenv.ConfigureShellCommand(cmd)
	out, err := shellenv.OutputShellCommand(cmd)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.EqualFold(fields[0], "hostname") {
			return fields[1], nil
		}
	}
	return "", nil
}

// ghKnowsHost reports whether host appears as a top-level key in gh's
// hosts.yml. Any read/parse error is treated as "not configured" so detection
// fails closed to ProviderUnknown.
func ghKnowsHost(host string) bool {
	path := ghConfigPath()
	if path == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var hosts map[string]interface{}
	if err := yaml.Unmarshal(data, &hosts); err != nil {
		return false
	}
	host = strings.ToLower(host)
	for key := range hosts {
		if strings.ToLower(strings.TrimSpace(key)) == host {
			return true
		}
	}
	return false
}

// ghConfigPath resolves gh's hosts config file location, preferring
// $GH_CONFIG_DIR, then $XDG_CONFIG_HOME/gh, then ~/.config/gh.
// It returns "" when no home/config directory can be determined.
func ghConfigPath() string {
	if dir := os.Getenv("GH_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "hosts.yml")
	}
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "gh", "hosts.yml")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "gh", "hosts.yml")
}

// CLIName returns the name of the provider's command-line client, or "" when
// the provider has none.
func (p Provider) CLIName() string {
	if p == ProviderGitHub {
		return "gh"
	}
	return ""
}

// AuthCheckCommand returns the command that exits zero when the provider's
// CLI is authenticated, or nil when the provider has no CLI.
func (p Provider) AuthCheckCommand() []string {
	if p == ProviderGitHub {
		return []string{"gh", "auth", "status"}
	}
	return nil
}

// CLIAvailable reports whether the provider's CLI is resolvable on PATH.
func CLIAvailable(provider Provider) bool {
	name := provider.CLIName()
	if name == "" {
		return false
	}
	_, err := exec.LookPath(name)
	return err == nil
}

// AuthConfigured reports whether the provider's CLI is authenticated, by
// running its auth check command in workDir.
func AuthConfigured(ctx context.Context, provider Provider, workDir string) bool {
	args := provider.AuthCheckCommand()
	if len(args) == 0 {
		return false
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = workDir
	winproc.Harden(cmd)
	return cmd.Run() == nil
}
