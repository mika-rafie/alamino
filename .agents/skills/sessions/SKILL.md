---
name: sessions
description: Use when changing how the sessions a person ran with an agent are found, matched to a project, stored, or shown, the readers of internal/agentsession, or the alamino session commands.
user-invocable: false
metadata:
  internal: true
---

# Captured agent work

A person runs agents outside the app: Claude Code, Codex, Copilot.
Each agent keeps a file of every session.
A capture reads from those files where a session ran and when, keeps the sessions that worked in a registered project, and stores one stretch of work per project and branch.
The board shows that work branch by branch.

## Owners

- `internal/agentsession`: a `Reader` per agent (`claude.go`, `codex.go`, `copilot.go`), listed in `Readers`.
  A reader returns a `Session` for each session its agent kept since `Options.Since`: the agent, the name the agent gives the session, the path of its file, and the `Place`s it worked in, each a folder, a branch and two moments.
  `Recent` asks every reader and returns the problems of the ones that failed next to what the others found.
  The package opens files and runs nothing: no git, no agent.
- `internal/core/session.go`: `CaptureSessions`, `Sessions`, and `capturedWork`, which fills `ProjectBoard.Captured`.
  `whereabouts` decides which project a folder belongs to, for every agent alike, and `stretches` turns a session into the rows that are stored.
- `internal/db/session.go`: the `session` table, `StoreSessions`, `Sessions` and `SessionWork`.
- `internal/cli/session.go`: `alamino session capture`, `alamino session list`, and `printCaptured`, the part of `alamino status` under the tasks of a project.
- `internal/bridge`: `CaptureSessions` and `Sessions`, which the window calls as the two commands do.
  `frontend/src/capture.ts` (`useCapture`) looks at the sessions when the window opens, then `captureEvery` after each look ends, and when asked, and `frontend/src/Sessions.tsx` is the sessions screen.

## Invariants

- What was said in a session is never returned, stored or printed.
  `Session` and `Place` have no field that could hold it, and `TestASessionHasNoFieldForWhatWasSaid` names every field, so adding one is a decision somebody reads.
  Every fixture holds the `said` marker where the agent keeps what was said, and the tests look for it in what a reader returns (`silent`), in what the core returns, and in every file of the home after a capture (`TestNothingOfWhatWasSaidInASessionIsStoredOrReturned`).
  A reader decodes the fields it needs and no other: never unmarshal a record into a map.
- The files of an agent are only read, and so is every folder a session worked in.
  The index of Codex is opened read-only (`readOnlyAddress`).
- A session found twice is stored once.
  A row is a project, an agent, the name of the session and a branch, and `StoreSessions` brings a row it finds up to date.
  Regression: `TestSessionsAreCapturedOnceHoweverOftenTheAgentsAreLookedAt`, `TestASessionFoundTwiceIsStoredOnce`.
- A folder belongs to a project when it is the checkout or below it, a working tree of it elsewhere, or another clone of the same repository.
  The first is answered from the folders above the folder with no git command, so it still holds for a folder that was deleted since.
  The other two ask git, in that folder, for the top of its repository and its origin, which takes no lock.
  Regression: `TestAWorktreeAndAnotherCloneOfARepositoryBelongToItsProject`, which also compares every file of the checkout before and after.
- A folder under the app's home belongs to no project.
  What runs there is the app's own work, which is not captured as work done outside it.
  Regression: `TestWhatRunsUnderTheHomeOfTheAppIsNotCaptured`.
- An agent names the branch of the place a session was started in, in every record, wherever the session went.
  So the branch is kept for the project of that place only, and a session that came from elsewhere is stored for the project with no branch.
  Regression: `TestTheBranchOfAnotherPlaceIsNotTakenForTheBranchOfAProject`.
- A session file is written by another program.
  A name in it that is too long, is not valid text or holds a control character is not kept (`kept`): a session with such a name is dropped, a place with such a folder is passed over, and such a branch or file path is stored as empty.
  The command prints what is kept through `printable`.
  Regression: `TestWhatASessionFileClaimsIsNotBelievedBlindly`, `TestWhatASessionFileNamesIsPrintedAsTextAndDoesNothing`.
- An agent whose files cannot be read is a problem of the capture and not an error, so the sessions of the others are still stored.
  The command prints what it could and then fails.
  Regression: `TestAnAgentThatCannotBeReadIsAProblemAndTheOthersStillCount`.
- A line of a session file longer than `maxLine` is passed over, and Codex is asked for `maxCodexSessions` at most, so one runaway file cannot take the memory of the program.
- The core reads the clock.
  A caller says how far back to look, as a length of time, and zero means `SessionWindow`.
- The window and the command look back as far, `SessionWindow`, and list as many, `SessionsListed`.
- A look stores each time, so the window never looks because the data changed, or each look would start the next.
- Captured work has no status and no control.
  It is shown, and nothing can be done with it yet.
- What the window loops over is never null: a project no agent worked in has an empty list.
- No test reads the sessions of whoever runs it: see the `testing-conventions` skill.

## Adding an agent

`CONTRIBUTING.md` has the steps under "Adding an agent whose sessions are captured".
