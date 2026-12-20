---
name: card-end
description: Use when changing how the pull request of a fully run card is opened, shown or approved, what Open and Approve are disabled by, the record of a card's pull request, how a card ends (a merge, a drop, a pull request closed on GitHub), the cleanup of a card that ended and the sweep, or the alamino pr and alamino card sweep commands.
user-invocable: false
metadata:
  internal: true
---

# The end of a card

A card that went down its whole pack ends in a pull request: the app runs the recipe on its final commit and measures it, pushes its branch from the app's clone, and opens the pull request.
The person approves it, the app merges the commit it showed and tested, and the card is cleaned up.
A card also ends when its task is dropped, or when its pull request is merged or closed on GitHub.

## Owners

- `internal/core/pullrequest.go`: `PullRequest` (records only), `ShowPullRequest` (asks GitHub), `OpenPullRequest`, `ApprovePullRequest`, `compose` (the facts handed to `internal/result`), and `recordEnd`.
  `cardEnd` reads every fact the status is derived from, and `allows` turns a disabled control into a `Refusal`.
- `internal/core/cardend.go`: the three ends of a card.
  `dropStarted` and `endLeftGoing` (Drop of a started task), `finishEnd` (what follows a merge or a closing GitHub reports), `endCard` and `cleanUp` (what a card that ended leaves), `excludeLeft`, `lockCard`, and `reviewPullRequests` and `reviewCard` (the read of the pull requests of the cards in review at `CardOptions.ReviewEvery`).
- `internal/core/sweep.go`: `SweepCards` and `Swept`, the sweep of the cards that ended, which `RunCards` does when it starts and at `CardOptions.SweepEvery`, and `alamino card sweep` (`internal/cli/card.go`) on demand.
- `internal/core/measure.go`: `measure`, the one measurement, for the default branch (`MeasureQuality`) and for a card (`target.cardID`), with or without the quality tools.
- `internal/status/pullrequest.go`: `CardEndFacts`, `OfPullRequest`, and the controls Open, Approve and Stop opening with their reasons.
- `internal/db/pullrequest.go` and step 9 of `internal/db/migrate.go`: the table `card_pull_request`, and `quality_sample.card_id`.
- `internal/clone/card.go`: `Push`, `Diff`, `Between`, `Touched`, `Commits`, `Archive`, `DeleteBranch` and `RemoveWorktree`.
- `internal/cli/pr.go`: `alamino pr open|show|approve <task>`, which print what the core returns.
- `pullRequestSummary` in `internal/core/pullrequest.go` and `CardEndFacts.Summary` in `internal/status/pullrequest.go`: what the line of steps of a card shows of its pull request, and `db.EndedCards` for the closed tasks whose pull request was merged or closed (the `tasks` skill).
- `internal/db`: `CloseTask` closes a task only while no turn or preparation of its card is recorded going on (`ErrCardRunning`), and `AddRoleTurn` and `SetCardSetup` record nothing for a card whose task is closed (`ErrNotOpen`); `CardsInReview`, `AllCards` and `EndGoingOfCard`.
- `internal/bridge/card.go`: `ShowPullRequest`, `OpenPullRequest`, `StopOpening` and `ApprovePullRequest` for the window, with the steps of an opening sent as `OpenEvent`; `frontend/src/PullRequests.tsx` is the Pull requests screen and `frontend/src/opens.ts` follows an opening (the `desktop-window` skill).

## Invariants

- Open is enabled only for a fully run card (`handoff.Facts.FullyRun`) with no pull request, an open task, no turn of it recorded as going on, a confirmed recipe and the tools free, and no commit from the base to the head that adds, changes or removes a path the recipe copies.
  Every commit counts and not only the final diff, since a push sends each of them.
  Regression: `TestABranchThatAddsACopiedFileIsNotPushed`, `TestACardThatDidNotGoDownItsWholePackIsNotOpened`, `TestAPullRequestIsNotOpenedNorACardCleanedUpWhileATurnRuns`.
