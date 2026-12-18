package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

// maxRecipeRead bounds what is read as a recipe written in a file.
const maxRecipeRead = 1 << 20

func newRecipe() *cobra.Command {
	r := &cobra.Command{
		Use:   "recipe",
		Short: "See and change the setup recipe of a project",
		Long: "The setup recipe of a project says how a fresh copy of it is made ready for work:\n" +
			"the commands that install, test and lint each of its folders, and the files git does\n" +
			"not track that are copied in from your checkout, such as a settings file.\n\n" +
			"alamino proposes a recipe from the lockfiles and the CI workflows of the project, and\n" +
			"the proposal follows the repository until you change something. From then on the\n" +
			"recipe is yours and stays as you left it. It is kept in alamino's own database and\n" +
			"never in the repository.\n\n" +
			"Nothing of a recipe runs until you confirm it as it is, and a change asks for the\n" +
			"confirmation again. Once it is confirmed, alamino recipe check tries it in a fresh\n" +
			"working tree of the project.\n\n" +
			"Each command is about the project whose checkout you are in, or the one named with\n" +
			"--project.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	r.AddCommand(newRecipeShow(), newRecipeSet(), newRecipeReset(), newRecipeFiles(), newRecipeConfirm(), newRecipeCheck())
	return r
}

func newRecipeShow() *cobra.Command {
	var (
		project  string
		proposed bool
		asJSON   bool
	)
	show := &cobra.Command{
		Use:   "show",
		Short: "Show the recipe of a project",
		Long: "Shows the recipe of a project: yours, or the proposed one while you changed nothing.\n" +
			"--proposed shows what alamino proposes now, whatever you made of it since.\n\n" +
			"--json prints the recipe in the form alamino recipe set --from reads.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				name, err := projectFor(ctx, c, project)
				if err != nil {
					return err
				}
				read := c.Recipe
				if proposed {
					read = c.ProposedRecipe
				}
				r, err := read(ctx, name)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, r)
				}
				if proposed {
					return printRecipe(out, r, false)
				}
				return printRecipeAndControls(out, r)
			})
		},
	}
	show.Flags().StringVar(&project, "project", "", "the project (default: the one whose checkout you are in)")
	show.Flags().BoolVar(&proposed, "proposed", false, "show what alamino proposes now and not the recipe you changed")
	show.Flags().BoolVar(&asJSON, "json", false, "print the recipe as JSON")
	return show
}

