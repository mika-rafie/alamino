---
name: plans
description: Use when changing how plan files are found, cut into items, stored, listed, or turned into tasks, or the alamino plan commands.
user-invocable: false
metadata:
  internal: true
---

# Plans

A plan file is a Markdown file of the person's checkout in which they wrote what they mean to do.
The file stays the source of truth.
The database holds a copy of its sections, called items, so that a task can point at the item it was made from.

## Owners

- `internal/plan`: `Find`, which finds the plan files of a folder by their name, `Parse`, which cuts a file into its items, and `Missing`, which says which of the paths an item names are not there.
  `CheckedPatterns` checks the names a person chose, and `DefaultPatterns` is the names used otherwise.
  The package reads through `io/fs` and knows nothing of git or of the database.
- `internal/core/plan.go`: `RefreshPlans`, the one place that opens a checkout for its plan files, `Plans`, `PlanItem`, `AddTaskFromPlanItem` and `SetProjectPlanPatterns`.
- `internal/db/plan.go`: the `plan`, `plan_item` and `task_link` tables, `StorePlans`, which replaces what is stored for a project in one transaction, and `CreateTaskFromPlanItem`.
- `internal/status`: `OfPlanItem`, which says whether an item can become a task and why not.
- `internal/cli/plan.go`: `alamino plan list` and `alamino plan show`.
  `alamino task add --plan-item` is in `internal/cli/task.go`, and `planItemCommands` says which command does each action on an item.
- The window: `RefreshPlans`, `Plans`, `PlanItem` and `AddTaskFromPlanItem` of `internal/bridge`, the Plans screen (`frontend/src/Plans.tsx`) and the panel of an item (`frontend/src/PlanItemPanel.tsx`).
  The screen reads the files when it opens and when asked, and on a change reads only what was stored, because a reading writes (the `desktop-window` skill).

## Invariants

- The checkout is only read, and no git command runs for plans.
  `RefreshPlans` opens the checkout as a root (`os.OpenRoot`), so a link inside it cannot lead the reading out of it.
  Regression: `TestReadingThePlansLeavesTheCheckoutAsItWas`, `TestALinkOutOfTheCheckoutIsNotFollowed`.
- A reading replaces what was stored, and listing reads again, so what a person sees is the files as they are.
- An item is known by its file and its anchor.
  The anchor is the slug of its heading under the slugs of the headings above it, so an item keeps its row, and its number, when text is added above it or its own text changes.
  A file with no heading is one item, with the anchor `plan`.
  Regression: `TestASectionReadAgainKeepsItsRow`, and the anchor tests of `internal/plan`.
- An item that left its file is deleted, unless a task was made from it: then it is kept, marked gone since the reading that first missed it, and listed after the items still in the file.
  The same holds for a file.
  Regression: `TestASectionThatIsGoneIsDeletedUnlessATaskWasMadeFromIt`, `TestAPlanFileThatIsGoneIsDeletedUnlessATaskWasMadeFromIt`.
- An item becomes a task once at a time: `OfPlanItem` disables the control while a task made from it is open, and when the item is gone.
  The core refuses with a `*core.Refusal` that carries that control.
  The condition is also part of the statement that stores the task, because the window and the command are two programs on one database.
  Regression: `TestATaskIsMadeFromAnItemOfAPlan`, `TestATaskIsMadeFromASectionOnlyWhileItIsFree`.
- A task made from an item has the title of the item as its title and the text of the item as its body.
  A text longer than a body may be is cut at the end of a line, and its last line says where the rest is (`bodyFrom`).
- A checkout that cannot be read is the `Problem` of its reading and not an error, so the plans of the other projects are still read, and what was stored for it is kept.
  The command prints what it could and then fails.
  Regression: `TestACheckoutThatCannotBeReadIsAProblemOfItsReadingOnly`.
- "Missing" means not in the checkout, and says no more: the path may be gone since the plan was written, or not made yet.
  Only a text between backticks with a slash in it, whose first folder exists at the top of the checkout, is taken for a path.
- The search is bounded: `maxDepth` folders deep, `maxEntries` entries, `MaxFileSize` per file, and neither dot folders nor `skippedFolders`.
  What is left out is a `Note` of the reading, which the command prints under "Left out".
- The text of a plan comes from outside.
  The command prints a title or a path through `printable` and a text through `printableLines`.
  The window shows it as plain text and does not draw its Markdown: drawing it would be a new kind of content, with its own check in `cmd/windowcheck`.
  Regression: `TestTheTextOfAPlanIsPrintedAsTypedAndDoesNothing`, and the "as it was typed" tests of `Plans.test.tsx` and `PlanItemPanel.test.tsx`.
- What the window loops over is never null: a reading with nothing has empty lists.
  Regression: `TestAProjectWithNoPlanFileReadsAsEmptyLists`.

## Adding an action on an item

1. Add the `Action` to `internal/status/status.go`, and say in `OfPlanItem` when it is enabled and why it is not.
2. Add the function that does it to `internal/core/plan.go`, and make it go through the control first, as `freePlanItem` does.
3. Add its command to `planItemCommands` in `internal/cli/plan.go`, or leave it out when it is done in the app only: `plan show` then says "in the app".
4. Add its method to `internal/bridge` and its call to the item panel's `Controls`, or the window says the command can do it and it cannot yet.
