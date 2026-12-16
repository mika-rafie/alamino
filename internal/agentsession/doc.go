// Package agentsession reads the session files that local coding agents
// (Claude Code, Codex CLI, OpenCode, Rovo Dev, Pi, and GitHub Copilot CLI)
// leave on the developer's machine.
//
// A Reader discovers the sessions that ran in one repository inside a time
// window, with their metadata only. Load reads the user and assistant turns
// of one session and leaves tool calls and tool results out.
package agentsession
