---
name: cards
description: Use when changing how a started task runs: starting a card, making its worktree ready with the recipe, the loop that runs the turns of its roles, what follows a turn, the role_turn and card_setup tables, answers and retries, the cap and wall time of turns, restart recovery, which program runs the cards, or the alamino task start and alamino card commands.
user-invocable: false
metadata:
  internal: true
---

# Running a card down its pack

A started task has a card (the `handoff` skill).
The run of the cards makes the card's worktree ready with the confirmed recipe, then runs the roles of its pack one turn at a time, until the card went down the whole pack, a role waits for the person, or a step failed.
It stops at `handoff.Facts.FullyRun`: opening the pull request is not part of it, though Open and Approve wait while a turn of the card is recorded as going on or the card waits to run (`cardRead.running`).
A send back, or an update from base that conflicts, gives the card an item again (the `handoff` skill), and the run takes it up as any other at its next look; the turn tells the role which it is and gives the comment as data (`promptOf`, with `handoff.Facts.Base` for the base).

## Owners

- `internal/core/card.go`: `StartTask`, `AnswerTask`, `RetryTask`, `Starting` and `StartNotice` (what starting a task exposes, printed by `alamino task start` and shown by the window's start form), the facts a task's status is derived from (`runFacts` gives `status.RunFacts` from `stepOf`), the `Card` view (worktree, runner, preparation, turn), and `TurnsOfTask` with its sums per role in the order of the pack.
  What failed, what waits on the person and whether the card is fully run are the status's, never the `Card`'s.
- `internal/core/cardstep.go`: `stepOf`, the one function that decides what a card is at and what runs next, from its records.
- `internal/core/engine.go`: `RunCards`, `StartCards`, `CardOptions`, `ErrCardsRunElsewhere`, `cardsRunBy` and the loop.
- `internal/core/prepare.go`: `prepareCard`, the preparation of a worktree, and `exclude`, what the clone ignores.
- `internal/core/turn.go`: `runTurn` and `promptOf`, one turn and the text it sends.
- `internal/db/turn.go` and step 10 of `internal/db/migrate.go`: the tables `role_turn` (one row per call of a role's agent) and `card_setup` (the last preparation of a card's worktree).
  The end of a card reads them through `cardRunning` and `roleRuns` in `internal/core/pullrequest.go` (the `card-end` skill).
- `internal/cli/card.go`: `alamino card run|turns|answer|retry`, and `alamino task start` in `internal/cli/task.go`.
- `internal/bridge/card.go`: `Starting`, `StartTask`, `AnswerTask` and `RetryTask` for the window, which pass on what the core returns; `useTaskCalls` in `frontend/src/TaskControls.tsx` and the forms of `frontend/src/TaskForms.tsx` draw them (the `desktop-window` skill).
- `cmd/alamino-app/main.go`: `startCards`, which runs the cards once the app is the only one running, with the `alamino` program beside it.
- `cmd/fixturealamino`: the command with the fixture packs, which the tests give the helper commands of a fixture card.

## Invariants

- What follows a turn is read from what the role recorded with its helper commands, never from what its agent said.
  A role that handed off or completed is done, and the next role runs; a challenged handoff resumes it for the audit; a question waits for the answer; a role that did none of these is resumed to finish; a stopped run is resumed.
  The automatic resumes in a row and their bound `maxAutomatic` are facts of the status (`status.RunFacts.Resumes`), and the status says the role failed once the bound is reached (`RunFacts.Failure`); the loop runs no turn the status says failed, and `cardRead.running` does not count one as waiting to run.
  A failed or timed-out turn waits for Retry, which starts a new run on the same item.
  Regression: `TestATwoPackCardGoesDownItsRolesAndIsFullyRun`, `TestAChangedCandidateIsChallengedAgainAndAFixturePackRuns`, `TestATurnPastItsWallTimeFailsAndIsRetried`, `TestARoleResumedUpToTheBoundFailsAndIsRetried`, `TestARoleResumedAsOftenAsTheBoundAllowsFailed`.
- A turn is recorded before anything else, queued, and ended once with how the runner ended it.
  Nothing an agent said is stored: a row holds the role, the item, the step, the agent, the session, the moments, the kind, the runner's reason, the tokens and the wall time.
  The live log of the turn is where the agent printed.
- The item of a turn is given with `Receive` before the agent runs, so the role's own ready_for_next.sh gives the same one.
- A preparation copies the recipe's files, owner-only and excluded in the clone under the lock of `paths.ExcludeLock`, since the cards of a project are prepared side by side, and runs its installs with `internal/setup`, whose output goes to `logs/card-<id>-setup.log`.
  A failed preparation is a step that failed, with a reason and Retry, and no role runs before one passed.
  Regression: `TestAFailedPreparationWaitsForARetryAndIsRunAgain`.
- One program runs the cards of a home at a time, by the lock of `paths.EngineLock`.
  The app waits for it, and `alamino card run` is refused with `ErrCardsRunElsewhere`.
  `paths.EngineRunning` is the lock another program looks at, and `Card.Runner` says here, elsewhere or nowhere.
  The loop reads the cards at every `cardCheck`, so a card started, answered or retried in the other program is taken up.
  It looks at the preparation of a card first (`nextStep`): a card is recorded before its branch is made, and only a prepared card's handoff records are read, each with a reader of its own.
  Regression: `TestOneProgramRunsTheCardsAndTakesUpACardTheOtherStarted`.
- A turn left going on by a program that stopped ends as stopped when the cards run again, and is resumed on the same item, which is done once.
  `Core.Close` stops the run and waits for it, and the runner sweeps the worktree, so no process is left.
  A program that was killed stops nothing, and its agent works on in the worktree: `RunCards` stops the processes in the worktree of every card with a turn or a preparation recorded going on (`stopWhatWasLeft`, `db.CardsGoingOn`) before it ends them, and tells `CardOptions.Problem` of a worktree it could not look at, and the run goes on.
  The guarantee is the step's: a turn that follows one that did not end as `ended` (stopped, failed, timed out, or left going on) stops what stands in the worktree before anything runs there (`cardStep.clear`), and so does a preparation that runs again.
  When the processes cannot be looked at, the step fails with `notCleared` as its reason and waits for a Retry, which tries again, while the other cards run: two agents, or an agent and an install, never work in one worktree.
  On a system where `ps` cannot run, that holds every such card, as a drop there fails too.
  The stop matches by working directory, so a person's own shell or editor in the worktree goes too, at each of those moments and at the end of each turn; the README says so in its Security notes.
  Regression: `TestARunStoppedMidTurnIsResumedAndItsItemDoneOnce`, `TestATurnAKilledProgramLeftRunsAgainOnlyOnceWhatItStartedIsStopped`, `TestACardWhoseWorktreeCannotBeClearedWaitsAndTheOthersRun`, `TestAPreparationThatRunsAgainDoesNotStartWhenItsWorktreeCannotBeCleared` (the `stopping` hook stands in for a stop that fails).
- A card whose task is closed runs nothing: the database records no turn and no preparation for it, and a turn or a preparation that finds it closed ends without one.
  A card that ends between the read of the list of the cards and the read of the card, whose branch can then be gone, is passed over with no problem told (`tellUnlessEnded`).
  Regression: `TestACardThatEndsWhileTheRunReadsItIsPassedOverQuietly`, which ends the card from the `reading` hook.
  Before the first turn, and at `CardOptions.SweepEvery`, the run sweeps the cards that ended, and at `CardOptions.ReviewEvery` it asks GitHub how the pull requests of the cards in review stand; `StartCards` sets both, and `alamino card run` sets them with `--watch` only (the `card-end` skill).
  A turn waiting for a slot reads as queued only while a program runs the cards: one left by a program that stopped runs nowhere, as a turn left going on does.
- An answer resumes the session of an agent that resumes, and is a new run with the question and the answer for one that cannot.
  Regression: `TestAnAnswerResumesTheSessionOfAnAgentThatResumes`.
- A turn beyond the cap waits, recorded as queued with the runner's reason, a sentence the status shows as the note of the card's step.
  Regression: `TestATurnBeyondTheCapIsQueuedWithItsReason`.
- Both programs start a card the same way: the pack defaults to `DefaultPack`, and the person is shown `StartNotice` before the card starts, by `alamino task start`, which prints it before it starts the task (on the standard error with `--json`) and not for a start the status disables, and by the window's start form, which reads it from `Starting` and sends nothing while Start is disabled.
  An answer and a retry from the window go through the same core calls, and the window refuses nothing itself: a disabled control sends nothing, and the core refuses what the status disables.
  Regression: `TestTheWindowStartsAnswersAndRetriesATaskAsTheCommandDoes`, `TestATaskIsStartedAndItsCardRunDownThePack`, `TestATaskStartedForJSONIsToldTheNoticeOnTheStandardError`.
- No program names a role: the roles and their order come from the pack (`TestNoProgramNamesARoleOfAPack`).
- The person's checkout is only read, as everywhere: the worktree is under the home, and the copies come from the checkout by their exact paths.

## Known limits

- On Windows the helper commands of a role are `#!/bin/sh` scripts (`handoff.WriteShims`), which run only in a shell that reads them, Git for Windows' sh, as the README says.
  An agent whose shell on Windows is PowerShell, as codex and copilot use, cannot run them, so a role on one of those agents cannot hand on its work there.
  The packs the programs carry all leave the agent to the app, which gives them claude, whose shell on Windows is Git Bash.
  Nothing checks it yet, so a pack that names such an agent would fail at its first handoff on Windows.
