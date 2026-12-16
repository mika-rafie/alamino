package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/status"
)

func newTask() *cobra.Command {
	task := &cobra.Command{
		Use:   "task",
		Short: "Keep the backlog of a project: add tasks, look at them, close them",
		Long: "A task is something you mean to do in a project. It stays in the backlog until you\n" +
			"close it, as done or as dropped. Every task has a number, which the other commands take.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	task.AddCommand(newTaskAdd(), newTaskList(), newTaskShow(),
		newTaskClose("done", "Close a task as done", "done", (*core.Core).MarkTaskDone),
		newTaskClose("drop", "Close a task that will not be done", "dropped", (*core.Core).DropTask))
	return task
}

// taskCommands is the command that does each action on a task. An action
// with no command here is done in the app.
var taskCommands = map[status.Action]string{
	status.MarkDone: "done",
	status.Drop:     "drop",
}

// maxBodyRead bounds what --body - reads from standard input. The core
// refuses a body far shorter than this, with a message that says how long a
// body may be.
const maxBodyRead = 1 << 20

func newTaskAdd() *cobra.Command {
	var (
		project, body string
		asJSON        bool
	)
	add := &cobra.Command{
		Use:   "add <title>",
		Short: "Add a task to the backlog of a project",
		Long: "Adds a task to the backlog of the project whose checkout you are in, or of the one\n" +
			"named with --project.\n\n" +
			"The title is one line, given as one argument. --body takes the rest of what there is to\n" +
			"say, on any number of lines, and --body - reads it from standard input.",
		Example: "  alamino task add \"Show the total in the cart\"\n" +
			"  alamino task add \"Fix the login redirect\" --project shop --body \"It loses the page asked for.\"",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("give the title of the task as one argument, in quotes (%d were given)", len(args))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if body == "-" {
				read, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxBodyRead+1))
				if err != nil {
					return fmt.Errorf("read the body from standard input: %w", err)
				}
				if len(read) > maxBodyRead {
					return errors.New("the body given on standard input is too long to be the body of a task")
				}
				body = string(read)
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				name, err := projectFor(ctx, c, project)
				if err != nil {
					return err
				}
				task, err := c.AddTask(ctx, core.NewTask{Project: name, Title: args[0], Body: body})
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, task)
				}
				_, err = fmt.Fprintf(out, "Added task %d to %s: %s\n", task.ID, printable(task.Project), printable(task.Title))
				return err
			})
		},
	}
	add.Flags().StringVar(&project, "project", "", "the project the task is for (default: the one whose checkout you are in)")
	add.Flags().StringVar(&body, "body", "", "the rest of the task, on any number of lines (- reads it from standard input)")
	add.Flags().BoolVar(&asJSON, "json", false, "print the new task as JSON")
	return add
}

// projectFor returns the name of the project a command is about: the one
// named, or the one whose checkout the command runs in.
func projectFor(ctx context.Context, c *core.Core, named string) (string, error) {
	if named != "" {
		return named, nil
	}
	here, err := c.ProjectAt(ctx, ".")
	if errors.Is(err, core.ErrNoProjectHere) {
		return "", fmt.Errorf("%w. Run this inside the checkout of a project, or name one with --project", err)
	}
	if err != nil {
		return "", err
	}
	return here.Name, nil
}

func newTaskList() *cobra.Command {
	var (
		project     string
		all, asJSON bool
	)
	list := &cobra.Command{
		Use:   "list",
		Short: "List the open tasks, of every project or of one",
		Long: "Lists the open tasks, the oldest first. --all adds the tasks that are done or dropped,\n" +
			"the last closed first.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				tasks, err := c.Tasks(ctx, core.TaskQuery{Project: project, Closed: all})
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, tasks)
				}
				if len(tasks) == 0 {
					what := "No open task."
					if all {
						what = "No task."
					}
					_, err := fmt.Fprintln(out, what, "Add one with alamino task add.")
					return err
				}
				table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
				fmt.Fprintln(table, "ID\tPROJECT\tSTATUS\tTASK")
				for _, task := range tasks {
					fmt.Fprintf(table, "%d\t%s\t%s\t%s\n", task.ID, printable(task.Project), printable(task.Status.Label), printable(task.Title))
				}
				return table.Flush()
			})
		},
	}
	list.Flags().StringVar(&project, "project", "", "list the tasks of this project only")
	list.Flags().BoolVar(&all, "all", false, "list the tasks that are done or dropped too")
	list.Flags().BoolVar(&asJSON, "json", false, "print the tasks as JSON")
	return list
}

func newTaskShow() *cobra.Command {
	var asJSON bool
	show := &cobra.Command{
		Use:   "show <number>",
		Short: "Show a task, where it stands and what you can do with it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := taskNumber(args[0])
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				task, err := c.Task(ctx, id)
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(cmd.OutOrStdout(), task)
				}
				return printTask(cmd.OutOrStdout(), task)
			})
		},
	}
	show.Flags().BoolVar(&asJSON, "json", false, "print the task as JSON")
	return show
}

// newTaskClose makes a command that closes a task. became is what the task
// is afterwards, as the command says it.
func newTaskClose(name, short, became string, act func(*core.Core, context.Context, int64) (core.Task, error)) *cobra.Command {
	return &cobra.Command{
		Use:   name + " <number>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := taskNumber(args[0])
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				task, err := act(c, ctx, id)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "Task %d of %s is %s: %s\n", task.ID, printable(task.Project), became, printable(task.Title))
				return err
			})
		},
	}
}

// taskNumber reads the number of a task as a person types it.
func taskNumber(typed string) (int64, error) {
	id, err := strconv.ParseInt(typed, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%q is not the number of a task: alamino task list shows the numbers", typed)
	}
	return id, nil
}

func printTask(out io.Writer, task core.Task) error {
	fmt.Fprintf(out, "Task %d: %s\n", task.ID, printable(task.Title))
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(table, "  project\t%s\n", printable(task.Project))
	fmt.Fprintf(table, "  status\t%s\n", printable(task.Status.Label))
	fmt.Fprintf(table, "  added\t%s\n", moment(&task.CreatedAt))
	fmt.Fprintf(table, "  closed\t%s\n", moment(task.ClosedAt))
	if err := table.Flush(); err != nil {
		return err
	}

	var can, cannot [][2]string
	for _, control := range task.Status.Controls {
		if control.Enabled {
			can = append(can, [2]string{control.Label, commandFor(control.Action, task.ID)})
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

	if task.Body != "" {
		if _, err := fmt.Fprintf(out, "\n%s\n", printableLines(task.Body)); err != nil {
			return err
		}
	}
	return nil
}

// commandFor is what a person types to do an action on a task.
func commandFor(action status.Action, id int64) string {
	if command, has := taskCommands[action]; has {
		return fmt.Sprintf("alamino task %s %d", command, id)
	}
	return "in the app"
}

// enabledNames is the actions a person can do on a task now, as the words
// typed after alamino task, or a dash when there is none.
func enabledNames(s status.Status) string {
	var names []string
	for _, control := range s.Enabled() {
		if command, has := taskCommands[control.Action]; has {
			names = append(names, command)
		} else {
			names = append(names, printable(control.Label)+" (in the app)")
		}
	}
	if len(names) == 0 {
		return "-"
	}
	return strings.Join(names, ", ")
}

// moment is a point in time in the place the command runs in, or a dash for
// one that has not come.
func moment(at *time.Time) string {
	if at == nil || at.IsZero() {
		return "-"
	}
	return at.Local().Format("2006-01-02 15:04")
}
