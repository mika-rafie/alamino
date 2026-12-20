package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

func newPR() *cobra.Command {
	pr := &cobra.Command{
		Use:   "pr",
		Short: "Open, show, update and approve the pull request of a card",
		Long: "A task started with a pack becomes a card, which goes down the roles of the pack in\n" +
			"a worktree under alamino's home. Once its last role handed off, alamino opens its pull\n" +
			"request on GitHub, shows it, and merges it when you approve it.\n\n" +
			"While the pull request is open, you can send the card back to its pack with a comment,\n" +
			"or bring the default branch into it, and then bring the pull request up to date.\n\n" +
			"alamino reaches GitHub through gh, signed in as you, and pushes the card's branch from\n" +
			"its own clone. Your checkout is never written to.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	pr.AddCommand(newPROpen(), newPRShow(), newPRSendBack(), newPRUpdate(), newPRApprove())
	return pr
}

func newPROpen() *cobra.Command {
	var asJSON bool
	open := &cobra.Command{
		Use:   "open <task>",
		Short: "Open the pull request of a card that went down its whole pack, or bring it up to date",
		Long: "Runs the recipe of the project on the final commit of the card and measures it with\n" +
			"the quality tools, in a fresh working tree of alamino's clone, and measures the commit\n" +
			"the card started from too when it was not measured and the tools are set up. Then it\n" +
			"writes the title and the text of the pull request from what was recorded of the card,\n" +
			"pushes the card's branch from alamino's clone to GitHub, and opens the pull request\n" +
			"into the default branch.\n\n" +
			"A branch one of whose commits adds a file the recipe copies from your checkout is not\n" +
			"pushed, and the command names the file.\n\n" +
			"Once the card of an open pull request went down its pack again, after alamino pr\n" +
			"send-back or a conflict of alamino pr update, the same command brings the pull request\n" +
			"up to date: it runs the recipe on the new head and measures it, pushes it, writes the\n" +
			"title and the text of the pull request again, and the pull request shows it.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := taskNumber(args[0])
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				out := cmd.OutOrStdout()
				var (
					progress core.OpenProgress
					before   core.PullRequest
				)
				if !asJSON {
					var err error
					if before, progress, err = measureProgress(ctx, c, out, id); err != nil {
						return err
					}
				}
				opened, err := c.OpenPullRequest(ctx, id, progress)
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(out, opened)
				}
				if before.Number != 0 {
					fmt.Fprintf(out, "\nPull request #%d of task %d shows %s now: %s\n\n", opened.Number, opened.Task, printable(short(opened.Shown)), printable(opened.URL))
				} else {
					fmt.Fprintf(out, "\nOpened pull request #%d of task %d: %s\n\n", opened.Number, opened.Task, printable(opened.URL))
				}
				return printPullRequest(out, opened)
			})
		},
	}
	open.Flags().BoolVar(&asJSON, "json", false, "print the pull request as JSON once it is opened")
	return open
}

// measureProgress returns the pull request of a task as recorded, and the
// progress of an opening that prints the commands and the tools of its
// measurements to out as they end, in a folder column as wide as the longest
// folder of the recipe, and the push.
func measureProgress(ctx context.Context, c *core.Core, out io.Writer, id int64) (core.PullRequest, core.OpenProgress, error) {
	shown, err := c.PullRequest(ctx, id)
	if err != nil {
		return core.PullRequest{}, core.OpenProgress{}, err
	}
	width := 0
	if r, err := c.Recipe(ctx, shown.Project); err == nil {
		width = folderWidth(r.Recipe.Folders)
	}
	then := "opening the pull request on GitHub"
	if shown.Number != 0 {
		then = fmt.Sprintf("writing pull request #%d on GitHub again", shown.Number)
	}
	return shown, core.OpenProgress{
		Measure: core.MeasureOptions{
			Started: func(commit, log string) {
				fmt.Fprintf(out, "Running the recipe on commit %s in a fresh working tree.\n", printable(short(commit)))
				fmt.Fprintf(out, "What the commands and the tools print goes to %s.\n\n", printable(log))
			},
			Ran: func(command setup.Command) {
				fmt.Fprintf(out, "  %s\n", commandLine(command, width))
			},
			Tool: func(run core.ToolRun) {
				fmt.Fprintf(out, "  %s\n", toolLine(run, width))
			},
		},
		Pushing: func(branch string) {
			fmt.Fprintf(out, "\nPushing the branch %s and %s.\n", printable(branch), then)
		},
	}, nil
}

