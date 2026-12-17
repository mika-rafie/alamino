package desktop

import (
	"errors"
	"fmt"
)

// errNoProbe says the sandbox could not be tried, so nothing is known.
var errNoProbe = errors.New("the sandbox cannot be tried here")

// sandboxProblem says why the webview's sandbox cannot start, or nil when
// nothing says that it cannot.
//
// WebKitGTK starts each of its helper processes in a sandbox made by bwrap,
// which needs a user namespace. Ubuntu 23.10 and later, and the systems built
// on them, allow one only to a program with an AppArmor profile. Without the
// profile WebKit does not report an error: it ends the whole program with a
// trap and a page of stack. So the same thing is tried first, and the reason
// is said in a sentence.
//
// It speaks up only where both signs agree: the system says it restricts user
// namespaces, and bwrap then fails. A system that restricts nothing is never
// refused on a guess.
func sandboxProblem(restricted bool, tryBwrap func() (output string, err error)) error {
	if !restricted {
		return nil
	}
	output, err := tryBwrap()
	if err == nil || errors.Is(err, errNoProbe) {
		return nil
	}
	if output == "" {
		output = err.Error()
	}
	return fmt.Errorf("the window cannot open, because the sandbox of the webview cannot start (%s). "+
		"This system lets a program set up a user namespace only when an AppArmor profile allows it. "+
		"The Linux section of the README installs the profile for the app, and CONTRIBUTING.md has the one for programs built from source", output)
}
