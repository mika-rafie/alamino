package pack

// Where the packs both programs carry come from. Robert C. Martin wrote
// swarm-forge, and alamino copies its packs from a fork of it.
const (
	Upstream = "https://github.com/unclebob/swarm-forge"
	Fork     = "https://github.com/mika-rafie/swarm-forge"
)

// BuiltinDir is the folder of this package that holds the packs both
// programs carry, as `go run ./build vendorpacks` writes it.
const BuiltinDir = "builtin"

// Source is one folder of swarm-forge copied into BuiltinDir.
type Source struct {
	// Into is the folder of the library it is written to.
	Into string
	// Branch and Commit are where it is read from. Commit is the pin; the
	// branch only says which line of the fork it is on.
	Branch string
	Commit string
	// From is the folder of swarm-forge it is read from, with everything in
	// it.
	From string
}

// Sources are the folders `go run ./build vendorpacks` copies, unchanged: the
// articles every pack shares from the main branch, and the swarmforge/
// folder of each pack's branch.
var Sources = []Source{
	{Into: SharedDir + "/" + ArticlesDir, Branch: "main", Commit: "75b2b129e7fe80da701271cba9a07df1f8efff92", From: "swarmforge/" + ArticlesDir},
	{Into: PacksDir + "/two-pack", Branch: "two-pack", Commit: "88b9dab58d588b80d9962a40217e442258eece42", From: "swarmforge"},
	{Into: PacksDir + "/four-pack", Branch: "four-pack", Commit: "ccc0e59b0571f5db10483f01ca8157660fedd795", From: "swarmforge"},
	{Into: PacksDir + "/six-pack", Branch: "six-pack", Commit: "8583f09fac22adfc5c996ffe2a7d6c177421e6bf", From: "swarmforge"},
}
