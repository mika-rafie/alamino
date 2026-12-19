package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/quality"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

func newQuality() *cobra.Command {
	q := &cobra.Command{
		Use:   "quality",
		Short: "Measure the quality of a project, and show what was measured",
		Long: "Measures a project at the head of its default branch with the quality tools: the\n" +
			"CRAP score of each function, the functions shaped like another, the mutants the\n" +
			"tests do not notice in what the commit changed, and how much of the code the tests\n" +
			"run. Each measurement is kept, so commits can be compared.\n\n" +
			"The tools are set up first, with alamino tools setup, and the recipe of the project\n" +
			"is confirmed, because a measurement runs its commands before the tools.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	q.AddCommand(newQualityMeasure(), newQualityShow())
	return q
}

func newQualityMeasure() *cobra.Command {
	var (
		project    string
		mutate     []string
		noMutation bool
		asJSON     bool
	)
	measure := &cobra.Command{
		Use:   "measure",
		Short: "Measure the quality of a project at the head of its default branch",
		Long: "Makes a fresh working tree of the default branch, as alamino last fetched it, copies\n" +
			"the files of the recipe into it, and runs the commands of the recipe there. Then it\n" +
			"runs crapper, dryer and mutator, one after the other, on the source files of the\n" +
			"parts the survey found, leaving out tests and files a program wrote. Nothing is\n" +
			"fetched for the tools: the tests they run use what the recipe installed.\n\n" +
			"mutator changes the files the commit changed, or those --mutate names, and tries\n" +
			"again only what changed or lived since the last measurement. --no-mutation runs no\n" +
			"mutation.\n\n" +
			"The tree is removed when the measurement ends, however it ends. What the commands and\n" +
			"the tools print goes to a log file, readable by you only. Ctrl-C stops it, and a\n" +
			"measurement that was stopped keeps nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				name, err := projectFor(ctx, c, project)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				// The lines of the commands are printed as they end, so the
				// width of their folder column is taken from the recipe first.
				r, err := c.Recipe(ctx, name)
				if err != nil {
					return err
				}
				width := folderWidth(r.Recipe.Folders)
				opts := core.MeasureOptions{Mutate: mutate, NoMutation: noMutation}
				if !asJSON {
					opts.Started = func(commit, log string) {
						fmt.Fprintf(out, "Measuring %s at commit %s in a fresh working tree.\n", printable(name), printable(short(commit)))
						fmt.Fprintf(out, "What the commands and the tools print goes to %s.\n\n", printable(log))
					}
					opts.Ran = func(command setup.Command) {
						fmt.Fprintf(out, "  %s\n", commandLine(command, width))
					}
					opts.Tool = func(run core.ToolRun) {
						fmt.Fprintf(out, "  %s\n", toolLine(run, width))
					}
				}
				sample, err := c.MeasureQuality(ctx, name, opts)
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(out, sample)
				}
				fmt.Fprintln(out)
				return printSample(out, sample, true)
			})
		},
	}
	measure.Flags().StringVar(&project, "project", "", "the project (default: the one whose checkout you are in)")
	measure.Flags().StringArrayVar(&mutate, "mutate", nil, "a file for mutator to change, from the top of the repository (repeat it for more)")
	measure.Flags().BoolVar(&noMutation, "no-mutation", false, "run no mutation")
	measure.Flags().BoolVar(&asJSON, "json", false, "print the sample as JSON once the measurement ends")
	measure.MarkFlagsMutuallyExclusive("mutate", "no-mutation")
	return measure
}

func newQualityShow() *cobra.Command {
	var (
		project string
		asJSON  bool
	)
	show := &cobra.Command{
		Use:   "show",
		Short: "Show the last measurements of a project, and whether it can be measured",
		Long: "Shows the scores of the last measurement of a project with what is behind them, the\n" +
			"scores of the ones before, and whether the project can be measured now. It changes\n" +
			"nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				name, err := projectFor(ctx, c, project)
				if err != nil {
					return err
				}
				q, err := c.Quality(ctx, name)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, q)
				}
				return printQuality(out, q)
			})
		},
	}
	show.Flags().StringVar(&project, "project", "", "the project (default: the one whose checkout you are in)")
	show.Flags().BoolVar(&asJSON, "json", false, "print the measurements as JSON")
	return show
}

