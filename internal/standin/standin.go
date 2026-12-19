// Package standin writes the programs a test puts in the place of a real one,
// such as a fake agent command, ps or git.
//
// macOS checks a program the first time it runs, which takes from a tenth of
// a second to several seconds, more on a busy machine. A test that started a
// new program inside a time window it measures would measure that check and
// fail at random. Write runs every stand-in once, with WarmUp as its only
// argument, so the check is paid where the stand-in is written and not where
// it is timed. TestEveryStandInIsWrittenByWrite keeps a test from writing a
// program another way.
package standin

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// WarmUp is the argument that makes a stand-in exit at once. Write puts a
// line at the top of every stand-in that does so.
const WarmUp = "--alamino-test-warm-up"

// Write writes script as a program at path, runs it once with WarmUp, and
// returns path. The script is a shell script that starts with "#!", or a
// Windows batch file whose path ends in .cmd or .bat. Windows cannot start a
// shell script itself, so there one is written and not run: what runs it, such
// as the shell of Git for Windows for a hook, is not checked on a first run.
func Write(t testing.TB, path, script string) string {
	t.Helper()
	program, err := withWarmUpExit(path, script)
	if err != nil {
		t.Fatalf("stand-in %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(program), 0o700); err != nil {
		t.Fatalf("write stand-in %s: %v", path, err)
	}
	if runtime.GOOS == "windows" && strings.HasPrefix(script, "#!") {
		return path
	}
	warm := exec.Command(path, WarmUp)
	warm.Dir = filepath.Dir(path)
	if out, err := warm.CombinedOutput(); err != nil {
		t.Fatalf("run stand-in %s once: %v\n%s", path, err, out)
	}
	return path
}

// withWarmUpExit returns script with a first line that exits when WarmUp is
// the first argument. A shell script keeps its "#!" line first, since the
// system reads the interpreter from it.
func withWarmUpExit(path, script string) (string, error) {
	if strings.HasPrefix(script, "#!") {
		interpreter, rest, _ := strings.Cut(script, "\n")
		return interpreter + "\n[ \"$1\" = " + WarmUp + " ] && exit 0\n" + rest, nil
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cmd", ".bat":
		return "@if \"%~1\"==\"" + WarmUp + "\" exit /b 0\r\n" + script, nil
	}
	return "", errors.New("is neither a script that starts with #! nor a Windows batch file")
}