// maxCommentRead bounds what alamino pr send-back reads from a file or from
// standard input. The core refuses a comment past its own length first.
const maxCommentRead = 1 << 20

func newPRSendBack() *cobra.Command {
	var (
		file   string
		asJSON bool
	)
	send := &cobra.Command{
		Use:   "send-back <task> [comment]",
		Short: "Send the card of an open pull request back to its pack with a comment",
		Long: "Posts your comment on the pull request of a card, then gives the card back to the first\n" +
			"role of its pack with the comment: the card goes down the whole pack again on the same\n" +
			"branch, and the pull request stays open. Approve waits until the card went down its\n" +
			"pack again and alamino pr open brought the pull request up to date.\n\n" +
			"The comment is the second argument, on any number of lines; - reads it from standard\n" +
			"input, and --file reads it from a file. It reaches gh on its standard input and the role\n" +
			"as data, and nothing in it is run.\n\n" +
			"The roles run where the cards run: in the app, or with alamino card run.",
		Example: "  alamino pr send-back 12 \"Keep the old endpoint working for a release.\"\n" +
			"  alamino pr send-back 12 - < review.md\n" +
			"  alamino pr send-back 12 --file review.md",
		Args: func(cmd *cobra.Command, args []string) error {
			switch {
			case len(args) == 2 && file == "", len(args) == 1 && file != "":
				return nil
			case len(args) == 2:
				return errors.New("give the comment once: as the second argument or with --file")
			}
			return fmt.Errorf("give the task and the comment, as the second argument, - for standard input, or with --file (%d arguments were given)", len(args))
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := taskNumber(args[0])
			if err != nil {
				return err
			}
			comment, err := readComment(cmd, args[1:], file)
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				sent, err := c.SendBack(ctx, id, comment)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, sent)
				}
				if sent.Undid != "" {
					fmt.Fprintf(out, "%s\n\n", printable(sent.Undid))
				}
				pr := sent.PullRequest
				commented := fmt.Sprintf("Commented on pull request #%d", pr.Number)
				if sent.FoundPosted {
					commented = fmt.Sprintf("Found the comment on pull request #%d already, from an earlier try that gh did not confirm, so it was not posted again,", pr.Number)
				}
				fmt.Fprintf(out, "%s and sent task %d back to its pack. It goes down the pack again where the cards run: in the app, or with alamino card run.\n\n", commented, pr.Task)
				return printPullRequest(out, pr)
			})
		},
	}
	send.Flags().StringVar(&file, "file", "", "a file that holds the comment (- reads it from standard input)")
	send.Flags().BoolVar(&asJSON, "json", false, "print what the send back did, with the pull request, as JSON")
	return send
}

// readComment reads the comment of a send back: the argument given, or what
// a file holds, or standard input for a dash.
func readComment(cmd *cobra.Command, args []string, file string) (string, error) {
	name := file
	if len(args) == 1 {
		if args[0] != "-" {
			return args[0], nil
		}
		name = "-"
	}
	source, in := "standard input", cmd.InOrStdin()
	if name != "-" {
		opened, err := os.Open(name)
		if err != nil {
			return "", fmt.Errorf("read the comment: %w", err)
		}
		defer opened.Close()
		source, in = name, opened
	}
	text, err := io.ReadAll(io.LimitReader(in, maxCommentRead+1))
	if err != nil {
		return "", fmt.Errorf("read the comment from %s: %w", source, err)
	}
	if len(text) > maxCommentRead {
		return "", fmt.Errorf("what %s holds is too long to be a comment", source)
	}
	return string(text), nil
}

