// Package pack reads the packs of the role pipeline as data.
//
// A pack is a line of roles that a card goes down, as swarm-forge defines
// it: its configuration (swarmforge.conf), its constitution, its own
// articles and one role file per role, beside the articles all packs share.
// The order of a pack's roles is the order the board's lanes and the status
// line are drawn from, so no other package names a role.
//
// The package reads what an fs.FS holds and carries no pack of its own.
package pack
