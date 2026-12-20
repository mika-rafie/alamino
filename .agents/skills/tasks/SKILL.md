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
  `Lanes` is the lanes of the board of a project, in order, from its open cards: the backlog, the roles of each of their packs, once each and by the names of the packs, and done.
- `internal/status/card.go`: what `Of` adds for a started task, from its `CardFacts`: the state, the lane of the role that has the card (`RoleLane`, of a pack and a role), the line of steps (`Steps`) and what waits on the person (`Waits`).
- `internal/core/card.go`: `cardFacts` reads the facts of a card from the handoff engine in one reading, `started` reads them for every open card, and `attention` collects the `Board.Attention` list from every project.
- `internal/core/task.go`: `AddTask`, `Task`, `Tasks`, `MarkTaskDone`, `DropTask`, `Board`, and `ProjectAt`, which finds the project of a folder.
  `viewTask` gives every task its status from `factsOf`.
- `internal/core/card.go`: `StartTask`, `AnswerTask` and `RetryTask`, the facts of a task (`factsOf`, `startFacts`, and `cardReader.facts` for its card) and its `Card`.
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
- `internal/cli/card.go`: the lines of steps, the marks of a step and the list of what waits, for `alamino status` and `alamino task show`.
- `frontend/src/Steps.tsx` (the line of steps on the board and in the panel, and what waits) and `frontend/src/Attention.tsx` (what waits on the person, at the top of the board).
- `frontend/src/Backlog.tsx` (the form that adds a task, and the list of `alamino task list`), `frontend/src/TaskPanel.tsx` (one task, as `alamino task show` prints it) and `frontend/src/TaskControls.tsx` (the controls of a task, on its card and in its panel).
  `calls` in `TaskControls.tsx` is the window's `taskCommands`: the call that does each action.

## Invariants

- A task is started once, only when its project was surveyed, its default branch is known, its recipe is confirmed and the program carries the pack asked for (`StartFacts`).
  A task with a card is closed by the end of its card (the `card-end` skill): Drop ends it, and Done never does, since the merge of its pull request closes it as done.
  `closingHolds` in `internal/status/card.go` is the one ordered list of why Drop waits, and a new reason is an entry of it, never a check elsewhere.
  Answer is enabled only while a role waits for an answer, and Retry only while a step failed.
  Regression: `TestATaskStartsOnceWithWhatAStartNeeds`, `TestAStartedTaskIsAnsweredAndRetriedOnlyWhenItWaitsForIt`, `TestAStartedTaskIsDroppedWhenNothingHoldsItAndDoneOnlyByAMerge`.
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

## Cards: the status of a started task

A task is started when it has a card, which goes down the roles of a pack.
`StartTask` makes one (`alamino task start`), and the run of the cards takes it down its pack (the `cards` skill).

