---
name: git-helpers
description: Use when changing how git is invoked, bare repository handling, or the push helpers in internal/git.
user-invocable: false
metadata:
  internal: true
---

# Git helpers

Owner: `internal/git/git.go`.

- Run git through `git.Run`, `RunRaw`, `RunWithEnv`, `RunWithInput`, or `RunWithEnvAndInput`, and never rely on `cmd.Dir` or `-C` discovery for a bare repository.
  These helpers detect a bare git directory with `isBareGitDir` (a `HEAD` file and an `objects` directory, with no `.git` entry) and prepend `--git-dir=<dir>`.
  Agent harnesses and hardened CI inject `safe.bareRepository=explicit`, which forbids discovering a bare repository from the working directory.
  Regressions: `TestRunOnBareRepoUnderSafeBareRepositoryExplicit`, `TestWorktreeAddRemoveOnBareRepoUnderSafeBareRepositoryExplicit`.
- `git.RunBare` always passes `--git-dir=<bareDir>` and never falls back to cwd discovery, so a malformed directory cannot discover or change an ancestor repository.
- `runInDirWithEnvAndInputRaw` starts git for all of these helpers, and it calls `winproc.Harden`, `shellenv.ConfigureShellCommand`, and `shellenv.OutputShellCommand`.
  It captures stderr itself, because `OutputShellCommand` captures stdout only and the error text would otherwise be empty.
- The error it returns passes the git arguments and stderr through `safeurl.RedactText`, so a URL with credentials cannot reach an error message.
  Reuse `internal/safeurl` for a new redaction site instead of adding a helper local to `internal/git`.
- `pushSourceWithOptions` passes `--force-with-lease=<ref>:<expectedSHA>` when `expectedSHA` is set and a bare `--force-with-lease` when it is empty.
  Nothing in `internal/git` refuses the unanchored form, so a caller that needs an anchored lease must pass the expected SHA.
