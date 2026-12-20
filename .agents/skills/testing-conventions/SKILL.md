---
name: testing-conventions
description: Use when adding or changing tests, test process isolation, the fake agent CLI, or recorded agent fixtures.
user-invocable: false
metadata:
  internal: true
---

# Testing conventions

## Isolation

- Prefer real git repositories in temp dirs over mocking git, as `initTestRepo` in `internal/git/git_test.go` does.
- Isolate filesystem and environment state with `t.TempDir()` and `t.Setenv()`.
- `paths.New()` refuses the default `~/.alamino` root under `go test`, so a test that touches app state must set `ALAMINO_HOME` to a temp dir.
  Only the test of the default path itself may set `ALAMINO_ALLOW_DEFAULT_ROOT_IN_TESTS=1`.
- `TestMain` in `internal/git` and `cmd/fakeagent` points `GIT_CONFIG_GLOBAL` at a nonexistent path in a temp directory and sets `GIT_CONFIG_NOSYSTEM=1`.
  The global override keeps fixture commits from following the developer's `commit.gpgsign`, and a `HOME` override alone does not isolate it because git also reads `$XDG_CONFIG_HOME/git/config`.
  The system override is there because some distributions ship `safe.bareRepository=explicit` in the system git config, which refuses git inside bare fixture repositories.
- The same two `TestMain` functions clear what git reads ahead of any config file: `GIT_CONFIG_COUNT`, `GIT_CONFIG_PARAMETERS`, `GIT_DIR`, the work tree, index and object variables, and the author and committer variables.
  Agent harnesses inject git config through `GIT_CONFIG_COUNT`, and a test run started from a git hook inherits `GIT_DIR` and the identity.
  A test that needs one of them sets it again with `t.Setenv`, as `setSafeBareRepositoryExplicit` does.
  Do the same in any new package whose tests run git.
- `internal/gittest` holds the same isolation as `gittest.Main`, for a new package: `internal/clone`, `internal/core` and `internal/cli` call it from their `TestMain`.
  A package that installs the fake gh too wraps one in the other: `os.Exit(gittest.With(func() int { return fakegh.With(m.Run) }))`.
- A repository many tests start from is made once in the test process with `gittest.Template` and copied for each test, as `shop` and `lockedShop` in `internal/core` and `internal/cli` are.
  Its build writes and commits files and reads nothing of the test, and the copies share their commit IDs.
- A test that opens a home starts from a database already brought up to date, which `dbtest.Put` copies in (`newCore` in `internal/core`, `useHome` in `internal/cli`), so the migration chain is not run again in every test; `internal/db` tests the chain itself.
  One test of each package starts from a home with no database, as a person's first run does, through `newFreshCore` or `useFreshHome`, and checks the file is its owner's alone.
- No test reads the sessions of whoever runs it.
  `newCore` in `internal/core` gives the agents a home of its own (`Core.sessions`), and `useHome` in `internal/cli` does it through the environment: the home folder, `CLAUDE_CONFIG_DIR` and `CODEX_HOME`.
  A new test that opens a core or runs the command goes through one of the two.
  It also makes repositories in temp folders (`gittest.NewRepo`) and stands one in for a repository on GitHub (`gittest.NewGitHub`): a global git config of the test's own carries a `url.<folder>.insteadOf` rule, so the code under test fetches a `github.com` address and reaches a folder on this machine.
  `GitHub.Missing` gives an address that leads to a folder that does not exist, for the case where origin cannot be reached.
  No test fetches from the network.
- `internal/agent` has no `TestMain`, so its tests that run git isolate per test through `identityAgentRepo` in `internal/agent/commit_identity_test.go`.
- A test that needs a global git config writes its own file and points `GIT_CONFIG_GLOBAL` at it with `t.Setenv`, as `internal/git/commit_identity_test.go` does.
- Production code must keep working without these overrides, which is why `internal/git` passes `--git-dir` for bare repositories.

## Platform traps

- Go applies an implicit GOOS constraint from a filename suffix, so a test file named `*_windows_test.go`, `*_linux_test.go`, or `*_darwin_test.go` compiles only on that platform.
  Give a platform-neutral test about Windows a different name.
