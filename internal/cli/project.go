package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/plan"
	"github.com/mika-rafie/alamino/internal/survey"
	"github.com/mika-rafie/alamino/internal/title"
)

func newProject() *cobra.Command {
	project := &cobra.Command{
		Use:   "project",
		Short: "Register the projects alamino works on, and look at them",
		Long: "A project is a repository on GitHub, registered from your checkout of it.\n" +
			"alamino keeps its own clone of each project under its home and only reads your checkout.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	project.AddCommand(newProjectAdd(), newProjectList(), newProjectShow(), newProjectRefresh(), newProjectSet(), newProjectRemove())
	return project
}

func newProjectAdd() *cobra.Command {
	var name, mission string
	add := &cobra.Command{
		Use:   "add [path]",
		Short: "Register the repository a checkout was cloned from",
		Long: "Registers the repository on GitHub that the checkout at path, or the current folder,\n" +
			"has as its origin. alamino makes its own clone, fetches the default branch with your\n" +
			"git credentials, and reads the structure of the project from it.\n" +
			"Your checkout is only read.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) == 1 {
				path = args[0]
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				p, err := c.AddProject(ctx, core.NewProject{Path: path, Name: name, Mission: mission})
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				fmt.Fprintf(out, "Registered %s.\n\n", printable(p.Name))
				return printProject(out, p)
			})
		},
	}
	add.Flags().StringVar(&name, "name", "", "the short name the project goes by (default: the name of the repository)")
	add.Flags().StringVar(&mission, "mission", "", "a short text on what the project is for")
	return add
}

func newProjectList() *cobra.Command {
	var asJSON bool
	list := &cobra.Command{
		Use:   "list",
		Short: "List the registered projects",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				projects, err := c.Projects(ctx)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, projects)
				}
				if len(projects) == 0 {
					_, err := fmt.Fprintln(out, "No project is registered. Run alamino project add inside a checkout.")
					return err
				}
				table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
				fmt.Fprintln(table, "NAME\tREPOSITORY\tBRANCH\tLANGUAGES\tCHECKOUT")
				for _, p := range projects {
					fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n",
						printable(p.Name), printable(p.Repo), printable(p.DefaultBranch), languageNames(p.Survey), printable(p.Checkout))
				}
				return table.Flush()
			})
		},
	}
	list.Flags().BoolVar(&asJSON, "json", false, "print the projects as JSON")
	return list
}

func newProjectShow() *cobra.Command {
	var asJSON bool
	show := &cobra.Command{
		Use:   "show <project>",
		Short: "Show a project and the structure read from its repository",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				p, err := c.Project(ctx, args[0])
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(cmd.OutOrStdout(), p)
				}
				return printProject(cmd.OutOrStdout(), p)
			})
		},
	}
	show.Flags().BoolVar(&asJSON, "json", false, "print the project as JSON")
	return show
}

func newProjectRefresh() *cobra.Command {
	return &cobra.Command{
		Use:   "refresh <project>",
		Short: "Fetch the default branch again and read the structure it has now",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				p, err := c.RefreshProject(ctx, args[0])
				if err != nil {
					return err
				}
				return printProject(cmd.OutOrStdout(), p)
			})
		},
	}
}

