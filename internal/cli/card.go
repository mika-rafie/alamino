package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/status"
)

// stepMarks is how the state of a step is drawn in a line of steps. The
// help of alamino status says what each means.
var stepMarks = map[status.StepState]string{
	status.StepDone:       "[x]",
	status.StepCurrent:    "[>]",
	status.StepWaiting:    "[?]",
	status.StepFailed:     "[!]",
	status.StepNotReached: "[ ]",
}

// stepLegend says what the marks of a line of steps mean.
const stepLegend = "[x] done, [>] where the card is, [?] waiting on you, [!] failed, [ ] not reached"

// marked is a step as a line of steps writes it: its mark and its name.
func marked(step status.Step) string {
	mark, known := stepMarks[step.State]
	if !known {
		mark = "[" + printable(string(step.State)) + "]"
	}
	return mark + " " + printable(step.Label)
}

// laneName is what a lane is called in a table: its label, and for the lane
// of a role the pack the role is of, since two packs can give a role one
// name.
func laneName(lane core.Lane) string {
	if lane.Pack == "" {
		return printable(lane.Label)
	}
	return fmt.Sprintf("%s (%s)", printable(lane.Label), printable(lane.Pack))
}

// printAttention prints what waits on the person across the projects,
// above the board. When nothing waits it prints nothing.
func printAttention(out io.Writer, list []core.Attention) error {
	if len(list) == 0 {
		return nil
	}
	fmt.Fprintln(out, "Waiting on you")
	for _, entry := range list {
		fmt.Fprintf(out, "  %s  task %d  %s\n", printable(entry.Project), entry.Task, printable(entry.Title))
		if err := printWait(out, "    ", entry.Wait); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(out)
	return err
}

// printWait prints one thing that waits: what it is in the words of the
// app, then the text that came with it from outside, each line of it made
// safe for a terminal.
func printWait(out io.Writer, indent string, wait status.Wait) error {
	if _, err := fmt.Fprintf(out, "%s%s: %s\n", indent, printable(wait.Label), printable(wait.What)); err != nil {
		return err
	}
	if wait.Text == "" {
		return nil
	}
	for _, line := range strings.Split(printableLines(wait.Text), "\n") {
		if _, err := fmt.Fprintf(out, "%s  %s\n", indent, line); err != nil {
			return err
		}
	}
	return nil
}

// printCards prints the line of steps of each card of a project, above its
// tasks: the steps on one line, then what each step that has something to
// say says.
func printCards(out io.Writer, band core.ProjectBoard) error {
	if len(band.Cards) == 0 {
		return nil
	}
	fmt.Fprintln(out, "  Cards")
	for _, task := range band.Cards {
		steps := make([]string, len(task.Status.Steps))
		for i, step := range task.Status.Steps {
			steps[i] = marked(step)
		}
		fmt.Fprintf(out, "    %d  %s\n", task.ID, printable(task.Title))
		if _, err := fmt.Fprintf(out, "       %s\n", strings.Join(steps, "  ")); err != nil {
			return err
		}
		for _, step := range task.Status.Steps {
			if step.Note == "" {
				continue
			}
			if _, err := fmt.Fprintf(out, "       %s: %s\n", printable(step.Label), printable(step.Note)); err != nil {
				return err
			}
		}
	}
	return nil
}

// printSteps prints the line of steps of the card of a task, a step per
// line, and then what of the task waits on the person. A task with no card
// has neither.
func printSteps(out io.Writer, s status.Status) error {
	if len(s.Steps) > 0 {
		fmt.Fprintln(out, "\nSteps")
		table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, step := range s.Steps {
			// A step with nothing to say ends at its state, with no cell after.
			if step.Note == "" {
				fmt.Fprintf(table, "  %s\t%s\n", marked(step), printable(step.StateLabel))
				continue
			}
			fmt.Fprintf(table, "  %s\t%s\t%s\n", marked(step), printable(step.StateLabel), printable(step.Note))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}
	if len(s.Waits) > 0 {
		fmt.Fprintln(out, "\nWaiting on you")
		for _, wait := range s.Waits {
			if err := printWait(out, "  ", wait); err != nil {
				return err
			}
		}
	}
	return nil
}

func newCard() *cobra.Command {
	card := &cobra.Command{
		Use:   "card",
		Short: "Run the roles of the started tasks, answer them, retry what failed",
		Long: "A started task has a card: a branch and a worktree in alamino's own clone of the\n" +
			"project, which the roles of its pack work in one after the other. alamino task start\n" +
			"starts one, and alamino task show says where it stands.\n\n" +
			"The roles run while the app is open, or while alamino card run runs in a terminal,\n" +
			"and one program runs them at a time. A card ends when its pull request is merged or\n" +
			"closed, or its task is dropped, and alamino card sweep removes what an end cut short\n" +
			"left.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	card.AddCommand(newCardRun(), newCardTurns(), newCardAnswer(), newCardRetry(), newCardSweep())
	return card
}

func newCardRun() *cobra.Command {
	var (
		watch       bool
		maxRunning  int
		maxWallTime time.Duration
	)
	run := &cobra.Command{
		Use:   "run",
		Short: "Run the roles of the started tasks, here in the foreground",
		Long: "Makes the worktree of each started task ready with the confirmed recipe of its project,\n" +
			"then runs the roles of its pack one turn after the other, until each card went down its\n" +
			"whole pack, waits for an answer, or failed. A role's agent runs in the card's worktree\n" +
			"with its permission checks bypassed.\n\n" +
			"Before the first turn it removes what the cards that ended left, as alamino card sweep.\n\n" +
			"--watch goes on, and takes up a card started meanwhile, until Ctrl-C. It also asks GitHub\n" +
			"how the pull requests of the cards in review stand every 5 minutes, and ends a card whose\n" +
			"pull request was merged or closed there, and sweeps the cards that ended every 10 minutes.\n" +
			"The app runs the cards on its own while it is open, so this is refused then.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			program, err := os.Executable()
			if err != nil {
				return fmt.Errorf("find this program, which the helper commands of a role call: %w", err)
			}
			out := cmd.OutOrStdout()
			opts := core.CardOptions{
				Program: program, MaxRunning: maxRunning, MaxWallTime: maxWallTime, UntilIdle: !watch,
				Problem: func(card int64, err error) {
					if card == 0 {
						fmt.Fprintf(cmd.ErrOrStderr(), "alamino: %s\n", printable(err.Error()))
						return
					}
					fmt.Fprintf(cmd.ErrOrStderr(), "card %d: %s\n", card, printable(err.Error()))
				},
				Swept: func(swept core.Swept) {
					_ = printSwept(cmd.ErrOrStderr(), swept)
				},
			}
			if watch {
				opts.ReviewEvery, opts.SweepEvery = core.DefaultReviewEvery, core.DefaultSweepEvery
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				err := c.RunCards(ctx, opts)
				if errors.Is(err, core.ErrCardsRunElsewhere) {
					return fmt.Errorf("%w. It takes up the cards started here too", err)
				}
				if err != nil {
					return err
				}
				// Ctrl-C ends a watch, and what the cards came to is
				// printed all the same.
				return printStarted(context.WithoutCancel(ctx), out, c)
			})
		},
	}
	run.Flags().BoolVar(&watch, "watch", false, "go on until Ctrl-C, and take up the cards started meanwhile")
	run.Flags().IntVar(&maxRunning, "max-running", 0, "the most turns of roles that run at one time (default 2)")
	run.Flags().DurationVar(&maxWallTime, "max-wall-time", 0, "how long one turn of a role may run before it is stopped and fails (default 1h)")
	return run
}

func newCardSweep() *cobra.Command {
	var asJSON bool
	sweep := &cobra.Command{
		Use:   "sweep",
		Short: "Remove what the cards that ended left behind",
		Long: "A card ends when its pull request is merged or closed, or its task is dropped, and its\n" +
			"worktree, the processes still standing in it, and its branch in alamino's clone go then.\n" +
			"The last commit of the branch stays under the tag archive/<branch>. When that was cut\n" +
			"short, by a crash or a kill, this removes what is left, as the program that runs the\n" +
			"cards does when it starts and every 10 minutes.\n\n" +
			"It touches only the worktrees and the branches recorded with cards, and the processes in\n" +
			"those worktrees. A folder in the folder of the worktrees that no card is recorded for is\n" +
			"left, and listed.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				swept, err := c.SweepCards(ctx)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, swept)
				}
				if len(swept.Ended) == 0 && swept.Stopped == 0 && len(swept.Left) == 0 && len(swept.Unowned) == 0 {
					_, err := fmt.Fprintln(out, "No card that ended left anything behind.")
					return err
				}
				return printSwept(out, swept)
			})
		},
	}
	sweep.Flags().BoolVar(&asJSON, "json", false, "print what was swept as JSON")
	return sweep
}