func newRecipeSet() *cobra.Command {
	var (
		project, from, folder string
		install, test, lint   []string
		dropped, copied       []string
		asJSON                bool
	)
	// The flag that gives the commands of each step.
	steps := map[lang.Step]*[]string{lang.StepInstall: &install, lang.StepTest: &test, lang.StepLint: &lint}
	set := &cobra.Command{
		Use:   "set",
		Short: "Change the recipe of a project, a part of it or the whole",
		Long: "Changes the recipe of a project. What you do not name stays as it is.\n\n" +
			"  --folder <path> with --install, --test or --lint gives a folder the commands of a\n" +
			"  step, in place of the ones it had. Give the flag once per command, in the order they\n" +
			"  run. A command is one line for a shell, run in the folder. An empty one, as in\n" +
			"  --lint \"\", leaves the step with no command. The top of the repository is written\n" +
			"  as a dot, and a folder the recipe does not have is added to it.\n\n" +
			"  --drop-folder <path> takes a folder out of the recipe.\n\n" +
			"  --copy <path> names the files that are copied from your checkout, in place of the\n" +
			"  ones named before. Give it once per file, each by its exact path from the top of the\n" +
			"  repository: a pattern is refused. --copy \"\" copies none. alamino recipe files lists\n" +
			"  the files git ignores in your checkout, which is where such a file is found.\n\n" +
			"  --from <file> stores a whole recipe, written as alamino recipe show --json prints it,\n" +
			"  in place of the one the project has. --from - reads it from standard input.",
		Example: "  alamino recipe set --folder api --install \"uv sync --locked --all-extras\"\n" +
			"  alamino recipe set --folder web --lint \"pnpm lint\" --lint \"pnpm typecheck\"\n" +
			"  alamino recipe set --copy api/.env --copy api/config/roles.py\n" +
			"  alamino recipe show --json > recipe.json\n" +
			"  alamino recipe set --from recipe.json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			given := cmd.Flags()
			edit := recipe.Edit{Folder: folder, Steps: map[lang.Step][]string{}, DropFolders: dropped}
			for _, step := range lang.Steps() {
				if given.Changed(string(step)) {
					edit.Steps[step] = *steps[step]
				}
			}
			if given.Changed("copy") {
				edit.SetCopy, edit.Copy = true, copied
			}
			parts := given.Changed("folder") || len(edit.Steps) > 0 || given.Changed("drop-folder") || edit.SetCopy

			var whole *recipe.Recipe
			switch {
			case given.Changed("from") && parts:
				return errors.New("--from stores a whole recipe and goes alone: change a part of it in a second command")
			case given.Changed("from"):
				read, err := readRecipeFile(cmd, from)
				if err != nil {
					return err
				}
				whole = &read
			case !parts:
				return errors.New("nothing to change: give --folder with --install, --test or --lint, --drop-folder, --copy or --from")
			case len(edit.Steps) > 0 && folder == "":
				return errors.New("--install, --test and --lint go with --folder, which says where the commands run")
			case given.Changed("folder") && len(edit.Steps) == 0:
				return errors.New("--folder goes with --install, --test or --lint, which give it its commands")
			}

			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				name, err := projectFor(ctx, c, project)
				if err != nil {
					return err
				}
				var r core.ProjectRecipe
				if whole != nil {
					r, err = c.SetRecipe(ctx, name, *whole)
				} else {
					r, err = c.EditRecipe(ctx, name, edit)
				}
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, r)
				}
				fmt.Fprintf(out, "Stored the recipe of %s.\n\n", printable(r.Project))
				return printRecipeAndControls(out, r)
			})
		},
	}
	set.Flags().StringVar(&project, "project", "", "the project (default: the one whose checkout you are in)")
	set.Flags().StringVar(&folder, "folder", "", "the folder whose commands are given, from the top of the repository (. for the top)")
	set.Flags().StringArrayVar(&install, string(lang.StepInstall), nil, "a command that installs what the folder needs (give it once per command)")
	set.Flags().StringArrayVar(&test, string(lang.StepTest), nil, "a command that tests the folder (give it once per command)")
	set.Flags().StringArrayVar(&lint, string(lang.StepLint), nil, "a command that lints the folder (give it once per command)")
	set.Flags().StringArrayVar(&dropped, "drop-folder", nil, "a folder to take out of the recipe (give it once per folder)")
	set.Flags().StringArrayVar(&copied, "copy", nil, "a file to copy from your checkout, by its exact path (give it once per file)")
	set.Flags().StringVar(&from, "from", "", "a file that holds a whole recipe as JSON (- reads it from standard input)")
	set.Flags().BoolVar(&asJSON, "json", false, "print the stored recipe as JSON")
	return set
}

// readRecipeFile reads a whole recipe from a file a person names, or from
// standard input for a dash.
func readRecipeFile(cmd *cobra.Command, name string) (recipe.Recipe, error) {
	source, in := "standard input", cmd.InOrStdin()
	if name != "-" {
		file, err := os.Open(name)
		if err != nil {
			return recipe.Recipe{}, fmt.Errorf("read the recipe: %w", err)
		}
		defer file.Close()
		source, in = name, file
	}
	text, err := io.ReadAll(io.LimitReader(in, maxRecipeRead+1))
	if err != nil {
		return recipe.Recipe{}, fmt.Errorf("read the recipe from %s: %w", source, err)
	}
	if len(text) > maxRecipeRead {
		return recipe.Recipe{}, fmt.Errorf("what %s holds is too long to be a recipe", source)
	}
	read, err := core.ReadRecipe(text)
	if err != nil {
		return recipe.Recipe{}, fmt.Errorf("%s: %w", source, err)
	}
	return read, nil
}

