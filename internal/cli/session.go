package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/core"
)

func newSession() *cobra.Command {
	session := &cobra.Command{
		Use:   "session",
		Short: "See the work agents did in your projects outside alamino",
		Long: "Claude Code, Codex and Copilot each keep a file of every session you run with them.\n" +
			"alamino reads from those files where a session ran and when, keeps the sessions that\n" +
			"worked in a registered project, and shows them by project and branch.\n\n" +
			"It stores the folder, the branch, the moments and the path of the file, so you can\n" +
			"find the session again. It reads and stores nothing of what was said in it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	session.AddCommand(newSessionCapture(), newSessionList())
	return session
}

// sessionsListed is how many sessions alamino session list prints unless it
// is asked for every one.
const sessionsListed = 50

const day = 24 * time.Hour

func newSessionCapture() *cobra.Command {
	var (
		days   int
		asJSON bool
	)
	capture := &cobra.Command{
		Use:   "capture",
		Short: "Look at the sessions the agents kept, and store the ones of your projects",
		Long: "Looks at the sessions of the last 7 days, or of as many days as --days says, and stores\n" +
			"each one that worked in a registered project. A session that is stored already is\n" +
			"brought up to date and not stored again, so run the command as often as you like.\n\n" +
			"A session belongs to a project when it worked in its checkout, in another working tree\n" +
			"of it, or in another clone of the same repository. A session that worked on two\n" +
			"branches is stored once for each.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Zero is the length of time the core looks back when not told.
			var back time.Duration
			if cmd.Flags().Changed("days") {
				most := int(core.MaxSessionWindow / day)
				if days < 1 || days > most {
					return fmt.Errorf("--days takes a number of days from 1 to %d, not %d", most, days)
				}
				back = time.Duration(days) * day
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				found, err := c.CaptureSessions(ctx, back)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					if err := printJSON(out, found); err != nil {
						return err
					}
					return unreadAgents(found)
				}
				if err := printCapture(out, found); err != nil {
					return err
				}
				return unreadAgents(found)
			})
		},
	}
	capture.Flags().IntVar(&days, "days", int(core.SessionWindow/day), "look at the sessions of this many days")
	capture.Flags().BoolVar(&asJSON, "json", false, "print what was found as JSON")
	return capture
}

// unreadAgents is the error of a capture in which the sessions of an agent
// could not be read, so that the command fails after it has printed what it
// could.
func unreadAgents(found core.Capture) error {
	if len(found.Problems) == 0 {
		return nil
	}
	names := make([]string, len(found.Problems))
	for i, problem := range found.Problems {
		names[i] = problem.Agent
	}
	return fmt.Errorf("the sessions of %s were not read", strings.Join(names, ", "))
}

func printCapture(out io.Writer, found core.Capture) error {
	fmt.Fprintf(out, "Sessions the agents kept since %s\n", moment(&found.Since))
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(table, "  found\t%d\n", found.Found)
	fmt.Fprintf(table, "  in a registered project\t%d\n", found.Kept)
	fmt.Fprintf(table, "  stored for the first time\t%d\n", found.New)
	if err := table.Flush(); err != nil {
		return err
	}
	if len(found.Problems) > 0 {
		fmt.Fprintln(out, "Not read")
		table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, problem := range found.Problems {
			fmt.Fprintf(table, "  %s\t%s\n", printable(problem.Agent), printable(problem.Problem))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}
	var err error
	switch {
	case found.Kept > 0:
		_, err = fmt.Fprintln(out, "alamino session list shows them, and alamino status shows them branch by branch.")
	case found.Found > 0:
		_, err = fmt.Fprintln(out, "None of them worked in a registered project: alamino project list shows the projects.")
	}
	return err
}

func newSessionList() *cobra.Command {
	var (
		project     string
		all, asJSON bool
	)
	list := &cobra.Command{
		Use:   "list",
		Short: "List the stored sessions, of every project or of one",
		Long: fmt.Sprintf("Lists the sessions alamino session capture stored, the last active first: the %d last\n"+
			"ones, or every one with --all.\n\n"+
			"A line is a session on one branch. BRANCH is the branch the agent recorded, and a dash\n"+
			"when it recorded none or when the session was started in another place. FILE is the\n"+
			"file the agent keeps the session in.", sessionsListed),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				query := core.SessionQuery{Project: project, Limit: sessionsListed}
				if all {
					query.Limit = 0
				}
				list, err := c.Sessions(ctx, query)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, list)
				}
				return printSessions(out, list, project)
			})
		},
	}
	list.Flags().StringVar(&project, "project", "", "list the sessions of this project only")
	list.Flags().BoolVar(&all, "all", false, "list every session, however old")
	list.Flags().BoolVar(&asJSON, "json", false, "print the sessions as JSON")
	return list
}

func printSessions(out io.Writer, list core.SessionList, project string) error {
	if len(list.Sessions) == 0 {
		_, err := fmt.Fprintln(out, "No session is stored. alamino session capture looks at what the agents kept.")
		return err
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tPROJECT\tAGENT\tBRANCH\tSTARTED\tLAST ACTIVE\tFILE")
	for _, session := range list.Sessions {
		fmt.Fprintf(table, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", session.ID, printable(session.Project), printable(session.Agent),
			orDash(session.Branch), moment(session.StartedAt), moment(&session.LastActivity), orDash(session.File))
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if list.More > 0 {
		command := "alamino session list --all"
		if project != "" {
			command += " --project " + printable(project)
		}
		_, err := fmt.Fprintf(out, "%s not listed: %s\n", counted(list.More, "older session"), command)
		return err
	}
	return nil
}

// printCaptured prints the work agents did in a project outside the app,
// branch by branch, under the tasks of the project. A project no agent
// worked in has no such part.
func printCaptured(out io.Writer, band core.ProjectBoard) error {
	if len(band.Captured) == 0 {
		return nil
	}
	fmt.Fprintln(out, "  Captured agent work")
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "    BRANCH\tAGENTS\tSESSIONS\tLAST ACTIVE\tLAST SESSION FILE")
	for _, work := range band.Captured {
		fmt.Fprintf(table, "    %s\t%s\t%d\t%s\t%s\n", orDash(work.Branch), printableList(work.Agents), work.Sessions,
			moment(&work.LastActivity), orDash(work.File))
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if band.CapturedMore > 0 {
		_, err := fmt.Fprintf(out, "    %s not listed: alamino session list --all --project %s\n",
			countedAs(band.CapturedMore, "older branch", "older branches"), printable(band.Name))
		return err
	}
	return nil
}
