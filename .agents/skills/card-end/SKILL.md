---
name: card-end
description: Use when changing how the pull request of a fully run card is opened, shown, brought up to date or approved, Send back and Update from base, what Open, Approve, Send back and Update from base are disabled by, the record of a card's pull request, the cleanup of a card that ended, or the alamino pr commands.
user-invocable: false
metadata:
  internal: true
---

# The end of a card

A card that went down its whole pack ends in a pull request: the app runs the recipe on its final commit and measures it, pushes its branch from the app's clone, and opens the pull request.
The person approves it, the app merges the commit it showed and tested, and the card is cleaned up.
While it is open, the person can send the card back to its pack with a comment, or bring the default branch into it, and the app then brings the pull request up to date.

## Owners

- `internal/core/pullrequest.go`: `PullRequest` (records only), `ShowPullRequest` (asks GitHub), `OpenPullRequest`, `ApprovePullRequest`, `compose` (the facts handed to `internal/result`), `finishMerge` and `endCard`.
  `cardEnd` reads every fact the status is derived from, and `allows` turns a disabled control into a `Refusal`.
- `internal/core/measure.go`: `measure`, the one measurement, for the default branch (`MeasureQuality`) and for a card (`target.cardID`), with or without the quality tools.
- `internal/core/cardreturn.go`: `SendBack`, `UpdateFromBase` and `bringUpToDate`, which `OpenPullRequest` calls for an open pull request.
  What a return records and how it reopens the roles is the `handoff` skill's (`internal/handoff/return.go`).
- `internal/status/pullrequest.go`: `CardEndFacts`, `OfPullRequest`, and the controls Open, Approve, Send back, Update from base and Stop opening with their reasons.
- `internal/db/pullrequest.go` and step 9 of `internal/db/migrate.go`: the table `card_pull_request`, and `quality_sample.card_id`.
- `internal/clone/card.go`: `Push`, `Diff`, `Between`, `Touched`, `Commits`, `Archive`, `DeleteBranch` and `RemoveWorktree`.
- `internal/clone/merge.go`: `IsAncestor`, `MergeTree`, `CommitMerge`, `WorkState`, `Merging`, `FastForward`, `MergeInto` and `AbortMerge`, the merge of the default branch into a card's branch.
- `internal/cli/pr.go`: `alamino pr open|show|send-back|update|approve <task>`, which print what the core returns.
- `internal/bridge/card.go`: `ShowPullRequest`, `OpenPullRequest`, `StopOpening` and `ApprovePullRequest` for the window, with the steps of an opening sent as `OpenEvent`; `frontend/src/PullRequests.tsx` is the Pull requests screen and `frontend/src/opens.ts` follows an opening (the `desktop-window` skill).
  The window has no Send back or Update from base yet: their controls are in the status, and `Controls` leaves them out of what it draws (`notDrawnYet`) until a follow-up adds their calls.
- `pullRequestSummary` in `internal/core/pullrequest.go` and `CardEndFacts.Summary` in `internal/status/pullrequest.go`: what the line of steps of a card shows of its pull request, and `db.MergedCards` for the merged cards of closed tasks (the `tasks` skill).

## Invariants

- Open is enabled only for a fully run card (`handoff.Facts.FullyRun`) with no pull request, an open task, no turn of it recorded as going on, a confirmed recipe and the tools free, and no commit from the base to the head that adds, changes or removes a path the recipe copies.
  Every commit counts and not only the final diff, since a push sends each of them; a merge commit counts for what it wrote itself, against all of its parents (`Touched`), and the default branch's own commits are left out by the range, which starts at `handoff.Facts.Base`.
  Regression: `TestABranchThatAddsACopiedFileIsNotPushed`, `TestTouchedCountsAMergeForWhatItWroteItself`, `TestACardThatDidNotGoDownItsWholePackIsNotOpened`, `TestAPullRequestIsNotOpenedNorACardCleanedUpWhileATurnRuns`.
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
- One program at a time opens the pull request of a card, brings it up to date, sends its card back, updates its card from its base or approves it: `lockedCardEnd` checks the control, `lockPullRequest` holds `paths.PullRequestLock` from before the measurement until the record is written, though the tools are let go before the push, and the card is read and checked again once it is held.
  Send back, Update from base and Open of an open pull request ask GitHub how it stands on each read too (`askedEnd`), so one merged or closed there is refused before anything is commented or pushed, and its end is recorded as a show records it (`TestAPullRequestMergedOnGitHubIsNeitherSentBackNorUpdated`).
  Approve asks GitHub on each read (`underLookedLock`), and merges only what the card is once the lock is held: a send back or an update pushes nothing, so GitHub's head alone does not show it (`TestACardSentBackWhileItIsApprovedIsNotMerged`).
  The lock also holds `paths.PullRequestRunning`, which a look sees (`Core.updating`, `CardEndFacts.Updating`), so the other controls say why they wait.
  Regression: `TestAPullRequestIsOpenedByOneProgramAtATime`, `TestAReturnIsRefusedWhileAnotherProgramUpdatesThePullRequest`.