func newProjectSet() *cobra.Command {
	var (
		mission, kind string
		prefixes      []string
		plans         []string
		defaultPlans  bool
	)
	set := &cobra.Command{
		Use:   "set <project>",
		Short: "Change the mission, the title convention or the plan file names of a project",
		Long: "Changes what you decide about a project.\n\n" +
			"The title convention is how the title of a pull request is written, which is also the\n" +
			"subject of the commit it is merged as:\n" +
			"  --title conventional              type(scope): summary\n" +
			"  --title prefix --prefix api ...   api: summary, with the areas of the project\n\n" +
			"The plan file names are the patterns a file must match to be read as a plan. A pattern\n" +
			"with no slash is matched against the name of a file wherever it is, and one with a slash\n" +
			"against its path from the top of the checkout:\n" +
			"  --plans '*_plan.md' --plans 'docs/plans/*.md'\n" +
			"  --default-plans                   *_plan.md and *next_step*.md again",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			changes := cmd.Flags()
			if !changes.Changed("mission") && !changes.Changed("title") && !changes.Changed("prefix") &&
				!changes.Changed("plans") && !defaultPlans {
				return errors.New("nothing to change: give --mission, --title with its --prefix, --plans or --default-plans")
			}
			if changes.Changed("prefix") && !changes.Changed("title") {
				return errors.New("--prefix goes with --title prefix")
			}
			if changes.Changed("plans") && defaultPlans {
				return errors.New("give --plans or --default-plans, not both")
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				// Everything is checked before anything is stored, so a
				// command that is refused changes nothing.
				p, err := c.Project(ctx, args[0])
				if err != nil {
					return err
				}
				convention := p.Title
				if changes.Changed("title") {
					if convention, err = (title.Convention{Kind: title.Kind(kind), Prefixes: prefixes}).Checked(); err != nil {
						return err
					}
				}
				if changes.Changed("plans") {
					if plans, err = plan.CheckedPatterns(plans); err != nil {
						return err
					}
				}
				if changes.Changed("mission") {
					if p, err = c.SetProjectMission(ctx, args[0], mission); err != nil {
						return err
					}
				}
				if changes.Changed("title") {
					if p, err = c.SetProjectTitle(ctx, args[0], convention); err != nil {
						return err
					}
				}
				if changes.Changed("plans") || defaultPlans {
					// No pattern is the default names.
					if p, err = c.SetProjectPlanPatterns(ctx, args[0], plans); err != nil {
						return err
					}
				}
				return printProject(cmd.OutOrStdout(), p)
			})
		},
	}
	set.Flags().StringVar(&mission, "mission", "", "a short text on what the project is for")
	set.Flags().StringVar(&kind, "title", "", "the title convention: conventional or prefix")
	set.Flags().StringArrayVar(&prefixes, "prefix", nil, "an area a prefix title starts with (give it once per area)")
	set.Flags().StringArrayVar(&plans, "plans", nil, "a pattern a plan file matches (give it once per pattern)")
	set.Flags().BoolVar(&defaultPlans, "default-plans", false, "look for plan files by the default names again")
	return set
}

func newProjectRemove() *cobra.Command {
	var withTasks bool
	remove := &cobra.Command{
		Use:   "remove <project>",
		Short: "Forget a project and delete alamino's own clone of it",
		Long: "Forgets a project and deletes the clone alamino keeps of it under its home, and its\n" +
			"tasks. Your checkout and the repository on GitHub are not touched.\n\n" +
			"A project that still has open tasks is removed only with --with-tasks.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				removed, err := c.RemoveProject(ctx, args[0], core.Removal{WithOpenTasks: withTasks})
				var open *core.OpenTasksError
				if errors.As(err, &open) {
					return fmt.Errorf("%w. Close what is open, or run this again with --with-tasks", err)
				}
				if err != nil {
					return err
				}
				what := printable(removed.Project.Name)
				if removed.Tasks > 0 {
					what += " and its " + counted(removed.Tasks, "task")
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "Removed %s. Your checkout at %s is as it was.\n", what, printable(removed.Project.Checkout))
				return err
			})
		},
	}
	remove.Flags().BoolVar(&withTasks, "with-tasks", false, "remove the project even though it has open tasks, and delete them with it")
	return remove
}

func printJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

// languageNames is the languages of a survey on one line, the largest first.
func languageNames(s *survey.Survey) string {
	if s == nil {
		return "(not read yet)"
	}
	names := make([]string, len(s.Languages))
	for i, l := range s.Languages {
		names[i] = printable(l.Name)
	}
	if len(names) == 0 {
		return "(none)"
	}
	return strings.Join(names, ", ")
}

func printProject(out io.Writer, p core.Project) error {
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(table, "%s\n", printable(p.Name))
	fmt.Fprintf(table, "  repository\t%s on %s\n", printable(p.Repo), printable(p.Host))
	fmt.Fprintf(table, "  origin\t%s\n", printable(p.Origin))
	fmt.Fprintf(table, "  checkout\t%s\n", printable(p.Checkout))
	fmt.Fprintf(table, "  default branch\t%s\n", orDash(p.DefaultBranch))
	fmt.Fprintf(table, "  mission\t%s\n", orDash(p.Mission))
	fmt.Fprintf(table, "  title\t%s\n", titleLine(p.Title))
	fmt.Fprintf(table, "  plan files\t%s\n", printableList(p.PlanPatterns))
	if p.Survey == nil {
		fmt.Fprintf(table, "  structure\tnot read yet: run alamino project refresh %s\n", printable(p.Name))
		return table.Flush()
	}
	fmt.Fprintf(table, "  structure\tread %s at commit %s\n", p.SurveyedAt.Local().Format("2006-01-02 15:04"), printable(short(p.Survey.Commit)))
	if err := table.Flush(); err != nil {
		return err
	}
	return printSurvey(out, *p.Survey)
}

