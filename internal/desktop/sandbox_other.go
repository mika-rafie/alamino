//go:build !linux

package desktop

// checkSandbox has nothing to try: the webviews of macOS and Windows start
// their sandbox without asking anything of the program.
func checkSandbox() error { return nil }