- The end of a card reads only the recipe a person stored (`cardRecipe`), as starting a task does: one that cannot be read is `CardEndFacts.RecipeUnreadable`, which disables Open and Update from base with its reason, and nothing else, so a pull request is still shown, drawn and approved; a recipe nobody stored is never confirmed and copies nothing, so the proposed one, and the survey it needs, are not read.
  Regression: `TestAnOpenPullRequestIsShownAndApprovedWhateverBecameOfTheRecipe`.
- Send back and Update from base are enabled only for an open pull request of an open task while no role has the card and no program holds its pull request; Update from base also needs a fully run card with no copied file on its branch, a worktree with no merge in progress that a return gave a role (`CardEndFacts.Merging`) and no change to a tracked file that no role committed (`CardEndFacts.Changed`), a confirmed recipe that can be read, and the tools free.
  The worktree is read with no lock taken (`clone.WorkState`), so a role that commits there at the same time is not refused for it.
  Only `cardEnd` reads it, for an action and for `pr show`: the line of steps, which every board read draws, runs no git command in a worktree, so its Update from base carries every reason but what the worktree holds, which a press checks and is refused for with the status's reason (`TestWhatTheWorktreeHoldsDisablesUpdateFromBaseWithItsReason`).
  A file git neither tracks nor ignores, such as a report a test run left, holds nothing back, since a merge leaves it as it is; one at a path the default branch added, changed or removed since the card parted from it (`clone.ChangedSince`, `overwritten`), which the merge would write over, refuses the update once it is fetched, before anything is merged, and one only the card removed does not (`TestAFileTheCardRemovedDoesNotStopAnUpdate`).
  What GitHub says holds neither back: a conflict is what an update is for.
  Regression: `TestACardIsGivenBackFromItsOpenPullRequestOnlyWhileNothingHasIt`, `TestTheCoreDoesExactlyWhatThePullRequestStatusEnables`, `TestWhatTheWorktreeHoldsDisablesUpdateFromBaseWithItsReason`.
- Send back posts the person's comment with `scm.Host.Comment`, on gh's standard input, and only then records the return (`handoff.Engine.SendBack`): a comment gh did not confirm leaves the card as it was, and says gh did not confirm it, since gh can post a comment and answer with something that is not its address.
  A comment is not posted twice: each try first counts the comments of that text the person gh is signed in as has on the pull request (`sameComments`, `scm.Host.Comments`) and records that count with the comment before it posts (`db.SendBackTried`, table `send_back_try` of step 11), keeping the count of the first try of the same comment.
  One more since then is the comment an earlier try posted, so the send back is recorded without posting again and says so (`SentBack.FoundPosted`); one the person wrote themselves before is theirs, and the comment is posted.
  A send back recorded clears its try in the same transaction (`CardChange.Return`).
  Regression: `TestACommentGhDidNotConfirmIsNotPostedTwice`, `TestACommentThePersonWroteThemselvesDoesNotStandForTheSendBack`, `TestTheFirstTryOfASendBackIsKeptUntilOneIsRecorded`.
  Regression: `TestACommentGhDidNotConfirmIsNotPostedTwice`.
  The comment reaches the entry role as data (the `handoff` skill), and nothing runs it.
  Regression: `TestASendBackPostsTheCommentAndTheCardGoesDownItsWholePackAgain`.
- Update from base fetches the default branch into the clone and merges it only when the card's branch does not have it.
  It is refused before anything is merged when the default branch tracks a file the recipe copies (`trackedCopy`), since the recipe copies only files git does not track and could not run on the merge.
  A worktree that is gone is made again first on the card's branch (`handoff.Engine.EnsureWorktree`, as a turn does), with no copied file and no install run, since no role runs then (`TestAnUpdateMakesTheWorktreeOfTheCardWhenItIsGone`).
  The merge is worked out in the clone (`MergeTree`); a clean one is made there under the person's git identity, asked of the status for a copied file it would push (`copiedIn` from the merged commit), then recorded (`handoff.Engine.Updated`) before the worktree moves to it, and the pull request is brought up to date.
  So a merge is never recorded that could leave a card whose pull request can be neither brought up to date nor approved.
  When the branch has the default branch already and the pull request does not show its head, an earlier clean update stopped at its push or at `gh pr edit`: the update merges nothing and brings the pull request up to date (`upToDate`, `Update.BroughtUpToDate`, `TestAnUpdateAskedAgainBringsUpToDateWhatAFailedOneLeftBehind`).
  A conflict is left in progress in the worktree, uncommitted, and given to `pack.Author` (`handoff.Engine.Conflicted`); a merge that cannot be recorded is aborted.
  The merge comes before the record, since a return recorded first would, after a kill, give a role a conflict its worktree does not hold, and a return is never taken back.
  A merge in progress that no return covers (`covered`: a conflicting update merged that commit into the head the branch is at) was left by an update that stopped in between: it holds nothing back, and Update from base and Send back abort it first and say so (`undoStray`, `Update.Undid`, `SentBack.Undid`).
  Regression: `TestAnUpdateWithACleanMergeIsTestedPushedAndShownByThePullRequest`, `TestAConflictingUpdateGivesTheConflictToTheAuthorAndReopensTheStepsFromIt`, `TestAnUpdateThatWouldPushACopiedFileIsRefusedBeforeItIsRecorded`, `TestAnUpdateBringsInADefaultBranchThatChangedACopiedFile`, `TestAnUpdateUndoesAMergeAStoppedUpdateLeftAndSaysSo`, `TestASendBackUndoesAMergeAStoppedUpdateLeftAndSaysSo`.
