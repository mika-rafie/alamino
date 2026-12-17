//go:build windowcheck_open

package main

// The app is never built without its policy. The windowcheck_open tag belongs
// to the second build of the window check alone, so the line below names
// something that does not exist and stops the compiler. The window check step
// of the build confirms that it does.
var _ = theAppIsNeverBuiltWithoutItsPolicy
