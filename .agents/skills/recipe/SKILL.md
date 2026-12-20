---
name: recipe
description: Use when changing how the setup recipe of a project is proposed, checked, stored, changed, shown, confirmed or run, the tools table of internal/lang, the reading of CI workflows for commands, the listing of files a recipe could copy, the copying of those files or the running of a recipe's commands in a working tree, or the alamino recipe commands.
user-invocable: false
metadata:
  internal: true
---

# The setup recipe of a project

A recipe says how a fresh working tree of a project is made ready: the commands that install, test and lint each folder, and the files git does not track that are copied in from the person's checkout.
It is proposed from the lockfiles and the CI workflows of the repository, and it is the person's from the moment they change a part or confirm it.
A person confirms it as it was shown, and only then can it be checked: tried in a fresh working tree of the default branch, which is removed when the check ends.
Only a confirmed recipe runs anywhere: in a check, in a measurement (the `quality` skill), and in the preparation of the worktree of a card (`prepareCard`, the `cards` skill).
A check's and a measurement's working tree goes when they end; a card's worktree under `cards/<id>` lasts until the card ends (`endCard`, the `card-end` skill), and its preparation runs the installs there, copies the files and logs to `paths.CardSetupLog`.

## Owners

- `internal/lang/tool.go`: the table of tools (`tools`), the programs that test or lint (`checks`), and what a script of a manifest is for (`scriptSteps`).
  `ToolOf` finds the tool of a unit from the files in its folder, `Tool.Commands` gives the commands it proposes, and `Tool.StepOf` says which step a command somebody else wrote belongs to.
- `internal/recipe/recipe.go`: `Recipe`, `Folder`, `Checked`, which is the one form a recipe is stored and returned in, `CheckedCopy`, `Stored`, `Fingerprint`, and `Edit` with `Recipe.With`, a change of one part.
- `internal/recipe/propose.go`: `Propose`, from a survey and the files of the commit it was read from.
- `internal/recipe/workflow.go`: `runLines`, the plain commands the workflows run and the folder each runs in.
- `internal/core/recipe.go`: `Recipe`, `ProposedRecipe`, `SetRecipe`, `EditRecipe`, `ResetRecipe`, `ConfirmRecipe`, `RecipeNotice`, `CopyCandidates` and `ReadRecipe`.
- `internal/core/check.go`: `CheckRecipe`, which takes the locks, makes the tree, copies, runs and keeps what came of it, `StopCheck`, and `checkingOf`, whether a check runs now and in which program.
- `internal/status/status.go`: `OfRecipe`, whether a recipe can be confirmed, checked or its check stopped, and why not.
- `internal/setup`: `Copy` and `Run`, the one package that runs a line with a shell (`shell_unix.go`, `shell_windows.go`).
- `internal/clone/worktree.go`: `Head`, `AddWorktree`, `RemoveWorktree` and `SetExcluded`.
- `internal/filelock`: the lock that lets one check of a project run at a time, across the two programs, and `Held`, a look at a lock that takes it from nobody.
- `internal/db/setup.go`: the `project_setup` table, one row for a project whose recipe a person changed or confirmed, with when it was confirmed and its last check.
- `internal/cli/recipe.go`: `alamino recipe show`, `set`, `reset`, `files`, `confirm` and `check`.
- `internal/bridge/bridge.go` and `frontend/src/Recipes.tsx`: the Recipes screen of the window, which reads and changes a recipe through the same functions of `internal/core`, one change at a time, confirms it by the fingerprint of the recipe it drew, and checks it with one line per command as it runs (`frontend/src/check.ts`).

## Invariants

- The package `internal/recipe` reads files and runs nothing.
  The commands of a recipe are shell strings, and `internal/setup` is the one package that runs them.
  `internal/core` calls it only from `CheckRecipe`, which the status refuses for a recipe that is not confirmed as it is.
  Do not add a caller that runs one without that confirmation.
  Regression: `TestTheCoreDoesExactlyWhatTheRecipeStatusEnables`, `TestARecipeThatIsNotConfirmedIsNotChecked`.