// printableList is a list of names on one line.
func printableList(names []string) string {
	shown := make([]string, len(names))
	for i, name := range names {
		shown[i] = printable(name)
	}
	return strings.Join(shown, ", ")
}

func orDash(text string) string {
	if text == "" {
		return "-"
	}
	return printable(text)
}

func titleLine(c title.Convention) string {
	if c.Kind != title.Prefix {
		return "conventional commit: type(scope): summary"
	}
	prefixes := make([]string, len(c.Prefixes))
	for i, prefix := range c.Prefixes {
		prefixes[i] = printable(prefix)
	}
	return "prefix: summary, with one of " + strings.Join(prefixes, ", ")
}

// short is the first twelve characters of a commit id, enough to find it.
func short(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

func printSurvey(out io.Writer, s survey.Survey) error {
	section := func(heading string) *tabwriter.Writer {
		fmt.Fprintf(out, "\n%s\n", heading)
		return tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	}

	if len(s.Languages) > 0 {
		var total int64
		for _, l := range s.Languages {
			total += l.Bytes
		}
		table := section("Languages")
		for _, l := range s.Languages {
			fmt.Fprintf(table, "  %s\t%s\t%s\t%s\n", printable(l.Name), share(l.Bytes, total), counted(l.Files, "file"), counted(l.Tests, "test file"))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}

	if len(s.Units) > 0 {
		names := map[string]string{}
		for _, l := range s.Languages {
			names[l.ID] = l.Name
		}
		// One block per unit, so a unit built on many frameworks does not
		// push the others off the screen.
		table := section("Units")
		for _, u := range s.Units {
			sources := counted(u.Sources, "source file")
			if u.Interface > 0 {
				sources += fmt.Sprintf(" (%d of the interface)", u.Interface)
			}
			fmt.Fprintf(table, "  %s\t%s, %s, %s\n", printable(u.Path), printable(names[u.Language]), sources, counted(u.Tests, "test file"))
			for _, line := range frameworkLines(u.Frameworks) {
				fmt.Fprintf(table, "  \t%s\n", line)
			}
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}

	if len(s.Folders) > 0 {
		table := section("Folders")
		for _, f := range s.Folders {
			fmt.Fprintf(table, "  %s\t%s\n", printable(f.Name), counted(f.Files, "file"))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}

	if len(s.Workflows) > 0 {
		table := section("CI workflows")
		for _, w := range s.Workflows {
			fmt.Fprintf(table, "  %s\t%s\n", printable(w.Path), printable(w.Name))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}

	if len(s.Notes) > 0 {
		table := section("Could not be read")
		for _, n := range s.Notes {
			fmt.Fprintf(table, "  %s\t%s\n", printable(n.Path), printable(n.Problem))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}
	return nil
}

// share is a part of a total as a percentage. A part too small to round to
// one percent is "<1%", so that it is not read as nothing.
func share(part, total int64) string {
	if total <= 0 || part <= 0 {
		return "0%"
	}
	percent := (part*100 + total/2) / total
	if percent == 0 {
		return "<1%"
	}
	return fmt.Sprintf("%d%%", percent)
}

// frameworkLines is one line per kind of framework, in the order the survey
// gives them: "service: FastAPI, Starlette".
func frameworkLines(frameworks []survey.Framework) []string {
	var kinds []string
	byKind := map[string][]string{}
	for _, f := range frameworks {
		kind := printable(string(f.Kind))
		if _, seen := byKind[kind]; !seen {
			kinds = append(kinds, kind)
		}
		byKind[kind] = append(byKind[kind], printable(f.Name))
	}
	lines := make([]string, len(kinds))
	for i, kind := range kinds {
		lines[i] = kind + ": " + strings.Join(byKind[kind], ", ")
	}
	return lines
}
