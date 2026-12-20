---
name: process-lifecycle
description: Use when changing subprocess execution, cancellation, process-tree cleanup, orphan reaping, Windows child hardening, or log rotation.
user-invocable: false
metadata:
  internal: true
---

# Process lifecycle

Owners: `internal/shellenv`, `internal/procreap`, `internal/winproc`, `internal/logstore`.

## Starting and stopping a subprocess

- Thread `context.Context` through long-running, subprocess, and networked work, and prefer `exec.CommandContext`.
- Configure every cancellable subprocess with `shellenv.ConfigureShellCommand`, because `exec.CommandContext` alone kills only the direct child and grandchildren such as test workers keep the working directory locked.
  On Unix it sets `Setpgid` and installs a `cmd.Cancel` that sends SIGTERM to the whole group, then SIGKILL from a separate goroutine when the group is still alive after `terminateGrace` (3s).
  On Windows it calls `winproc.Harden`, and `StartShellCommand` starts the child suspended, assigns it to a kill-on-close Job Object, and resumes it.
- `cmd.Cancel` fires only on cancellation, so a clean exit or an ordinary error reaps nothing, and leaked grandchildren pile up until the host runs out of memory.
  Use `shellenv.RunShellCommand`, `OutputShellCommand`, or `CombinedOutputShellCommand` for one-shot commands, because they call `TerminateShellCommandGroup` on every return path.
  When the caller reads the pipes itself, call `StartShellCommand` and defer `TerminateShellCommandGroup` right after a successful start.
- `TerminateShellCommandGroup` sends SIGTERM first and SIGKILL only after `terminateGrace`, so a worker pool can flush its output and remove its temporary state.
- `ConfigureShellCommand` sets `cmd.WaitDelay` to `defaultWaitDelay` (5s) unless the caller already set one, so a grandchild holding an inherited pipe cannot block `cmd.Wait` forever.
- `ConfigureCooperativeShellCommand` equals `ConfigureShellCommand` on Unix.
  On Windows its cancel path has a helper process send `CTRL_BREAK_EVENT` to the target, waits up to `windowsTerminateGrace` (3s), then falls back to the forced Job Object kill.
  The helper is the running binary itself (`os.Executable`), so it works only in a program whose `main` calls `shellenv.RunWindowsCooperativeCommandHelper` before any other argument handling, as `cmd/alamino/main.go` and `cmd/alamino-app/main.go` do.
  The helper needs a console its target shares.
  The command-line program always has one, but the app is built without a console and can only allocate one from Windows build 26100 on (`ensureWindowsCooperativeConsole`).
  On an older Windows the app's cancel would silently fall back to the forced kill, so a caller added to the app must start the command through `alamino.exe` instead.
- Regressions: `internal/shellenv/shell_command_unix_test.go` and `shell_command_windows_test.go`.

## Recipe commands

- `internal/setup` runs each command of a confirmed recipe through `ConfigureShellCommand` and `RunShellCommand`, under a context with its own time limit, so a timeout or Ctrl-C stops the whole tree.
- On Windows it sets `SysProcAttr.CmdLine` for `cmd.exe /d /s /c` before `ConfigureShellCommand`, which keeps the fields it finds; on Unix `ConfigureShellCommand` replaces `SysProcAttr`, so set nothing there before it.
- Regressions: `TestACommandThatRunsTooLongIsStopped` and `TestAStoppedCheckRunsNothingMore` in `internal/setup/setup_test.go`.

## Agent subprocesses

- Native agent adapters start their CLI through `startNativeAgentCommand` in `internal/agent/native_command.go`, which terminates the process group once the leader exits.
- For claude, codex, and pi, a result that was complete when the CLI exited cleanly stays usable when the `WaitDelay` backstop closes an inherited pipe (`closedByWaitDelay`, `waitKeepingResult`).
  Without a complete result the parse error is kept, and its text says whether a result event arrived.
- `internal/agent/claude.go` stops a claude process still open `claudeResultGrace` (10s) after its finished result, because background work holds print mode open.
- With `RunOpts.RequireCompletedChildren`, that claude turn fails, and any native agent whose group still has a live member `ownedChildrenSettleWindow` (2s) after a successful exit is refused.
- Regressions: `TestClaudeAgent_BackgroundWorkAfterResult` and `TestNativeAgents_*` in `internal/agent/reap_unix_test.go`.

## Sweep by working directory (`internal/procreap`)

- A descendant that calls `setsid(2)` or `setpgid(2)` leaves its process group, and after its parent exits no signal aimed at the group can reach it.
- `procreap.Sweep` matches a process by the directory its cwd resolves under, never by argv, because a path also appears in the argv of legitimate commands such as `git worktree remove`.
- It never signals pid 0 or 1, its own process, its ancestors, or its descendants (`protectedPIDs`), and it sends SIGKILL only after SIGTERM and `Options.Grace` (`DefaultGrace`, 3s).
  A descendant is a process the program runs now, such as a `git status` that reads a card's worktree for a view of its pull request while a turn of another card ends, and a leftover never is one, since init takes up a process whose parent ended (`TestSweepNeverSignalsWhatThisProgramRuns`).
  A test that stands in for a leftover starts it from a shell that ends at once (`stays` in `internal/core/cardend_test.go`).
