---
name: redaction
description: Use when changing home path redaction or URL credential redaction.
user-invocable: false
metadata:
  internal: true
---

# Redaction

Owners: `internal/safepath` (filesystem paths), `internal/safeurl` (URL credentials).

## Paths (`internal/safepath`)

- `safepath.RedactText` is the one owner of home directory redaction.
  It rewrites the process's own home directory, then `/home/<user>`, `/Users/<user>`, `C:\Users\<user>`, and their `file://` spellings, to `~` (`Placeholder`), unconditionally and for every occurrence.
  Add a new path shape there instead of scrubbing paths at a call site.
- `~` is never longer than what it replaces, so redaction can only shrink a length-capped text (`TestRedactText_NeverGrowsTheText`).
- `usableHomeCandidate` and `trimAbsoluteRoot` must stay free of `filepath.IsAbs`, `filepath.VolumeName`, and any reliance on the separator handling of `filepath.Clean`.
  Those answer for the build platform, and on Windows `IsAbs` rejects the POSIX-rooted `HOME` that Git Bash, MSYS2, and Cygwin set, which silently disables redaction instead of failing.
  Regressions: `TestUsableHomeCandidate_AcceptsBothPlatformSpellings`, `TestHomeCandidates_AreSeparatorSpellingIndependent`.
- Call `safepath.RedactWorktrees` before `safepath.RedactText`, because once the home prefix is `~` its roots no longer match.
  It rewrites matching paths to `{run-worktree}` and `{worktrees}`, and it assumes the layout `<root>/<repo-id>/<run-id>`.
- `internal/scm/github` passes what gh prints on its standard error through `safepath.RedactText` and then `safeurl.RedactText` before an error quotes it (`redact`).

## URLs (`internal/safeurl`)

- `safeurl.Redact` replaces the userinfo of a URL with `redacted` and leaves a value without credentials unchanged.
- `safeurl.RedactText` applies that to every `http` and `https` URL in a text.
- `runInDirWithEnvAndInputRaw` in `internal/git/git.go` passes git error text through `safeurl.RedactText`, and `internal/scm/github` passes gh's.
- Reuse `internal/safeurl` for a new redaction site instead of adding a local helper.