- One measurement takes the scores: the final commit is measured with the tools when they are ready, and without them otherwise, so the recipe still runs.
  A run without the tools stores an empty tools digest, so it is never taken for a measurement by them, and the text compares no score with it.
  The base is the sample of the card's base commit by the same tools, whoever took it, as long as its mutation ran on exactly the card's files there (`mutatedAt`, read from the commit with nothing checked out), since those are the files whose mutation the final commit has.
  It is taken now only when there is no such sample and the tools are ready, and is "not taken" otherwise.
  A base whose measurement fails is "not taken" too, since a base broken at its commit must not keep the card's pull request from opening.
  A card's samples carry `card_id` and are not in the project's history (`QualitySamples`).
  The base and the final commit are measured into logs of their own (`paths.CardMeasureLog`), apart from each other and from the project's `MeasureLog`.
  Regression: `TestTheCommitACardStartedFromIsMeasuredOnceWhenTheToolsAreReady`, `TestABaseSampleWhoseMutationRanOnOtherFilesIsNotTheCardsBefore`, `TestABaseThatCannotBeMeasuredIsNotTakenAndThePullRequestIsOpened`, `TestTheBaseAndTheFinalCommitAreMeasuredIntoLogsOfTheirOwn`, `TestAFinalCommitTheToolsDidNotMeasureIsNotComparedWithABaseTheyDid`.
- A retry of Open after a push or a `gh pr create` that failed takes the sample of the final commit the first try stored for the card (`finalRun`, `db.SampleOfCard`), by the same tools or as surely without them, when it ran the recipe as it is now and every command passed; any other is measured again.
  Regression: `TestARetryAfterAFailedCreateDoesNotMeasureTheSameHeadAgain`.
- One program at a time opens the pull request of a card: `lockPullRequest` holds `paths.PullRequestLock` from before the measurement until the record is written, though the tools are let go before the push, and Open reads the card again once it holds it.
  Regression: `TestAPullRequestIsOpenedByOneProgramAtATime`.
- The branch is pushed from the app's clone to origin, never from or into the person's checkout, and only after the measurement.
  A pull request that is open from the same branch at the same head and base is taken as the one a stopped program opened, and any other one is refused.
- The record keeps what the status needs and what must survive a restart: number, base, the commit opened and the commit shown, the sample of the app's own run, and once known, the merge or the closing.
  What GitHub says (state, head, checks, runs) is read each time and never stored as truth, except that a merge or a closing it reports is recorded.
- Approve is disabled while there is no open pull request, once the task is closed, while a role of the card runs again, when the app's own test or lint commands on the commit shown did not pass, before GitHub was asked, while the head is not the commit shown, on a conflict, while GitHub has not settled mergeability, while the branch is behind and GitHub requires it up to date, and while a check failed, was cancelled or has not finished.
  No check at all does not hold it back.
  Regression: `TestApproveIsRefusedWhileSomethingHoldsItBack`, `TestApproveIsAllowedOnceEveryCheckPassed`, `TestTheCoreDoesExactlyWhatThePullRequestStatusEnables`, `TestThePullRequestOfAClosedTaskIsNotMerged`.
- A card ends in one of three ways, and each closes the task first and then removes what the card left (`endCard`): a merge closes it as done (Approve, or a merge GitHub reports), a Drop as dropped, and a pull request closed on GitHub without a merge as dropped too, which the status shows as "Pull request closed" (`NotMerged`).
  The database closes a task only while nothing of its card is recorded going on, and records no turn or preparation for a card whose task is closed, so a turn and a closing that race end with one of them refused, and nothing of a card runs once its task is closed.
  An end cut short after the closing is finished by the next end of the same card or by the sweep.
  Regression: `TestATaskIsClosedOnlyWhileNothingOfItsCardGoesOnAndThenRunsNothing`.
- Done of a started task is never enabled: the merge says it is done (`doneByMerge`).
  Drop of a started task is disabled while what is recorded of its card cannot be read, while a turn of its card runs or waits for a slot, while this program opens its pull request (`PullRequestFacts.Opening`; another program that opens it holds the lock, and the drop is refused with that), while its pull request is open (close it on GitHub, or approve it), and while a merge is recorded and its end was cut short: the ordered `closingHolds` that `CardFacts.closingHeld` in `internal/status/card.go` reads (the `tasks` skill).
  Drop never closes a pull request on GitHub.
  A turn or a preparation recorded going on while no program runs the cards was left by a program that stopped: Drop is enabled, and `endLeftGoing` holds `paths.EngineLock`, stops the processes in the worktree and ends what was left as stopped before the closing.
  `closeTask` reads the card through `allowed`, so the core refuses what the status disables.
  Regression: `TestATaskWhosePullRequestIsOpenIsNotClosed`, `TestATaskWhoseCardHasAnOpenPullRequestIsNotClosed`, `TestATaskIsNotClosedWhileATurnOfItsCardRunsOrWaits`, `TestADropEndsWhatAProgramThatStoppedLeftGoingOn`, `TestTheCoreDoesExactlyWhatTheStatusEnables`.
