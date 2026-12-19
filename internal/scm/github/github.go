// Package github is the repository of a project on GitHub, reached through
// gh with the person's own login.
//
// A Host is bound to one repository when it is made, and no method takes a
// repository: every gh command it runs names that one with --repo or
// --hostname and the owner and name, so gh never guesses one from its
// folder. Every value from outside reaches gh as one argument or on standard
// input, and gh runs with no shell.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/safepath"
	"github.com/mika-rafie/alamino/internal/safeurl"
	"github.com/mika-rafie/alamino/internal/scm"
	"github.com/mika-rafie/alamino/internal/shellenv"
)

const (
	// callLimit is how long one gh command may run before it is stopped.
	callLimit = 2 * time.Minute
	// outputLimit is the most a gh command may print. A pull request with
	// its body and 3000 files fits many times over.
	outputLimit = 16 << 20
	// detailLimit is how much of what gh printed on its standard error an
	// error quotes.
	detailLimit = 2000
)

// Host is one repository on GitHub.
type Host struct {
	host  string
	owner string
	name  string
	dir   string
	limit time.Duration
}

var _ scm.Host = (*Host)(nil)

var (
	hostPattern  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	ownerPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,38})$`)
	namePattern  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
)

// New returns the repository repo, given as owner/name, on the GitHub host
// host, as a project records them. gh runs in dir, which must be a folder of
// the app's own and never a checkout: gh looks at the git repository of the
// folder it runs in for some commands, and the person's checkout is only
// read.
func New(host, repo, dir string) (*Host, error) {
	if !hostPattern.MatchString(host) {
		return nil, fmt.Errorf("%q is not the name of a GitHub host", host)
	}
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || !ownerPattern.MatchString(owner) || !namePattern.MatchString(name) || name == "." || name == ".." {
		return nil, fmt.Errorf("%q is not a repository on GitHub, given as owner/name", repo)
	}
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("gh needs a folder given by its full path to run in, not %q", dir)
	}
	return &Host{host: host, owner: owner, name: name, dir: dir, limit: callLimit}, nil
}

// Repo returns the repository as owner/name.
func (h *Host) Repo() string { return h.owner + "/" + h.name }

// repoFlag names the repository to a gh command that is not gh api: owner/name
// on github.com, and host/owner/name on any other host.
func (h *Host) repoFlag() string {
	if h.host == "github.com" {
		return "--repo=" + h.Repo()
	}
	return "--repo=" + h.host + "/" + h.Repo()
}

// Available returns nil when gh is installed and logged in to the host.
func (h *Host) Available(ctx context.Context) error {
	_, err := h.run(ctx, "auth status", nil, "auth", "status", "--hostname="+h.host)
	return err
}

// environment is the person's, with what would let gh guess another
// repository or host, print for a terminal, ask a question, check for an
// update of itself or send telemetry taken out.
func (h *Host) environment() []string {
	drop := []string{
		"GH_REPO", "GH_HOST", "GH_DEBUG", "DEBUG", "GH_FORCE_TTY", "CLICOLOR_FORCE",
		"GH_PAGER", "PAGER", "GH_EDITOR", "GH_BROWSER", "GIT_DIR", "GIT_WORK_TREE",
		"GH_TELEMETRY", "DO_NOT_TRACK",
	}
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if !dropped(key, drop) {
			env = append(env, kv)
		}
	}
	return append(env,
		"GH_TELEMETRY=0",
		"DO_NOT_TRACK=1",
		"GH_NO_UPDATE_NOTIFIER=1",
		"GH_NO_EXTENSION_UPDATE_NOTIFIER=1",
		"GH_PROMPT_DISABLED=1",
		"GH_SPINNER_DISABLED=1",
		"NO_COLOR=1",
		"CLICOLOR=0",
		// Git finds no repository above the folder gh runs in, even when the
		// home of the app is inside one.
		"GIT_CEILING_DIRECTORIES="+h.dir,
	)
}

func dropped(key string, drop []string) bool {
	for _, d := range drop {
		if key == d || (runtime.GOOS == "windows" && strings.EqualFold(key, d)) {
			return true
		}
	}
	return false
}

// run runs gh with args and what is given on its standard input, and
// returns what it printed. It stops gh and everything gh started when ctx
// ends or after the call limit. what names the command in an error, which
// quotes what gh printed on its standard error with home folders and
// credentials taken out, and never the arguments.
func (h *Host) run(ctx context.Context, what string, stdin []byte, args ...string) ([]byte, error) {
	path, err := exec.LookPath("gh")
	if err != nil {
		return nil, fmt.Errorf("gh is not installed, or not on the PATH: %w", err)
	}
	limited, cancel := context.WithTimeout(ctx, h.limit)
	defer cancel()

	cmd := exec.CommandContext(limited, path, args...)
	cmd.Dir = h.dir
	cmd.Env = h.environment()
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	stdout := &capped{limit: outputLimit}
	stderr := &capped{limit: detailLimit, quiet: true}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	shellenv.ConfigureShellCommand(cmd)

	err = shellenv.RunShellCommand(cmd)
	switch {
	case ctx.Err() != nil:
		return nil, fmt.Errorf("gh %s was stopped: %w", what, ctx.Err())
	case errors.Is(limited.Err(), context.DeadlineExceeded):
		return nil, fmt.Errorf("gh %s ran longer than %s and was stopped", what, h.limit)
	case stdout.over:
		return nil, fmt.Errorf("gh %s printed more than %d bytes", what, outputLimit)
	case err != nil:
		if detail := redact(stderr.String()); detail != "" {
			return nil, &Error{What: what, Detail: detail, err: err}
		}
		return nil, &Error{What: what, err: err}
	}
	return stdout.Bytes(), nil
}

// Error is a gh command that failed, with what it printed on its standard
// error.
type Error struct {
	What   string
	Detail string
	err    error
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("gh %s: %v", e.What, e.err)
	}
	return fmt.Sprintf("gh %s: %s", e.What, e.Detail)
}

func (e *Error) Unwrap() error { return e.err }

// redact takes home folders and the credentials of addresses out of what gh
// printed, and makes it one trimmed text.
func redact(text string) string {
	return strings.TrimSpace(safeurl.RedactText(safepath.RedactText(text)))
}

// capped keeps what a command prints up to a limit. Past the limit it
// refuses more, which stops the command, unless it is quiet, when it drops
// the rest: an error quotes the start of what gh printed.
type capped struct {
	bytes.Buffer
	limit int
	quiet bool
	over  bool
}

func (c *capped) Write(p []byte) (int, error) {
	room := c.limit - c.Len()
	if len(p) <= room {
		return c.Buffer.Write(p)
	}
	c.over = true
	if room > 0 {
		c.Buffer.Write(p[:room])
	}
	if c.quiet {
		return len(p), nil
	}
	return 0, io.ErrShortWrite
}

// decode reads one JSON value from what gh printed into v, refusing a field
// v does not have, a value of the wrong type and anything after the value.
func decode(out []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("more than one value")
	}
	return nil
}
