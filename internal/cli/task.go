package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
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
	task.AddCommand(newTaskAdd(), newTaskList(), newTaskShow(), newTaskStart(),
		newTaskClose("done", "Close a task as done", "done",
			"Closes a task that was not started as done. A started task is done when its pull request\n"+
				"is merged: alamino pr approve, or a merge on GitHub.",
			(*core.Core).MarkTaskDone),
		newTaskClose("drop", "Close a task that will not be done", "dropped",
			"Closes a task as dropped. The card of a started task ends with it: its worktree, the files\n"+
				"the recipe copied into it and its branch in alamino's clone are removed, and the last\n"+
				"commit of the branch stays under the tag archive/<branch>. A started task is not dropped\n"+
				"while a turn of its roles runs, or while its pull request is open: close that on GitHub,\n"+
				"and the card ends once alamino sees it closed.",
			(*core.Core).DropTask))
	return task
}

// taskCommand is the command that does an action on a task: the words typed
// after alamino, then the number of the task, then what follows it.
type taskCommand struct {
	path, rest string
}

// taskCommands is the command that does each action on a task. An action
// with no command here is done in the app.
var taskCommands = map[status.Action]taskCommand{
	status.Start:    {path: "task start"},
	status.Answer:   {path: "card answer", rest: ` "<answer>"`},
	status.Retry:    {path: "card retry"},
	status.MarkDone: {path: "task done"},
	status.Drop:     {path: "task drop"},
}

// maxBodyRead bounds what --body - reads from standard input. The core
// refuses a body far shorter than this, with a message that says how long a
// body may be.
const maxBodyRead = 1 << 20

func newTaskAdd() *cobra.Command {
	var (
		project, body string
		planItem      int64
		asJSON        bool
	)
	add := &cobra.Command{
		Use:   "add <title>",
		Short: "Add a task to the backlog of a project",
		Long: "Adds a task to the backlog of the project whose checkout you are in, or of the one\n" +
			"named with --project.\n\n" +
			"The title is one line, given as one argument. --body takes the rest of what there is to\n" +
			"say, on any number of lines, and --body - reads it from standard input.\n\n" +
			"--plan-item makes the task from an item of a plan instead, by the number alamino plan list\n" +
			"gives it: the title of the item is the title of the task, and its text is the body.",
		Example: "  alamino task add \"Show the total in the cart\"\n" +
			"  alamino task add \"Fix the login redirect\" --project shop --body \"It loses the page asked for.\"\n" +
			"  alamino task add --plan-item 12",
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("plan-item") {
				if len(args) != 0 || cmd.Flags().Changed("body") || cmd.Flags().Changed("project") {
					return errors.New("--plan-item goes alone: the item gives the task its title, its body and its project")
				}
				return nil
			}
			if len(args) != 1 {
				return fmt.Errorf("give the title of the task as one argument, in quotes (%d were given)", len(args))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("plan-item") {
				if planItem <= 0 {
					return fmt.Errorf("%d is not the number of an item of a plan: alamino plan list shows the numbers", planItem)
				}
				return withCore(cmd, func(ctx context.Context, c *core.Core) error {
					task, err := c.AddTaskFromPlanItem(ctx, planItem)
					if err != nil {
						return err
					}
					out := cmd.OutOrStdout()
					if asJSON {
						return printJSON(out, task)
					}
					_, err = fmt.Fprintf(out, "Added task %d to %s from %s\n", task.ID, printable(task.Project), origin(task.From))
					return err
				})
			}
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
	add.Flags().Int64Var(&planItem, "plan-item", 0, "make the task from the item of a plan with this number")
	add.Flags().BoolVar(&asJSON, "json", false, "print the new task as JSON")
	return add
}

// origin is where a task came from, on one line, or a dash for a task that
// was typed.
func origin(from *core.TaskOrigin) string {
	if from == nil {
		return "-"
	}
	text := fmt.Sprintf("item %d of %s: %s", from.ItemID, printable(from.Plan), printable(from.Item))
	if from.Gone {
		text += " (no longer in the file)"
	}
	return text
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
		Long: "Shows a task: what was typed, where it stands, and for each thing you could do with it\n" +
			"either the command to type or the reason it is not possible.\n\n" +
			"A task that was started also shows the line of steps of its card, a step per line, and\n" +
			"what of it waits on you, such as a question a role asked.\n" +
			"  " + stepLegend,
		Args: cobra.ExactArgs(1),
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

func newTaskStart() *cobra.Command {
	var (
		packName string
		asJSON   bool
	)
	start := &cobra.Command{
		Use:   "start <number>",
		Short: "Start a card of a task, to run the roles of a pack on it",
		Long: "Starts a card of a task: a branch and a worktree in alamino's own clone of the project,\n" +
			"which the roles of a pack work in one after the other. The project needs a confirmed\n" +
			"recipe, which makes the worktree ready.\n\n" +
			"The roles run while the app is open, or while alamino card run runs in a terminal.",
		Example: "  alamino task start 12\n" +
			"  alamino task start 12 --pack four-pack",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := taskNumber(args[0])
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				out := cmd.OutOrStdout()
				// The notice comes before the start, as the app, when it is
				// open, runs the first role at once. It is not printed for a
				// start the status disables, which the core refuses.
				shown, err := c.Task(ctx, id)
				if err != nil {
					return err
				}
				if start, _ := shown.Status.Control(status.Start); start.Enabled {
					told := out
					if asJSON {
						told = cmd.ErrOrStderr()
					}
					for _, sentence := range core.StartNotice {
						fmt.Fprintf(told, "%s\n", printable(sentence))
					}
					fmt.Fprintln(told)
				}
				task, err := c.StartTask(ctx, id, packName)
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(out, task)
				}
				fmt.Fprintf(out, "Started task %d of %s with the %s pack: %s\n", task.ID, printable(task.Project), printable(task.Card.Pack), printable(task.Title))
				fmt.Fprintln(out, runnerHint(task.Card.Runner))
				return nil
			})
		},
	}
	start.Flags().StringVar(&packName, "pack", core.DefaultPack, "the pack whose roles run on the task")
	start.Flags().BoolVar(&asJSON, "json", false, "print the started task as JSON")
	return start
}

