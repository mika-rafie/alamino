//go:build windows

package setup

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// shell makes the command that runs one line of a recipe: cmd.exe from the
// system folder, never one found in the working tree. The line is given to it
// as it was written, because cmd.exe reads its own command line and Go's
// quoting of arguments is not the one it reads. /d leaves out the AutoRun
// commands of the registry, and /s with the outer quotes keeps the line
// whole.
func shell(ctx context.Context, line string) *exec.Cmd {
	system := os.Getenv("SystemRoot")
	if system == "" {
		system = `C:\Windows`
	}
	cmd := exec.CommandContext(ctx, filepath.Join(system, "System32", "cmd.exe"))
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /s /c "` + line + `"`}
	return cmd
}
