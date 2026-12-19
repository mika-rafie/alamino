package pack

import (
	"embed"
	"io/fs"
	"sync"
)

//go:embed builtin
var builtin embed.FS

var openBuiltin = sync.OnceValues(func() (*Library, error) {
	sub, err := fs.Sub(builtin, BuiltinDir)
	if err != nil {
		return nil, err
	}
	return Open(sub)
})

// Builtin returns the packs both programs carry: the two-pack, the
// four-pack and the six-pack of swarm-forge.
func Builtin() (*Library, error) {
	return openBuiltin()
}