func newPRUpdate() *cobra.Command {
	var asJSON bool
	update := &cobra.Command{
		Use:   "update <task>",
		Short: "Bring the default branch into the card of an open pull request",
		Long: "Fetches the default branch from origin into alamino's clone and merges it into the\n" +
			"card's branch, unless the branch has it already. Your checkout is not touched.\n\n" +
			"A clean merge is made in alamino's clone, then tested and measured as alamino pr open\n" +
			"does, pushed, and the pull request shows it.\n\n" +
			"A merge that conflicts is left in the card's worktree and given to the role of the pack\n" +
			"that writes the change, and the card goes down the pack again from that role. Once it\n" +
			"went down its pack again, alamino pr open brings the pull request up to date.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := taskNumber(args[0])
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				out := cmd.OutOrStdout()
				var progress core.OpenProgress
				if !asJSON {
					if _, progress, err = measureProgress(ctx, c, out, id); err != nil {
						return err
					}
				}
				done, err := c.UpdateFromBase(ctx, id, progress)
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(out, done)
				}
				pr := done.PullRequest
				if done.Undid != "" {
					fmt.Fprintf(out, "%s\n\n", printable(done.Undid))
				}
				switch {
				case done.BroughtUpToDate:
					fmt.Fprintf(out, "\nThe branch of task %d has commit %s of %s already, from an earlier update whose pull request was not brought up to date, so nothing was merged, and pull request #%d shows the branch now.\n\n", pr.Task, printable(short(done.Merged)), printable(pr.Base), pr.Number)
				case done.UpToDate:
					fmt.Fprintf(out, "The branch of task %d has commit %s of %s already: nothing was merged.\n\n", pr.Task, printable(short(done.Merged)), printable(pr.Base))
				case len(done.Conflicts) > 0:
					fmt.Fprintf(out, "Merging commit %s of %s into the branch of task %d conflicts in %s:\n", printable(short(done.Merged)), printable(pr.Base), pr.Task, counted(len(done.Conflicts), "file"))
					for _, file := range done.Conflicts {
						fmt.Fprintf(out, "  %s\n", printable(file))
					}
					fmt.Fprintf(out, "\nThe merge is left in the card's worktree for %s, and the card goes down its pack again from there, where the cards run: in the app, or with alamino card run.\n\n", printable(done.Role))
				default:
					fmt.Fprintf(out, "\nMerged commit %s of %s into the branch of task %d as %s, and pull request #%d shows it now.\n\n", printable(short(done.Merged)), printable(pr.Base), pr.Task, printable(short(done.Made)), pr.Number)
				}
				return printPullRequest(out, pr)
			})
		},
	}
	update.Flags().BoolVar(&asJSON, "json", false, "print what the update did, with the pull request, as JSON")
	return update
}

func newPRShow() *cobra.Command {
	var asJSON bool
	show := &cobra.Command{
		Use:   "show <task>",
		Short: "Show the pull request of a card as GitHub has it now",
		Long: "Asks GitHub how the pull request of a card stands now: its title and head, whether it\n" +
			"can be merged, the checks on its head, and once it is merged, the workflow runs of the\n" +
			"merge commit. A merge or a closing GitHub reports is recorded, and the card ends: it is\n" +
			"cleaned up and its task closed, as done for a merge and as dropped for a closing. While\n" +
			"a turn of the card runs, the card ends at a later look, and the command says so.\n" +
			"Everything else is only read.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := taskNumber(args[0])
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				shown, err := c.ShowPullRequest(ctx, id)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, shown)
				}
				if shown.Waits != "" {
					fmt.Fprintf(out, "%s\n\n", printable(shown.Waits))
				}
				return printPullRequest(out, shown)
			})
		},
	}
	show.Flags().BoolVar(&asJSON, "json", false, "print the pull request as JSON")
	return show
}

