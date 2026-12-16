//go:build !production

package frontend

import "io/fs"

// Assets reports that this program was built without the interface.
func Assets() (fs.FS, error) {
	return nil, ErrNotBuilt
}
