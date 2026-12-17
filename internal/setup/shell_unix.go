//go:build !windows

package setup

import (
	"context"
	"os/exec"
)

// shell makes the command that runs one line of a recipe: the system's own
// shell, which every Unix has at this path.
func shell(ctx context.Context, line string) *exec.Cmd {
	return exec.CommandContext(ctx, "/bin/sh", "-c", line)
}
