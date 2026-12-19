---
name: packs
description: Use when changing how a pack of the role pipeline is read, the swarmforge.conf grammar, the order of a pack's roles, its role files and articles, the fixture packs, or where the packs alamino offers come from.
user-invocable: false
metadata:
  internal: true
---

# Packs

A pack is a line of roles that a card goes down, as swarm-forge defines it.
`internal/pack` reads packs as data from an `fs.FS`, and carries none of its own.
Nothing calls it yet: the handoff engine, the board, the status line and the role runner of phase 3 will.

## Owners

- `internal/pack/config.go`: `ParseConfig`, the grammar of `swarmforge.conf`, `Role`, `Receive`, `Propagation`, `DefaultAgent`, `WorktreeMaster`, `WorktreeNone` and `ConfigError`.
- `internal/pack/pack.go`: `Open` and `Library`, the layout of a library (`SharedDir`, `PacksDir` and the names of a pack's files), and `Pack` with its roles in order, `Entry`, `Next`, `Last`, `CopiesBack`, `RolePrompt`, `Constitution` and `Articles`.
- `internal/pack/packtest`: the fixture library, `pair` (maker, checker) and `relay` (scout, maker, Polisher, warden, closer), written for alamino's tests.
- `internal/agentcfg`: `Known`, the agents a line may name besides `default`.

## The grammar

- A line is blank, a comment that starts with `#`, or `<window|window-invisible> <role> <agent> <worktree> [task|batch] [forward-only|back-one|back-all] [extra arguments...]`, with a `provider=NAME` token anywhere after the worktree.
  A line that names no mode takes `task` and `forward-only`, as in swarm-forge.
- The parse is stricter than swarm-forge's where swarm-forge would pass a mistake on to the agent: a mode out of its place or given twice, and a comment after a role, are refused instead of becoming extra arguments.
  A role name holds letters, digits and single inner hyphens, since it names a file and the case of a duplicate is refused.
  Regression: `TestWhatTheGrammarDoesNotAllowIsRefusedWithItsLine`.
- The agent is kept as written, in lower case, and `default` is left for the role runner to resolve to the app's default agent.
  A provider is refused on any agent but claude and `default`, so the runner must refuse it when `default` resolves to another agent.
  Whether the provider's settings file exists is a fact of the project, not of the pack, and is the runner's to check.
- Extra arguments are one per token and reach the agent as arguments, never through a shell.

## Invariants

- The order of a pack's roles is the order of its configuration, and the board's lanes and the status line are drawn from `RoleNames`.
  No program names a role of a pack: a pack with other roles needs no change in the code or the interface.
  Regression: `TestNoProgramNamesARoleOfAPack`, `TestTheRolesOfAPackComeInTheOrderOfItsConfiguration`.
- A role file is read from the folder of its pack only, never shared by role name across packs.
  A pack holds exactly one role file per role.
  Regression: `TestEachPackGivesARoleItsOwnRoleFile`.
- The shared articles and a pack's own are listed as one folder, and a pack may not carry an article of a shared name, so no pack replaces what they share.
  Regression: `TestAPackReadsTheSharedArticlesAndItsOwnAsOneFolder`, `TestWhatALibraryMayNotHoldIsRefusedWithItsFile`.
- A library is read whole or refused, with the file that is wrong.
- `CopiesBack` follows the sender's propagation: nothing for `forward-only`, the role before for `back-one`, every role before for `back-all`, never a role after.
  Regression: `TestTheCopiesBackFollowThePropagationOfTheSender`.

## Where the real packs come from

swarm-forge carries no licence, so no text of it (a role file, an article or a configuration) is copied into this repository, not even as a fixture.
Where the two-pack, the four-pack and the six-pack come from waits on the maintainer's decision about the licence, and until then the programs read no pack.
A test uses `packtest`, whose packs have role names of their own.
