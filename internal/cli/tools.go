package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/status"
)

func newTools() *cobra.Command {
	t := &cobra.Command{
		Use:   "tools",
		Short: "See and set up the tools that measure the quality of a project",
		Long: "alamino measures the quality of a project with three tools it carries: crapper scores\n" +
			"each function by its complexity and how much of it the tests cover, dryer finds\n" +
			"functions shaped like another, and mutator changes the code one place at a time to\n" +
			"find what the tests do not notice.\n\n" +
			"They are Python programs, and need Python " + strings.TrimPrefix(qualitytools.MinimumPython, "Python ") + " or later on this machine. Setting them\n" +
			"up makes their environment under alamino's own folder, and it is the one time\n" +
			"anything is fetched for them: they fetch nothing when they measure.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	t.AddCommand(newToolsStatus(), newToolsSetup())
	return t
}

func newToolsStatus() *cobra.Command {
	var asJSON bool
	show := &cobra.Command{
		Use:   "status",
		Short: "Say whether the tools are set up, and what is missing",
		Long: "Says whether the tools are set up: the Python they run on, their environment, the\n" +
			"grammars they parse with, and what a measurement needs that is not there. It changes\n" +
			"nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				tools, err := c.Tools(ctx)
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(cmd.OutOrStdout(), tools)
				}
				return printTools(cmd.OutOrStdout(), tools)
			})
		},
	}
	show.Flags().BoolVar(&asJSON, "json", false, "print the state of the tools as JSON")
	return show
}

func newToolsSetup() *cobra.Command {
	var asJSON bool
	setup := &cobra.Command{
		Use:   "setup",
		Short: "Set up the tools: their Python environment, their packages and their grammars",
		Long: "Makes what the tools need and is not there yet, under alamino's own folder: a Python\n" +
			"environment made from the Python on this machine, the two packages the tools need,\n" +
			"installed from PyPI and checked against the hashes alamino carries, the grammars the\n" +
			"tools parse with, fetched from the releases of tree-sitter-language-pack on GitHub,\n" +
			"and the tools themselves, written out of the program.\n\n" +
			"It is the one time alamino reaches PyPI or that host. What it runs prints to a log\n" +
			"file readable by you only. Ctrl-C stops it, and a setup that did not end says so in\n" +
			"alamino tools status until it is run again.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				out := cmd.OutOrStdout()
				current, err := c.Tools(ctx)
				if err != nil {
					return err
				}
				control, _ := current.Status.Control(status.SetUpTools)
				var ran func(qualitytools.Step)
				// The notice is for a setup that is about to run: a refused
				// one says only why.
				if !asJSON && control.Enabled {
					fmt.Fprintln(out, "Before it runs")
					for _, sentence := range core.ToolsNotice {
						fmt.Fprintf(out, "  %s\n", printable(sentence))
					}
					fmt.Fprintln(out)
					ran = func(step qualitytools.Step) {
						if step.Done {
							fmt.Fprintf(out, "  done     %s  %s\n", printable(step.Name), took(step.Millis))
						} else {
							fmt.Fprintf(out, "  there    %s\n", printable(step.Name))
						}
					}
				}
				tools, err := c.SetUpTools(ctx, core.SetupProgress{Ran: ran})
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(out, tools)
				}
				fmt.Fprintln(out)
				return printTools(out, tools)
			})
		},
	}
	setup.Flags().BoolVar(&asJSON, "json", false, "print the state of the tools as JSON once the setup ends")
	return setup
}

// printTools prints where the tools stand and what can be done with them.
func printTools(out io.Writer, t core.Tools) error {
	fmt.Fprintf(out, "The quality tools: %s.\n", strings.ToLower(t.Status.Label))
	switch {
	case t.Python == nil:
		fmt.Fprintln(out, "  Python    none that the tools run on")
	default:
		fmt.Fprintf(out, "  Python    %s (%s)\n", printable(t.Python.Version), printable(t.Python.Path))
	}
	grammars := "none"
	if len(t.Grammars) > 0 {
		grammars = strings.Join(t.Grammars, ", ")
	}
	fmt.Fprintf(out, "  Grammars  %s\n", printable(grammars))
	fmt.Fprintf(out, "  Set up    %s\n", moment(t.SetUpAt))
	fmt.Fprintf(out, "  Folder    %s\n", printable(t.Folder))
	if len(t.Status.Missing) > 0 {
		fmt.Fprintln(out, "\nWhat a measurement needs and is not there")
		for _, sentence := range t.Status.Missing {
			fmt.Fprintf(out, "  %s\n", printable(sentence))
		}
	}
	if t.Log != "" {
		fmt.Fprintf(out, "\nWhat the last setup printed is in %s.\n", printable(t.Log))
	}
	return printControls(out, t.Status.Controls, func(action status.Action) string {
		// A setup is stopped by the program that runs it, and Ctrl-C stops
		// the one this command runs.
		if action == status.StopSetup {
			return "Ctrl-C where alamino tools setup runs"
		}
		return "alamino tools setup"
	})
}