func newPRApprove() *cobra.Command {
	var (
		yes    bool
		asJSON bool
	)
	approve := &cobra.Command{
		Use:   "approve <task>",
		Short: "Merge the pull request of a card, as the commit alamino showed and tested",
		Long: "Merges the pull request of a card into its base as one squashed commit whose subject\n" +
			"is the title of the pull request with its number, and deletes its branch on GitHub.\n" +
			"Only the head commit alamino showed and tested is merged: GitHub refuses the merge when\n" +
			"the head moved. Then the card's worktree and branch are removed from alamino's clone,\n" +
			"its last commit is kept under the tag archive/<branch>, and its task is closed as done.\n\n" +
			"A merge can start a deploy, so the command says what it would merge and merges it only\n" +
			"with --yes.\n\n" +
			"Once the merge is done, the command exits 0 even when what follows it failed, the\n" +
			"cleanup or the look at GitHub: it says what was left, and alamino pr show finishes it.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := taskNumber(args[0])
			if err != nil {
				return err
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				shown, err := c.ShowPullRequest(ctx, id)
				if err != nil {
					return err
				}
				control, _ := shown.Status.Control(status.Approve)
				if !control.Enabled {
					return &core.Refusal{Subject: "task " + strconv.FormatInt(id, 10), Control: control}
				}
				out := cmd.OutOrStdout()
				if !yes {
					// What it would merge is the pull request as shown:
					// its Subject, Shown, Branch and Base.
					if asJSON {
						return printJSON(out, shown)
					}
					return printApproval(out, shown)
				}
				merged, err := c.ApprovePullRequest(ctx, id, core.Approval{Head: shown.Shown, Subject: shown.Subject})
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(out, merged)
				}
				fmt.Fprintf(out, "Merged pull request #%d into %s as %s: %s\n\n", merged.Number, printable(merged.Base),
					printable(short(merged.MergeCommit)), printable(shown.Subject))
				if merged.Unfinished != "" {
					fmt.Fprintf(out, "%s\nRun alamino pr show %d.\n\n", printable(merged.Unfinished), merged.Task)
				}
				if merged.Waits != "" {
					fmt.Fprintf(out, "%s\n\n", printable(merged.Waits))
				}
				return printPullRequest(out, merged)
			})
		},
	}
	approve.Flags().BoolVar(&yes, "yes", false, "merge it, as it is shown")
	approve.Flags().BoolVar(&asJSON, "json", false, "print the pull request as JSON: the one it would merge, or with --yes the merged one")
	return approve
}

// printApproval says what approve would merge, and how to merge it.
func printApproval(out io.Writer, pr core.PullRequest) error {
	fmt.Fprintf(out, "Approve would merge pull request #%d of %s into %s, as one commit:\n\n", pr.Number, printable(pr.Repo), printable(pr.Base))
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(table, "  subject\t%s\n", printable(pr.Subject))
	fmt.Fprintf(table, "  head\t%s, the commit alamino showed and tested\n", printable(short(pr.Shown)))
	fmt.Fprintf(table, "  into\t%s, whose branch %s is deleted on GitHub\n", printable(pr.Base), printable(pr.Branch))
	if err := table.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "\nA merge can start a deploy. To merge it, run:\n  alamino pr approve %d --yes\n", pr.Task)
	return err
}

