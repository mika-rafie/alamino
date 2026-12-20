---
name: tasks
description: Use when changing tasks, the backlog, the board, the status of a task and its controls, or the alamino task and alamino status commands.
user-invocable: false
metadata:
  internal: true
---

# Tasks and their status

A task is something a person means to do in a project.
It is open until a person closes it, as done or as dropped.

## Owners

- `internal/status`: `Of`, the one function that derives where a task stands from its `Facts`: its state, its lane of the board, and every control, enabled or disabled with a reason.
  `Lanes` is the lanes of the board, in order.
- `internal/core/task.go`: `AddTask`, `Task`, `Tasks`, `MarkTaskDone`, `DropTask`, `Board`, and `ProjectAt`, which finds the project of a folder.
  `viewTask` gives every task its status from `factsOf`.
- `internal/core/card.go`: `StartTask`, `AnswerTask` and `RetryTask`, the facts of a task (`factsOf`, `startFacts`, `taskFacts`) and its `Card`.
  `allowed` and `allowedBy` are the guard every action goes through.
  The `cards` skill owns how a started task runs.
- `internal/core/text.go`: `checkedLine` and `checkedBlock`, the checks of what a person types.
- A task made from an item of a plan carries where it came from (`Task.From`).
  The `plans` skill owns that.
- A band of the board also carries the work agents did in the project outside the app (`ProjectBoard.Captured`).
  The `sessions` skill owns that.
- `internal/db/task.go`: the `task` table, `CloseTask` and `DeleteProjectWithoutOpenTasks`.
- `internal/cli/task.go` and `internal/cli/status.go`: the commands, which print what the core returns.
- `frontend/src/Board.tsx`: the board in the window, from `Board` of `internal/bridge`, which is what `alamino status --json` prints.
  `taskCommands` in `internal/cli/task.go` says which command does each action, under `alamino task` or `alamino card`.
- `frontend/src/Backlog.tsx` (the form that adds a task, and the list of `alamino task list`), `frontend/src/TaskPanel.tsx` (one task, as `alamino task show` prints it) and `frontend/src/TaskControls.tsx` (the controls of a task, on its card and in its panel).
  `calls` in `TaskControls.tsx` is the window's `taskCommands`: the call that does each action.

## Invariants

- A task is started once, only when its project was surveyed, its default branch is known, its recipe is confirmed and the program carries the pack asked for (`StartFacts`).
  A started task cannot be closed yet, since its worktree and the turns of its roles would be left with no owner.
  Answer is enabled only while a role waits for an answer, and Retry only while a step failed.
  Regression: `TestATaskStartsOnceWithWhatAStartNeeds`, `TestAStartedTaskIsAnsweredAndRetriedOnlyWhenItWaitsForIt`, `TestAStartedTaskCannotBeClosed`.
- A status is never stored.
  The table holds the facts (`closed_at`, `closed_as`), and `status.Of` works out the rest each time it is asked.
- `status.Of` is the only place that decides a state, a lane, or whether something can be done.
  `core.Board` puts a task in the lane its status names and counts the older done tasks in the lane the status gives a done task, without naming a lane itself.
  Regression: `TestATaskOfTheBoardIsInTheLaneItsStatusNames`.
- Every status lists every control in the same order.
  A control is enabled, or disabled with a reason that is a sentence a person can read on its own.
  Regression: `TestEveryStatusListsEveryControlInTheSameOrder`, `TestAControlIsEnabledOrSaysWhyItIsNot`.
- The core does exactly what the status enables.
  An action whose control is disabled is refused with a `*core.Refusal` that carries that control, so the reason printed is the reason shown.
  Regression: `TestTheCoreDoesExactlyWhatTheStatusEnables`, which also fails when an action is added to `internal/status` and not asked about there.
- Closing is one conditional statement (`WHERE closed_as = ''`), because the window and the command are two programs on one database.
  Of two that close the same task at the same moment, exactly one succeeds.
  Regression: `TestOfTwoProgramsClosingATaskOneSucceeds`.
- The words the database accepts as a closing (the `CHECK` of `closed_as`) and the ones `internal/status` reads are written in two places.
  Regression: `TestEveryClosingIsStoredAndReadBackAsItself`.
- The number of a task is never used twice (`AUTOINCREMENT`), because a person types it to close a task.
- A task is kept as typed.
  The title is trimmed and is one line.
  The body keeps its lines, with line feeds whatever system it was typed on, and loses only the empty lines before it and the space after it.
  A text that is not valid UTF-8, holds a NUL or is too long is refused, and nothing is stored.
- The command prints a title through `printable` and a body through `printableLines`, which keeps the lines and the tabs.
  As JSON the text comes back exactly as typed.
  Regression: `TestTheTextOfATaskIsPrintedAsTypedAndDoesNothing`.
- `ProjectAt` only reads the folder: the top of its main working tree, compared with the checkouts of the registered projects as files (`os.SameFile`), so a worktree, a symbolic link or another spelling of the path finds the same project.
  A command outside every registered checkout does not guess a project.
- The window draws every control of a status, on a card and in the panel, and a disabled one is drawn with `aria-disabled`: pressing it shows its reason and sends nothing.
  Regression: the tests of `TaskControls` in `Board.test.tsx` and `TaskPanel.test.tsx`.
- What the window loops over is never null: a lane with no task has an empty list, and a task that is open has a `closedAt` of null.
  Regression: `TestTheBoardIsWrittenAsJSONTheWindowCanLoopOver`, which pins the whole shape.

## Adding an action

1. Add the `Action` and its label to `actions` in `internal/status/status.go`, and say in `Of` when it is enabled and why it is not.
2. Add the function that does it to `internal/core`, and make it call `allowed` first.
3. Add it to `acts` in `TestTheCoreDoesExactlyWhatTheStatusEnables`.
4. Add its command to `taskCommands` in `internal/cli/task.go`, or leave it out when it is done in the app only: `task show` then says "in the app".
   `TestEveryActionOnATaskIsACommand` checks the command exists.
5. Add its method to `internal/bridge` and its call to `calls` in `frontend/src/TaskControls.tsx`, or the window says it cannot do it yet when the control is pressed.
