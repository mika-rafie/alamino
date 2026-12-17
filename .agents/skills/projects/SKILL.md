---
name: projects
description: Use when changing how a project is registered, the app's clone of it, the structure survey, the language table, or the pull request title convention.
user-invocable: false
metadata:
  internal: true
---

# Projects

A project is a repository on GitHub, registered from the person's checkout of it.

## Owners

- `internal/core/project.go`: `AddProject`, `RefreshProject`, `RemoveProject`, `SetProjectMission`, `SetProjectTitle`, and `readCheckout`, which is everything read from the person's checkout to register it.
  The plan files of a checkout are read by `RefreshPlans`, which the `plans` skill owns.
- `internal/clone`: the app's bare clone (`Ensure`, `DefaultBranch`, `Fetch`, `Remove`), the files of a commit as an `io/fs` file system (`Files`, `tree.go`), and `Address`, which takes a password or a token out of a remote address.
- `internal/survey`: `Read`, the structure of a project from the files of one commit, and `Stored`, which reads a survey back.
- `internal/lang`: the table of languages (`lang.go`), manifests and their dependency readers (`manifest.go`), and frameworks.
- `internal/title`: `Detect`, the title convention read from commit subjects, and `Convention.Checked`.
- `internal/db/project.go`: the `project` table.
- `internal/cli/project.go`: the `alamino project` commands, which print what the core returns.
- The window: `frontend/src/Projects.tsx` (the projects screen and its form) and `frontend/src/ProjectPanel.tsx` (one project, with every change the `project set`, `refresh` and `remove` commands make), through the methods of `internal/bridge` the `desktop-window` skill owns.

## Invariants

- The person's checkout is only read.
  `readCheckout` asks it for the main working tree and for the `origin` address as written in its config, and nothing else in the program runs git there.
  Regression: `TestRegisteringLeavesTheCheckoutAsItWas`, which also checks that its snapshot would see a fetch.
- A project is registered whole or not at all.
  The row is created first, because the clone's folder is named after its id, and `AddProject` removes the clone and then the row when a later step fails.
  Regression: `TestAFailedRegistrationLeavesNothingBehind`.
- An id is never used twice (`AUTOINCREMENT`), so a clone folder left behind can never be taken for another project's.
  Regression: `TestTheIDOfARemovedProjectIsNotUsedAgain`.
- `RemoveProject` deletes the clone before the row, so a folder that cannot be deleted still has an owner and the removal can be run again.
  The tasks of a project are deleted with it, so a project with open tasks is removed only when the person says so (`Removal.WithOpenTasks`, `--with-tasks`).
  The count that decides is a moment old, so the statement that deletes checks the condition again (`db.DeleteProjectWithoutOpenTasks`).
  Regression: `TestAProjectWithOpenTasksIsRemovedOnlyWhenToldTo`.
- No secret is stored.
  `clone.Address` runs before the address reaches the database or the clone's config.
  Regression: `TestATokenInTheOriginIsStoredNowhere` reads every file under the home for the token.
- Only GitHub is accepted, and the host is matched, never guessed (`scm.DetectProviderContext`).
  An origin must name exactly an owner and a name.
- The clone fetches one branch and no tag (`git.FetchRemoteBranch`), and its hooks are its own (`git.IsolateHooksPath`).
- Git is given ids and never names from the project: `Files` and `Subjects` refuse anything that is not a full object id, and a file's content is read by the id of its content.
- The survey reads through `io/fs` and never touches git, so its tests use `fstest.MapFS`.
  It gives the same answer for the same commit, with lists that are empty and never null, and `Stored` reads one back with lists too, because the window loops over them.
  Regression: `TestAStoredSurveyIsReadBackWithLists`.
- The window removes a project with open tasks only after a confirmation that counts them, and sends `withOpenTasks` only when it said they go; the core checks the count again as it deletes.
- A manifest under documents or examples (`asideFolders`) makes no unit, and a manifest with no source of its ecosystem next to it makes none either.
- A unit's dependencies come from the first manifest of its folder that names any, in the table's order.
  A `requirements.txt` next to a `pyproject.toml` that declares dependencies is the full list of what got installed, and reading it would take a library three levels down for a choice of the project.
- A file that is not what it claims to be becomes a note of the survey and never an error of the registration.
- `survey.Version` marks the shape of a stored survey.
  A stored survey of another version is shown as not read, and a refresh makes it again.
- The title convention is read with the first survey of a project and never again, because the person may have corrected it.
  A word such as `docs` that is both a conventional type and an area of the project counts as conventional when the convention is decided and is kept as a prefix when the project turns out to use prefixes.

## Adding to the table

`CONTRIBUTING.md`, "Adding a language or a framework", is the list of steps.
`TestTheTableIsWellFormed` fails on an extension or a package claimed twice, and on a language whose ecosystem has no manifest.