- On Windows the test suite is bound by process spawns and not by compute, so git-backed packages cost ten to thirty times their Linux time.
  A git process takes about 30 ms to start on a Windows runner and 50 ms to run, and most of the time of a test of `internal/core` or `internal/cli` is spent in git, the test's own and the code's.
  So a test helper starts as few processes as it can: the helpers of `internal/gittest` write a config file in the place of a `git config` each, make a checkout with one `git clone`, and read the commit a commit wrote from its ref file.
  Keep the step that leaves the build and test trees out of Defender scanning in CI, whose comment owns the reason.
- Running the tests of `internal/core` in four processes side by side was tried, and the package took as long on every runner, and the other packages longer: the runners are bound by starting processes, not by waiting for them.
  Putting the git that Git for Windows' own `git.exe` starts first on the runner's PATH was tried too, and saved no time that showed above the noise of a runner.
  The way to a faster test is fewer processes, the test's own and those of the code under test.
- A Windows runner can be twice as slow as another one, so the times of two changes are compared from runs of both in the same workflow run, from `go test -json` (the `Elapsed` of each test).
- A test that gives a turn a short wall time, so that a turn that hangs is stopped, gives the turns that are meant to finish the default, since on a slow runner real work takes more than a couple of seconds.
- macOS checks a program the first time it runs, which takes from a tenth of a second to several seconds, so a new program started inside a window a test measures fails the test at random.
  A test writes every program it stands in for a real one (a fake agent command, `ps`, `git`, a hook) with `standin.Write`, which runs it once with `standin.WarmUp` before the test times anything.
  A built program, such as `cmd/fakeagent`, is put in place with `standin.Copy`, and must exit on `standin.WarmUp` itself.
  `TestEveryStandInIsWrittenByWrite` fails on a program written another way, and `notStandIns` names the few the code under test must never run.

## Fake agent CLI (`cmd/fakeagent`)

- `cmd/fakeagent` is one binary that picks its wire protocol from the basename of `argv[0]`: `claude`, `codex`, `grok`, `pi`, `antigravity` or `agy`, `opencode`, `copilot`, and `gh`.
- `FAKEAGENT_SCENARIO` names a YAML file that drives the responses, and without it the binary changes nothing and answers `done` (`defaultScenario`).
- `FAKEAGENT_LOG` receives one JSON object per invocation with the agent name, argv, prompt, cwd, and `PATH`, so a test can assert on exactly what was sent.
- The fake claude puts a session on every event: the one `--resume` names, or a new one each run.
- A scenario action's `env_files` writes a text to the file an environment variable names, as a helper command would, and `background` starts a process that outlives the agent in its working directory and keeps writing to the file a variable names, out of the agent's process group on Unix.
  The agent goes on only once that process has written, so a test can tell whether whatever ran the agent stopped it.
- `FAKEAGENT_FIXTURE` names a root of recorded wire output that is read from `<root>/<agent>/`, and a configured root with a missing file is an error (`readFixtureFile`).
- `extractCodexPrompt` in `cmd/fakeagent/codex.go` accepts both real codex argv shapes, `codex exec ... -` and `codex exec resume ... <id> -`, and reads the prompt from stdin.
  It mirrors the argv that `codexAgent.buildArgs` in `internal/agent/codex.go` builds.
- Under the name `gh` the binary is the fake of `internal/fakegh`, which answers for the repository in the file `FAKEAGENT_GH_FORGE` names and refuses everything without one, so a test cannot reach github.com through an installed `gh`.
  A test installs it with `fakegh.Install`, and the `github` skill owns it.

## Recorded fixtures (`cmd/recordfixture`)

- `go run ./cmd/recordfixture <claude|codex|opencode|antigravity> --out <dir>` records the real CLI's wire output, and every recording spends real API quota.
- `scrubBytes` in `cmd/recordfixture/scrub.go` replaces home and temp directory paths in what it records.
- The recordings are committed under `cmd/fakeagent/fixtures/<agent>/`, and `cmd/fakeagent/recorded_fixtures_test.go` replays each of them with `FAKEAGENT_FIXTURE=fixtures`.
  The fake opencode server loads only the `structured` recording, and the plain one is replayed through the rewrite functions.
- The parser fixtures live in `internal/agent/testdata/`.
- `internal/roleturn` launches the fake agent, built in its `TestMain` and given to the runner as the program of claude and copilot, and `internal/scm/github` launches the fake gh.