// printSwept says what a sweep of the cards removed, and what it left.
func printSwept(out io.Writer, swept core.Swept) error {
	if len(swept.Ended) > 0 {
		cards := make([]string, len(swept.Ended))
		for i, id := range swept.Ended {
			cards[i] = fmt.Sprint(id)
		}
		fmt.Fprintf(out, "Removed what the cards that ended left: card %s.\n", strings.Join(cards, ", "))
	}
	// Processes are stopped before the rest goes, so a card whose cleanup
	// was not finished can have had some stopped too.
	if swept.Stopped > 0 {
		fmt.Fprintf(out, "Stopped %s left in the worktrees of cards that ended.\n", countedAs(swept.Stopped, "process", "processes"))
	}
	for _, left := range swept.Left {
		fmt.Fprintf(out, "Card %d of task %d ended, and what it left stays: %s\n", left.Card, left.Task, printable(left.Reason))
	}
	if len(swept.Unowned) > 0 {
		fmt.Fprintln(out, "No card is recorded for these, so they were left:")
		for _, path := range swept.Unowned {
			fmt.Fprintf(out, "  %s\n", printable(path))
		}
	}
	return nil
}

// printStarted says where each open started task stands once the cards were
// run.
func printStarted(ctx context.Context, out io.Writer, c *core.Core) error {
	tasks, err := c.Tasks(ctx, core.TaskQuery{})
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	listed := false
	for _, task := range tasks {
		if task.Card == nil {
			continue
		}
		if !listed {
			fmt.Fprintln(table, "ID\tPROJECT\tCARD\tTASK")
			listed = true
		}
		fmt.Fprintf(table, "%d\t%s\t%s\t%s\n", task.ID, printable(task.Project), cardState(task), printable(task.Title))
	}
	if !listed {
		_, err := fmt.Fprintln(out, "No open task was started. Start one with alamino task start.")
		return err
	}
	return table.Flush()
}

