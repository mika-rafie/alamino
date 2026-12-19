// Package shim writes the small POSIX shell scripts that put a command of
// the app on the PATH of a role under another name: the helper commands of
// the handoff engine, and the quality tools.
//
// A shell runs them, so on Windows a role needs a POSIX shell, the one Git
// for Windows carries, as its agent's shell.
package shim

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mika-rafie/alamino/internal/atomicfile"
)

// Header is the first lines of a script: the shell that runs it, and a line
// that says what it is.
func Header(what string) string {
	return "#!/bin/sh\n# Written by alamino: " + what + "\n"
}

// Path writes a path as the shell of Git for Windows reads it, with forward
// slashes, which the programs of Windows read too.
func Path(path string) string {
	if runtime.GOOS == "windows" {
		return filepath.ToSlash(path)
	}
	return path
}

// Quote writes a text as one word of a POSIX shell, read as written.
func Quote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// Export is the lines that set a variable to a value, read as written, and
// export it.
func Export(name, value string) string {
	return name + "=" + Quote(value) + "\nexport " + name + "\n"
}

// Write writes a script whole, readable and runnable by its owner only: next
// to its place first, then moved over it, so nothing ever runs half of one.
func Write(path, text string) error {
	next := path + ".next"
	if err := os.WriteFile(next, []byte(text), 0o700); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := os.Chmod(next, 0o700); err != nil {
		os.Remove(next)
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := atomicfile.Replace(next, path); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	return nil
}