func newRecipeReset() *cobra.Command {
	var (
		project string
		asJSON  bool
	)
	reset := &cobra.Command{
		Use:   "reset",
		Short: "Forget your changes, so that the project has the proposed recipe again",
		Long: "Forgets the recipe you left for a project. The project then has the recipe alamino\n" +
			"proposes, which follows the repository again.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				name, err := projectFor(ctx, c, project)
				if err != nil {
					return err
				}
				r, err := c.ResetRecipe(ctx, name)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					return printJSON(out, r)
				}
				fmt.Fprintf(out, "%s has the proposed recipe again.\n\n", printable(r.Project))
				return printRecipeAndControls(out, r)
			})
		},
	}
	reset.Flags().StringVar(&project, "project", "", "the project (default: the one whose checkout you are in)")
	reset.Flags().BoolVar(&asJSON, "json", false, "print the proposed recipe as JSON")
	return reset
}

func newRecipeFiles() *cobra.Command {
	var (
		project string
		asJSON  bool
	)
	files := &cobra.Command{
		Use:   "files",
		Short: "List the files of your checkout that git ignores, which a recipe could copy",
		Long: "Lists the files git ignores in your checkout of a project. A fresh copy of the project\n" +
			"lacks them, and among them are the ones its tests need: a settings file, a list of\n" +
			"roles. Name those with alamino recipe set --copy.\n\n" +
			"Only the names are read, and nothing is kept. A folder git ignores as a whole, such\n" +
			"as what a package manager installed, is not looked into: a file inside one can still\n" +
			"be named by its path.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				name, err := projectFor(ctx, c, project)
				if err != nil {
					return err
				}
				candidates, err := c.CopyCandidates(ctx, name)
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(cmd.OutOrStdout(), candidates)
				}
				return printCandidates(cmd.OutOrStdout(), candidates)
			})
		},
	}
	files.Flags().StringVar(&project, "project", "", "the project (default: the one whose checkout you are in)")
	files.Flags().BoolVar(&asJSON, "json", false, "print the files as JSON")
	return files
}

func newRecipeConfirm() *cobra.Command {
	var (
		project string
		asJSON  bool
	)
	confirm := &cobra.Command{
		Use:   "confirm [fingerprint]",
		Short: "Let alamino run the recipe of a project as it is",
		Long: "Without a fingerprint, prints the recipe as it is, what confirming it allows, and the\n" +
			"command that confirms it, which ends with the fingerprint of the recipe shown.\n\n" +
			"With the fingerprint, confirms the recipe. A recipe that changed since it was shown\n" +
			"has another fingerprint and is not confirmed, so what you confirm is what you read.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				name, err := projectFor(ctx, c, project)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if len(args) == 0 {
					r, err := c.Recipe(ctx, name)
					if err != nil {
						return err
					}
					// The answer of the status is shown, and nothing is decided
					// here: the core refuses the same.
					if control, _ := r.Status.Control(status.ConfirmRecipe); !control.Enabled {
						return &core.Refusal{Subject: "the recipe of " + r.Project, Control: control}
					}
					return printConfirmation(out, r)
				}
				r, err := c.ConfirmRecipe(ctx, name, args[0])
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(out, r)
				}
				fmt.Fprintf(out, "Confirmed the recipe of %s.\n\n", printable(r.Project))
				return printRecipeAndControls(out, r)
			})
		},
	}
	confirm.Flags().StringVar(&project, "project", "", "the project (default: the one whose checkout you are in)")
	confirm.Flags().BoolVar(&asJSON, "json", false, "print the confirmed recipe as JSON")
	return confirm
}

