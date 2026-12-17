---
name: recipe
description: Use when changing how the setup recipe of a project is proposed, checked, stored, changed or shown, the tools table of internal/lang, the reading of CI workflows for commands, the listing of files a recipe could copy, or the alamino recipe commands.
user-invocable: false
metadata:
  internal: true
---

# The setup recipe of a project

A recipe says how a fresh working tree of a project is made ready: the commands that install, test and lint each folder, and the files git does not track that are copied in from the person's checkout.
It is proposed from the lockfiles and the CI workflows of the repository, and it is the person's from the moment they change a part.
What has landed proposes, shows, changes and stores a recipe.
Nothing runs one yet.

## Owners

- `internal/lang/tool.go`: the table of tools (`tools`), the programs that test or lint (`checks`), and what a script of a manifest is for (`scriptSteps`).
  `ToolOf` finds the tool of a unit from the files in its folder, `Tool.Commands` gives the commands it proposes, and `Tool.StepOf` says which step a command somebody else wrote belongs to.
- `internal/recipe/recipe.go`: `Recipe`, `Folder`, `Checked`, which is the one form a recipe is stored and returned in, `CheckedCopy`, `Stored`, and `Edit` with `Recipe.With`, a change of one part.
- `internal/recipe/propose.go`: `Propose`, from a survey and the files of the commit it was read from.
- `internal/recipe/workflow.go`: `runLines`, the plain commands the workflows run and the folder each runs in.
- `internal/core/recipe.go`: `Recipe`, `ProposedRecipe`, `SetRecipe`, `EditRecipe`, `ResetRecipe`, `CopyCandidates` and `ReadRecipe`.
- `internal/db/setup.go`: the `project_setup` table, one row for a project whose recipe a person changed.
- `internal/cli/recipe.go`: `alamino recipe show`, `set`, `reset` and `files`.

## Invariants

- The package `internal/recipe` reads files and runs nothing, and so does everything else that has landed.
  The commands of a recipe are shell strings, which is why a person will confirm them before the first run.
  Do not add a caller that runs one without that confirmation.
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
  The content of such a file is never read: the core only looks whether it is there (`isFile`), following a link, because it is the file a link points to that will be copied.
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
- A command and a file name are text from outside: the command prints them through `printable`.
  Regression: `TestWhatARecipeHoldsIsPrintedAsTextAndRunsNothing`.

## Adding a tool

`CONTRIBUTING.md` has the steps under "Adding a tool".
