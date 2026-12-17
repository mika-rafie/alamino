---
name: release-workflow
description: Use when changing the build tool in build/, what a release archive holds, the CI or release workflows, or the checks a release must pass.
user-invocable: false
metadata:
  internal: true
---

# Build, release and workflows

Owners: `build/` (the Go program that builds, packages and checks), `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `.github/actions/toolchain`, `.github/actions/install-linux`.

## One set of steps

- Every build, lint, test, package and check step is a step of `go run ./build`, listed in `steps` in `build/main.go`.
  The `Makefile` only gives the steps short names, and the workflows call the steps directly, because the Windows runner has no `make`.
  Add a step there instead of writing shell in a workflow or in the `Makefile`.
- The build tool is run with `go run`, so it must compile without cgo and must not import `internal/desktop`.
  What it needs to know about the app's side it reads from source in a test, as `TestTheAppLogsTheLineTheTryStepWaitsFor` does.
- `windowEnv` in `build/steps.go` decides cgo for a program with the window: on for macOS and Linux, off for Windows, where Wails reaches WebView2 from Go.
  The command-line program is always built with `CGO_ENABLED=0` (`buildCLI`).
- `minimumMacOS` in `build/builder.go` is the one definition of the oldest macOS.
  It feeds the `Info.plist` template and the C and link flags (`macDeploymentEnv`), and it cannot be lower than what the Go toolchain itself targets, or every link prints a warning.
- The Wails tool that generates bindings and Windows resources is pinned by a module of its own, `build/wails3`, and run with `go tool -modfile` (`wailsTool`).
  Its `go.sum` pins every module the tool is built from, so no build asks a checksum server about them, and the tool's dependencies never decide a version the two programs are built with.
  `TestTheWailsToolIsTheReleaseGoModRequires` keeps the tool and the library at one release.
  Do not go back to `go run <tool>@<version>`: it verified 150 modules over the network in every job, and one failed lookup failed the job.

## What a release holds

- `targets` in `build/targets.go` is the one definition of a release: one archive per system, the folder at its top and every file in it.
  `package` builds an archive from it, `check` verifies an archive against it, and `try` runs what it holds.
- The app is built on the system it is for, because it needs that system's webview, so `package` only builds the host's archive (`hostTarget`).
- An archive must hold exactly its entries: an extra file fails `checkArchive` as surely as a missing one.
- `check` with no `-target` wants every archive and `checksums.txt`, and `checkChecksums` wants that file to list exactly the archives.
  That is what stops a release from being published half empty.
- `inspectProgram` reads the file format of each program, so a check on Linux can tell that a Windows program has the right subsystem: the command-line program must open a console and the app must not.
- `try` is the only step that runs the packed programs.
  It starts the app with a scratch `ALAMINO_HOME` and waits for the line `the window is ready` in the app's log, which `internal/desktop` writes when the page has loaded.
  It fails when another alamino app is open, because the app is single instance.
  It unpacks under `tmp/` in the repository and not under the system's temp folder, because the development AppArmor profile names the app unpacked there.
  With `-installed <folder>` it unpacks nothing and runs the programs where the archive was installed.

## Linux: one install folder

- `linuxInstallFolder` in `build/targets.go` is `/opt/alamino`, and the desktop entry and the AppArmor profile in the archive both name it (`TestTheLinuxArchiveIsMadeForTheFolderTheReadmeInstallsItTo`).
  It is a folder only root can write to, because the profile lets whatever program sits there set up a user namespace.
- `.github/actions/install-linux` installs the archive with the README's own `sudo` lines, and `TestCIInstallsOnLinuxWithTheReadmesCommands` keeps the two lists equal.
  Change an install command in both places, or the test fails.
- `ci.yml` and the `verify` job of `release.yml` then run `try -installed /opt/alamino`, which is the only thing that shows the shipped profile works where Ubuntu restricts user namespaces.
- `go run ./build apparmor` prints the profile for the programs built in a checkout (`devProfileFor`).
  The toolchain action loads it on Linux, so the window check and a plain `try` run under the same rule a person's system applies.
  Do not turn the restriction off in a workflow instead: that would hide exactly the failure a person on Ubuntu would meet.
- Archives are written with fixed entry order and one timestamp (`writeArchive`), and macOS bundles are signed ad hoc after the two architectures are joined with `lipo`.
  There is no Apple Developer ID signature, no notarization and no Windows code signature, and the README says so.

## Workflows

- Every action is pinned to a full commit with its version in a comment, every workflow starts from `permissions: {}`, every job names its permissions and a timeout, checkout never leaves the token in the git folder, and only a `matrix` value may be pasted into a script.
  `build/workflows_test.go` fails otherwise.
- `.github/actions/toolchain` is the one place that installs Go, Node, pnpm and the Linux libraries.
  The versions come from `go.mod` (the `toolchain` line), `frontend/.node-version` and the `packageManager` field of `frontend/package.json`.
  It also fetches every Go module once, with retries, so a network error fails that step and never a test.
- A step that opens a window runs under `dbus-run-session -- xvfb-run` on Linux, through the `display` value of the job's matrix.
  The session bus is not optional: without one the window opens after three waits of 25 seconds, which is most of the 90 seconds a step gives it.
- `release.yml`: release-please makes a draft release and its tag, `build` makes one archive per target on its own system, `upload` refuses to upload a set that `check` does not accept, and `verify` downloads the release's files and runs `check` and `try` on each system.
  On Linux `verify` installs only the runtime libraries the README names and installs the archive with the README's commands, so it also checks that part of the README.
- The release stays a draft, and no job publishes it.
  A draft can only be read with a token that may write, which is why `verify` has `contents: write`, and that token is given to the download step alone.
- The rows of the `build` and `verify` jobs must be the targets of `build/targets.go` (`TestTheReleaseWorkflowBuildsAndVerifiesEveryTarget`), and the README must name every archive (`TestTheReadmeNamesEveryArchive`).
- `CHANGELOG.md` and `.release-please-manifest.json` belong to release-please, and CI ignores a pull request that only touches them.
