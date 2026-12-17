package cli

import (
	"context"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/status"
)

func newPlan() *cobra.Command {
	plan := &cobra.Command{
		Use:   "plan",
		Short: "Read the plan files of a project, and see what became a task",
		Long: "A plan file is a Markdown file of your checkout in which you wrote what you mean to do.\n" +
			"alamino finds the files by their name, *_plan.md and *next_step*.md unless you chose other\n" +
			"names with alamino project set --plans, and cuts each into its sections.\n" +
			"A section is an item, and an item can become a task of the backlog.\n\n" +
			"The files stay yours and stay what counts: alamino only reads them, each time you ask.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	plan.AddCommand(newPlanList(), newPlanShow())
	return plan
}

// planItemCommands is what a person types to do each action on an item of a
// plan, with the number of the item where the %d is. An action with no
// command here is done in the app.
var planItemCommands = map[status.Action]string{
	status.AddToBacklog: "alamino task add --plan-item %d",
}

func newPlanList() *cobra.Command {
	var (
		project string
		asJSON  bool
	)
	list := &cobra.Command{
		Use:   "list",
		Short: "Read the plan files again and list their items, of every project or of one",
		Long: "Reads the plan files in the checkout of every project, or of the one named, and lists\n" +
			"their items with the tasks made from them.\n\n" +
			"MISSING PATHS counts the paths an item names between backticks that are not in the\n" +
			"checkout: gone since the plan was written, or not made yet. alamino plan show lists them.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				readings, err := c.RefreshPlans(ctx, project)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					if err := printJSON(out, readings); err != nil {
						return err
					}
					return unread(readings)
				}
				if len(readings) == 0 {
					_, err := fmt.Fprintln(out, "No project is registered. Run alamino project add inside a checkout.")
					return err
				}
				for i, reading := range readings {
					if i > 0 {
						fmt.Fprintln(out)
					}
					if err := printReading(out, reading); err != nil {
						return err
					}
				}
				return unread(readings)
			})
		},
	}
	list.Flags().StringVar(&project, "project", "", "read the plan files of this project only")
	list.Flags().BoolVar(&asJSON, "json", false, "print what was read as JSON")
	return list
}

// unread is the error of a listing in which a checkout could not be read, so
// that the command fails after it has printed what it could.
func unread(readings []core.PlanReading) error {
	var names []string
	for _, reading := range readings {
		if reading.Problem != "" {
			names = append(names, reading.Project)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return fmt.Errorf("the plan files of %s were not read", strings.Join(names, ", "))
}

func printReading(out io.Writer, reading core.PlanReading) error {
	fmt.Fprintln(out, printable(reading.Project))
	if reading.Problem != "" {
		fmt.Fprintf(out, "  Not read: %s.\n", printable(reading.Problem))
		if len(reading.Plans) > 0 {
			fmt.Fprintln(out, "  What follows is what was read the last time.")
		}
	} else if len(reading.Plans) == 0 {
		fmt.Fprintf(out, "  No plan file. alamino looks for %s: alamino project set %s --plans changes that.\n",
			printableList(reading.Patterns), printable(reading.Project))
	}

	for _, p := range reading.Plans {
		heading := printable(p.Path)
		if p.Title != path.Base(p.Path) {
			heading += ": " + printable(p.Title)
		}
		if p.GoneAt != nil {
			heading += " (no longer in the checkout)"
		}
		fmt.Fprintf(out, "  %s\n", heading)
		top := topLevel(p.Items)
		table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(table, "    ID\tTASKS\tMISSING PATHS\tITEM")
		for _, item := range p.Items {
			missing := "-"
			if len(item.Missing) > 0 {
				missing = strconv.Itoa(len(item.Missing))
			}
			fmt.Fprintf(table, "    %d\t%s\t%s\t%s%s\n", item.ID, madeTasks(item.Tasks), missing,
				strings.Repeat("  ", max(item.Level-top, 0)), itemTitle(item))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}

	if len(reading.Notes) > 0 {
		fmt.Fprintln(out, "  Left out")
		table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, note := range reading.Notes {
			fmt.Fprintf(table, "    %s\t%s\n", printable(note.Path), printable(note.Problem))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}
	return nil
}

// topLevel is the level of the highest heading among the items of a file, so
// that the list starts at the margin whatever level the file starts at.
func topLevel(items []core.PlanItem) int {
	top := 0
	for _, item := range items {
		if item.Level > 0 && (top == 0 || item.Level < top) {
			top = item.Level
		}
	}
	return top
}

// itemTitle is the title of an item, which says so when the item has left
// its file.
func itemTitle(item core.PlanItem) string {
	if item.GoneAt != nil {
		return printable(item.Title) + " (no longer in the file)"
	}
	return printable(item.Title)
}

// madeTasks is the tasks made from an item on one line, each with its number
// and where it stands, or a dash when there is none.
func madeTasks(tasks []core.Task) string {
	if len(tasks) == 0 {
		return "-"
	}
	made := make([]string, len(tasks))
	for i, task := range tasks {
		made[i] = fmt.Sprintf("%d %s", task.ID, printable(task.Status.Label))
	}
	return strings.Join(made, ", ")
}

func newPlanShow() *cobra.Command {
	var asJSON bool
	show := &cobra.Command{
		Use:   "show <number>",
		Short: "Show an item of a plan as it was last read, and what you can do with it",
		Long: "Shows an item of a plan by the number alamino plan list gives it: its text as it was\n" +
			"last read, the tasks made from it, and the paths it names that are not in the checkout.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := planItemNumber(args[0])
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				p, err := c.PlanItem(ctx, id)
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(cmd.OutOrStdout(), p)
				}
				return printPlanItem(cmd.OutOrStdout(), p)
			})
		},
	}
	show.Flags().BoolVar(&asJSON, "json", false, "print the item, inside its plan, as JSON")
	return show
}