func newRecipeCheck() *cobra.Command {
	var (
		project string
		asJSON  bool
	)
	check := &cobra.Command{
		Use:   "check",
		Short: "Try the confirmed recipe of a project in a fresh working tree",
		Long: "Makes a fresh working tree of the default branch, as alamino last fetched it, copies\n" +
			"the files of the recipe into it from your checkout, and runs the commands of the\n" +
			"recipe there: the installs of every folder, then the tests and the lints of each\n" +
			"folder whose installs passed. The tree is removed with everything in it when the check\n" +
			"ends, however it ends. Ctrl-C stops it.\n\n" +
			"What each command came to is kept until the recipe changes. What the commands print\n" +
			"goes to a log file, readable by you only, that the next check writes anew.\n\n" +
			"The command exits with 1 when a command of the recipe did not pass.",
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
				progress := core.CheckProgress{}
				if !asJSON {
					progress.Started = func(commit, log string) {
						fmt.Fprintf(out, "Checking the recipe of %s in a fresh working tree of commit %s.\n", printable(name), printable(short(commit)))
						fmt.Fprintf(out, "What the commands print goes to %s.\n\n", printable(log))
					}
					progress.Ran = func(command setup.Command) {
						fmt.Fprintf(out, "  %s\n", commandLine(command, width))
					}
				}
				r, err = c.CheckRecipe(ctx, name, progress)
				if err != nil {
					return err
				}
				if asJSON {
					if err := printJSON(out, r); err != nil {
						return err
					}
				}
				if r.Check == nil || !r.Check.Passed {
					return fmt.Errorf("the recipe of %s did not pass its check", r.Project)
				}
				if !asJSON {
					fmt.Fprintln(out, "\nThe check passed.")
				}
				return nil
			})
		},
	}
	check.Flags().StringVar(&project, "project", "", "the project (default: the one whose checkout you are in)")
	check.Flags().BoolVar(&asJSON, "json", false, "print the checked recipe as JSON once the check ends")
	return check
}

// printConfirmation prints a recipe with what confirming it allows and the
// command that confirms it as it is shown.
func printConfirmation(out io.Writer, r core.ProjectRecipe) error {
	if err := printRecipe(out, r, true); err != nil {
		return err
	}
	fmt.Fprintln(out, "\nBefore you confirm")
	for _, sentence := range core.RecipeNotice {
		fmt.Fprintf(out, "  %s\n", printable(sentence))
	}
	fmt.Fprintln(out, "\nIf this is the recipe you want run, confirm it as it is shown here:")
	_, err := fmt.Fprintf(out, "  alamino recipe confirm --project %s %s\n", printable(r.Project), printable(r.Fingerprint))
	return err
}

// printRecipeAndControls prints the recipe a project has, its last check, and
// what can be done with it.
func printRecipeAndControls(out io.Writer, r core.ProjectRecipe) error {
	if err := printRecipe(out, r, true); err != nil {
		return err
	}
	if check := r.Check; check != nil {
		result := "passed"
		if !check.Passed {
			result = "did not pass"
		}
		fmt.Fprintf(out, "\nLast check, of commit %s at %s: it %s.\n", printable(short(check.Commit)), moment(check.CheckedAt), result)
		width := folderWidth(r.Recipe.Folders)
		for _, command := range check.Commands {
			fmt.Fprintf(out, "  %s\n", commandLine(command, width))
		}
		fmt.Fprintf(out, "What the commands printed is in %s, until the next check.\n", printable(check.Log))
	}
	return printControls(out, r.Status.Controls, func(action status.Action) string {
		// A check is stopped by the program that runs it, and Ctrl-C stops
		// the one this command runs.
		if action == status.StopCheck {
			return "Ctrl-C where alamino recipe check runs"
		}
		return fmt.Sprintf("alamino recipe %s --project %s", action, r.Project)
	})
}

// outcomeColumn is the width of the column the outcome of a command is
// printed in.
const outcomeColumn = len(setup.TimedOut) + 2

// folderWidth is the width of the column the folders of a recipe are printed
// in.
func folderWidth(folders []recipe.Folder) int {
	width := 0
	for _, folder := range folders {
		width = max(width, len([]rune(printable(folder.Path))))
	}
	return width
}

// commandLine is a command of a check on one line: what came of it, where
// and what it is, and why it did not pass or how long it ran. width is the
// width of the folder column.
func commandLine(command setup.Command, width int) string {
	line := fmt.Sprintf("%-*s%-*s  %-*s%s", outcomeColumn, command.Outcome, width, printable(command.Folder), stepColumn, command.Step, printable(command.Command))
	if command.ExitCode != 0 {
		line += fmt.Sprintf("  exit %d", command.ExitCode)
	}
	if command.Note != "" {
		line += "  " + printable(command.Note)
	}
	switch command.Outcome {
	case setup.Passed, setup.TimedOut, setup.Stopped:
		line += "  " + took(command.Millis)
	case setup.Failed:
		if command.ExitCode != 0 {
			line += "  " + took(command.Millis)
		}
	}
	return line
}

