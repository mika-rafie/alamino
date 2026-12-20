---
name: result
description: Use when changing the title or the text of the pull request a fully run card opens, its sections, what each says when a fact is missing, how text from outside is put in its Markdown, or how a long text is cut to GitHub's limit.
user-invocable: false
metadata:
  internal: true
---

# The pull request of a card

`internal/result` writes the title and the text of the pull request a fully run card opens, from what was recorded of the card and nothing else.
It is pure: no database, no git, no agent call.
`compose` in `internal/core/pullrequest.go` fills its `Facts` from the records and hands what it returns to `CreatePR` of `internal/scm`, or to `EditPR` when an open pull request is brought up to date (the `card-end` and `github` skills).
A role's agent, tokens and wall time come from the turns the runner of cards recorded (`roleRuns`), and a role with no ended turn says those are not recorded.
No summary is drafted, so the text lists the changed files.

## Owners

- `result.go`: `Facts` and the types in it, `PullRequest`, and `Compose`.
- `title.go`: `composeTitle`, the title in the convention of the project (`internal/title`), and `MaxTitleChars`.
- `sections.go`: the five sections, in their order, and what each says when a fact is missing.
- `scores.go`: the scores the body shows, and which way of each is worse.
- `markdown.go`: `clean`, `line`, `code` and `fenced`, the only ways text from outside reaches the body.
- `fit.go`: `part`, the ranks, and `body.fit`, which cuts the body to the limit.
- `format.go`: counts, numbers and durations, as the command-line program writes them.

## What the caller records

- The task's title and text, and the project's title convention.
- The pack's name, the pack recommended for the project, the reasons recorded with the recommendation, and whether it was made from the survey alone.
- Per role, in the order of the pack: the agent the role ran with as resolved, its commits on the card's branch, the audits its handoffs went through, the tokens of its runs and whether every run reported them, and their wall time.
- `Author`, the role that writes the change the task asks for.
  No program names a role, so the caller takes it from the pack, and the body says it is not known when it is empty.
- `Updated`, that the card's branch was updated from the default branch: its diff and its measurement before are then of the commit of the default branch it last merged, and the text says so.
  Regression: `TestACardUpdatedFromItsBaseIsComparedWithTheCommitItWasUpdatedFrom`.
- The files of the final diff against the commit the card started from, or was last updated from, with their lines added and deleted or that they are binary (`git diff --numstat`), and the roles whose commits changed each, a merge counting for what it wrote itself.
- The measurement of the commit the card started from, or was last updated from, and of the final commit (`core.Sample`): commit, tools digest (empty when the tools did not run), scores, survivors, the commands of the recipe and the runs of the tools.
- An optional summary drafted from the final diff.

## Invariants

- The sections are Intent, What Changed, Risk Assessment, Testing and Pipeline, as second-level headings, in that order, and there is no other heading.
  Regression: `checkStructure`, run on every body the tests compose.
- Every section is stated from facts.
  A fact that was not recorded is said to be missing in plain words, never shown as a zero, and a score not taken is "not taken".
  Regression: `TestAMissingFactIsSaidPlainly`.
- A quality tool that did not run (`setup.Skipped`) did not fail: the checks that did not pass count only what ran, and each such tool is listed as not measured with the note of its run, the tools of one note together.
  The one note the body writes as it is is `ToolsNotSetUp`, which `internal/core/measure.go` records, and any other is text from outside.
  Regression: `TestAToolThatWasNotSetUpIsNotMeasuredRatherThanFailed`.
- The Risk Assessment holds measured facts only: size and areas of the diff, the files changed only by roles after `Author`, the files no recorded role changed, the scores that got worse or were not taken again, the surviving mutants, the checks that did not pass and the tools that did not run.
  It gives no level of risk, since nothing measures one.
  Regression: `TestTheFilesChangedOnlyAfterTheAuthorAreNamed`.
- Two measurements are compared only when they name the same tools, as in the window.
  Regression: `TestScoresAreComparedOnlyWhenBothCommitsWereMeasuredByTheSameTools`.
- Text from outside (task, summary, reasons, paths, names, commands, commits, and any value of a record that is not one the package knows) reaches the body only through `code` or `fenced`.
  A code span and a fence are delimited by one backtick or tilde more than the longest run in the text, a line has its line breaks and controls taken out and is at most `maxInline` runes, and control characters and direction overrides become U+FFFD.
  GitHub renders no markup, link, mention or issue reference in code, so nothing a person or an agent wrote can notify anyone or link to an issue.
  Regression: `TestTextFromOutsideIsShownAsText`, which renders a body of hostile values with goldmark and finds every one of them in code only.
- No table holds text from outside, because a pipe in a cell splits it even in a code span.
- There is no agent signature and no co-author line.
  Regression: `TestNoSignatureAndNoCoAuthor`.
- No role is named in the code: the golden bodies are of the two-pack and of the fixture pack `relay`, whose author is not its first role.
  Regression: `TestTheBodyOfACardOfTheTwoPack`, `TestTheBodyOfACardOfAPackWithOtherRoles`, `TestNoProgramNamesARoleOfAPack`.
- A title is one clean line within `MaxTitleChars`, and a task without a title or a convention that is not valid is an error.
  A prefix is taken only from an area of the changed files, and a title without one is said in the Risk Assessment.
  Regression: `TestTheTitleFollowsTheConventionOfTheProject`, `TestATitleWithNoPrefixIsSaidInTheRisks`.

## How a long text is cut

- A body is at most `scm.MaxPRBodyChars`, counted as `scm.PRBodyLen` counts.
- What can grow is a part: a fenced text, cut into its lines and into pieces of `chunk` runes, or a list, cut into its items.
  Everything else is fixed and bounded.
- While the body is too long, the part of the lowest rank keeps the most of its pieces that fits, or none, and then the next.
  The ranks, from the first cut to the last: the drafted summary, the list of changed files, the commands of the test run, the reasons of the recommendation, the task, the areas, the surviving mutants, the failed checks, the files no role changed, the roles, and the files changed only after the author.
- A part that was cut says what it left out, as a count of characters or of items.
- `scm.ClampPRBody` is the last resort, and only a limit far below GitHub's reaches it.
  Regression: `TestALongBodyIsCutByItsPartsWithinTheLimit`, `TestWhatMattersLeastIsCutFirst`, `TestAOneLineTextIsCutCloseToTheLimit`.

## The golden bodies

`testdata/two-pack.md` and `testdata/relay.md` are whole pull requests, title first.
After a change of the text on purpose, write them again with `go test ./internal/result -update` and read the diff.
