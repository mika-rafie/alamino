# Contributing

## Set up

You need [Go](https://go.dev/dl/) 1.26 or later.
To run the tests on Windows you also need a C compiler such as MinGW-w64 `gcc`, because the race detector needs one there.

## Before you push

```sh
make fmt
make lint
make test
```

On Windows there is no `make`: run `gofmt -l cmd internal`, `go vet ./...` and `go test -race ./...`.
CI runs the same checks on macOS, Windows and Linux for every pull request.

## Conventions

- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/), because release-please reads them to choose the next version and to write the changelog.
  A change that breaks a user is marked with `!`, as in `feat!:`.
- `CHANGELOG.md` and `.release-please-manifest.json` are written by release-please.
  Do not edit them by hand.
- The command-line program builds without cgo.
- In a workflow, every action is pinned to a full commit and every job names its own permissions.
- In Markdown, each sentence goes on its own line.

`AGENTS.md` holds what a coding agent needs to know before it works here, and `VISION.md` the principles a change is judged against.