// cardState is where the card of a started task stands, on one line, with
// the command that moves it when a person is waited for. What waits on the
// person, and where a card in review stands, is its status's, and a command
// is named only for what the status says can be done: a wait it lists, or a
// control it enables. What runs is the card's.
func cardState(task core.Task) string {
	card := task.Card
	for _, wait := range task.Status.Waits {
		what := printable(strings.TrimSuffix(wait.What, "."))
		switch wait.Kind {
		case status.WaitQuestion:
			return fmt.Sprintf("%s: alamino card answer %d \"<answer>\"", what, task.ID)
		case status.WaitFailed:
			if control, _ := task.Status.Control(status.Retry); control.Enabled {
				return fmt.Sprintf("%s: alamino card retry %d", what, task.ID)
			}
			return what
		case status.WaitUpdate:
			return fmt.Sprintf("%s: alamino pr open %d", what, task.ID)
		case status.WaitApproval:
			return fmt.Sprintf("%s: alamino pr approve %d", what, task.ID)
		}
	}
	switch {
	case task.Status.State == status.FullyRun:
		return "went down the whole " + printable(card.Pack) + " pack"
	case task.Status.State == status.InReview:
		// Its pull request is held for a reason, which the step the card is
		// at says.
		if note := noteOfStepAt(task.Status); note != "" {
			return printable(strings.TrimSuffix(note, "."))
		}
		return fmt.Sprintf("its pull request is open: alamino pr show %d", task.ID)
	case card.Turn != nil && card.Runner == core.Nowhere:
		// What no program runs was left going on by one that stopped.
		return fmt.Sprintf("the %s role was going on when alamino stopped (%s)", printable(card.Turn.Role), printable(card.Turn.Step))
	case card.Turn != nil && card.Turn.Queued:
		return fmt.Sprintf("the %s role waits for a slot", printable(card.Turn.Role))
	case card.Turn != nil:
		return fmt.Sprintf("the %s role runs (%s)", printable(card.Turn.Role), printable(card.Turn.Step))
	case card.Preparation != nil && card.Preparation.State == "going" && card.Runner == core.Nowhere:
		return "the worktree was being made ready when alamino stopped"
	case card.Preparation != nil && card.Preparation.State == "going":
		return "the worktree is being made ready"
	case card.Next != nil:
		return fmt.Sprintf("the %s role runs next (%s)", printable(card.Next.Role), printable(card.Next.Step))
	case card.Preparation == nil:
		return "the worktree is made ready next"
	}
	return "no role has anything to do"
}