- It spares a directory that `Options.RunActive` reports as active, and an unscoped sweep also requires `Options.MinAge` (`DefaultMinAge`, 10 minutes).
- Its reach is `Options.WorktreesRoot`, matched by the path shape `<root>/<repoID>/<runID>`, plus exactly the directories named in `Options.Worktrees`.
  That shape is the old layout: a folder of card worktrees one level deep does not match it, so a card's worktree must be named in `Options.Worktrees` until the sweep follows the new layout.
  `internal/roleturn` names it, with the turn's ID as the run, and `stopProcesses` in `internal/core/cardend.go` names the worktree of a card that ends, scoped to it.
- `SweepRunWorktree` and `SweepRunWorktrees` are scoped to named directories, so they apply no age floor and no active check.
- They return what they stopped and log nothing, and their caller says it where its owner reads it: a process's command line is outside text, so it never goes to the default logger, which the command-line program prints on its terminal.
- `pathPrefixes` compares both the cleaned path and `paths.Canonical`, because macOS reports `/private/var` for `/var` and the directory is often already deleted.
- Off Unix the process table is empty (`proc_other.go`), because Job Objects already contain the whole tree.

## Windows console windows (`internal/winproc`)

- A process without a console gives every console child a window of its own, so call `winproc.Harden(cmd)` on every child or a window flashes per spawn.
- `Harden` keeps existing creation flags, is idempotent, and does nothing off Windows.
- `shellenv.ConfigureShellCommand` already calls it, and a command built directly must call it itself, as `internal/git/git.go` does.
- The one exception is the cooperative helper's target, which uses `HideWindow` with `CREATE_NEW_PROCESS_GROUP` so it stays on the helper's console and can receive `CTRL_BREAK_EVENT`.

## Login-shell environment probe (`internal/shellenv/shellenv.go`)

- `defaultShellCommandOutput` runs the probe in its own session through `detachFromTerminal` (`Setsid`), because an interactive shell that inherits a terminal stops itself with SIGTTIN when it is not the foreground process group.
  Do not fold `Setsid` into `ConfigureShellCommand`, because `Setpgid` fails for a session leader.
- `probeLoginShell` adds `-i` only for bash and zsh (`SupportsInteractive`).
- `resolveUncached` retries only a missing shell binary (`shellBinaryMissing`), and only inside the caller's window.
- `ResolveWithShellRetry` caches only a successful probe, never the degraded fallback.

## What `agent` and `shellenv` log

- `internal/agent` and `internal/shellenv` log through their own logger (`logger.go`), which discards until a program gives one with `SetLogger`, and never through `slog`'s default logger.
  The app gives them its log, and the command-line program gives them none, so nothing they say reaches a terminal unprinted.
- What a managed agent server prints goes to `SetManagedServerOutput`, which discards by default.
- Regression: `TestNoPackageTheCLIReachesLogsToTheDefaultLogger` in `cmd/alamino` fails on a call of the default logger in any package the command-line program reaches.

## Log rotation (`internal/logstore`)

- `RotatingWriter.rotateLocked` copies the current file into the backup chain and truncates it in place with `os.Truncate(path, 0)`, so a subprocess that still holds a descriptor for the path keeps writing to the live file (`TestRotationKeepsCurrentInodeForHeldDescriptors`).
- A log and the folder it is in are readable by their owner only (`fileMode`, `dirMode`), and opening a log that was readable by others narrows it (`TestOpenNarrowsALogThatWasReadableByOthers`).
- Backups are moved and removed with `atomicfile.Rename` and `atomicfile.Remove`, which on Windows try again for a few seconds while another handle (a person's editor, a reader of the log) holds the file, as Windows refuses to move or remove an open file.
- `clone.RemoveWorktree` removes a working tree with `atomicfile.RemoveAll`, which on Windows tries again the same way, since a process stopped in the tree (a measurement whose opening was stopped, a card's turn) can hold a file of it for a moment after it was killed.
  Regression: `TestAFolderIsRemovedWhileAFileInItIsRead`, which fails on Windows without it.
- `ProgramLogPolicy` is the one policy: the app's log and the command-line program's log rotate the same way.

## Not wired today

- No production code calls `ConfigureCooperativeShellCommand`, or `shellenv.Resolve` and `shellenv.ApplyToProcess`, so do not assume a probed environment is in effect.
- The callers of `procreap` are `internal/roleturn`, which sweeps a turn's worktree with `SweepRunWorktree` when its agent returns, and `stopProcesses` in `internal/core/cardend.go`, which sweeps the worktree of a card that ends (a merge, a drop, a pull request closed on GitHub, a stopped program's turn ended by a drop) and of each card that ended the sweep of the cards finds, at the start of the run of the cards and at an interval (the `card-end` skill).
  Each is scoped to the named worktrees, and no unscoped sweep, `WorktreesRoot` or `RunActive` is in effect.