// took is how long a command ran, to a tenth of a second, always in
// seconds below a minute: 0.5s, 7.7s, 1m55.9s.
func took(millis int64) string {
	ran := (time.Duration(millis) * time.Millisecond).Round(100 * time.Millisecond)
	if ran < time.Minute {
		return fmt.Sprintf("%.1fs", ran.Seconds())
	}
	return ran.String()
}

// stepColumn is the width of the column the name of a step is printed in.
const stepColumn = len("install") + 2

// printRecipe prints a recipe. inUse says it is the one the project has, and
// not a proposal that was asked for by itself.
func printRecipe(out io.Writer, r core.ProjectRecipe, inUse bool) error {
	switch {
	case !r.Proposed:
		fmt.Fprintf(out, "%s: your recipe, last changed %s.\n", printable(r.Project), moment(r.UpdatedAt))
	case inUse:
		fmt.Fprintf(out, "%s: the proposed recipe, read from commit %s. You changed nothing, so it follows the repository.\n",
			printable(r.Project), printable(short(r.Commit)))
	default:
		fmt.Fprintf(out, "%s: what alamino proposes now, read from commit %s.\n", printable(r.Project), printable(short(r.Commit)))
	}
	if inUse {
		if r.ConfirmedAt != nil {
			fmt.Fprintf(out, "Confirmed %s.\n", moment(r.ConfirmedAt))
		} else {
			fmt.Fprintln(out, "Not confirmed: nothing of it runs until you confirm it.")
		}
	}

	if len(r.Recipe.Folders) == 0 {
		fmt.Fprintln(out, "\nNo folder has a command.")
	}
	for _, folder := range r.Recipe.Folders {
		where := printable(folder.Path)
		if folder.Path == "." {
			where += " (the top of the repository)"
		}
		fmt.Fprintf(out, "\n%s\n", where)
		for _, step := range lang.Steps() {
			commands := folder.Commands(step)
			if len(commands) == 0 {
				commands = []string{"-"}
			}
			for i, command := range commands {
				name := string(step)
				if i > 0 {
					name = ""
				}
				fmt.Fprintf(out, "  %-*s%s\n", stepColumn, name, printable(command))
			}
		}
	}

	if len(r.Recipe.Copy) == 0 {
		_, err := fmt.Fprintln(out, "\nNo file is copied from your checkout.")
		return err
	}
	fmt.Fprintln(out, "\nCopied from your checkout")
	width := 0
	for _, file := range r.Recipe.Copy {
		width = max(width, len([]rune(printable(file))))
	}
	for _, file := range r.Recipe.Copy {
		if slices.Contains(r.NotInCheckout, file) {
			fmt.Fprintf(out, "  %-*s  not in your checkout now\n", width, printable(file))
			continue
		}
		fmt.Fprintf(out, "  %s\n", printable(file))
	}
	return nil
}

func printCandidates(out io.Writer, candidates core.CopyCandidates) error {
	if len(candidates.Files) == 0 {
		_, err := fmt.Fprintf(out, "Git ignores no file in your checkout of %s, apart from folders it ignores as a whole.\n", printable(candidates.Project))
		return err
	}
	fmt.Fprintf(out, "%s: the files git ignores in your checkout\n", printable(candidates.Project))
	width := 0
	for _, file := range candidates.Files {
		width = max(width, len([]rune(printable(file.Path))))
	}
	for _, file := range candidates.Files {
		if file.InRecipe {
			fmt.Fprintf(out, "  %-*s  in the recipe\n", width, printable(file.Path))
			continue
		}
		fmt.Fprintf(out, "  %s\n", printable(file.Path))
	}
	if candidates.More > 0 {
		fmt.Fprintf(out, "%s not listed.\n", countedAs(candidates.More, "more file is", "more files are"))
	}
	_, err := fmt.Fprintln(out, "\nName the ones a fresh copy needs with alamino recipe set --copy <path>.")
	return err
}