// noteOfStepAt is the note of the step the card of a status is at: the one
// step its line has neither behind nor ahead of the card.
func noteOfStepAt(s status.Status) string {
	for _, step := range s.Steps {
		if step.State != status.StepDone && step.State != status.StepNotReached {
			return step.Note
		}
	}
	return ""
}

// printCard adds what is known of the card of a started task to the table
// of the task. Its steps and what waits on the person come after the table,
// from its status.
func printCard(table io.Writer, task core.Task) {
	card := task.Card
	fmt.Fprintf(table, "  card\t%s pack, on the branch %s, started %s\n", printable(card.Pack), printable(card.Branch), moment(&card.StartedAt))
	fmt.Fprintf(table, "  worktree\t%s\n", printable(card.Worktree))
	fmt.Fprintf(table, "  where\t%s\n", cardState(task))
	switch {
	case card.Runner == core.Here:
		fmt.Fprintf(table, "  roles run\there\n")
	case card.Runner == core.Elsewhere:
		fmt.Fprintf(table, "  roles run\tin another alamino program\n")
	case card.Next != nil || card.Turn != nil || card.Preparation == nil || card.Preparation.State == "going":
		// Only a card with something to run waits for a program.
		fmt.Fprintf(table, "  roles run\tnowhere: open the app, or run alamino card run\n")
	}
	if p := card.Preparation; p != nil {
		fmt.Fprintf(table, "  preparation\t%s, %s\n", printable(p.State), printable(p.Log))
	}
}

// runnerHint says what runs the roles of a card that was just changed.
func runnerHint(runner core.Where) string {
	switch runner {
	case core.Here, core.Elsewhere:
		return "The program that runs the cards takes it up."
	}
	return "Its roles run while the app is open, or while alamino card run runs."
}

