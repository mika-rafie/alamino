package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/buildinfo"
)

func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runWith(t, "", args...)
}

// runWith runs the command with a text on its standard input.
func runWith(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = Run(context.Background(), args, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestVersionPrintsTheBuildVersion(t *testing.T) {
	code, stdout, stderr := run(t, "version")
	if code != 0 || stderr != "" {
		t.Fatalf("version: code %d, stderr %q", code, stderr)
	}
	if want := "alamino " + buildinfo.String() + "\n"; stdout != want {
		t.Errorf("version printed %q, want %q", stdout, want)
	}
}

func TestNoArgumentsPrintsHelpAndSucceeds(t *testing.T) {
	code, stdout, stderr := run(t)
	if code != 0 || stderr != "" {
		t.Fatalf("no arguments: code %d, stderr %q", code, stderr)
	}
	for _, want := range []string{"Usage:", "version", "alamino-app"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("help does not mention %q:\n%s", want, stdout)
		}
	}
}

func TestAnUnknownCommandFailsOnStderrOnly(t *testing.T) {
	code, stdout, stderr := run(t, "no-such-command")
	if code != 1 {
		t.Errorf("unknown command: code %d, want 1", code)
	}
	if stdout != "" {
		t.Errorf("unknown command wrote to stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "no-such-command") || strings.Count(stderr, "no-such-command") != 1 {
		t.Errorf("the error should name the command once, got %q", stderr)
	}
}

func TestVersionRefusesArguments(t *testing.T) {
	if code, _, stderr := run(t, "version", "extra"); code != 1 || stderr == "" {
		t.Errorf("version with an argument: code %d, stderr %q, want a failure with a message", code, stderr)
	}
}