- Once the card of an open pull request is fully run again at a head the pull request does not show (`CardEndFacts.CardHead`), Approve is disabled, and Open, labelled "Update the pull request", brings it up to date (`bringUpToDate`): the recipe runs on the head and the tools measure it (`finalRun`), the head is pushed, which only moves the branch forward, and `db.ShowPullRequestAt` records the commit and the sample shown.
  It measures and writes the text as Open does (`measuredText`): the base sample, the diff and the work of each role are counted from `handoff.Facts.Base`, the commit of the default branch the last update merged that the card's branch holds, and the title and the text are written again on GitHub (`scm.Host.EditPR`) after the push and before the record, so a text that could not be written leaves Open enabled.
  The files the recipe copies are looked for from `handoff.Facts.Base` too.
  The merge commit of a clean update (`Return.Made`) is the app's, so `roleWork` counts it for no role, neither its commit nor its files (`clone.Commits`, `clone.TouchedBy`).
  Regression: `TestASendBackPostsTheCommentAndTheCardGoesDownItsWholePackAgain`, `TestAnUpdateWithACleanMergeIsTestedPushedAndShownByThePullRequest`, `TestTheMergeOfACleanUpdateIsNoRolesCommit`.
- The branch is pushed from the app's clone to origin, never from or into the person's checkout, and only after the measurement.
  A pull request that is open from the same branch at the same head and base is taken as the one a stopped program opened, and any other one is refused.
- The record keeps what the status needs and what must survive a restart: number, base, the commit opened and the commit shown, the sample of the app's own run, and once known, the merge or the closing.
  What GitHub says (state, head, checks, runs) is read each time and never stored as truth, except that a merge or a closing it reports is recorded.
- Approve is disabled while there is no open pull request, once the task is closed, while a role of the card runs again, while the card has not gone down its whole pack since it was given back, while its branch is at a commit the pull request does not show, when the app's own test or lint commands on the commit shown did not pass, before GitHub was asked, while the head is not the commit shown, on a conflict, while GitHub has not settled mergeability, while the branch is behind and GitHub requires it up to date, and while a check failed, was cancelled or has not finished.
  No check at all does not hold it back.
  Regression: `TestApproveIsRefusedWhileSomethingHoldsItBack`, `TestACardSentBackIsNotApprovedUntilItWentDownItsPackAgain`, `TestApproveIsAllowedOnceEveryCheckPassed`, `TestTheCoreDoesExactlyWhatThePullRequestStatusEnables`, `TestThePullRequestOfAClosedTaskIsNotMerged`.
- A task whose pull request is open is not closed: Done and Drop are disabled with the reason, one of the ordered `closingHolds` that `CardFacts.closingHeld` in `internal/status/card.go` reads (the `tasks` skill).
  A pull request closed on GitHub lifts that reason but not the last one, that a started task owns its worktree and its turns, since nothing yet cleans up after a dropped card: only a merge closes a started task for now.
  `closeTask` reads the card, so the core refuses what the status disables.
  Regression: `TestATaskWhosePullRequestIsOpenIsNotClosed`, `TestATaskWhoseCardHasAnOpenPullRequestIsNotClosed`.
