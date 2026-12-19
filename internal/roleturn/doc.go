// Package roleturn runs one turn of a role: one headless run of the role's
// agent, in a card's worktree, through the adapters of internal/agent.
//
// A role is a headless agent run per inbound item. The same session is
// resumed for the audit step and for the answer to a question, and an agent
// that cannot resume is given a new run with a prompt the caller assembles
// for that. What a prompt says is the caller's: the runner sends it as it is,
// on standard input or as an argument as the adapter does, never through a
// shell.
//
// Everything a turn starts has an owner, a limit and an end. A Runner runs
// no more turns at one time than its cap, and a turn beyond it waits,
// queued, with its reason. A turn that passes its maximum wall time is
// stopped and ends TimedOut, a turn whose context ends is stopped, and
// before Run returns every process the turn left in the worktree is gone.
//
// The agent's output goes to the turn's live log under the home, readable by
// its owner only, and nowhere else. The Outcome holds how the turn ended,
// its session, its tokens and its wall time.
//
// A role asks the person a question through a helper command of the handoff
// engine, which records it. Whether a turn asked one is read by the caller
// from those records once Run returns, never from the runner.
package roleturn
