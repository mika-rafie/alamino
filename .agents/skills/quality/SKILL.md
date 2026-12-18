---
name: quality
description: Use when changing the quality tools alamino carries (crapper, dryer, mutator), their vendoring and patches, the setup of their Python environment and grammars, the status of the tools, or the alamino tools commands.
user-invocable: false
metadata:
  internal: true
---

# The quality tools

alamino measures the quality of a project with three Python tools by Uncle Bob: crapper (CRAP score per function), dryer (functions shaped like another) and mutator (mutation testing).
They are vendored into this repository at a pinned commit and carried inside both programs.
They need Python 3.11 or later on the machine, two packages from PyPI and the tree-sitter grammars, which a person sets up once with `alamino tools setup`.

## Owners

- `internal/qualitytools/qualitytools.go`: `Tools`, the pin of each tool and its patches, `VendoredFiles`, the embedded sources (`carried`), `Requirements`, `Digest`, `PackageIndex` and `GrammarManifest`.
- `internal/qualitytools/vendored/<tool>`: the tools as `go run ./build vendortools` wrote them, never edited by hand.
- `internal/qualitytools/patches`: one recorded patch per change to a tool, applied at vendoring, each with a paragraph that says why and when it goes.
- `internal/qualitytools/requirements.txt`: the two packages, each pinned to one version and to the hash of every wheel PyPI holds for it.
- `internal/qualitytools/run.py`: the one entry point, `run.py <tool> args`, run with `python -I`.
- `internal/qualitytools/grammars.py`: fetches the grammars named, and prints the ones there.
- `internal/qualitytools/python.go`: `FindPython`, `ALAMINO_PYTHON`, `ErrNoPython`.
- `internal/qualitytools/environment.go`: `Environment`, `Inspect` (`Facts`) and `Setup` (`Step`), and the state file of a setup that ended.
- `internal/qualitytools/toolstest`: fake wheels, a local grammar manifest and the requirements that pin them, for tests that set up without the network.
- `internal/status/status.go`: `OfTools`, whether the tools are ready, what is missing, and whether a setup can start.
- `internal/core/tools.go`: `Tools`, `SetUpTools`, `ToolsNotice`, and the lock a setup and a measurement share (`lockTools`, `paths.ToolsLock`).
- `internal/lang/lang.go`: `Grammars`, the grammar names of each language.
- `internal/clone/worktree.go`: `SetExcluded`, which also excludes what the tools write in a working tree.
- `internal/cli/tools.go`: `alamino tools status` and `alamino tools setup`.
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
- A setup removes the state file first and writes it, through a rename, only once every step ended well.
  A setup that stopped half-way reads as not set up, and the next setup does only the steps that are missing.
  The state names the digest of the requirements and of the tools, so a program that carries other tools or other pins asks for a setup again.
  Regression: `TestASetupMakesEverythingUnderTheHomeAndNothingElsewhere`, `TestToolsThatAreSetUpAreNotSetUpAgain`.
- The status of the tools is derived (`OfTools`) and never stored, and the core refuses a setup its control disables.
  Missing Python is said in plain words, with the version found when there is one that is too old.
  Regression: `TestTheToolsAreSetUpOnlyWhereThereIsAPythonAndOnlyWhenSomethingIsMissing`, `TestTheCoreDoesExactlyWhatTheToolsStatusEnables`, `TestNoPythonIsSaidPlainly`, `TestAPythonTooOldIsNamedAndPassedOver`.
- One setup or measurement runs at a time, across both programs, under `paths.ToolsLock`.
  Asking the status makes no file.
  Regression: `TestOneSetupOrMeasurementRunsAtATime`, `TestToolsStatusSaysWhatIsMissingAndChangesNothing`.
- What a setup runs prints to `paths.ToolsLog`, owner-only and written anew, and nowhere else.
  The tools, the environment and the grammars are owner-only.
  Regression: `TestTheLogOfASetupIsReadableByItsOwnerOnly`, `TestTheToolsAreWrittenOutReadableByTheirOwnerOnly`.
- What the tools write in a working tree (`.metrics/`, `target/`) is in the exclude file of the app's clone, so no working tree sees it as new, and the person's checkout is never touched.
  Regression: `TestExcludedFilesAreNotSeenAsNewInAWorktree`.

## Tests

A test that sets the tools up uses `toolstest.Sources`, which builds wheels of the two packages with a fake `tree_sitter_language_pack` that copies grammar files from a local manifest, so no test reaches the network.
`toolstest.Python` skips a test when Python 3.11 or later is not on the machine.
CI installs Python 3.11 in the toolchain action, so these tests run there on every system.

## Updating a tool

`CONTRIBUTING.md` has the steps under "Updating a quality tool".
