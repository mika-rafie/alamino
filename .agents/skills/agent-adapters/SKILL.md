---
name: agent-adapters
description: Use when changing an agent adapter, its argv or wire format, model and effort mapping, session resume, structured output handling, or agent liveness reporting.
user-invocable: false
metadata:
  internal: true
---

# Agent adapters

Owners: `internal/agent` (one adapter per harness CLI), `internal/agentcfg` (model and effort mapping), `internal/types/types.go` (agent names and ACP aliases).

## Model and effort

- `agent.NewWithOptions` is the constructor every caller reaches, and it calls `agentcfg.Validate` first, so a model or effort the harness cannot express is refused instead of silently dropped.
- The `harnesses` table and `acpHarness` in `internal/agentcfg/agentcfg.go` are the whole mapping.
  claude takes `--model` and `--effort`.
  codex takes `-m` and a `-c model_reasoning_effort=...` config override.
  grok takes `--model` and `--reasoning-effort`.
  copilot takes `--model` and `--effort`.
  pi takes `--model` and `--thinking`.
  opencode carries both in an HTTP request body and requires the `provider/model` form.
  rovodev and antigravity express neither.
  ACP targets (`cursor`, `devin`, `acp:<target>`) take the model as acpx `--model` and refuse effort.
- `agentcfg.NativeArgs` skips a knob that the caller's raw args already pin (`flagPinned`, `codexConfigPinned`), because harnesses resolve a repeated flag differently: first wins, last wins, or a hard error.
- `NewWithOptions` appends the mapped flags after the caller's raw `extraArgs`.
- OpenCode v2 (`opencode_v2.go`) sends the model as `id`, `providerID`, and `variant` in the `POST /api/session` body.
  OpenCode v1 (`messageBody` in `opencode_http.go`) sends `model{providerID, modelID}` and `variant` in the session-message body, because `opencode serve` exits with usage on an unknown flag.
- `agentcfg.ServedMatchesRequested` compares only the final path segment of the model id and never the provider.
- Regressions: `internal/agent/profile_test.go` and `internal/agentcfg/agentcfg_test.go`.

## Deadlines and liveness

- No adapter puts a deadline on an agent turn, so the caller's `ctx` is the only bound.
  Adapters bound only their own version probes, server health checks, and shutdown waits.
- `LifecyclePhaseActivity` (`internal/agent/lifecycle.go`) is emitted on a non-empty read of a native subprocess's stdout or stderr, throttled by `nativeAgentActivityInterval` (5s).
  Adapters forward only assistant prose to `RunOpts.OnChunk`, so a turn that emits only tool events is silent there, and the activity phase is what tells a working agent from a blocked one.
- Regressions: `TestPiAgent_ToolOnlyStreamStillReportsSubprocessLiveness`, `TestPiAgent_SilentSubprocessReportsNoLiveness`, `TestCodexAgent_RunCancelsSilentHang`.

## Sessions

- `RunOpts.Session` asks an adapter to start or resume a native session, and an adapter without support ignores it and runs cold.
  The caller detects that by an empty `Result.SessionID`.
- `agent.SupportsSessionResume` is true for claude, codex, grok, antigravity, and pi, and false for rovodev, opencode, copilot, and ACP targets (`TestSupportsSessionResume_PerAdapter`).
  `roleturn.Resumes` reads it, so the settings and the role runner say the same (`roleturn` skill).
- claude resumes with `--resume <id>` (`claudeAgent.buildArgs`).
- codex resumes with `codex exec resume <extraArgs> <id> - --json` (`codexAgent.buildArgs`).
  `codex exec resume` accepts fewer flags than `codex exec` (no `--color`, no `-s` or `--sandbox`), so `--color never` is added only on a fresh session.
  codex token usage is cumulative across a resumed thread, which the adapter reports as `Result.SessionUsageCumulative`.
- pi runs with `--no-session` when `Session` is nil and `--session <id>` on resume.
  `isPiSessionID` accepts only the full canonical UUID, because pi itself also accepts paths and partial ids and an ambiguous session must never be resumed.

## Structured output

- `agent.IsStructuredOutputRejected` means the turn completed but its final structured response was absent, malformed, or refused by the schema.
  Provider, process, and timeout failures are never marked that way.
- The marking sites are `finalizeTextResult` (text adapters), claude (`errNoStructuredOutput`), grok, pi (the strict path ended without calling its output tool alone), and opencode (`opencodeMessageFailure`).
- A claude result with a non-success subtype returns a plain `claude error: subtype=...` and is not a rejection.
- `parseClaudeEvents` keeps the latest accepted `StructuredOutput` tool submission and uses it when the final `result` event carries only prose.
- `codexFillNullableRequiredFields` writes explicit nulls for fields that were optional in the caller's schema and that codex omitted.
- `SchemaViolation.Field` is a dotted path without array indices, and it is empty when the whole output has the wrong type.
- A rejection is excluded from the unavailable-agent fallback (`internal/agent/fallback.go`) and from the quota check (`internal/agent/retry.go`).

## Environment

- `Options.Environment` (`runenv.Overlay`) reaches every adapter subprocess through `subprocessContext`.
  `RunOpts.Env` does not reach antigravity, so a caller that must reach every agent, as `internal/roleturn` does with `PATH`, sets `Options.Environment`.
- `runenv.Overlay.String` and `GoString` print variable names only, because a value can be a credential.

## Managed servers

- The rovodev and opencode servers are started by `internal/agent/server.go` in their own process group on Unix and with `winproc.Harden` on Windows.
- Their stdout and stderr go to the writer set by `agent.SetManagedServerOutput`, which defaults to `os.Stderr` and affects only servers started after the call.
- Nothing calls `SetManagedServerOutput` or `SetServerPIDsDir` today.

## Project instruction files

- `Options.DisableProjectSettings` asks an adapter to launch without the working repository's instruction files (`AGENTS.md`, `CLAUDE.md`) and project settings.
- codex adds `-c project_doc_max_bytes=0` and `--ignore-rules` unless the caller's args already set them.
- claude adds `--setting-sources user` unless the caller's args already pin `--setting-sources`.
- pi adds `--no-context-files` as its first argument.
- The `acp:omp` target is launched with a `--config` overlay plus `--no-rules`, `--no-skills`, and `--no-extensions`, and only when no raw ACP command override is set.
- grok only swaps its system prompt and is not verified, and the other adapters ignore the option.
- `agent.SuppressesProjectInstructions` reports whether that holds for an agent, and it fails closed: an adapter without a verified mechanism, a nil agent, or a wrapper with one member that does not suppress them is reported as not suppressing.
  A caller that needs the option to hold calls `agent.EnsureProjectInstructionsSuppressed` before launching, and only codex, claude, pi, and `acp:omp` pass it.

## Wrappers

- `agent.NewFallback` tries the next agent only when the current one is unavailable (it could not start, its server could not start, or it exited), and returns any other failure as it is.
- `agent.WithSteering` adds one preamble that keeps an agent's writes inside its worktree, and wrapping twice adds it once.
