---
name: github
description: Use when changing how the programs reach GitHub through gh, the pull request, check and workflow run operations of internal/scm, or the fake gh of internal/fakegh.
user-invocable: false
metadata:
  internal: true
---

# GitHub

GitHub is the one outside service besides fetching, reached through `gh` with the person's own login, and only for a project's own repository.
Its one caller is the end of a card (`internal/core/pullrequest.go`, the `card-end` skill), which opens, reads and merges the pull request of a card, and the README's "Security notes" say the programs reach GitHub through `gh`.

## Owners

- `internal/scm`: the types (`PullRequest`, `NewPR`, `Approved`, `Check`, `WorkflowRun`), the errors a merge refuses with, the `Host` interface, the body-length helpers (`prbody.go`), and the detection of a GitHub host that `internal/core/project.go` uses to register a project.
- `internal/scm/github`: `Host`, the one implementation.
  `github.go` runs gh, `pulls.go` creates, finds, reads, writes again, comments on, reads the comments of and merges a pull request, `checks.go` reads the checks and the workflow runs of a commit, and `names.go` checks what reaches gh.
- `internal/fakegh` and `cmd/fakeagent`: the fake gh the tests run against.
- `internal/result`: the title and the text of the pull request of a card, which `CreatePR` and `EditPR` are given (the `result` skill).

## The gh command of each operation

- `Available`: `gh auth status --hostname=<host>`.
- `CreatePR`: `gh pr create --repo=<repo> --base=<base> --head=<head> --title=<title> --body-file=-`, with the body on standard input.
- `OpenPR`: `gh pr list --repo=<repo> --head=<head> --state=open --json=number,url,headRefName,isCrossRepository --limit=30`.
- `PR`: `gh api --hostname=<host> graphql -f query=<pullRequestQuery> -f owner=<owner> -f name=<name> -F number=<n> [-f cursor=<c>]`, a page of 100 files at a time.
- `Checks`: `gh api --hostname=<host> graphql -f query=<checksQuery> -f owner=<owner> -f name=<name> -f oid=<commit> [-f cursor=<c>]`, then `WorkflowRuns`.
- `EditPR`: `gh pr edit <n> --repo=<repo> --title=<title> --body-file=-`, with the body on standard input, cut to what GitHub takes as for `CreatePR`, and gh's answer must be the address of that pull request.
- `Comment`: `gh pr comment <n> --repo=<repo> --body-file=-`, with the body on standard input, and gh's answer must be the address of a comment on that pull request, or the comment is not confirmed.
- `Comments`: `gh pr view <n> --repo=<repo> --json=comments`, the text of each comment the signed-in person wrote (`viewerDidAuthor`).
  gh gives every field of a comment whichever are asked for, so this one answer is read without refusing fields it does not know.
- `Merge`: `PR`, then `gh pr merge <n> --repo=<repo> --squash --delete-branch --match-head-commit=<head> [--subject=<subject>]`, then `PR` again.
- `WorkflowRuns`: `gh run list --repo=<repo> --commit=<commit> --limit=101 --json=...`.

`<repo>` is `owner/name` on github.com and `host/owner/name` on any other host.

## Invariants

- A `Host` is bound to one repository by `New`, which refuses anything that is not a host name and an `owner/name`, and no method takes a repository.
  A pull request is named by its number, and an address gh prints is read back only when it is one of that repository.
  A pull request whose head is in a fork is refused when it is read.
- Every value from outside reaches gh as one argument in the `--flag=value` form, or on standard input, and gh runs with no shell.
  A branch is checked by `checkBranch`, so it can be neither an option nor `owner:branch`, and a commit must be a full id.
  `-F` is used only for a number the code formats, because gh reads a file for a `-F` value that starts with `@`.
  Regressions: `TestAPullRequestIsCreatedWithItsBody`, `TestAPullRequestIsWrittenAgainWithItsBodyOnStandardInput`, `TestACommentGoesThroughUnchanged`, `TestCreatingRefusesWhatIsNotABranchOrATitle`.
- gh runs through `shellenv.ConfigureShellCommand` and `RunShellCommand`, under `callLimit`, with what it prints capped at `outputLimit`.
  Regression: `TestGhIsStoppedWithTheCallerAndAfterItsLimit`.
- gh runs in the folder given to `New`, never a checkout, with `GIT_CEILING_DIRECTORIES` set to it, because some gh commands run git in a repository they find there, and the person's checkout is only read.
  Its environment has `GH_TELEMETRY=0`, `DO_NOT_TRACK=1` and the update notifiers off, and drops `GH_REPO`, `GH_HOST` and what makes it print for a terminal.
  Regression: `TestEveryCallNamesTheRepositoryAndRunsWhereItIsTold`.
- What gh prints is decoded with `decode`, which refuses an unknown field, a wrong type and a second value, and every value is checked: a state or mergeable state GitHub does not give is an error, not a guess.
- An error quotes gh's standard error through `safepath.RedactText` and `safeurl.RedactText`, and never the arguments, which hold the person's text.
  Regression: `TestAnErrorQuotesGitHubWithoutHomeFoldersOrCredentials`.
- The checks are those of a commit, not of a pull request, so the head a caller shows and the checks it shows are of the same commit.
  A workflow run that made no check, such as one GitHub could not start, is a check of its own, and of the check runs of one workflow that share a name only the latest run is kept (`latestByName`, after `withRunsWithoutChecks`).
- `Merge` refuses with `scm.ErrNotOpen`, `ErrBaseChanged`, `ErrHeadChanged` or `ErrConflict` from a read just before, and merges nothing then.
  GitHub itself refuses a head that moved after that read, through `--match-head-commit`.
  A merge gh accepted that left the pull request open, as a merge queue does, is `ErrNotMerged`.
  Regressions: `TestMergeIsRefusedWhenTheHeadHasMoved`, `TestMergeIsRefusedWhenTheHeadMovesAsItIsMerged`, `TestMergeIsRefusedForWhatWasNotApproved`, `TestAMergeThatGitHubQueuesIsNotTakenForDone`.
- Whether Approve is enabled is decided by `internal/status` from what these reads return, never here.

## The fake gh

- `fakegh.Main` from `TestMain`, or `fakegh.With` inside `gittest.With` for a package that runs git too, then `fakegh.Install(t, host, repo)` in a test: it builds `cmd/fakeagent` as `gh` once per test process, from the folder and environment the tests started with, and puts it first on the PATH.
- `Fake.Over(dir)` makes the forge answer for a git repository on this machine: its branches are read from it on every call, and a merge writes the squash commit there and deletes the branch, so a test sees a push and a merge as GitHub would.
- The forge is a JSON file (`fakegh.Forge`) the fake reads and writes on every call.
  A test changes it with `Fake.Change` to push (`Forge.Push`), close a pull request, set a conflict, add checks or runs, make a command fail (`Forge.Fail`), make one do what it does and answer something else (`Forge.Prints`), make one wait for a file before it reads the forge, so the test acts while a caller waits on GitHub (`Forge.Waits`), land a push just before a merge (`PR.PushBeforeMerge`) or give the base a merge queue (`PR.MergeQueue`).
- `Fake.Calls` and `Fake.Last` return what each call was given: arguments, standard input, folder and the gh and git variables of its environment.
- The fake answers the two GraphQL queries by what they ask for, so a change to `pullRequestQuery` or `checksQuery` changes `internal/fakegh/api.go` too.
- It refuses a flag it does not know and a command without `--repo`, so a test fails when gh would be asked to guess.
