// Package packtest carries packs written for alamino's tests, with role
// names of their own, so a test proves what it checks holds for any pack
// and names no role of a real one.
//
// The pair pack has two roles, maker and checker. The relay pack has five,
// scout, maker, Polisher, warden and closer, with every receive mode and
// propagation, and a maker with a role file of its own. The relay pack's
// project article has the sections of a carried pack's, and the pair pack
// has none.
package packtest

import (
	"embed"
	"io/fs"
	"testing"

	"github.com/mika-rafie/alamino/internal/pack"
)

//go:embed library
var library embed.FS

// FS returns the fixture library, laid out as pack.Open reads it.
func FS() fs.FS {
	sub, err := fs.Sub(library, "library")
	if err != nil {
		panic(err)
	}
	return sub
}

// Library opens the fixture library.
func Library(tb testing.TB) *pack.Library {
	tb.Helper()
	lib, err := pack.Open(FS())
	if err != nil {
		tb.Fatalf("open the fixture packs: %v", err)
	}
	return lib
}

// Pack returns the fixture pack of that name.
func Pack(tb testing.TB, name string) *pack.Pack {
	tb.Helper()
	p, ok := Library(tb).Pack(name)
	if !ok {
		tb.Fatalf("no fixture pack %q", name)
	}
	return p
}