- An opening runs in a context of its own, noted in `Core.openings` by card, which `StopOpening` and `Close` cancel and wait for, so a stop or a quit leaves no working tree of the measurement.
  Stop opening is a control of the status, enabled only in the program that runs the opening (`CardEndFacts.Opening`); the command maps it to Ctrl-C.
  `OpenPullRequest` tells each measurement and the push through `OpenProgress`, and the window shows them as they come.
  Regression: `TestAnOpeningIsStoppedByTheProgramThatRunsIt`, `TestClosingTheCoreStopsTheOpeningAndLeavesNothing`, `TestAnOpeningTellsItsMeasurementAndItsPush`, `TestTheOpeningOfAPullRequestIsStoppedOnlyByTheProgramThatRunsIt`, `TestTheWindowStopsTheOpeningItStartedAndQuittingEndsOne`.
- The Pull requests screen reads GitHub through `ShowPullRequest` when it opens and when the person asks, never in the background; the one read in the background is that of the run of the cards (`reviewPullRequests`).
  Its Approve asks for a confirmation that names the target branch and the subject exactly as the show gave them, and sends back that head and subject, so a pull request changed behind it is refused.
  Regression: `TestTheWindowOpensShowsAndApprovesThePullRequestAsTheCommandDoes`.
- Approve merges the exact commit shown, under the subject shown: the caller passes the `Shown` head and `Subject` of the pull request it showed, the core asks GitHub again and refuses anything else, and `Merge` gets `--match-head-commit`.
  The subject is GitHub's current title with ` (#N)`.
  A merge GitHub queued is `scm.ErrNotMerged`, and nothing is recorded or cleaned up then.
  Regression: `TestApproveMergesTheExactHeadShownAndTheCardIsCleanedUp`, `TestAMergeGitHubQueuedIsNotTakenForDone`.
- Once `Merge` and `MarkPullRequestMerged` worked, `ApprovePullRequest` answers the merged pull request and no error: a failure of the show, the cleanup or the read of the runs that follows is said in `PullRequest.Unfinished` ("merged as <commit>, but ..."), and `alamino pr approve` prints it and exits 0.
  Regression: `TestAMergeThatWorkedIsAnsweredAsMergedWhenWhatFollowsFails`, `TestAMergeThatWorkedExitsZeroAndSaysWhatWasLeft`.
- After a merge, `ApprovePullRequest` shows the pull request again, and `ShowPullRequest` closes the task and runs `endCard` (`finishEnd`) for a merge or a closing it finds recorded, so an end made on GitHub or a cleanup cut short is finished by the next show.
  The program that runs the cards asks GitHub how the pull request of each open card in review stands at `CardOptions.ReviewEvery` (`DefaultReviewEvery`, 5 minutes, in the app and with `alamino card run --watch`), one call per pull request and at most `reviewLimit` per look, and ends the card as a show would; a pull request recorded merged is not asked about again.
  A pull request reopened, or reopened and merged, on GitHub after its card ended is not taken up again: once the task is closed, `recordEnd` records nothing and `ask` keeps the recorded end in the status.
  Regression: `TestAPullRequestMergedOnGitHubAfterItsCardEndedByAClosingIsNotTakenUp`.
  A turn or a preparation that a stopped program left going on is ended first, as a drop ends it (`endLeftGoing`), so the card ends on its own; while one goes on in the program that runs the cards, the task stays open and `finishEnd` returns an `*endWaits`, which `ShowPullRequest` puts in `PullRequest.Waits`, apart from `Unfinished` since nothing failed; the read of the pull requests in review (`reviewCard`) tells no problem of it, since the card ends at a later read; the Pull requests screen shows it with no offer to read again.
  Regression: `TestACleanupCutShortIsFinishedByTheNextShow`, `TestAPullRequestClosedOnGitHubEndsItsCardAsDropped`, `TestTheProgramThatRunsTheCardsEndsWhatGitHubEndedAndSweepsWhatAKillLeft`, `TestAPullRequestClosedOnGitHubEndsTheTurnAKilledProgramLeftAndTheCard`, `TestAPullRequestClosedOnGitHubSaysWhyItsCardWaitsWhileATurnRunsElsewhere`.
