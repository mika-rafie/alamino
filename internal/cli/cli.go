// Package cli is the alamino command. Each subcommand prints what the desktop
// app shows, from the same functions, so the two never give different answers.
package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/buildinfo"
)

// Run executes the command with the given arguments and returns the process
// exit code: 0 on success, 1 when the command failed.
func Run(args []string, stdout, stderr io.Writer) int {
	root := newRoot()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.Execute(); err != nil {
		fmt.Fprintln(stderr, "alamino:", err)
		return 1
	}
	return 0
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "alamino",
		Short: "Track your work and run the role pipeline on a project",
		Long: "alamino tracks the tasks you are doing and improves a project by moving each\n" +
			"change down a line of narrow roles, with its quality measured before and after.\n" +
			"This is the command-line program. The desktop app is alamino-app.",
		// An error is printed once, by Run. Usage is shown for a wrong
		// invocation only, never for a command that ran and failed.
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.AddCommand(newVersion())
	return root
}

func newVersion() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version of this program",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "alamino", buildinfo.String())
			return err
		},
	}
}
