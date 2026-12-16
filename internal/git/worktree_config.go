package git

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// runGit is the Git runner the worktree-config helpers use. Tests replace it
// to simulate a Git without `git config --worktree`.
var runGit = RunBare

// IsolateHooksPath gives a bare repository per-worktree configuration, so a
// `git config` write made from one of its linked worktrees cannot change how
// the bare repository itself behaves.
//
// Linked worktrees share the bare repository's local config. A tool that runs
// `git config core.hookspath <dir>` inside a linked worktree (husky does this
// during `pnpm install`) therefore writes to <bareDir>/config and changes the
// hooks lookup of the bare repository too. IsolateHooksPath enables
// extensions.worktreeConfig on the bare repository and pins core.hookspath to
// its own absolute hooks directory in <bareDir>/config.worktree. Per-worktree
// scope wins over local scope, so the bare repository keeps resolving hooks
// from its own directory whatever is written to the shared config.
//
// With extensions.worktreeConfig on, Git requires core.bare to live in
// per-worktree scope. Left in the shared config, core.bare=true reaches the
// linked worktrees, where `git rebase` fails with "this operation must be run
// in a work tree" and CLIs such as gh cannot resolve the repository from the
// worktree. IsolateHooksPath moves it.
//
// The target is verified to be the bare repository itself before anything is
// written, so an invalid target is refused even when Git does not support
// `git config --worktree`. For a verified target without that support it
// returns nil and changes nothing.
//
// It is idempotent, and it moves core.bare for a repository where an earlier
// call enabled the extension but left core.bare in the shared config.
func IsolateHooksPath(ctx context.Context, bareDir string) error {
	_, err := EnsureHooksPathIsolation(ctx, bareDir)
	return err
}

// EnsureHooksPathIsolation is IsolateHooksPath that also reports whether the
// per-worktree configuration is in place. It reports false with a nil error
// when Git does not support `git config --worktree`.
func EnsureHooksPathIsolation(ctx context.Context, bareDir string) (bool, error) {
	verifiedDir, err := bareRepositoryIdentity(ctx, bareDir)
	if err != nil {
		return false, err
	}
	bareDir = verifiedDir
	if _, err := runGit(ctx, bareDir, "config", "--worktree", "--get", "core.hookspath"); err != nil {
		if isWorktreeConfigUnsupported(err) {
			return false, nil
		}
	}
	if _, err := runGit(ctx, bareDir, "config", "extensions.worktreeConfig", "true"); err != nil {
		return false, fmt.Errorf("enable worktree config: %w", err)
	}
	hooksDir, err := filepath.Abs(filepath.Join(bareDir, "hooks"))
	if err != nil {
		return false, fmt.Errorf("resolve hooks dir: %w", err)
	}
	if _, err := runGit(ctx, bareDir, "config", "--worktree", "core.hookspath", hooksDir); err != nil {
		if isWorktreeConfigUnsupported(err) {
			return false, nil
		}
		return false, fmt.Errorf("pin core.hookspath per-worktree: %w", err)
	}
	if err := relocateCoreBareToWorktreeScope(ctx, bareDir); err != nil {
		return false, err
	}
	return true, nil
}

// relocateCoreBareToWorktreeScope moves core.bare out of the shared local
// config into the bare repository's per-worktree config. Git requires this
// once extensions.worktreeConfig is on: otherwise core.bare=true reaches the
// linked worktrees and breaks rebase, merge and repository resolution there.
func relocateCoreBareToWorktreeScope(ctx context.Context, bareDir string) error {
	if _, err := runGit(ctx, bareDir, "config", "--worktree", "core.bare", "true"); err != nil {
		if isWorktreeConfigUnsupported(err) {
			return nil
		}
		return fmt.Errorf("pin core.bare per-worktree: %w", err)
	}
	if _, err := runGit(ctx, bareDir, "config", "--local", "--unset", "core.bare"); err != nil {
		if isConfigKeyMissing(err) {
			return nil
		}
		return fmt.Errorf("unset shared core.bare: %w", err)
	}
	return nil
}

// isConfigKeyMissing reports whether a `git config --unset` failure is the
// benign "key not set" case (exit 5), which makes the unset idempotent.
func isConfigKeyMissing(err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() == 5
}

func isWorktreeConfigUnsupported(err error) bool {
	if errors.Is(err, exec.ErrNotFound) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "unknown option") && strings.Contains(msg, "worktree")
}
