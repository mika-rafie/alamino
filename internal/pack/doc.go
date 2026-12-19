// Package pack reads the packs of the role pipeline as data.
//
// A pack is a line of roles that a card goes down, as swarm-forge defines
// it: its configuration (swarmforge.conf), its constitution, its own
// articles and one role file per role, beside the articles all packs share.
// The order of a pack's roles is the order the board's lanes and the status
// line are drawn from, so no other package names a role.
//
// Open reads a library of packs from any fs.FS. Builtin is the library both
// programs carry: the two-pack, the four-pack and the six-pack, copied from
// swarm-forge into builtin/ by `go run ./build vendorpacks` and never edited
// by hand.
package pack
