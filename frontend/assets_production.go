//go:build production

package frontend

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Assets returns the built interface, with index.html at its root.
func Assets() (fs.FS, error) {
	return fs.Sub(dist, "dist")
}