- A recipe is confirmed by the fingerprint of the one that was shown (`Fingerprint`), and the database confirms only a row that still holds that recipe (`ConfirmProjectSetup`).
  Any change clears the confirmation and the last check, and a proposed recipe that is confirmed becomes a stored row, so what was confirmed is what runs.
  Both programs show `RecipeNotice` where the confirmation is asked.
  Regression: `TestARecipeIsConfirmedAsItWasShown`, `TestAChangeOfARecipeAsksForTheConfirmationAgain`, `TestARecipeIsConfirmedAsItWasShownAndThenChecked`.
- A check runs under a file lock beside its tree (`paths.CheckLock`), so one check of a project runs at a time in either program.
  Its tree (`paths.CheckDir`) is a detached worktree of the clone at the commit the default branch was last fetched at, and nothing is fetched for it.
  A tree a killed check left is removed by the next check, once the lock is held.
  The tree is removed however the check ends, with a context that is not cancelled.
  Regression: `TestACheckTriesTheConfirmedRecipeInAFreshTreeAndLeavesNothing`, `TestOneCheckOfAProjectRunsAtATime`, `TestACheckLeftBehindIsClearedByTheNext`, `TestAStoppedCheckKeepsNothingAndLeavesNothing`.
- Whether a check runs is a fact of the status (`RecipeFacts.Checking`), derived each time and never stored: here, from the checks this core runs, or elsewhere, from a second lock a check holds (`paths.CheckRunning`), looked at with `filelock.Held`.
  A look holds a share of that lock for a moment, which would turn a check's `TryLock` away, so a check takes `CheckLock` first, refusing when it is held, and then `CheckRunning` with `filelock.Wait`; nothing ever looks at `CheckLock`.
  While a check runs the check control is disabled with its reason, and the stop control is enabled only in the program that runs it, because only that program holds what the check started; a check that loses the race for `CheckLock` is refused with the reason the status gives then.
  `Close` stops every check of the core and waits until its tree is gone, so the app quitting mid-check leaves nothing, and `WatchChanges` tells of a check that starts or ends in either program, which writes nothing until it ends.
  Regression: `TestACheckOfTheOtherProgramIsSeenAndNotStoppedHere`, `TestACheckIsStoppedByTheProgramThatRunsIt`, `TestClosingTheCoreStopsItsCheckAndLeavesNothing`, `TestTheWatchTellsWhenACheckStartsAndEnds`, `TestACheckOfTheCommandShowsInTheWindow`, `TestALockIsSeenHeldWithoutBeingTaken`.
- The files to copy are listed in the clone's exclude file before they are copied (`SetExcluded`), so no working tree of the clone sees them as new.
  `setup.Copy` reads each through a link to its file, writes it through `os.Root` so a link in the tree cannot lead the copy out, readable by its owner only, and refuses a path the tree holds already, which is a file git tracks.
  Their contents never reach the database.
  Regression: `TestCopiedFilesAreTheCheckoutsReadableByTheirOwnerOnly`, `TestACopyInThePlaceOfAFileOfTheTreeIsRefused`, `TestACopyThatLeadsOutOfTheTreeIsRefused`, `TestExcludedFilesAreNotSeenAsNewInAWorktree`.
- `setup.Run` runs the installs of every folder, then the tests and lints of each folder whose installs passed, each command with `shellenv.ConfigureShellCommand` and `RunShellCommand`, so its whole process tree goes with it, under a time limit (`DefaultTimeout`), with nothing on its input.
  A folder that is missing, not a folder, or led out of the tree by a link runs nothing.
  What a command prints goes to the log the core opens (`paths.CheckLog`, owner-only, written anew by each check) and nowhere else; the stored check holds per command its outcome, exit code, time and a note in the program's own words, and the window is told the same of each command as it starts and ends (`TestTheWindowChecksTheRecipeAndIsToldEachCommand`).
  A check that was stopped, or whose recipe changed while it ran, keeps nothing (`SetProjectCheck` stores only for the confirmed recipe it ran).
  Regression: `TestTheInstallsRunFirstThenTheTestsAndLintsOfEachFolder`, `TestAFolderWhoseInstallDidNotPassIsNotTested`, `TestAFolderThatIsNotOneOfTheTreeRunsNothing`, `TestACommandThatRunsTooLongIsStopped`, `TestARecipeChangedDuringItsCheckKeepsNoCheck`.