- The facts are plain values that default to nothing.
  `CardFacts.Run` (`RunFacts`: a turn running here or elsewhere, why the next turn waits for a slot, the last failed turn and why, why the worktree could not be prepared) is set by `cardReader.facts` from what the runner of cards recorded (`runFacts`, from `stepOf`).
  Regression: `TestTheTurnsThatRunWaitAndFailShowInTheStatus`, `TestAFailedPreparationShowsInTheStatusWithItsRetry`.
  `CardFacts.PullRequest` (`PullRequestFacts`: none, open, merged or closed, its number, why it could not be opened, why Approve, Send back and Update from base are disabled, whether it shows the card's head) is `status.CardEndFacts.Summary` of the records, read by `pullRequestSummary` without asking GitHub (the `card-end` skill).
- A closed task whose pull request was merged or closed gets `CardFacts` of its pack and its pull request only, from one query of every such card (`db.EndedCards`), so it says merged or "Pull request closed" and no closed task costs a read of its own.
  Its card ended and its worktree is gone, so nothing of its turns or its worktree is read, and the task has no `Card`.
- A card whose records cannot be read (its branch missing from the clone, a pack this program does not carry) is read as `CardFacts.Unreadable`, with why, and stands failed at the start of its line; every other card and project still reads.
  `started` reads only the cards of the project asked for, and the Board reads every project's cards, since Attention lists them all.
  Regression: `TestACardThatCannotBeReadStandsFailedAndTheRestStillReads`.
- A survey or a recipe a project stored that cannot be read is `StartFacts.Unreadable`, with why: it disables Start for the tasks of that project alone, and every list still reads.
  Regression: `TestAStoredTextThatCannotBeReadDisablesStartForItsProjectOnly`.
- A started task that is open is queued, working, waiting on you, failed, fully run, in review, not merged or merged, and lives in the lane of the role that has its card, or in done once no role has it.
  A closed task stands where its closing says and has no line, except that a task done by a merge says merged, and a task dropped because its pull request was closed on GitHub says so (`NotMerged`, "Pull request closed").
  Drop of a task with a card is disabled with the first reason of `closingHolds` in `internal/status/card.go` that holds (`CardFacts.closingHeld`): its card unreadable, a turn running, a turn waiting for a slot, its pull request being opened by this program, its pull request open, its merge recorded and not finished.
  Done of a task with a card is disabled with those, or else because the merge closes it (`doneByMerge`).
  `closeTask` reads the card through `allowed`, so the core refuses them too, and drops a started task with `dropStarted`.
- The line has one step per role of the pack, then the pull request, then the approval.
  The steps behind the card are done, the step it is at is current, waiting on you or failed, and the steps ahead are not reached.
  A role's step is done once its handoff passed the audit gate and was delivered to a later role (`handoff.Facts.HandedOn`), and a handback does not reopen it: the step the card is at then says which role has it again.
  Only a return reopens steps: a send back every role step and the pull request step, an update from base that conflicts the steps from `pack.Author` on and the pull request step (the `handoff` skill).
  The pull request step is done once the pull request is open and shows the head of the fully run card; while the card is fully run again at a head it does not show (`PullRequestFacts.Outdated`), the card is at the pull request step, in review.
  There it waits for the person to update the pull request (`WaitUpdate`) when Open is enabled, and otherwise the note of the step gives Open's reason (`PullRequestFacts.OpenBlocked`).
  Where a card in review stands is the status's: `cardState` in `internal/cli/card.go` prints a wait with its command (Approval: `alamino pr approve`, Update: `alamino pr open`), and else the note of the step the card is at, and never works out a state from the line (`TestWhereACardInReviewStandsIsItsStatus`).
  The step the card is at holds the task's Start, Answer and Retry, as the task's own controls say them, then Send back and Update from base while its pull request is open, and every other step none, except that the approve step always holds Approve, and then Send back and Update from base when the card is there.
  Each control of the pull request on the line is the one `OfPullRequest` derives from the same records, so it is enabled exactly when the status of the pull request enables it once GitHub holds nothing back; Approve is enabled only for a card fully run to the head its pull request shows, which is where the card waits for approval.
  `TestWhateverIsRecordedTheLineAndTheStatusAgree` derives the pull request of each line from the facts of its end and checks it.
  `alamino task show` lists the controls of the step the card is at, with the command that does each.
  Regression: `TestTheStepACardIsAtHoldsItsStartAnswerAndRetry`, `TestTheStepACardIsAtHoldsSendBackAndUpdateFromBase`.
  Regression: `TestAStartedTaskStandsWhereItsCardDoes`, `TestWhateverIsRecordedTheLineAndTheStatusAgree`, `TestACardMovesThroughTheLanesAndTheStepsOfItsPack`, `TestTheLineIsTheSameAfterTheProgramStartsAgain`.
- A band's lanes come from the packs of its open cards, which `status.Lanes` chooses and orders by name, one pack after the other: a role is of its pack, so two packs never share a lane, even for roles of one name.
  Regression: `TestAProjectWhoseCardsGoDownTwoPacksHasTheLanesOfEach`.
- `Board.Attention` is every `Wait` of every open card, project after project, whichever projects the board shows (`alamino status --project` included): an unanswered question, a card that cannot go on by itself, and a pull request waiting for approval or for an update, which the window leads to the Pull requests screen.
  A question is text from outside, printed through `printableLines` and drawn as text.
  Regression: `TestAttentionListsWhatWaitsAcrossTheProjects`, `TestTheStepsOfACardAndWhatWaitsArePrinted`.
- The window draws the lanes, the steps and what waits from the answer and names no role (`frontend/src/Cards.test.tsx` draws a fixture pack and reads the source of the window for its role names, and `TestNoProgramNamesARoleOfAPack` checks the real ones).

## Adding an action

1. Add the `Action` and its label to `actions` in `internal/status/status.go`, and say in `Of` when it is enabled and why it is not.
2. Add the function that does it to `internal/core`, and make it call `allowed` first.
3. Add it to `acts` in `TestTheCoreDoesExactlyWhatTheStatusEnables`.
4. Add its command to `taskCommands` in `internal/cli/task.go`, or leave it out when it is done in the app only: `task show` then says "in the app".
   `TestEveryActionOnATaskIsACommand` checks the command exists.
5. Add its method to `internal/bridge` and its call to `calls` in `frontend/src/TaskControls.tsx`, or the window says it cannot do it yet when the control is pressed.