// printPullRequest prints the pull request of a card, what GitHub said of it
// when it was asked, and what can be done with it.
func printPullRequest(out io.Writer, pr core.PullRequest) error {
	if pr.Number == 0 {
		fmt.Fprintf(out, "Task %d of %s has no pull request.\n", pr.Task, printable(pr.Project))
	} else {
		fmt.Fprintf(out, "Task %d: pull request #%d of %s, %s\n", pr.Task, pr.Number, printable(pr.Repo), printable(pr.Status.Label))
		table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintf(table, "  address\t%s\n", printable(pr.URL))
		fmt.Fprintf(table, "  branch\t%s into %s\n", printable(pr.Branch), printable(pr.Base))
		if gh := pr.GitHub; gh != nil {
			fmt.Fprintf(table, "  title\t%s\n", printable(gh.Title))
			fmt.Fprintf(table, "  head\t%s\n", headLine(pr))
			if pr.Status.State == status.PullRequestOpen {
				fmt.Fprintf(table, "  mergeable\t%s\n", printable(string(gh.Mergeable)))
			}
		} else {
			fmt.Fprintf(table, "  shown\t%s, the commit alamino tested\n", printable(short(pr.Shown)))
		}
		fmt.Fprintf(table, "  opened\t%s\n", moment(pr.OpenedAt))
		if pr.MergedAt != nil {
			fmt.Fprintf(table, "  merged\t%s, as %s\n", moment(pr.MergedAt), printable(short(pr.MergeCommit)))
		}
		if pr.ClosedAt != nil {
			fmt.Fprintf(table, "  closed\t%s\n", moment(pr.ClosedAt))
		}
		fmt.Fprintf(table, "  test run\t%s\n", testRunLine(pr.TestRun))
		if err := table.Flush(); err != nil {
			return err
		}
		if err := printOnGitHub(out, pr); err != nil {
			return err
		}
	}
	return printControls(out, pr.Status.Controls, func(action status.Action) string {
		return commandFor(action, pr.Task)
	})
}

// headLine says which commit the pull request is at, and whether it is the
// one alamino showed and tested.
func headLine(pr core.PullRequest) string {
	head := printable(short(pr.GitHub.Head))
	if pr.GitHub.Head == pr.Shown {
		return head + ", the commit alamino showed and tested"
	}
	return head + ", and the commit alamino showed and tested is " + printable(short(pr.Shown))
}

// testRunLine is the outcome of alamino's own run of the recipe on the
// commit it showed.
func testRunLine(s *core.Sample) string {
	if s == nil {
		return "none"
	}
	failed := 0
	for _, command := range s.Detail.Commands {
		if command.Outcome != setup.Passed {
			failed++
		}
	}
	if failed == 0 {
		return fmt.Sprintf("every command of the recipe passed on %s", printable(short(s.Commit)))
	}
	return fmt.Sprintf("%s of %d did not pass on %s", counted(failed, "command"), len(s.Detail.Commands), printable(short(s.Commit)))
}

// printOnGitHub prints the checks GitHub reports on the head of an open pull
// request, and the workflow runs of the merge commit of a merged one.
func printOnGitHub(out io.Writer, pr core.PullRequest) error {
	gh := pr.GitHub
	if gh == nil {
		_, err := fmt.Fprintf(out, "\nalamino pr show %d asks GitHub how it stands now.\n", pr.Task)
		return err
	}
	switch pr.Status.State {
	case status.PullRequestOpen:
		if len(gh.Checks) == 0 {
			fmt.Fprintln(out, "\nNo check runs on the head.")
		} else {
			fmt.Fprintln(out, "\nChecks on the head")
			table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			for _, check := range gh.Checks {
				fmt.Fprintf(table, "  %s\t%s\t%s\n", printable(string(check.Bucket)), printable(check.Name), printable(check.Link))
			}
			if err := table.Flush(); err != nil {
				return err
			}
		}
	case status.PullRequestMerged:
		if len(gh.Runs) == 0 {
			fmt.Fprintln(out, "\nNo workflow run of the merge commit yet.")
		} else {
			fmt.Fprintln(out, "\nWorkflow runs of the merge commit")
			table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			for _, run := range gh.Runs {
				fmt.Fprintf(table, "  %s\t%s\t%s\t%s\n", printable(string(run.Bucket)), printable(run.Name), printable(run.Event), printable(run.URL))
			}
			if err := table.Flush(); err != nil {
				return err
			}
		}
	}
	return nil
}
