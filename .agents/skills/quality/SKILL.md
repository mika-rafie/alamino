---
name: quality
description: Use when changing the quality tools alamino carries (crapper, dryer, mutator), their vendoring and patches, the setup of their Python environment and grammars, the status of the tools, a measurement of a project and its quality samples, the reading of what the tools write, or the alamino tools and alamino quality commands.
user-invocable: false
metadata:
  internal: true
---

# The quality tools

alamino measures the quality of a project with three Python tools by Uncle Bob: crapper (CRAP score per function), dryer (functions shaped like another) and mutator (mutation testing).
They are vendored into this repository at a pinned commit and carried inside both programs.
They need Python 3.11 or later on the machine, two packages from PyPI and the tree-sitter grammars, which a person sets up once with `alamino tools setup` or from Quality in the app.
A measurement (`alamino quality measure`, or Measure in the app) runs them on a project at the head of its default branch and keeps a quality sample.

## Owners

- `internal/qualitytools/qualitytools.go`: `Tools`, the pin of each tool and its patches, `VendoredFiles`, the embedded sources (`carried`), `Requirements`, `Digest`, `PackageIndex` and `GrammarManifest`.
- `internal/qualitytools/vendored/<tool>`: the tools as `go run ./build vendortools` wrote them, never edited by hand.
- `internal/qualitytools/patches`: one recorded patch per change to a tool, applied at vendoring, each with a paragraph that says why and when it goes.
- `internal/qualitytools/requirements.txt`: the two packages, each pinned to one version and to the hash of every wheel PyPI holds for it.
- `internal/qualitytools/run.py`: the one entry point, `run.py <tool> args`, run with `python -I`; a listed path that starts with a dash is given as `./path`, since no tool reads `--` (`TestAFileNamedLikeAnOptionIsGivenAsAFile`).
- `internal/qualitytools/grammars.py`: fetches the grammars named, and prints the ones there.
- `internal/qualitytools/python.go`: `FindPython`, `ALAMINO_PYTHON`, `ErrNoPython`.
- `internal/qualitytools/environment.go`: `Environment`, `Inspect` (`Facts`) and `Setup` (`Step`, told through `Progress` as each starts and ends), and the state file of what the setups made.
- `internal/qualitytools/toolstest`: fake wheels, a local grammar manifest and the requirements that pin them, for tests that set up without the network.
- `internal/status/status.go`: `OfTools`, whether the tools are ready, what is missing, and whether a setup can start or be stopped; `ToolsUse`, what uses the tools now.
- `internal/core/tools.go`: `Tools`, `SetUpTools`, `StopSetup`, `ToolsNotice`, the locks a setup and a measurement share (`lockTools`, `paths.ToolsLock`, `paths.ToolsRunning`), and `runningTools`, the one setup or measurement this program runs (`toolsUse`, `usedNow`, `stopTools`).
- `internal/lang/lang.go`: `Grammars`, the grammar names of each language.
- `internal/clone/worktree.go`: `SetExcluded`, which also excludes what the tools write in a working tree.
- `internal/cli/tools.go`: `alamino tools status` and `alamino tools setup`.
- `internal/qualitytools/run.go`: `Environment.Run`, one run of a tool in a working tree, and `Offline`, what every run has in its environment.
- `internal/quality`: reads `crap.edn`, `dry.edn`, the records of mutator (a small EDN reader), Go cover profiles and LCOV, and works out `Scores`. It runs nothing.
- `internal/survey/scope.go`: `Survey.Measured` and `Generated`, which files the tools are given, and `Survey.MeasuredLanguages`, the languages they measure.
- `internal/roleprompt/project.go`: the project article that tells a role the tools of each language and how to run them, from the top of the worktree as a measurement does (`packs` skill).
- `internal/lang/tool.go`: `Offline`, the variables that keep the tools of each ecosystem from fetching.
- `internal/lang/coverage.go`: `CoverageReports`, the one list of the places crapper reads coverage reports from, the unit an LCOV report is of, and `CoverageReport.Named`, which turns the name a report gives a file into its path (from the report's unit for a relative LCOV path, by the module a `go.mod` names for a cover profile).
- `internal/clone/clone.go`: `Changed`, the files a commit changed against its first parent, which mutator changes by default.
- `internal/status/status.go`: `OfMeasurement`, whether a project can be measured.
- `internal/core/measure.go`: `Quality`, `MeasureQuality`, `StopMeasurement`, `Sample`, and the order of a measurement in `measure`, which the end of a card calls too for its final commit and its base (the `card-end` skill).
- `internal/db/quality.go` and step 7 of `internal/db/migrate.go`: the `quality_sample` table.
- `internal/cli/quality.go`: `alamino quality measure` and `alamino quality show`.
- `frontend/src/Quality.tsx` and `frontend/src/toolruns.ts`: the Quality screen of the app, which shows what `tools status` and `quality show` give, and follows a setup and the measurements step by step; `internal/bridge` passes them on (`desktop-window` skill).
- `build/vendor.go`: the `vendortools` step.

## Invariants

- The vendored tools are what `vendortools` writes from the pinned commit and the patches, and nothing else.
  Updating a tool is a new pin and a new run of the step, never an edit in `vendored/`.
  Each licence file is kept beside its tool, and is written out with it.
  Regression: `TestEachToolIsVendoredAtItsPinWithItsLicence`, `TestEachPatchIsAppliedToItsVendoredTool`.
- `alamino tools setup` is the one action that reaches PyPI or the grammar host, and only when a person asks for it.
  pip runs with `--isolated --no-cache-dir --require-hashes --only-binary :all: --no-deps`, so nothing is built, nothing comes in that is not pinned by hash, and nothing is read from or written to the person's pip configuration or cache.
  The grammars go to `paths.ToolsGrammars`, never the person's cache folder: `grammarEnv` names the folder and the manifest.
  Regression: `TestASetupMakesEverythingUnderTheHomeAndNothingElsewhere`, `TestAPackageWhoseHashIsNotPinnedIsNotInstalled`.
- A tool runs as `<env python> -I <ToolsSource>/run.py <tool>`, so neither the person's `PYTHON*` variables nor a module in the folder it runs in is read.
- A setup writes the state file again, through a rename, before a step changes something (without what the step makes) and after it (with it), and sets `SetUpAt` only once every step ended well, in the same write that records the grammars.
  A setup that stopped half-way, however it stopped, reads as not set up, with only what it did not finish missing, and the next setup does only those steps.
  The state names the digest of the requirements and of the tools, so a program that carries other tools or other pins asks for a setup again.
  Regression: `TestASetupMakesEverythingUnderTheHomeAndNothingElsewhere`, `TestToolsThatAreSetUpAreNotSetUpAgain`, `TestASetupThatStoppedIsPickedUpWhereItWas`.
- The status of the tools is derived (`OfTools`) and never stored, and the core refuses a setup its control disables.
  Missing Python is said in plain words, with the version found when there is one that is too old.
  Regression: `TestTheToolsAreSetUpOnlyWhereThereIsAPythonAndOnlyWhenSomethingIsMissing`, `TestTheCoreDoesExactlyWhatTheToolsStatusEnables`, `TestNoPythonIsSaidPlainly`, `TestAPythonTooOldIsNamedAndPassedOver`.
- One setup or measurement runs at a time, across both programs, under `paths.ToolsLock`.
  It also holds `paths.ToolsRunning`, taken with `filelock.Wait`, and the status looks only at that one with `filelock.Held`, so a look never turns a setup or a measurement away (the pattern of a check).
  Asking the status makes no file.
  The status says what uses the tools (`ToolsUse`): a setup or a measurement of this program, which it can stop, or a run of another program, which only that program stops.
  A stop cancels the run's context: a stopped setup keeps what it finished, a stopped measurement keeps nothing, and `core.Close` stops either and waits until its working tree is gone.
  Regression: `TestOneSetupOrMeasurementRunsAtATime`, `TestASetupIsStoppedByTheProgramThatRunsIt`, `TestAMeasurementIsStoppedByTheProgramThatRunsIt`, `TestAMeasurementOfTheOtherProgramIsSeenAndNotStoppedHere`, `TestClosingTheCoreStopsItsSetup`, `TestClosingTheCoreStopsItsMeasurementAndLeavesNothing`, `TestALookAtTheToolsNeverTurnsASetupAway`, `TestToolsStatusSaysWhatIsMissingAndChangesNothing`.
- What a setup runs prints to `paths.ToolsLog`, owner-only and written anew, and nowhere else.
  The tools, the environment and the grammars are owner-only.
  Regression: `TestTheLogOfASetupIsReadableByItsOwnerOnly`, `TestTheToolsAreWrittenOutReadableByTheirOwnerOnly`.
- What the tools write in a working tree is in the exclude file of the app's clone, each pattern tied to where they write it (`/.metrics/`, `/target/coverage/`, `/target/mutator-backup/`, `/target/mutation-workers/`, and `**/target/coverage/go/` for the cover profile of a Go module), so no working tree sees it as new, a folder of the project with the same name elsewhere is still seen, and the person's checkout is never touched.
  Regression: `TestExcludedFilesAreNotSeenAsNewInAWorktree`.

- A measurement is refused when `OfMeasurement` disables it: tools not ready, structure not read, nothing in a language the tools read, recipe not confirmed as it is, or a setup or measurement running.
  It holds `paths.ToolsLock` and `paths.ToolsRunning` for its whole run.
  Regression: `TestTheCoreDoesExactlyWhatTheMeasurementStatusEnables`, `TestAMeasurementWaitsForNoOtherAndRefusesAnUnconfirmedRecipe`, `TestAProjectIsMeasuredOnlyWithItsToolsAndItsConfirmedRecipe`.
- A measurement runs in `paths.MeasureDir`, a detached worktree of the clone at the fetched head of the default branch, removed however it ends; it copies the recipe's files there as a check does, runs the recipe (installs, then tests and lints), and stops with nothing kept when an install failed or it was stopped.
  `measuredFiles` takes the names of the commit's files from one listing and reads only the first `survey.GeneratedHead` bytes of each from the tree, never a whole file and never one per git process (`TestTheMeasuredFilesAreReadFromTheTopOfTheTree`).
  Then crapper, dryer and mutator run one at a time, from the top of the tree, on the files of `measuredFiles` written to a list under `paths.QualityDir`, never on the command line and never through a shell.
  Regression: `TestAMeasurementRunsTheRecipeThenTheToolsAndKeepsTheirScores`.
- Every run of a tool has `Environment.Offline` in its environment: the grammar folder under the home, an unreachable grammar list, and `lang.Offline`.
  For Go, `GOPROXY=off` alone lets a module `GOPRIVATE` or `GONOPROXY` names be fetched from its repository, so those and `GONOSUMDB` get a pattern that names no module (an empty value would let go read the file `go env -w` writes), and `GOSUMDB` and `GOVCS` are off.
  Regression: `TestAMeasurementRunsTheRecipeThenTheToolsAndKeepsTheirScores` reads the environment each stand-in tool saw, and `TestGoReachesNoNetworkWhateverThePersonSet` asks go itself.
- mutator changes the measured files the commit changed, or the measured files `--mutate` names (any other is refused), with `--use-existing-coverage` and at most `mutationWorkers` at once.
  Its record (`.metrics/mutate`) is brought in from `paths.QualityDir` before the run and kept back after it, so the next run tries only what changed or lived.
  Exit 3, a mutant lived, is a run that passed.
  Regression: `TestMutationTriesTheNamedFilesAndKeepsItsRecordForTheNextTime`.
- The coverage of a sample is read from the reports in the places crapper reads, from the list of `internal/lang`, so a sample has a report exactly when crapper scored with one.
  A relative path in an LCOV report names a file of the unit the report is of, never any file that ends with it.
  Regression: `TestCoverageIsReadFromThePlacesTheVendoredCrapperReads`, `TestCoverageIsReadFromThePlacesCrapperReads`, `TestARelativePathInAReportIsReadFromItsUnit`.
- What the commands and the tools print goes to `paths.MeasureLog`, owner-only, and the sample holds scores, names of functions and files, and outcomes, never output.
  Two measurements of one commit give the same scores.
  Regression: `TestAMeasurementRunsTheRecipeThenTheToolsAndKeepsTheirScores`, `TestASecondMeasurementOfACommitGivesTheSameScores`.
- `quality_sample` is append-only per measurement; a score that could not be taken is NULL, not 0.
  A tool that did not run or did not pass takes no score: what it found is kept only when it passed and what it wrote was read whole, and `quality show` says the score was not taken and why, and `--json` gives it as null.
  Regression: `TestAQualitySampleIsStoredAndReadBackTheLastFirst`, `TestAToolThatDidNotPassTakesNoScore`, `TestAScoreNotTakenIsNotPrintedAsAZero`.
- What the command prints of a sample (a function, a file, a note) goes through `printable`, and the window shows it as text.
  The window compares a score with the sample before only when both name the same tools, and draws nothing for a score not taken.
  Regression: `TestASampleIsPrintedAsText`, `frontend/src/Quality.test.tsx`.

## Not done, on purpose

- A narrower test command per changed file for Python and JavaScript: mutator runs the whole suite of the unit there (`pytest`, `npm test`), because naming a file would mean splicing a path into `--test-command`, which mutator runs with a shell.
  Go is already narrow: mutator runs `go test` on the package of the file.
- Fetching a coverage tool a project does not install: crapper tries to install `coverage`, `pytest` or `@vitest/coverage-v8`, and the offline variables make that fail, so the language scores no coverage.

## Tests

A test that sets the tools up uses `toolstest.Sources`, which builds wheels of the two packages with a fake `tree_sitter_language_pack` that copies grammar files from a local manifest, so no test reaches the network.
A test of another package opens a core with those sources through `core.OpenWithSources`, and `toolstest.Waiting` makes a setup wait at the grammars, for a test that stops one.
A test that measures sets `Sources.Tools` to `toolstest.FakeTools`: stand-in crapper, dryer and mutator that write what the real ones write from the files they are given, and record their arguments, folder and environment under `toolstest.RecordVariable`.
`toolstest.Python` skips a test when Python 3.11 or later is not on the machine.
CI installs Python 3.11 in the toolchain action, so these tests run there on every system.

## Updating a tool

`CONTRIBUTING.md` has the steps under "Updating a quality tool".
