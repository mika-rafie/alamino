---
name: roleturn
description: Use when changing how one turn of a role runs (internal/roleturn), its agent and the default agent, its live log, its session resume and the new run in the place of one, its maximum wall time, the cap on turns at one time and its queue, or the cleanup of its processes.
user-invocable: false
metadata:
  internal: true
---

# Role turns

A role is a headless agent run per inbound item, resumed in the same session for the audit step and for the answer to a question.
`internal/roleturn` runs one such turn through the adapters of `internal/agent`, in a card's worktree under the home.
The run of the cards in `internal/core` calls it, one runner per program, with the prompt `internal/roleprompt` assembles and the folders of the helper commands and the quality tools' commands first on the PATH (the `cards` skill).

## Owners

- `internal/roleturn/agent.go`: `Agent` (the role's agent, model, effort, extra arguments and provider), `ForRole`, which resolves `pack.DefaultAgent` to the app's default and refuses a provider on any agent but claude, `ProviderSettings`, `Resumes`, `Agents` and `Program`.
- `internal/roleturn/runner.go`: `Config`, `New`, `Runner` with its cap (`DefaultMaxRunning`, `SetMaxRunning`), its queue and `Turns`, the turns going on, held in memory only.
- `internal/roleturn/turn.go`: `Request`, `Resume`, `Outcome`, `Kind` and `Runner.Run`.
- `internal/roleturn/log.go`: the live log of a turn.
- `internal/paths`: `TurnLog` (`logs/turns/<id>.log`).

## A turn

- `Run` refuses a request it cannot run with an error and starts nothing: an ID that cannot name a file, a worktree that is not under `CardsDir`, no folder for the `PATH`, or one that is not an absolute folder, an empty prompt, a resume with no prompt for a new run, an agent alamino does not know or `default`, a provider on an agent but claude, a model or effort the agent cannot express, and a variable of the request named `PATH`.
  Regression: `TestAWrongRequestIsRefusedAndRunsNothing`.
- A turn the person can fix ends `Failed` with a reason and starts no agent: a program that is not found, and a provider whose `.claude/providers/NAME.json` is not in the worktree.
  A provider's file reaches claude as `--settings <file>`, after the pack's arguments.
  Regression: `TestAProviderNeedsItsSettingsFileInTheWorktree`, `TestAnAgentThatCannotStartFails`.
- The agent's environment is set through `agent.Options.Environment`, which reaches every adapter's subprocess: `PATH` with the request's `PathDirs` first, in their order, and the request's own variables.
  Regression: `TestTheFoldersOfTheRequestAreFirstOnThePathAndTheVariablesReachTheAgent`.
- The prompt goes to the adapter as it is, which sends it on standard input or as an argument, never through a shell.
  The runner adds no text of its own to it: the framing and `agent.WorktreeSteering` are the caller's to put in.
- The project's own instruction files are loaded (`DisableProjectSettings` is off), because a role works on the project as its own agents do.

## How a turn ends

- `Ended`, `Failed`, `TimedOut` or `Stopped`, and `Kind.IsFailure` is true for the two failures.
- The runner does not tell whether a role asked the person a question.
  A role asks through the helper command its role file names (`pack_dashboard_request.sh clarify`), which the handoff engine records, and the caller reads whether a turn asked from those records once `Run` returns.
  The answer comes back as a `Resume`, with `FreshPrompt` for an agent that cannot resume.
- `Reason` is a sentence of the runner's.
  The error of an agent can quote what it printed, so it goes to the log only, and `Outcome` holds nothing the agent said.
- `Tokens` is what the call spent and `SessionTokens` what the session spent so far: for an agent that counts the whole session (`Result.SessionUsageCumulative`, codex) the call is the difference from `Resume.SessionTokens`.
  Regression: `TestTheTokensOfAResumedCallAreItsOwn`.
- `WallTime` is how long the agent ran, and `Queued` how long the turn waited for a slot.

## Sessions

- A new turn of an agent that resumes asks for a new session (`SessionRef` with no ID), so pi does not run with `--no-session`.
- `Resume` with a session continues it for an agent that resumes, with `Request.Prompt`.
  For an agent that cannot (`Resumes` is false: copilot, opencode, rovodev and every ACP target), or with no session known, the call is a new run with `Resume.FreshPrompt`, and `Outcome.Fresh` says so.
  Regression: `TestAResumeContinuesTheSessionOfAnAgentThatCan`, `TestAResumeStartsANewRunForAnAgentThatCannot`, `TestAResumeWithNoSessionStartsANewSession`.
- A resume that fails is a failure and is not retried as a new run, because the agent may have worked in the session before it failed.
  A retry passes a `Resume` with no session to start over.
- `Resumes` asks the adapter (`agent.SupportsSessionResume`), so the settings and the runner cannot disagree with it.
  Regression: `TestResumesSaysWhatTheAdaptersSay`.

## Limits and ends

- A turn's agent runs under a context that ends at its maximum wall time (`Request.MaxWallTime`, `DefaultMaxWallTime` when not set) with the cause `errWallTime`, so a timeout is told apart from a stop by the caller.
  The queue does not count against it.
  Regression: `TestATurnPastItsWallTimeIsStoppedAndFailed`.
- A runner never runs more turns at one time than its cap.
  A turn beyond it waits in order, queued with a reason that says the cap and how many wait before it, told through `Request.OnState` and `Turns`.
  A queued turn whose context ends is `Stopped` and starts no agent, and a raised cap starts the turns that wait at once.
  Regression: `TestATurnBeyondTheCapWaitsWithItsReason`, `TestARaisedCapStartsAQueuedTurn`, `TestATurnStoppedBeforeItIsRunStartsNoAgent`.
- Two turns of one ID, or in one worktree, never go on at once.
  Regression: `TestTwoTurnsInOneWorktreeAreRefused`.
- When the agent returns, `procreap.SweepRunWorktree` stops every process that still stands in the worktree, which reaches one that left the agent's process group.
  It matches by working directory, so it also stops a person's own shell or editor standing in the worktree, as the README says; only what this program runs is spared (the `process-lifecycle` skill).
  Limiting it to what the turn started would need a mark the process carries, such as a variable in its environment read back with `ps -E` or `/proc/<pid>/environ`, which a process can drop and which is not read the same way on every system, so the folder stays the match.
  On Windows the agent's job object already took the whole tree.
  Each process it stopped, and a sweep that failed, is said in the live log of the turn, never in the default logger.
  The slot is given back only after the sweep, and nothing else of the program may run in the worktree until `Run` returns.
  Regression: `TestStoppingATurnLeavesNoProcess`, `TestATurnThatEndsLeavesNoProcess`, which fail without the sweep.
  `TestAProcessATurnLeftIsSaidInTheLogOfTheTurnAndNowhereElse` keeps the default logger empty.

## The live log

- One file per turn ID, under `logs/turns/`, readable by its owner only (`logstore`, 8 MiB and one older file).
  A second call of the same ID writes on after the first.
- It holds what the adapter passes to `OnChunk`, which is the agent's prose, between lines of the runner's own that start with `[alamino]`: what the call runs, the start and exit of the agent's process, the processes the sweep stopped, and how the call ended.
- The activity of the agent is not written, and sets `Turn.LastActivity`, which tells an agent at work from one that hangs.

## Tests

- The tests build `cmd/fakeagent` once in `TestMain` and copy it as `claude` and `copilot`, given to the runner through `Config.Programs`, so no test changes its own `PATH` and they run in parallel.
- The fake is driven through `Request.Env` (`FAKEAGENT_SCENARIO`, `FAKEAGENT_LOG`), and its log gives each call's arguments, prompt, folder and `PATH`.