// toolLine is a run of a tool on one line, in the columns commandLine
// prints a command in: it has no folder, and its step is "tool".
func toolLine(run core.ToolRun, width int) string {
	line := fmt.Sprintf("%-*s%-*s  %-*s%s", outcomeColumn, run.Outcome, width, "", stepColumn, "tool", run.Tool)
	if run.ExitCode != 0 {
		line += fmt.Sprintf("  exit %d", run.ExitCode)
	}
	if run.Note != "" {
		line += "  " + printable(run.Note)
	}
	return line + "  " + took(run.Millis)
}

// printQuality prints the last sample in full, the ones before in a table,
// and whether the project can be measured.
func printQuality(out io.Writer, q core.Quality) error {
	if len(q.Samples) == 0 {
		fmt.Fprintf(out, "%s has not been measured.\n", printable(q.Project))
	} else {
		fmt.Fprintf(out, "%s: ", printable(q.Project))
		if err := printSample(out, q.Samples[0], false); err != nil {
			return err
		}
	}
	if len(q.Samples) > 1 {
		fmt.Fprintln(out, "\nThe measurements before")
		table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(table, "  COMMIT\tMEASURED\tWORST CRAP\tABOVE 10\tDUPLICATES\tMUTANTS LIVED\tCOVERAGE\tTESTS")
		for _, s := range q.Samples[1:] {
			fmt.Fprintf(table, "  %s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", printable(short(s.Commit)), moment(s.MeasuredAt),
				worstCRAP(s.Scores), number(s.Scores.CRAPAbove), number(s.Scores.Duplicates), lived(s.Scores.Mutation),
				coverageShare(s.Scores.Coverage), fmt.Sprintf("%d of %d", s.TestsPassed, s.TestsPassed+s.TestsFailed))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}
	if q.Log != "" {
		fmt.Fprintf(out, "\nWhat the last measurement printed is in %s.\n", printable(q.Log))
	}
	return printControls(out, q.Status.Controls, func(action status.Action) string {
		// A measurement is stopped by the program that runs it, and Ctrl-C
		// stops the one this command runs.
		if action == status.StopMeasurement {
			return "Ctrl-C where alamino quality measure runs"
		}
		return "alamino quality measure --project " + q.Project
	})
}

// printSample prints the scores of a sample and what is behind them. ran
// says the runs were printed already, as they ended.
func printSample(out io.Writer, s core.Sample, ran bool) error {
	fmt.Fprintf(out, "commit %s, measured %s.\n", printable(short(s.Commit)), moment(s.MeasuredAt))
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(table, "  Files\t%d measured\n", s.Detail.Files)
	fmt.Fprintf(table, "  CRAP\t%s\n", crapLine(s))
	fmt.Fprintf(table, "  Duplicates\t%s\n", duplicatesLine(s))
	fmt.Fprintf(table, "  Mutation\t%s\n", mutationLine(s))
	fmt.Fprintf(table, "  Coverage\t%s\n", coverageLine(s.Scores))
	fmt.Fprintf(table, "  Tests\t%s\n", tests(s))
	if err := table.Flush(); err != nil {
		return err
	}

	if len(s.Detail.Worst) > 0 {
		fmt.Fprintln(out, "\nThe worst CRAP scores")
		table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, f := range s.Detail.Worst[:min(10, len(s.Detail.Worst))] {
			fmt.Fprintf(table, "  %s\tcomplexity %d\tcoverage %s\t%s %s\n", score(f.CRAP), f.Complexity, percent(f.Coverage),
				printable(f.Namespace), printable(f.Name))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}
	if len(s.Detail.Duplicates) > 0 {
		fmt.Fprintln(out, "\nThe functions most alike")
		for _, d := range s.Detail.Duplicates[:min(10, len(s.Detail.Duplicates))] {
			fmt.Fprintf(out, "  %.2f  %s:%d-%d  %s:%d-%d\n", d.Score, printable(d.Left.File), d.Left.Start, d.Left.End,
				printable(d.Right.File), d.Right.Start, d.Right.End)
		}
	}
	if len(s.Detail.Survivors) > 0 {
		fmt.Fprintln(out, "\nWhere a mutant lived")
		for _, f := range s.Detail.Survivors {
			fmt.Fprintf(out, "  %s:%d  %s  %d lived, %d killed\n", printable(f.Source), f.Line, printable(f.ID), f.Survived, f.Killed)
		}
	}
	if !ran {
		fmt.Fprintln(out, "\nWhat ran")
		width := 0
		for _, command := range s.Detail.Commands {
			width = max(width, len([]rune(printable(command.Folder))))
		}
		for _, command := range s.Detail.Commands {
			fmt.Fprintf(out, "  %s\n", commandLine(command, width))
		}
		for _, run := range s.Detail.Tools {
			fmt.Fprintf(out, "  %s\n", toolLine(run, width))
		}
	}
	return nil
}

func crapLine(sample core.Sample) string {
	s := sample.Scores
	switch {
	case s.Functions == nil || s.CRAPAbove == nil:
		return notTaken(sample, qualitytools.Crapper, "")
	case s.CRAPWorst == nil:
		return fmt.Sprintf("%s scored, none with coverage", counted(*s.Functions, "function"))
	}
	return fmt.Sprintf("worst %s, %d of %s above %g", score(s.CRAPWorst), *s.CRAPAbove, counted(*s.Functions, "function"), quality.CRAPLimit)
}

func duplicatesLine(sample core.Sample) string {
	if sample.Scores.Duplicates == nil {
		return notTaken(sample, qualitytools.Dryer, "")
	}
	return counted(*sample.Scores.Duplicates, "pair")
}

// notTaken says why the scores a tool takes are not in a sample: its run did
// not pass, and what it printed is in the log, or it did not run. on, when
// it is set, says what the tool ran on.
func notTaken(s core.Sample, tool, on string) string {
	if on != "" {
		on = " on " + on
	}
	for _, run := range s.Detail.Tools {
		if run.Tool == tool && run.Outcome != setup.Passed {
			return fmt.Sprintf("not taken: %s did not pass%s, and what it printed is in the log", tool, on)
		}
	}
	return fmt.Sprintf("not taken: %s did not run", tool)
}

func worstCRAP(s quality.Scores) string {
	return score(s.CRAPWorst)
}

func mutationLine(s core.Sample) string {
	m := s.Scores.Mutation
	if m == nil {
		for _, run := range s.Detail.Tools {
			if run.Tool == qualitytools.Mutator {
				return notTaken(s, qualitytools.Mutator, counted(len(s.Detail.Mutated), "file"))
			}
		}
		return "none ran"
	}
	return fmt.Sprintf("%d killed, %d lived, %d places no test runs, in %s", m.Killed, m.Survived, m.Uncovered, counted(len(s.Detail.Mutated), "file"))
}

func lived(m *quality.Mutation) string {
	if m == nil {
		return "-"
	}
	return fmt.Sprintf("%d of %d", m.Survived, m.Survived+m.Killed)
}

func coverageLine(s quality.Scores) string {
	if s.Coverage == nil {
		return "no report"
	}
	return fmt.Sprintf("%s (%d of %d statements and lines)", coverageShare(s.Coverage), s.Covered.Covered, s.Covered.Total)
}

func tests(s core.Sample) string {
	if s.TestsPassed+s.TestsFailed == 0 {
		return "no test command"
	}
	return fmt.Sprintf("%d passed, %d did not, of the test commands of the recipe", s.TestsPassed, s.TestsFailed)
}

// number is a count, or "-" when it was not taken.
func number(v *int) string {
	if v == nil {
		return "-"
	}
	return strconv.Itoa(*v)
}

func score(v *float64) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprintf("%.1f", *v)
}

func percent(v *float64) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", *v)
}

func coverageShare(v *float64) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprintf("%.1f%%", *v*100)
}