// planItemNumber reads the number of an item of a plan as a person types it.
func planItemNumber(typed string) (int64, error) {
	id, err := strconv.ParseInt(typed, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%q is not the number of an item of a plan: alamino plan list shows the numbers", typed)
	}
	return id, nil
}

// printPlanItem prints a plan that holds one item, as core.PlanItem returns
// it.
func printPlanItem(out io.Writer, p core.Plan) error {
	item := p.Items[0]
	fmt.Fprintf(out, "Item %d of %s: %s\n", item.ID, printable(p.Path), itemTitle(item))
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(table, "  project\t%s\n", printable(p.Project))
	fmt.Fprintf(table, "  plan\t%s\n", printable(p.Title))
	fmt.Fprintf(table, "  line\t%d\n", item.Line)
	fmt.Fprintf(table, "  read\t%s\n", moment(&p.ReadAt))
	fmt.Fprintf(table, "  tasks\t%s\n", madeTasks(item.Tasks))
	if err := table.Flush(); err != nil {
		return err
	}
	err := printControls(out, item.Controls, func(action status.Action) string {
		if command, has := planItemCommands[action]; has {
			return fmt.Sprintf(command, item.ID)
		}
		return "in the app"
	})
	if err != nil {
		return err
	}
	if len(item.Missing) > 0 {
		fmt.Fprintln(out, "\nNot in the checkout")
		for _, missing := range item.Missing {
			fmt.Fprintf(out, "  %s\n", printable(missing))
		}
	}
	if item.Text != "" {
		if _, err := fmt.Fprintf(out, "\n%s\n", printableLines(item.Text)); err != nil {
			return err
		}
	}
	return nil
}

// printControls prints what can be done and what cannot, each control on a
// line: an enabled one with the command that does it, a disabled one with
// its reason.
func printControls(out io.Writer, controls []status.Control, commandFor func(status.Action) string) error {
	var can, cannot [][2]string
	for _, control := range controls {
		if control.Enabled {
			can = append(can, [2]string{control.Label, commandFor(control.Action)})
		} else {
			cannot = append(cannot, [2]string{control.Label, control.Reason})
		}
	}
	for _, section := range []struct {
		heading string
		rows    [][2]string
	}{{"You can", can}, {"You cannot", cannot}} {
		if len(section.rows) == 0 {
			continue
		}
		fmt.Fprintf(out, "\n%s\n", section.heading)
		table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, row := range section.rows {
			fmt.Fprintf(table, "  %s\t%s\n", printable(row[0]), printable(row[1]))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}
	return nil
}