- A project whose recipe nobody changed has no row.
  Its recipe is proposed each time it is read, from the stored survey and the files of the surveyed commit in the app's clone, so it follows the repository and a better proposer reaches every such project.
  A stored row is the person's recipe, and no refresh and no update of the program changes it.
  Regression: `TestAProjectHasTheProposedRecipeUntilAPersonChangesIt`, `TestAChangedRecipeIsThePersonsAndStaysAsItIs`.
- A proposal is the same each time for the same commit.
  It never depends on the order of a map or on the checkout.
  Regression: `TestAProposalIsTheSameEachTime`.
- A command of a workflow is proposed only when it is plain words (`plain`), runs in the folder of the unit, and is a command of the unit's own tool (`Tool.StepOf`).
  A line with a variable, a quote, a pipe or a redirection means something only inside the workflow and stays there.
  A workflow is text from a repository: nothing in it is run to read it, and a file larger than `maxWorkflowSize` is passed over.
  Regression: `TestThePlainCommandsOfAWorkflowAreReadWithTheirFolder`, `TestACommandOfAnotherFolderOrAnotherToolIsNotTaken`.
- No file to copy is ever proposed.
  Which ignored file a test needs is the person's to say, and a wrong guess would copy a secret nobody asked for.
  Regression: `TestNoFileToCopyIsEverProposed`.
- A file to copy is an exact path from the top of the repository, with slashes.
  `CheckedCopy` refuses a pattern, a path out of the repository, an absolute path and anything in a `.git` folder, in any case of letters.
  Outside a check the content of such a file is never read: the core only looks whether it is there (`isFile`), following a link, because it is the file a link points to that is copied.
- `Checked` is the only way a recipe reaches the database or a caller: folders in the order of their paths, each path written one way, commands trimmed and the empty ones gone, files in order and each once, and no list null.
  A command is one line: a control character in it is refused.
  Regression: `TestARecipeIsStoredInOneWay`, `TestWhatCannotBeARecipeIsRefused`.
- A change of a part (`Recipe.With`) leaves every other part as it was, and a change that is refused stores nothing.
  A change to a proposed recipe makes the whole of it the person's.
  Regression: `TestARecipeIsChangedPartByPart`, `TestAChangeThatIsRefusedLeavesTheRecipeAsItWas`.
- A reset makes the proposal before it forgets the row, so a project that cannot be proposed a recipe keeps the one it has.
  Regression: `TestAProjectThatWasNotReadIsProposedNothing`.
- The files a recipe could copy are asked of git in the person's checkout (`ignoredFiles`): `git ls-files --others --ignored --exclude-standard --directory`, which takes no lock.
  It is run with `core.fsmonitor=false`, because a checkout can name a program as its file system monitor and git would start it.
  The folder must still be the top of its own repository, or git would answer for a repository above it.
  Only names are read, and none is stored.
  Regression: `TestTheFilesGitIgnoresInACheckoutAreOfferedForCopying`, which compares every file of the checkout before and after, `TestListingWhatCouldBeCopiedRunsNothingOfTheCheckout`, `TestACheckoutThatIsNoLongerARepositoryOffersNothing`.
- What `show --json` prints is what `set --from` reads (`ReadRecipe`).
  A name it does not know is refused, because what was written under it would be lost without a word.
  Regression: `TestARecipeIsReadFromTheJSONItIsPrintedAs`.
- A command and a file name are text from outside: the command prints them through `printable`, and only a check runs a command.
  Regression: `TestWhatARecipeHoldsIsPrintedAsTextAndRunsNothing`.

## Adding a tool

`CONTRIBUTING.md` has the steps under "Adding a tool".
