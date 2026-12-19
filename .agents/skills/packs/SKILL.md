---
name: packs
description: Use when changing how a pack of the role pipeline is read, the swarmforge.conf grammar, the order of a pack's roles, its role files and articles, the packs both programs carry and their vendoring from swarm-forge, or the fixture packs.
user-invocable: false
metadata:
  internal: true
---

# Packs

A pack is a line of roles that a card goes down, as swarm-forge defines it.
`internal/pack` reads packs as data from an `fs.FS`, and carries the two-pack, the four-pack and the six-pack of swarm-forge.
Nothing calls it yet: the handoff engine, the board, the status line and the role runner of phase 3 will, and the programs carry the packs from then on.

## Owners

- `internal/pack/config.go`: `ParseConfig`, the grammar of `swarmforge.conf`, `Role`, `Receive`, `Propagation`, `DefaultAgent`, `WorktreeMaster`, `WorktreeNone` and `ConfigError`.
- `internal/pack/pack.go`: `Open` and `Library`, the layout of a library (`SharedDir`, `PacksDir` and the names of a pack's files), and `Pack` with its roles in order, `Entry`, `Next`, `Last`, `CopiesBack`, `RolePrompt`, `Constitution` and `Articles`.
- `internal/pack/sources.go`: `Sources`, the folder of swarm-forge each part of the library is copied from and its pinned commit, `Upstream` and `Fork`.
- `internal/pack/builtin.go`: `Builtin`, the library embedded from `internal/pack/builtin`.
- `internal/pack/builtin`: the packs as `go run ./build vendorpacks` wrote them, with a `README.md` of where they come from and a `MANIFEST` of the git blob of each file, never edited by hand.
- `build/packs.go`: the `vendorpacks` step, which reads a swarm-forge repository with `git ls-tree` and `git cat-file` only.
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
  Whether the provider's settings file exists is a fact of the project, not of the pack, and is the runner's to check: `roleturn.ForRole` resolves `default` and refuses a provider on another agent, and a turn fails when `.claude/providers/NAME.json` is not in the card's worktree.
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

## The packs both programs carry

- They are copied from swarm-forge, by Robert C. Martin, through the fork mika-rafie/swarm-forge: the articles every pack shares from the main branch, and the `swarmforge/` folder of each pack's branch.
  The maintainer decided that alamino copies these files and changes them as it needs.
- `internal/pack/builtin` is written only by `go run ./build vendorpacks`, from the pins of `Sources`, and never edited by hand.
  Each file is the git blob `MANIFEST` names, and the README and the `MANIFEST` are what the step writes.
  Regression: `TestTheVendoredPacksAreWhatTheStepWrote`, `TestTheStepCopiesEachFolderAtItsPinUnchanged`, and `TestTheStepWritesTheVendoredPacksAgain` when `ALAMINO_SWARMFORGE` names a swarm-forge repository.
- The step copies every file unchanged today.
  A change to a pack's text is kept as a recorded patch that the step applies, as `vendortools` does for the quality tools, and the patch machinery comes with the first one.
- `.gitattributes` marks the folder `-text`, so git stores and checks out each file byte for byte on every system.
- The library opens, and each pack gives the roles, receive modes and propagation of its configuration.
  Regression: `TestTheCarriedPacksGiveTheRolesOfTheirConfigurations`.
- A test of the pipeline uses `packtest`, whose packs have role names of their own, so it proves nothing depends on the names of the carried packs.
  `CONTRIBUTING.md` has the steps under "Updating the packs".