// newTaskClose makes a command that closes a task. became is what the task
// is afterwards, as the command says it.
func newTaskClose(name, short, became, long string, act func(*core.Core, context.Context, int64) (core.Task, error)) *cobra.Command {
	return &cobra.Command{
		Use:   name + " <number>",
		Short: short,
		Long:  long,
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
	fmt.Fprintf(table, "  from\t%s\n", origin(task.From))
	if task.Card != nil {
		printCard(table, task)
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if err := printSteps(out, task.Status); err != nil {
		return err
	}
	// The controls of the task, then those of the step its card is at.
	controls := slices.Clone(task.Status.Controls)
	for _, step := range task.Status.Steps {
		if step.State == status.StepDone || step.State == status.StepNotReached {
			continue
		}
		// The step the card is at holds the task's own Start, Answer and
		// Retry too, which are listed once.
		for _, control := range step.Controls {
			if _, own := task.Status.Control(control.Action); !own {
				controls = append(controls, control)
			}
		}
	}
	err := printControls(out, controls, func(action status.Action) string {
		return commandFor(action, task.ID)
	})
	if err != nil {
		return err
	}
	if task.Body != "" {
		if _, err := fmt.Fprintf(out, "\n%s\n", printableLines(task.Body)); err != nil {
			return err
		}
	}
	return nil
}

// stepCommands is the command that does each action at a step of the card
// of a task, with the number of the task to write in.
var stepCommands = map[status.Action]string{
	status.OpenPullRequest: "alamino pr open %d",
	status.SendBack:        "alamino pr send-back %d <comment>",
	status.UpdateFromBase:  "alamino pr update %d",
	status.Approve:         "alamino pr approve %d",
}

// commandFor is what a person types to do an action on a task.
func commandFor(action status.Action, id int64) string {
	if command, has := taskCommands[action]; has {
		return fmt.Sprintf("alamino %s %d%s", command.path, id, command.rest)
	}
	if command, has := stepCommands[action]; has {
		return fmt.Sprintf(command, id)
	}
	if action == status.StopOpening {
		// An opening is stopped by the program that runs it, and Ctrl-C
		// stops the one alamino pr open runs.
		return "Ctrl-C where alamino pr open runs"
	}
	return "in the app"
}

// enabledNames is the actions a person can do on a task now, as the words
// typed after alamino, with task left out, or a dash when there is none.
func enabledNames(s status.Status) string {
	var names []string
	for _, control := range s.Enabled() {
		if command, has := taskCommands[control.Action]; has {
			names = append(names, strings.TrimPrefix(command.path, "task "))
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