func newCardTurns() *cobra.Command {
	var asJSON bool
	turns := &cobra.Command{
		Use:   "turns <number>",
		Short: "List the turns of the roles of a started task, and what they came to",
		Long: "Lists each call of a role's agent on the card of a task, in order: the role, why it was\n" +
			"called, how it ended, how long it ran and the tokens it reported. Then the sums of each\n" +
			"role, in the order of the pack. Nothing the agent said is kept: the log of a call is where\n" +
			"it printed, and stays under alamino's home.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := taskNumber(args[0])
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				turns, err := c.TurnsOfTask(ctx, id)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, turns)
				}
				return printTurns(out, turns)
			})
		},
	}
	turns.Flags().BoolVar(&asJSON, "json", false, "print the turns as JSON")
	return turns
}

func printTurns(out io.Writer, turns core.CardTurns) error {
	if len(turns.Turns) == 0 {
		_, err := fmt.Fprintf(out, "No role of task %d has run yet.\n", turns.Task)
		return err
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "#\tROLE\tSTEP\tAGENT\tENDED\tWALL\tTOKENS IN/OUT\tREASON")
	for i, t := range turns.Turns {
		kind := t.Kind
		if kind == "" && t.StartedAt == nil {
			kind = "queued"
		} else if kind == "" {
			kind = "running"
		}
		fmt.Fprintf(table, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", i+1, printable(t.Role), printable(t.Step), printable(t.Agent),
			printable(kind), millis(t.WallMillis), tokens(t.Tokens), printable(t.Reason))
	}
	if err := table.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nBy role, in the order of the %s pack\n", printable(turns.Pack))
	table = tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "  ROLE\tAGENT\tCALLS\tWALL\tTOKENS IN/OUT")
	for _, r := range turns.Roles {
		sum := fmt.Sprintf("%d/%d", r.Tokens.Input, r.Tokens.Output)
		if r.Unreported > 0 {
			sum += fmt.Sprintf(" (%s reported none)", counted(r.Unreported, "call"))
		}
		fmt.Fprintf(table, "  %s\t%s\t%d\t%s\t%s\n", printable(r.Role), printable(r.Agent), r.Calls, millis(r.WallMillis), sum)
	}
	return table.Flush()
}

func millis(ms int64) string {
	if ms <= 0 {
		return "-"
	}
	return (time.Duration(ms) * time.Millisecond).Round(time.Second).String()
}

func tokens(t *core.Tokens) string {
	if t == nil {
		return "-"
	}
	return fmt.Sprintf("%d/%d", t.Input, t.Output)
}

func newCardAnswer() *cobra.Command {
	var asJSON bool
	answer := &cobra.Command{
		Use:   "answer <number> <answer>",
		Short: "Answer the question a role of a started task asked",
		Long: "Answers the question alamino task show shows. The role is given the answer at its next\n" +
			"turn: it resumes its session on an agent that resumes one, and starts again with the\n" +
			"question and the answer on one that cannot.",
		Example: "  alamino card answer 12 \"Twenty-five items a page.\"",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := taskNumber(args[0])
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				task, err := c.AnswerTask(ctx, id, args[1])
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, task)
				}
				fmt.Fprintf(out, "Answered the question of task %d: %s\n", task.ID, printable(task.Title))
				_, err = fmt.Fprintln(out, runnerHint(task.Card.Runner))
				return err
			})
		},
	}
	answer.Flags().BoolVar(&asJSON, "json", false, "print the task as JSON")
	return answer
}

func newCardRetry() *cobra.Command {
	var asJSON bool
	retry := &cobra.Command{
		Use:   "retry <number>",
		Short: "Run again the step of a started task that failed",
		Long: "Runs again what failed on the card of a task: the preparation of its worktree, or the\n" +
			"turn of a role, which starts a new run of the role on the same item.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := taskNumber(args[0])
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				task, err := c.RetryTask(ctx, id)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, task)
				}
				fmt.Fprintf(out, "Task %d will run again what failed: %s\n", task.ID, printable(task.Title))
				_, err = fmt.Fprintln(out, runnerHint(task.Card.Runner))
				return err
			})
		},
	}
	retry.Flags().BoolVar(&asJSON, "json", false, "print the task as JSON")
	return retry
}
