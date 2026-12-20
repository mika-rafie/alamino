# AGENTS.md

This file is for agentic coding tools working in this repo.

alamino is a desktop app and a command-line program that share their code.
`cmd/alamino-app` is the window (Wails v3 over the system webview) and `cmd/alamino` is the command-line program, which builds without cgo.
Implementation code lives under `internal/`, and the package names there are the layout map.
The interface is `frontend/` (React, TypeScript, Vite, pnpm).
Every build, lint, test, package and release step is a step of the Go program in `build/`: `go run ./build` lists them, and the `Makefile` gives them short names.

alamino is being rebuilt in phases, and the Status table of `README.md` says which have landed.
Several packages under `internal/` are kept for a later phase and have no caller yet (`agent`, `agentcfg`, `procreap`, `safepath` and others).
Do not delete one for being unused, and do not describe a feature of a phase that has not landed as if it existed.

Safest local verification sequence after non-trivial changes:

- `make fmt`
- `make lint`
- `make test`
- `make windowcheck` when touching `internal/desktop`, `internal/bridge`, `frontend/` or `cmd/windowcheck`
- `make package` when touching `build/` or what a release holds

## Where detail lives

- Principles a change is judged against: `VISION.md`.
- What a person installs and what stays exposed to them: `README.md`.
  Its "Security notes" must stay true, so a change that alters what is exposed updates them in the same pull request.
- Conventions and how a release is made: `CONTRIBUTING.md`.
- Per-area implementation maps (owning functions, invariants, regression lists): `.agents/skills/<area>/SKILL.md` (`.claude/skills` is a symlink to it).
  Read the matching skill before changing that area.
- What a release archive holds: `build/targets.go`.
- Never hand-edit `CHANGELOG.md`, which release-please wrote, or `frontend/bindings/` and `frontend/dist/`, which the build writes.
- Releases are paused: the release workflow and the release-please files live on the branch `release-parked`, and `main` makes no release.
  Do not bring them back unless asked.

## Invariants every change must keep

- This repository is public and the app is used on private projects.
  Never name or describe such a project in code, tests, fixtures, documents, commit messages or pull requests.
- The command-line program builds with `CGO_ENABLED=0`.
  `internal/desktop` is the only package that imports Wails, and nothing reachable from `cmd/alamino` may import it, `internal/bridge` or `frontend` (`TestTheCLIDoesNotDependOnTheWindow`).
- The window's content security policy (`internal/desktop/policy.go`) allows no inline script or style, no remote origin and no frame.
  Never loosen a directive to make something work, and give a new kind of content in the window a new check in `cmd/windowcheck`.
  Only the second build of the window check serves the window without its policy (the `windowcheck_open` tag), and the app refuses to compile with that tag.
  Owner: `desktop-window` skill.
- The webview's sandbox stays on.
  On Ubuntu it needs an AppArmor profile, which the Linux archive ships for `/opt/alamino/alamino-app` and the README installs.
  Never turn the sandbox or Ubuntu's restriction off to make a window open, in the app or in a workflow.
- What the page can ask of the Go side is the method list of `internal/bridge`, pinned by `TestTheWindowCanCallOnlyTheListedMethods`.
  Only `frontend/src/core.ts` imports the generated bindings or `@wailsio/runtime`.
- Text from outside (task text, pull request text, branch names, agent output) is shown as text and never as markup, and it reaches `git`, `gh` and agents as arguments or on standard input, never spliced into a shell command.
  The one line a shell runs is a command of a setup recipe that a person confirmed.
- No telemetry, no update check and no analytics client.
  The programs contact the origin of a registered project to fetch, and to push the branch of a card from the app's clone when its pull request is opened (`internal/clone`), and they reach GitHub only through `gh`, for that pull request (`internal/scm`, `card-end` skill).
  The one other place is reached only by the setup of the quality tools a person asks for (`alamino tools setup`, or Quality in the app): PyPI for the two packages pinned by hash in `internal/qualitytools/requirements.txt`, and the release host of the grammars.
  The tools fetch nothing when they measure, though the commands of a confirmed recipe reach what they reach.
  The README's "Security notes" say so, and a change that adds another place updates them.
- The quality tools (crapper, dryer, mutator) are vendored at a pinned commit under `internal/qualitytools/vendored` by `go run ./build vendortools`, with their licences and the patches of `internal/qualitytools/patches`, and are never edited by hand.
  Their environment, sources and grammars live under the home, and what they write in a working tree (`.metrics/`, `target/`) is excluded in the app's clone, never in the person's checkout.
  A measurement runs in a working tree of the clone that goes when it ends, only for a confirmed recipe, with the tools one at a time and the offline variables of `internal/lang`, and stores scores in `quality_sample`, never what a tool printed.
  Owner: `quality` skill.
