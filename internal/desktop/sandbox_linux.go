package desktop

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// usernsRestriction is "1" where AppArmor allows a user namespace only to a
// program with a profile. The file does not exist where AppArmor is not used.
const usernsRestriction = "/proc/sys/kernel/apparmor_restrict_unprivileged_userns"

func checkSandbox() error {
	return sandboxProblem(usernsRestricted(), tryBwrap)
}

func usernsRestricted() bool {
	value, err := os.ReadFile(usernsRestriction)
	return err == nil && strings.TrimSpace(string(value)) == "1"
}

// tryBwrap sets up the kind of sandbox WebKit sets up, around a program that
// does nothing. It runs as a child of this program, as WebKit's own does, so
// it is allowed exactly what WebKit will be allowed.
func tryBwrap() (string, error) {
	bwrap := "/usr/bin/bwrap" // where WebKitGTK looks for it
	if _, err := os.Stat(bwrap); err != nil {
		found, err := exec.LookPath("bwrap")
		if err != nil {
			return "", errNoProbe
		}
		bwrap = found
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var output bytes.Buffer
	cmd := exec.CommandContext(ctx, bwrap, "--unshare-user", "--ro-bind", "/", "/", "true")
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := cmd.Run()
	return strings.TrimSpace(output.String()), err
}
