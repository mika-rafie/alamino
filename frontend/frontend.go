// Package frontend holds the window's interface: a React app built by Vite
// into dist, and embedded into the desktop app.
//
// The built files are embedded only under the production build tag, so
// go build, go vet and go test work on a fresh checkout with no Node. The
// desktop app is always built with that tag, by make app.
package frontend

import "errors"

// ErrNotBuilt is returned by Assets in a program built without the production
// tag, which therefore carries no interface.
var ErrNotBuilt = errors.New("this build has no interface: build the app with make app")