- An opening runs in a context of its own, noted in `Core.openings` by card, which `StopOpening` and `Close` cancel and wait for, so a stop or a quit leaves no working tree of the measurement.
  Bringing an open pull request up to date through `OpenPullRequest` is an opening too; one that `UpdateFromBase` does after a clean merge is not, and Ctrl-C stops it.
  The opening is noted once the lock of the pull request is held, and ended before the lock goes and before its answer is read, which `Close` waits for.
  Stop opening is a control of the status, enabled only in the program that runs the opening (`CardEndFacts.Opening`); the command maps it to Ctrl-C.
  `Opening` implies `Updating`, since the opening holds the lock: `heldNow` gives one reason for both, and says what this program does when it is the one.
  `OpenPullRequest` tells each measurement and the push through `OpenProgress`, and the window shows them as they come.
  Regression: `TestAnOpeningIsStoppedByTheProgramThatRunsIt`, `TestClosingTheCoreStopsTheOpeningAndLeavesNothing`, `TestAnOpeningTellsItsMeasurementAndItsPush`, `TestTheOpeningOfAPullRequestIsStoppedOnlyByTheProgramThatRunsIt`, `TestTheWindowStopsTheOpeningItStartedAndQuittingEndsOne`.
- The window reads GitHub through `ShowPullRequest` when the Pull requests screen opens and when the person asks, never in the background.
  Its Approve asks for a confirmation that names the target branch and the subject exactly as the show gave them, and sends back that head and subject, so a pull request changed behind it is refused.
  Regression: `TestTheWindowOpensShowsAndApprovesThePullRequestAsTheCommandDoes`.
- Approve merges the exact commit shown, under the subject shown: the caller passes the `Shown` head and `Subject` of the pull request it showed, the core asks GitHub again and refuses anything else, and `Merge` gets `--match-head-commit`.
  The subject is GitHub's current title with ` (#N)`.
  A merge GitHub queued is `scm.ErrNotMerged`, and nothing is recorded or cleaned up then.
  Regression: `TestApproveMergesTheExactHeadShownAndTheCardIsCleanedUp`, `TestAMergeGitHubQueuedIsNotTakenForDone`.
- Once `Merge` and `MarkPullRequestMerged` worked, `ApprovePullRequest` answers the merged pull request and no error: a failure of the show, the cleanup or the read of the runs that follows is said in `PullRequest.Unfinished` ("merged as <commit>, but ..."), and `alamino pr approve` prints it and exits 0.
  Regression: `TestAMergeThatWorkedIsAnsweredAsMergedWhenWhatFollowsFails`, `TestAMergeThatWorkedExitsZeroAndSaysWhatWasLeft`.
- After a merge, `finishMerge` runs `endCard` and closes the task as done, and `ShowPullRequest` runs it again for a merge it finds recorded, so a merge made on GitHub or a cleanup cut short is finished by the next show.
  Regression: `TestACleanupCutShortIsFinishedByTheNextShow`.
- `endCard` removes the card's worktree under the home, keeps the branch's last commit under the tag `archive/<branch>` and deletes the branch in the clone, touching only the paths and refs recorded with the card.
  It can run twice and after a crash, and refuses while a turn or the preparation of the card is recorded as going on or the card waits to run again (`cardRunning`).
  Only a merge calls it for now (`finishMerge`, from `ApprovePullRequest` and `ShowPullRequest`): no cleanup of a dropped card or sweep exists yet, which is why Done and Drop wait while the pull request is open.
- `cardRunning` and `roleRuns` are what the end of a card reads of the turns the runner of cards recorded (the `cards` skill).
  The card runs while a turn or its preparation is recorded as going on, or while what it is at is its preparation or a turn (`cardRead.running`), which disables Open and Approve and holds `endCard` back; a fully run card waits for nothing, but its last turn can still be going on.
  A card whose branch was cleaned up already is looked at only for what is recorded going on, since what its roles recorded cannot be read any more.
  `roleRuns` gives per role the agent of its last turn as resolved (`claude (opus, high)` when a model or an effort was), the tokens of its ended turns, reported only when every one reported them, and the wall time of its agents.
  Regression: `TestThePipelineOfACardItsRolesRanNamesTheAgentTokensAndTimeOfEachRole`.
- The board is read on every change, so what it shows of a pull request comes from the records alone: the state, the number, a copied file that keeps the branch from being pushed (`NotOpened`), the reasons Approve is disabled that the app recorded (a role has the card again, a head the pull request does not show, its own test run did not pass), whether it shows the card's head (`Outdated`), and the reasons of Send back and Update from base.
  The step the card is at holds Send back and Update from base while its pull request is open, after Approve when that is the approval.
  What only GitHub knows is read by `ShowPullRequest` and `ApprovePullRequest`, and an open pull request that nothing recorded holds back waits for the person's approval.
  Regression: `TestTheLineOfACardShowsItsPullRequestFromTheRecordsAlone`, `TestTheApproveStepHoldsTheApproveControl`, `TestThePullRequestOfACardIsShownInTheStatus`.
- Errors of `gh` and `git` are shown with home folders and credentials taken out.
  Regression: `TestAnErrorOfGitHubOrOfThePushNamesNoHomeAndNoCredentials`.
- The person's checkout is never touched.
  Regression: `TestAPullRequestIsOpenedWithItsFiveSectionsInTheConventionOfTheProject` and the tests of Send back and Update from base compare it before and after.