- The person's checkout is only read: its origin address, the folder it is in, its plan files, which are opened as files with no git command, the names of the files git ignores in it, and the files a confirmed recipe copies.
  Never fetch into it, write to it, or run a git command there that takes a lock or starts a program the checkout names (`ignoredFiles` in `internal/core/recipe.go` shows how one is kept from it).
  Everything the app does with a repository happens in its own bare clone under the home (`internal/clone`).
  `TestRegisteringLeavesTheCheckoutAsItWas` compares every file of a checkout before and after.
- `internal/core` is what both programs call, and it holds the rules.
  `internal/cli` and `internal/bridge` only print or pass on what it returns.
- The status of a task is derived by `internal/status` from what is recorded, and never stored.
  Its answer holds every control, enabled or disabled with a reason.
  Both programs show that answer, and `internal/core` refuses an action whose control is disabled (`TestTheCoreDoesExactlyWhatTheStatusEnables`).
  The same package says whether an item of a plan can become a task, whether a recipe can be confirmed or checked (`TestTheCoreDoesExactlyWhatTheRecipeStatusEnables`), and whether the pull request of a card can be opened or approved (`TestTheCoreDoesExactlyWhatThePullRequestStatusEnables`).
  No other package decides a state, a lane or whether something can be done.
- Of a session a person ran with an agent, the programs read and store where it ran and when, and a pointer to its file.
  Never read, return or store what was said in it: `internal/agentsession` has no field for that, and `TestNothingOfWhatWasSaidInASessionIsStoredOrReturned` reads every file of the home after a capture.
  Owner: `sessions` skill.
- The roles of a started task run only in the run of the cards of `internal/core` (`RunCards`), which one program runs at a time by the engine lock: the app while it is open, or `alamino card run`.
  What follows a turn is read from what the role recorded with its helper commands, every automatic resume is bounded, and a turn stores how it went, never what its agent said.
  Owner: `cards` skill.
- A pack's roles and their order come from `internal/pack`, and no program names a role (`TestNoProgramNamesARoleOfAPack`).
  The packs copied from swarm-forge under `internal/pack/builtin` are written only by `go run ./build vendorpacks` and never edited by hand (`TestTheVendoredPacksAreWhatTheStepWrote`).
  Owner: `packs` skill.
- `internal/lang` is the one table of languages, manifests, frameworks and the tools that install and check a unit.
  No other package names a language or a tool.
- A setup recipe is proposed when it is read, from the stored survey and the app's clone, and stored only once a person changes or confirms it.
  It names each file to copy by its exact path.
  `internal/setup` is the one package that runs a line with a shell, and `internal/core` calls it only for a recipe confirmed as it is, by the fingerprint of what was shown, in a working tree under the home: one that goes when a check or a measurement ends, or the worktree of a card under `cards/<id>`, which its preparation makes ready and which goes when the card ends.
  What a command prints goes to an owner-only log and never to the database.
  Owner: `recipe` skill.
- What the command prints from outside (a person's text, a file name, a workflow's name, an error that quotes one) goes through `printable` in `internal/cli/text.go`, so a terminal obeys none of it.
- Everything the programs write goes under the home that `internal/paths` gives (`ALAMINO_HOME`, or `~/.alamino`), in folders and logs readable by their owner only.
  `paths.New()` refuses the default home under `go test`, so a test sets `ALAMINO_HOME` to a temp dir.
- `internal/db` is the one SQLite database of both programs.
  Its migration chain is append-only: a step that has shipped is never edited, and a database newer than the program is refused.
- `build/targets.go` is the one definition of a release.
  The package step, the check step and the README's install section all follow it, and tests fail when they disagree.
  Owner: `release-workflow` skill.
- In a workflow, every action is pinned to a full commit, every job names its own permissions, and nothing but a `matrix` value is pasted into a script (`build/workflows_test.go`).

## Test and CI conventions

- Run the Go tests through `make test` or `go run ./build test`.
  A direct `go test` of a package that links the window works, but on macOS it prints linker warnings about the deployment target that mean nothing.
- The tests of `frontend` under the `production` build tag read the built interface, so they need `make frontend` first, and `make test` does that.
- A package whose tests run git calls `gittest.Main` from its `TestMain`, and stands a local repository in for one on GitHub with `gittest.NewGitHub`.
  No test fetches from the network.
- CI runs lint, tests, the window check and the release archive on macOS, Windows and Linux, and on Linux it installs the archive with the README's own commands.
  Only macOS is ever checked by hand, so a change to the window or the build is not verified on the other two until CI has run.
- The rest is owned by the `testing-conventions` skill.

## Maintaining this file

Keep this file for knowledge useful to almost every future agent session in this project.
Do not repeat what the codebase already shows; point to the authoritative file or command instead.
Prefer rewriting or pruning existing entries over appending new ones.
When updating this file, preserve this bar for all agents and keep entries concise.
