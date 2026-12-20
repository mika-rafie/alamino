// Package cli is the alamino command. Each subcommand prints what the desktop
// app shows, from the same functions, so the two never give different answers.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/buildinfo"
	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/paths"
)

// packsKey holds the packs a command carries in the place of the packs
// built in, under the context WithPacks returns.
type packsKey struct{}

// WithPacks returns a context under which Run carries the packs of lib in
// the place of the packs built into the program. The program never uses it:
// cmd/fixturealamino does, which the tests give the roles of a card that
// goes down a fixture pack.
func WithPacks(ctx context.Context, lib *pack.Library) context.Context {
	return context.WithValue(ctx, packsKey{}, lib)
}

// Run executes the command with the given arguments and returns the process
// exit code: 0 on success, 1 when the command failed, and the code a helper
// command of a role ends with as the role files say. Ending ctx stops a
// command that is waiting on git, and the command then cleans up after
// itself before it returns.
//
// Standard input is read only by a command that was asked to, such as
// task add --body -.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	root := newRoot()
	root.SetArgs(args)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.ExecuteContext(ctx)
	var exit *exitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		fmt.Fprintln(stderr, printableLines(exit.text))
		return exit.code
	}
	fmt.Fprintln(stderr, "alamino:", printable(err.Error()))
	return 1
}

// withCore opens the app's home and its database for one command, and closes
// them when the command is done. A command that needs neither, such as
// version, does not call it, so it works before anything exists.
func withCore(cmd *cobra.Command, run func(ctx context.Context, c *core.Core) error) error {
	home, err := paths.New()
	if err != nil {
		return err
	}
	c, err := core.Open(home)
	if err != nil {
		return err
	}
	defer c.Close()
	if lib, ok := cmd.Context().Value(packsKey{}).(*pack.Library); ok {
		c.UsePacks(lib)
	}
	return run(cmd.Context(), c)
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
	root.AddCommand(newVersion(), newProject(), newRecipe(), newTask(), newPlan(), newSession(), newStatus(), newTools(), newQuality(), newHandoff(), newCard(), newPR())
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
