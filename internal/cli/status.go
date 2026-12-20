package cli

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/core"
)

func newStatus() *cobra.Command {
	var (
		project string
		asJSON  bool
	)
	status := &cobra.Command{
		Use:   "status",
		Short: "Show where every task stands and what you can do with it",
		Long: "Prints the board of the app: for each project its tasks, lane after lane, each with\n" +
			"its status and what you can do with it now. The app shows the same answer, because\n" +
			"both ask the same function.\n\n" +
			"A task that was started has a card, which goes down the roles of its pack. Above the\n" +
			"tasks of a project come its cards, each with its line of steps: one step per role of its\n" +
			"pack, then the pull request, then the approval.\n" +
			"  " + stepLegend + "\n" +
			"What waits on you in any project is listed first.\n\n" +
			"Under the tasks of a project comes the work agents did in it outside alamino, branch\n" +
			"by branch, as alamino session capture last stored it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				board, err := c.Board(ctx, project)
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(cmd.OutOrStdout(), board)
				}
				return printBoard(cmd.OutOrStdout(), board)
			})
		},
	}
	status.Flags().StringVar(&project, "project", "", "show this project only")
	status.Flags().BoolVar(&asJSON, "json", false, "print the board as JSON")
	return status
}

func printBoard(out io.Writer, board core.Board) error {
	if len(board.Projects) == 0 {
		_, err := fmt.Fprintln(out, "No project is registered. Run alamino project add inside a checkout.")
		return err
	}
	if err := printAttention(out, board.Attention); err != nil {
		return err
	}
	for i, band := range board.Projects {
		if i > 0 {
			fmt.Fprintln(out)
		}
		fmt.Fprintf(out, "%s  %s\n", printable(band.Name), printable(band.Repo))
		if err := printCards(out, band); err != nil {
			return err
		}
		if err := printLanes(out, band); err != nil {
			return err
		}
		if err := printCaptured(out, band); err != nil {
			return err
		}
	}
	return nil
}

// printLanes prints the tasks of a project, lane after lane.
func printLanes(out io.Writer, band core.ProjectBoard) error {
	listed := 0
	for _, lane := range band.Lanes {
		listed += len(lane.Tasks) + lane.More
	}
	if listed == 0 {
		_, err := fmt.Fprintf(out, "  No task. Add one with alamino task add --project %s.\n", printable(band.Name))
		return err
	}
	// One table for the lanes of a project, so the columns line up from the
	// first lane to the last.
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "  ID\tLANE\tSTATUS\tYOU CAN\tTASK")
	var older []string
	for _, lane := range band.Lanes {
		for _, task := range lane.Tasks {
			fmt.Fprintf(table, "  %d\t%s\t%s\t%s\t%s\n",
				task.ID, laneName(lane), printable(task.Status.Label), enabledNames(task.Status), printable(task.Title))
		}
		if lane.More > 0 {
			older = append(older, fmt.Sprintf("  %s in %s not listed: alamino task list --all --project %s",
				counted(lane.More, "older task"), laneName(lane), printable(band.Name)))
		}
	}
	if err := table.Flush(); err != nil {
		return err
	}
	for _, line := range older {
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
}
