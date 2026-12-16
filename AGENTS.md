# AGENTS.md

This file is for agentic coding tools working in this repo.

alamino is being rebuilt as a desktop app with a command-line companion, in phases.
Today the repository holds the command-line program, `cmd/alamino`, and the packages kept from the product it replaces.
Implementation code lives under `internal/`, and the package names there are the layout map.
Build, test and lint commands are owned by the `Makefile`.

Several packages under `internal/` are kept for a later phase and have no caller yet (`agent`, `agentcfg`, `agentsession`, `git`, `scm`, `procreap`, `safepath` and others).
Do not delete one for being unused, and do not describe a feature of a phase that has not landed as if it existed.

Safest local verification sequence after non-trivial changes:

- `make fmt`
- `make lint`
- `make test`
- `make build`

## Where detail lives

- Principles a change is judged against: `VISION.md`.
- What exists today: `README.md`.
- Conventions: `CONTRIBUTING.md`.
- Per-area implementation maps (owning functions, invariants, regression lists): `.agents/skills/<area>/SKILL.md` (`.claude/skills` is a symlink to it).
  Read the matching skill before changing that area.
- Never hand-edit `CHANGELOG.md` or `.release-please-manifest.json`, which release-please writes.

## Invariants every change must keep

- This repository is public and the app is used on private projects.
  Never name or describe such a project in code, tests, fixtures, documents, commit messages or pull requests.
- The command-line program builds with `CGO_ENABLED=0`.
- Text from outside (task text, pull request text, branch names, agent output) reaches `git`, `gh` and agents as arguments or on standard input, never spliced into a shell command.
- No telemetry, no update check and no analytics client.
- Everything the program writes goes under the home that `internal/paths` gives (`ALAMINO_HOME`, or `~/.alamino`), in folders and logs readable by their owner only.
  `paths.New()` refuses the default home under `go test`, so a test sets `ALAMINO_HOME` to a temp dir.
- `internal/db` is the one SQLite database.
  Its migration chain is append-only: a step that has shipped is never edited, and a database newer than the program is refused.
- In a workflow, every action is pinned to a full commit and every job names its own permissions.

## Test and CI conventions

- CI runs lint and the tests on macOS, Windows and Linux.
- The rest is owned by the `testing-conventions` skill.

## Maintaining this file

Keep this file for knowledge useful to almost every future agent session in this project.
Do not repeat what the codebase already shows; point to the authoritative file or command instead.
Prefer rewriting or pruning existing entries over appending new ones.
When updating this file, preserve this bar for all agents and keep entries concise.