- `endCard` stops the processes that still stand in the card's worktree (`procreap`, scoped to that folder), removes the worktree with the files the recipe copied into it, writes the exclude file of the clone again so the files only ended cards copied leave it (`excludeLeft`, which keeps the recipe's copies while a check or a measurement of the project goes on), keeps the branch's last commit under the tag `archive/<branch>` and deletes the branch in the clone, touching only the paths and refs recorded with the card.
  It can run twice and after a crash, and refuses while the task is open or a turn or the preparation of the card is recorded as going on.
  It runs under `lockCard`, the lock of the opening of the card's pull request too, so one program at a time opens a card's pull request or ends it.
  Once the card is cleaned up, `cardLock.Unlock` removes the file of that lock: while held on Unix, after letting go on Windows, which refuses to remove an open file, and a removal that loses to another holder is left to the sweep.
  Regression: `TestApproveMergesTheExactHeadShownAndTheCardIsCleanedUp`, `TestADroppedCardIsCleanedUpAsAMergedOneAndItsCopiesLeaveTheExcludeFile`, `TestTheLockOfTheEndOfACardGoesWithTheCard`.
- The sweep (`SweepCards`) runs `endCard` again for every card that ended whose worktree, branch or lock is still there, under the card's lock, skipping one another program is ending.
  `RunCards` sweeps before the first turn and at `CardOptions.SweepEvery` (`DefaultSweepEvery`, 10 minutes, in the app and with `alamino card run --watch`), and tells `CardOptions.Swept` what it removed or left.
  It reads the folder of the worktrees before the cards, since a card is recorded before its worktree is made, and leaves the folders there with no card recorded for them, listed in `Swept.Unowned` past the ones a system writes (`systemFolders`), never deleted; files there are not listed.
  It reaches no process outside the worktrees of cards that ended.
  Regression: `TestTheProgramThatRunsTheCardsEndsWhatGitHubEndedAndSweepsWhatAKillLeft`.
- `roleRuns` is what the end of a card reads of the turns the runner of cards recorded (the `cards` skill).
  The card runs while a turn or its preparation is recorded as going on, or while what it is at is its preparation or a turn (`cardRead.running`), which disables Open and Approve; a fully run card waits for nothing, but its last turn can still be going on.
  A card whose branch was cleaned up already is looked at only for what is recorded going on, since what its roles recorded cannot be read any more.
  `roleRuns` gives per role the agent of its last turn as resolved (`claude (opus, high)` when a model or an effort was), the tokens of its ended turns, reported only when every one reported them, and the wall time of its agents.
  Regression: `TestThePipelineOfACardItsRolesRanNamesTheAgentTokensAndTimeOfEachRole`.
- The board is read on every change, so what it shows of a pull request comes from the records alone: the state, the number, a copied file that keeps the branch from being pushed (`NotOpened`), and the reasons Approve is disabled that the app recorded (a role has the card again, its own test run did not pass).
  What only GitHub knows is read by `ShowPullRequest` and `ApprovePullRequest`, and an open pull request that nothing recorded holds back waits for the person's approval.
  Regression: `TestTheLineOfACardShowsItsPullRequestFromTheRecordsAlone`, `TestTheApproveStepHoldsTheApproveControl`, `TestThePullRequestOfACardIsShownInTheStatus`.
- Errors of `gh` and `git` are shown with home folders and credentials taken out.
  Regression: `TestAnErrorOfGitHubOrOfThePushNamesNoHomeAndNoCredentials`.
- The person's checkout is never touched.
  Regression: `TestAPullRequestIsOpenedWithItsFiveSectionsInTheConventionOfTheProject` compares it before and after.
