# The packs of swarm-forge

These files are copied from swarm-forge (https://github.com/unclebob/swarm-forge), written by Robert C. Martin, through the fork https://github.com/mika-rafie/swarm-forge.
alamino's maintainer decided that alamino copies these files and changes them as it needs.
`go run ./build vendorpacks` writes this folder, and nothing in it is edited by hand.
A change is a new pin in `internal/pack/sources.go` and a new run of the step.
`MANIFEST` names the git blob of every file copied, and the tests check each file against it.

| Folder | Branch | Commit | Copied from |
| --- | --- | --- | --- |
| `shared/constitution/articles` | `main` | `75b2b129e7fe80da701271cba9a07df1f8efff92` | `swarmforge/constitution/articles` |
| `packs/two-pack` | `two-pack` | `88b9dab58d588b80d9962a40217e442258eece42` | `swarmforge` |
| `packs/four-pack` | `four-pack` | `ccc0e59b0571f5db10483f01ca8157660fedd795` | `swarmforge` |
| `packs/six-pack` | `six-pack` | `8583f09fac22adfc5c996ffe2a7d6c177421e6bf` | `swarmforge` |
