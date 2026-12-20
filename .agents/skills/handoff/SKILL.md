---
name: handoff
description: Use when changing cards, how a card goes down the roles of its pack, the handoffs, inbox items, audits and questions of a card, the audit gate, a card given back to its pack by a send back or an update from base, the helper commands a role runs (ready_for_next.sh and the others) or their shims, or the alamino handoff commands.
user-invocable: false
metadata:
  internal: true
---

# Cards and the handoff engine

A card is a task started with a pack.
It has a branch of the app's clone and one worktree under the home, and the roles of its pack run in that worktree one after the other.
The engine follows swarm-forge's handoff protocol, adapted to one worktree per card.
`swarm-forge`'s `handoff_test.clj` and `script_test.clj` are what it was ported from.

## Owners

- `internal/handoff/handoff.go`: `Engine`, `SeatAt` and `CardAt` (which card and role a helper acts for), `Receive` (ready_for_next.sh), `Done` (done_with_current.sh) and `Merged` (merge_and_process.sh).
  `Refusal` is a helper that changed nothing, with its exit code.
- `internal/handoff/send.go`: `Send` (swarm_handoff.sh), the reading of a draft (`parseDraft`), its validation, the audit gate and `deliveries`, which says who a handoff reaches and which items are merge-only.
- `internal/handoff/text.go`: `Received.Text` and `Completed.Text`, the shapes ready_for_next.sh and done_with_current.sh print.
- `internal/handoff/start.go`: `Start`, `BranchName` and `EnsureWorktree`.
- `internal/handoff/facts.go`: `Next` and `Turns` (which role runs next, and what a program that starts again resumes), `Facts` (what the status of a card is derived from, with `FullyRun`), `Ask` and `Answer`.
  `internal/handoff/progress.go` reads more from one `Facts`: `Next` (the role that runs next, from the same reading), `HandedOn` (a role's handoff moved the card on down the pack) and `Unanswered` (the questions with no answer yet).
  `Engine.Reader` reads the facts of many cards with one look at the branches of each project's clone (`clone.BranchHeads`), which a board needs: a git program per project, not two per card (`TestTheBoardLooksAtTheBranchesOfEachProjectOnce`).
- `internal/handoff/shims.go`: `Helpers` and `WriteShims`, the helper commands as POSIX shell scripts under `paths.HelpersDir()`.
- `internal/handoff/tool.go`: `Tool` (swarm_tool.sh).
- `internal/handoff/return.go`: `SendBack`, `Conflicted` and `Updated`, the returns that give a card with a pull request back to its pack or record a clean update from base, and `Facts.Base`, the commit the work of the card is counted from.
  The base is the merge of the last update from base that the card's branch holds (`Reader.base`, one `merge-base --is-ancestor` in the clone), or that is still being resolved on the head it was left on: a clean update whose fast-forward failed, or a conflict merge the author dropped, does not move it (`TestTheBaseIsAMergeOfTheDefaultBranchOnlyOnceTheBranchHoldsIt`).
  A merged commit the clone no longer has, which git pruned after the default branch was pushed over, is not held, and the read goes on to the earlier return (`TestAMergedCommitGoneFromTheCloneIsNotHeld`).
  The role given a conflict hands the card on only with the merge in its commit (`unmerged` in `internal/handoff/send.go`), so an aborted merge cannot send the card down its pack as if it were updated (`TestTheAuthorHandsOnAConflictOnlyWithTheMergeInItsCommit`).
- `internal/db/card.go`: the tables `card`, `handoff`, `inbox_item`, `handoff_audit` and `card_question` (migration step 8) and `card_return` (step 11), and `ChangeCard`, the one way they change.
- `internal/clone/worktree.go`: `AddBranchWorktree` and `BranchHead`, and `/tmp/` in the exclude file of the clone.
- `internal/cli/handoff.go`: `alamino handoff ready|done|send|merge|request|tool`, which print what the engine returns as swarm-forge's scripts print it.
  `exitError` in `internal/cli/cli.go` carries a helper's own exit code.
- `internal/core/handoff.go`: `Handoffs`, the engine of the home with the packs the programs carry.
  The run of the cards in `internal/core` drives the engine: `Start`, `EnsureWorktree`, `Next`, `Receive`, `Facts`, `Answer` and `WriteShims` (the `cards` skill).

## Invariants

- A card's records change only inside `db.ChangeCard`, one write transaction that reads them first, so two helpers of one card never both take an item or both pass the gate.
  Regression: `TestAChangeOfACardIsKeptWholeOrNotAtAll`, `TestAnItemMovesOnlyFromTheStateItIsIn`.
- An item's state is derived from its moments (`dequeued_at`, `completed_at`), never stored as a word.
  A merge-only item (a copy back by propagation, and every item of the last role's git_handoff, the terminal broadcast) is stored delivered and completed at once, so no role ever runs for it.
  Regression: `TestPropagationCopiesTheHandoffBackAsMergeOnly`.
- One role of a card works at a time, since they share the worktree: `Receive` answers `BUSY` with exit code 2 while another role has work in process.
  Regression: `TestARoleWaitsWhileAnotherWorksInTheSameWorktree`.
- `Received.Text` is what ready_for_next.sh prints, and it is the same each time the same work is given, resumed or not.
  A role runner takes the item of a run with `Receive` before the run starts and gives its `Text` to the run (`roleprompt.Run.Item`), so the role's own ready_for_next.sh in that run resumes and prints the same item.
  The command prints it through `printableLines` and the run gets it as it is.
  Regression: `TestReadyPrintsTheSameItemTheAppGaveTheRun`.
- Work in process is resumed, not taken again or lost: `Receive` gives it back first, `Next` names its role with `Resume`, and `Done` completes it once.
  Regression: `TestWorkInProcessSurvivesARestartAndIsDoneOnce`.
- Receiving merges nothing: the commit handed off is in the card's worktree already, and `Receive` and `Merged` check the worktree's HEAD holds it.
  Regression: `TestReadyRefusesAnItemWhoseCommitTheWorktreeLost`, `TestMergeAndProcessChecksTheWorktreeHoldsTheCommit`.
- The audit gate challenges the first call with a candidate and queues the same candidate on the next.
  A candidate is the digest of the type, the recipients, the priority, the commit, the base of the work in process, the draft's path and its bytes.
  Any call with another candidate drops the challenge before anything is checked, even when it is then refused.
  Regression: the `TestTheAuditGate...`, `TestAChangedCandidate...`, `TestOnlyTheLatestCandidateIsPending` and `TestARefusedCallDropsTheChallengeBeforeItIsRefused` tests.
- A git_handoff carries the worktree's HEAD and the card's task, whatever the draft says, and is refused when the card has no change since it started or the worktree is not on the card's branch.
- A draft lives under `tmp/` of the card's worktree, which the clone excludes, so a draft is never committed.
  Regression: `TestADraftOutsideTmpOfTheWorktreeIsRefused`, `TestExcludedFilesAreNotSeenAsNewInAWorktree`.
- What a draft says reaches git as an argument only, and the prose after its headers is never stored.
  Regression: `TestTheHeadersEndAtTheFirstLineThatIsNotOne`.
- A card is fully run when the last role's terminal broadcast is recorded after the last return, the head of the card's branch is its commit or a merge commit a clean update made on top of it, and nothing waits or is in process.
  `Facts` says so, and the status of a card is derived from `Facts` (`cardFacts` in `internal/core/card.go`), never stored.
  Regression: `TestACardIsFullyRunWhenTheLastRolesAuditedCommitIsTheHeadOfItsBranch`, `TestACleanUpdateLeavesTheCardFullyRunAtTheMergeCommitTheAppMade`.
- A return is recorded in `card_return` with a handoff of type task from no role, as the task a card starts with: no role passes the audit gate for it, and its one item waits, is taken and is completed as any other.
  A send back gives the item to the entry role with the person's comment, and an update from base whose merge conflicts gives it to `pack.Author` with the commit merged; a clean update records the merge commit the app made and gives no item.
  A return is refused while a role has work waiting or in process (`ErrCardBusy`).
  A role's handoffs before a return that gave the card to it or to a role before it move the card on no more (`HandedOn`), so the steps from that role on are open again.
  The item's payload says what the return is, and the role's turn gets the comment as data, between the marked lines of `internal/roleprompt`.
  Regression: `TestASendBackGivesTheCardToTheEntryRoleAndReopensEveryRole`, `TestAConflictGivesTheCardToTheAuthorAndReopensTheRolesFromIt`, `TestTheCommentOfASendBackIsGivenAsData`.
- A card is recorded before its worktree is made, so a program that stops in between leaves a card whose worktree `EnsureWorktree` makes, never a worktree no card owns.
- The helper commands print outside text (a task's title and body, a draft's name) through `printable` and `printableLines`, and their failures without the `alamino:` prefix, with swarm-forge's exit codes: 2 for a state the helper will not guess about and for an invalid draft, 1 for the rest.
- The shims quote the home and the program as one shell word each, and pass the role's arguments as `"$@"`.
  On Windows they need the POSIX shell of Git for Windows.
  Regression: `TestTheHelperCommandsAreWrittenUnderTheNamesTheRoleFilesGive`.
- `swarm_tool.sh` fetches nothing: every tool of swarm-forge's catalog is missing, and ensure makes none.

## Left out of swarm-forge, and why

- The shared-worktree cases: merging an inbound commit, merge conflicts between roles, and the `master` branch as integration point.
  The one merge conflict a role sees is the one an update from base leaves for `pack.Author`.
- The `non-forwarding` header: a merge-only item never reaches a role, so there is no inbound non-forwarding handoff to refuse.
- Approval holds (`WAITING_FOR_APPROVAL`) and the board's task ids: the card is the task.
- `pack_dashboard_request.sh` `create`, `list` and `answer`: a person answers a question in alamino (`Engine.Answer`).
- The wording of prompts and payloads, which no test pins.
