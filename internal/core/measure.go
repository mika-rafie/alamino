package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/quality"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/result"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
	"github.com/mika-rafie/alamino/internal/survey"
)

// Quality is where the quality of a project stands: whether it can be
// measured now, and its last samples.
type Quality struct {
	Project string                   `json:"project"`
	Status  status.MeasurementStatus `json:"status"`
	// Samples are the last measured first.
	Samples []Sample `json:"samples"`
	// Log is the file that holds what the last measurement printed, and
	// empty before the first one.
	Log string `json:"log"`
}

// Sample is what one measurement found at one commit.
type Sample struct {
	ID         int64      `json:"id"`
	Commit     string     `json:"commit"`
	MeasuredAt *time.Time `json:"measuredAt"`
	// Tools is the digest of the tools that measured: two samples are
	// comparable when they were measured by the same tools.
	Tools  string         `json:"tools"`
	Scores quality.Scores `json:"scores"`
	// TestsPassed and TestsFailed count the test commands of the recipe.
	TestsPassed int          `json:"testsPassed"`
	TestsFailed int          `json:"testsFailed"`
	Detail      SampleDetail `json:"detail"`
}

// SampleDetail is what is behind the scores of a sample.
type SampleDetail struct {
	// Files counts the files measured, and Mutated names those mutator
	// changed.
	Files   int      `json:"files"`
	Mutated []string `json:"mutated"`
	// Uncovered counts the places of the mutated functions no test runs,
	// which mutator does not try.
	Uncovered int `json:"uncovered"`
	// Covered is what the coverage is the share of.
	Covered quality.Count `json:"covered"`
	// Worst are the functions with the worst CRAP scores, Duplicates the
	// pairs most alike, and Survivors the functions where a mutant lived.
	Worst      []quality.Function  `json:"worst"`
	Duplicates []quality.Duplicate `json:"duplicates"`
	Survivors  []quality.Form      `json:"survivors"`
	// Commands are the commands of the recipe, and Tools the runs of the
	// tools, with what came of each.
	Commands []setup.Command `json:"commands"`
	Tools    []ToolRun       `json:"tools"`
}

// ToolRun is what came of one run of a quality tool.
type ToolRun struct {
	Tool     string        `json:"tool"`
	Outcome  setup.Outcome `json:"outcome"`
	ExitCode int           `json:"exitCode"`
	Millis   int64         `json:"millis"`
	// Note says, in the program's own words, why a run did not pass or did
	// not happen.
	Note string `json:"note"`
}

// MeasureOptions say what a measurement mutates, and who is told how it
// goes.
type MeasureOptions struct {
	// Mutate names the files mutator changes, from the top of the
	// repository. When it is empty, they are the measured files the commit
	// changed.
	Mutate []string
	// NoMutation runs no mutation at all.
	NoMutation bool
	// Started is told the commit and the log once the working tree is
	// ready. Running is told each command of the recipe just before it
	// starts, with the outcome setup.Running, and Ran each command once it
	// ran. ToolRunning is told each run of a tool just before it starts,
	// with the outcome setup.Running, and Tool each run once it ended. Any
	// of them can be nil.
	Started     func(commit, log string)
	Running     func(setup.Command)
	Ran         func(setup.Command)
	ToolRunning func(ToolRun)
	Tool        func(ToolRun)
}

// The limits of the runs of the tools. Each covers a run on every file of a
// project; mutation tries each place of each function it changes.
const (
	crapperTimeout = 60 * time.Minute
	dryerTimeout   = 15 * time.Minute
	mutatorTimeout = 120 * time.Minute
)

// detailLimit bounds each list of a sample's detail.
const detailLimit = 25

// sampleLimit is how many samples Quality returns.
const sampleLimit = 20

// sampleVersion is the shape of the stored detail of a sample. A detail of
// another shape is shown empty.
const sampleVersion = 1

// storedDetail is the detail as the database keeps it.
type storedDetail struct {
	Version int `json:"version"`
	SampleDetail
}

// Quality says whether a project can be measured, and returns its last
// samples.
func (c *Core) Quality(ctx context.Context, project string) (Quality, error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return Quality{}, err
	}
	measurement, err := c.measurementOf(ctx, row)
	if err != nil {
		return Quality{}, err
	}
	rows, err := c.db.QualitySamples(ctx, row.ID, sampleLimit)
	if err != nil {
		return Quality{}, err
	}
	q := Quality{Project: row.Name, Status: measurement, Samples: []Sample{}}
	for _, r := range rows {
		q.Samples = append(q.Samples, sampleOf(r))
	}
	if log := c.home.MeasureLog(strconv.FormatInt(row.ID, 10)); fileExists(log) {
		q.Log = log
	}
	return q, nil
}

// measurementOf derives whether a project can be measured now.
func (c *Core) measurementOf(ctx context.Context, row db.Project) (status.MeasurementStatus, error) {
	use, measured := c.toolsUse()
	return c.measurementWith(ctx, row, use, measured)
}

// measurementWith derives whether a project can be measured, with what uses
// the tools as given.
func (c *Core) measurementWith(ctx context.Context, row db.Project, use status.ToolsUse, measured string) (status.MeasurementStatus, error) {
	facts, err := c.tools().Inspect(ctx)
	if err != nil {
		return status.MeasurementStatus{}, err
	}
	current, err := c.recipeOf(ctx, row)
	if err != nil {
		return status.MeasurementStatus{}, err
	}
	surveyed, ok, err := survey.Stored(row.Survey)
	if err != nil {
		return status.MeasurementStatus{}, fmt.Errorf("project %s: %w", row.Name, err)
	}
	return status.OfMeasurement(status.MeasurementFacts{
		Project:         row.Name,
		ToolsReady:      facts.Ready(),
		RecipeConfirmed: current.Status.State == status.RecipeConfirmed,
		Surveyed:        ok,
		Measurable:      ok && len(surveyed.Units) > 0,
		Use:             use,
		Measured:        measured,
	}), nil
}

// MeasureQuality measures the quality of a project at the commit the app's
// clone last fetched its default branch at, in a working tree of the clone
// that goes when the measurement ends, however it ends.
//
// It copies the files of the confirmed recipe there, runs the recipe's
// installs, tests and lints, then crapper, dryer and mutator one after the
// other, each on the files of the survey's units and with nothing to fetch
// from, and stores the scores. What the commands and the tools print goes
// to an owner-only log, and none of it to the database.
//
// It is refused when the status disables it, and while a setup of the tools
// or another measurement runs, from this program or the other one.
// StopMeasurement stops it, and so does closing the core: a measurement
// that was stopped keeps nothing.
func (c *Core) MeasureQuality(ctx context.Context, project string, opts MeasureOptions) (sample Sample, err error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return Sample{}, err
	}
	measurement, err := c.measurementOf(ctx, row)
	if err != nil {
		return Sample{}, err
	}
	if control, _ := measurement.Control(status.Measure); !control.Enabled {
		return Sample{}, &Refusal{Subject: row.Name, Control: control}
	}
	current, err := c.recipeOf(ctx, row)
	if err != nil {
		return Sample{}, err
	}
	surveyed, _, err := survey.Stored(row.Survey)
	if err != nil {
		return Sample{}, err
	}
	ctx, release, err := c.lockTools(ctx, &runningTools{use: status.MeasuringHere, projectID: row.ID, project: row.Name})
	if errors.Is(err, errToolsTaken) {
		// One started between the look of the status and the lock, so the
		// refusal is the one the status gives now.
		use, measured := c.usedNow()
		if measurement, err = c.measurementWith(ctx, row, use, measured); err != nil {
			return Sample{}, err
		}
		control, _ := measurement.Control(status.Measure)
		return Sample{}, &Refusal{Subject: row.Name, Control: control}
	}
	if err != nil {
		return Sample{}, err
	}
	// A measurement that was stopped fails for that reason, whatever step it
	// was in. The run is told ended last of all, once its tree is gone, so a
	// core that is closing waits for the tree to go.
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = &stopped{what: fmt.Sprintf("the measurement of %s was stopped, and nothing of it is kept", row.Name), stop: ctx.Err()}
		}
		err = errors.Join(err, release())
	}()

	repo := c.cloneOf(row.ID)
	commit, err := repo.Head(ctx, row.DefaultBranch)
	if err != nil {
		return Sample{}, fmt.Errorf("the repository of %s has not been fetched yet: refresh the project: %w", row.Name, err)
	}
	return c.measure(ctx, row, current.Recipe, surveyed, target{
		commit:  commit,
		changed: func(ctx context.Context) ([]string, error) { return repo.Changed(ctx, commit) },
		tools:   true,
	}, opts)
}

// target is a commit a measurement measures, and what for.
type target struct {
	commit string
	// cardID is the card the commit is measured for, and 0 for the head of
	// the default branch.
	cardID int64
	// changed lists the files the measured change added or changed, of which
	// mutator changes those the tools measure when no file is named.
	changed func(ctx context.Context) ([]string, error)
	// tools says the quality tools run after the recipe. Without them the
	// measurement is the app's own run of the recipe, and takes no score.
	tools bool
	// log is the file what the commands and the tools print goes to, and
	// empty for the log of the project's measurements (MeasureLog).
	log string
}

// measure measures a commit of a project, with the tools held by this
// program (lockTools), and stores what it found. It makes a working tree of
// the clone at the commit, copies the files of the recipe there, runs the
// recipe and then the tools, and removes the tree however it ends.
func (c *Core) measure(ctx context.Context, row db.Project, r recipe.Recipe, surveyed survey.Survey, t target, opts MeasureOptions) (sample Sample, err error) {
	id := strconv.FormatInt(row.ID, 10)
	if err := os.MkdirAll(c.home.MeasuresDir(), 0o700); err != nil {
		return Sample{}, err
	}
	keep := c.home.QualityDir(id)
	if err := os.MkdirAll(keep, 0o700); err != nil {
		return Sample{}, err
	}
	repo := c.cloneOf(row.ID)
	tree := c.home.MeasureDir(id)
	// A measurement that was cut short can have left its tree. The lock
	// says none is using it now.
	if err := repo.RemoveWorktree(ctx, tree); err != nil {
		return Sample{}, err
	}
	if err := repo.AddWorktree(ctx, tree, t.commit); err != nil {
		return Sample{}, err
	}
	// The tree goes, with the copied files in it, however the measurement
	// ends, and a tree that could not be removed is said.
	defer func() {
		if removeErr := repo.RemoveWorktree(context.WithoutCancel(ctx), tree); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("the working tree of the measurement is left at %s: %w", tree, removeErr))
		}
	}()
	// What the tools are given is known from the commit and its fresh
	// tree before anything runs, so a file named for mutation that is not
	// measured is refused at once.
	listing, err := repo.Files(ctx, t.commit)
	if err != nil {
		return Sample{}, err
	}
	files, err := measuredFiles(listing, tree, surveyed)
	if err != nil {
		return Sample{}, err
	}
	var mutate []string
	if t.tools && !opts.NoMutation {
		if mutate, err = toMutate(ctx, t.changed, t.commit, files, opts.Mutate); err != nil {
			return Sample{}, err
		}
	}
	if err := c.exclude(ctx, row, r.Copy); err != nil {
		return Sample{}, err
	}
	if err := setup.Copy(row.Checkout, tree, r.Copy); err != nil {
		return Sample{}, fmt.Errorf("the files of the recipe of %s cannot be copied from %s: %w", row.Name, row.Checkout, err)
	}

	logFile := t.log
	if logFile == "" {
		logFile = c.home.MeasureLog(id)
	}
	log, err := c.openLog(logFile)
	if err != nil {
		return Sample{}, err
	}
	defer log.Close()
	if opts.Started != nil {
		opts.Started(t.commit, logFile)
	}

	// The project's own commands come first: the installs make the tree
	// ready for the tests the tools run, and the lint is the project's own
	// word on its code before the tools have theirs.
	commands, err := setup.Run(ctx, tree, r, setup.Options{Log: log, Running: opts.Running, Ran: opts.Ran})
	if err != nil {
		return Sample{}, fmt.Errorf("the measurement of %s was stopped, and nothing of it is kept: %w", row.Name, err)
	}
	detail := SampleDetail{Commands: commands, Tools: []ToolRun{}, Mutated: []string{}}
	var testsPassed, testsFailed int
	for _, command := range commands {
		if command.Step == lang.StepInstall && command.Outcome != setup.Passed {
			return Sample{}, fmt.Errorf("an install of the recipe of %s did not pass, so the tools cannot run and nothing is kept: what it printed is in %s", row.Name, logFile)
		}
		if command.Step == lang.StepTest {
			if command.Outcome == setup.Passed {
				testsPassed++
			} else {
				testsFailed++
			}
		}
	}

	detail.Files = len(files)
	listed := filepath.Join(keep, "files.txt")
	if err := writeList(listed, files); err != nil {
		return Sample{}, err
	}

	tools := c.tools()
	// ran runs a tool, and then read, which reads what it wrote, when it
	// passed. passes are the exit codes other than 0 that are a result.
	ran := func(tool string, args []string, list string, limit time.Duration, read func() error, passes ...int) (ToolRun, error) {
		if opts.ToolRunning != nil {
			opts.ToolRunning(ToolRun{Tool: tool, Outcome: setup.Running})
		}
		started := time.Now()
		code, runErr := tools.Run(ctx, qualitytools.Run{Tool: tool, Dir: tree, Args: args, FilesFrom: list, Log: log, Timeout: limit})
		done := ToolRun{Tool: tool, Outcome: setup.Passed, ExitCode: code, Millis: time.Since(started).Milliseconds()}
		switch {
		case ctx.Err() != nil:
			return done, fmt.Errorf("the measurement of %s was stopped, and nothing of it is kept: %w", row.Name, ctx.Err())
		case runErr != nil:
			done.Outcome, done.Note = setup.Failed, runErr.Error()
		case code != 0 && !slices.Contains(passes, code):
			done.Outcome = setup.Failed
		default:
			if err := read(); err != nil {
				done.Outcome, done.Note = setup.Failed, err.Error()
			}
		}
		detail.Tools = append(detail.Tools, done)
		if opts.Tool != nil {
			opts.Tool(done)
		}
		return done, nil
	}

	// With no file to measure the tools do not run: given none, they would
	// walk the whole tree. What a tool found is kept only when it passed
	// and what it wrote was read whole, and stays nil otherwise, so a tool
	// that did not pass takes no score.
	var (
		functions  []quality.Function
		duplicates []quality.Duplicate
		forms      []quality.Form
		coverage   map[string]quality.Count
	)
	if !t.tools {
		for _, tool := range []string{qualitytools.Crapper, qualitytools.Dryer, qualitytools.Mutator} {
			skipped := ToolRun{Tool: tool, Outcome: setup.Skipped, Note: result.ToolsNotSetUp}
			detail.Tools = append(detail.Tools, skipped)
			if opts.Tool != nil {
				opts.Tool(skipped)
			}
		}
	}
	if t.tools && len(files) > 0 {
		if _, err := ran(qualitytools.Crapper, nil, listed, crapperTimeout, func() error {
			found, err := readReport(tree, ".metrics/crap.edn", quality.ReadCRAP)
			if err == nil {
				functions = found
			}
			return err
		}); err != nil {
			return Sample{}, err
		}
		if _, err := ran(qualitytools.Dryer, nil, listed, dryerTimeout, func() error {
			found, err := readReport(tree, ".metrics/dry.edn", quality.ReadDuplicates)
			if err == nil {
				duplicates = found
			}
			return err
		}); err != nil {
			return Sample{}, err
		}
	}
	if len(mutate) > 0 {
		detail.Mutated = mutate
		forms, err = runMutator(tree, keep, mutate, func(list string, read func() error) (ToolRun, error) {
			// 3 is a run where a mutant lived, which is a result and not a
			// failure of the run.
			return ran(qualitytools.Mutator, []string{"--use-existing-coverage", "--max-workers", strconv.Itoa(mutationWorkers())}, list, mutatorTimeout, read, 3)
		})
		if err != nil {
			return Sample{}, err
		}
	}

	// The coverage is a score of the tools too: without them it is not
	// taken, though a test may have written a report.
	if t.tools {
		if coverage, err = coverageOf(tree, files); err != nil {
			return Sample{}, err
		}
	}
	scores := quality.Score(functions, duplicates, forms, coverage)
	detail.Worst = quality.Worst(functions, detailLimit)
	detail.Duplicates = quality.Alike(duplicates, detailLimit)
	detail.Survivors = []quality.Form{}
	for _, form := range forms {
		if form.Survived > 0 && len(detail.Survivors) < detailLimit {
			detail.Survivors = append(detail.Survivors, form)
		}
	}

	detail.Covered = scores.Covered
	if scores.Mutation != nil {
		detail.Uncovered = scores.Mutation.Uncovered
	}
	text, err := json.Marshal(storedDetail{Version: sampleVersion, SampleDetail: detail})
	if err != nil {
		return Sample{}, fmt.Errorf("keep the sample: %w", err)
	}
	// A run of the recipe without the tools names no tools, so it is never
	// taken for a measurement by them and compared with one.
	digest := ""
	if t.tools {
		digest = tools.Digest()
	}
	stored := db.QualitySample{
		ProjectID: row.ID, CardID: t.cardID, Commit: t.commit, MeasuredAt: c.now(), Tools: digest,
		Functions: toColumn(scores.Functions), CRAPWorst: scores.CRAPWorst, CRAPAbove: toColumn(scores.CRAPAbove),
		Duplicates: toColumn(scores.Duplicates), Coverage: scores.Coverage,
		TestsPassed: testsPassed, TestsFailed: testsFailed, Detail: text,
	}
	if scores.Mutation != nil {
		killed, survived := int64(scores.Mutation.Killed), int64(scores.Mutation.Survived)
		stored.MutantsKilled, stored.MutantsSurvived = &killed, &survived
	}
	added, err := c.db.AddQualitySample(ctx, stored)
	if err != nil {
		return Sample{}, err
	}
	// The sample is returned as it is read back, so it is the one the
	// command shows, to the precision and in the zone the database keeps.
	kept, err := c.db.QualitySample(ctx, added)
	if err != nil {
		return Sample{}, err
	}
	return sampleOf(kept), nil
}

// StopMeasurement stops the measurement of a project that this program
// runs, and returns once it has ended and its working tree is gone. A
// stopped measurement keeps nothing. It is refused when this program does
// not measure the project, as the status says: a measurement is stopped by
// the program that runs it.
func (c *Core) StopMeasurement(ctx context.Context, project string) (Quality, error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return Quality{}, err
	}
	measurement, err := c.measurementOf(ctx, row)
	if err != nil {
		return Quality{}, err
	}
	if control, _ := measurement.Control(status.StopMeasurement); !control.Enabled {
		return Quality{}, &Refusal{Subject: row.Name, Control: control}
	}
	if err := c.stopTools(ctx, func(r *runningTools) bool {
		return r.use == status.MeasuringHere && r.projectID == row.ID
	}); err != nil {
		return Quality{}, err
	}
	return c.Quality(ctx, project)
}

// measuredFiles lists the files of a commit the tools measure: those the
// survey says are measured, less the ones a program wrote. listing names the
// files of the commit, and only their names are read from it; whether a
// program wrote one is read from the first bytes of the file in tree, the
// commit checked out, so no file is read whole and none from the
// repository.
func measuredFiles(listing fs.FS, tree string, s survey.Survey) ([]string, error) {
	root, err := os.OpenRoot(tree)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	measured := []string{}
	err = fs.WalkDir(listing, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		ok, err := measuredFile(root.FS(), name, s)
		if ok {
			measured = append(measured, name)
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list the files to measure: %w", err)
	}
	slices.Sort(measured)
	return measured, nil
}

// mutatedAt is what a measurement of a commit for a change mutates, read
// from the files of the commit with nothing checked out: the files of the
// change that are at the commit and that the tools measure there, as
// measuredFiles and toMutate choose them.
func mutatedAt(listing fs.FS, changed []string, s survey.Survey) ([]string, error) {
	mutate := []string{}
	for _, name := range changed {
		info, err := fs.Stat(listing, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			continue
		}
		ok, err := measuredFile(listing, name, s)
		if err != nil {
			return nil, err
		}
		if ok {
			mutate = append(mutate, name)
		}
	}
	slices.Sort(mutate)
	return slices.Compact(mutate), nil
}

// measuredFile says the tools measure a file: the survey counts it, and the
// first bytes of the file, read from files, do not say it was generated.
func measuredFile(files fs.FS, name string, s survey.Survey) (bool, error) {
	if !s.Measured(name) {
		return false, nil
	}
	file, err := files.Open(name)
	if err != nil {
		return false, err
	}
	defer file.Close()
	head, err := io.ReadAll(io.LimitReader(file, survey.GeneratedHead))
	if err != nil {
		return false, err
	}
	return !survey.Generated(head), nil
}

// toMutate is what mutator changes: the files named, or the measured files
// the measured change added or changed. A file named that is not measured is refused, since
// it would be mutated against no test.
func toMutate(ctx context.Context, changed func(context.Context) ([]string, error), commit string, measured, named []string) ([]string, error) {
	if len(named) > 0 {
		var mutate []string
		for _, file := range named {
			file = path.Clean(filepath.ToSlash(file))
			if !slices.Contains(measured, file) {
				return nil, fmt.Errorf("%s is not a file the tools measure at %s: name a source file of the project that is not a test", file, commit[:min(12, len(commit))])
			}
			mutate = append(mutate, file)
		}
		slices.Sort(mutate)
		return slices.Compact(mutate), nil
	}
	files, err := changed(ctx)
	if err != nil {
		return nil, err
	}
	mutate := []string{}
	for _, file := range files {
		if slices.Contains(measured, file) {
			mutate = append(mutate, file)
		}
	}
	slices.Sort(mutate)
	return mutate, nil
}

// runMutator runs mutator on files, from the record it left last time, and
// keeps the record it leaves for the next time. It returns the functions of
// those files as the record has them after the run, or nil when the run
// did not pass.
func runMutator(tree, keep string, files []string, run func(list string, read func() error) (ToolRun, error)) ([]quality.Form, error) {
	list := filepath.Join(keep, "mutate.txt")
	if err := writeList(list, files); err != nil {
		return nil, err
	}
	record := filepath.Join(keep, "mutate")
	inTree := filepath.Join(tree, ".metrics", "mutate")
	if err := copyTree(record, inTree); err != nil {
		return nil, fmt.Errorf("bring the record of the last mutation in: %w", err)
	}
	var forms []quality.Form
	done, err := run(list, func() error {
		read, err := readMutations(inTree, files)
		forms = read
		return err
	})
	if err != nil || done.Outcome != setup.Passed {
		return nil, err
	}
	// The record is kept whole, so that the next run tries only what
	// changed since and what lived.
	if err := os.RemoveAll(record); err != nil {
		return nil, err
	}
	if err := copyTree(inTree, record); err != nil {
		return nil, fmt.Errorf("keep the record of the mutation: %w", err)
	}
	return forms, nil
}

// readMutations reads the functions of files from the record of mutator.
func readMutations(record string, files []string) ([]quality.Form, error) {
	forms := []quality.Form{}
	err := filepath.WalkDir(record, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(name) != ".edn" {
			return err
		}
		text, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		read, err := quality.ReadMutations(text)
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(name), err)
		}
		for _, form := range read {
			if slices.Contains(files, form.Source) {
				forms = append(forms, form)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read what mutator found: %w", err)
	}
	slices.SortFunc(forms, func(a, b quality.Form) int {
		return cmp.Or(strings.Compare(a.Source, b.Source), cmp.Compare(a.Line, b.Line), strings.Compare(a.ID, b.ID))
	})
	return forms, nil
}

// mutationWorkers is how many mutants of a file run at once: half the
// processors, from one to four, so that a measurement leaves the machine
// usable.
func mutationWorkers() int {
	return max(1, min(4, runtime.NumCPU()/2))
}

// coverageOf reads the coverage reports the tests wrote in the tree, for
// the measured files: those in the places crapper reads them from, which
// internal/lang lists. The tree is read through a root, so a link in it
// cannot lead out of it.
func coverageOf(tree string, measured []string) (map[string]quality.Count, error) {
	resolved, err := filepath.EvalSymlinks(tree)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(tree)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	reports, err := lang.CoverageReports(root.FS(), measured)
	if err != nil {
		return nil, fmt.Errorf("find the coverage reports: %w", err)
	}
	counts := map[string]quality.Count{}
	for _, report := range reports {
		text, err := fs.ReadFile(root.FS(), report.File)
		if err != nil {
			return nil, fmt.Errorf("read the coverage report %s: %w", report.File, err)
		}
		named := func(name string) (string, bool) { return report.Named(name, resolved, tree) }
		var found map[string]quality.Count
		switch report.Format {
		case lang.LCOV:
			found = quality.LCOV(text, named)
		case lang.CoverProfile:
			found = quality.GoProfile(text, named)
		}
		for file, count := range found {
			if !slices.Contains(measured, file) {
				continue
			}
			// Two reports of one file, from two runs of its tests, are not
			// added: the larger one is kept.
			if count.Total > counts[file].Total || count.Total == counts[file].Total && count.Covered > counts[file].Covered {
				counts[file] = count
			}
		}
	}
	return counts, nil
}

// readReport reads what a tool wrote in the tree.
func readReport[T any](tree, file string, read func([]byte) (T, error)) (T, error) {
	text, err := os.ReadFile(filepath.Join(tree, filepath.FromSlash(file)))
	if err != nil {
		var none T
		return none, fmt.Errorf("it wrote no %s", file)
	}
	return read(text)
}

// writeList writes paths one per line, readable by its owner only.
func writeList(file string, list []string) error {
	var b strings.Builder
	for _, item := range list {
		b.WriteString(item)
		b.WriteByte('\n')
	}
	return os.WriteFile(file, []byte(b.String()), 0o600)
}

// copyTree copies the files of a folder into another, made when needed. A
// folder that is not there copies nothing.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(name string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && name == from {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, name)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		in, err := os.Open(name)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

// sampleOf turns a stored sample into the one shown.
func sampleOf(r db.QualitySample) Sample {
	s := Sample{
		ID: r.ID, Commit: r.Commit, MeasuredAt: moment(r.MeasuredAt), Tools: r.Tools,
		TestsPassed: r.TestsPassed, TestsFailed: r.TestsFailed,
		Scores: quality.Scores{
			Functions: fromColumn(r.Functions), CRAPWorst: r.CRAPWorst, CRAPAbove: fromColumn(r.CRAPAbove),
			Duplicates: fromColumn(r.Duplicates), Coverage: r.Coverage,
		},
	}
	var read storedDetail
	if err := json.Unmarshal(r.Detail, &read); err == nil && read.Version == sampleVersion {
		s.Detail = read.SampleDetail
	}
	s.Scores.Covered = s.Detail.Covered
	if r.MutantsKilled != nil && r.MutantsSurvived != nil {
		s.Scores.Mutation = &quality.Mutation{
			Killed: int(*r.MutantsKilled), Survived: int(*r.MutantsSurvived), Uncovered: s.Detail.Uncovered,
		}
	}
	s.Detail.listed()
	return s
}

// toColumn is a score as the database keeps it, nil when it was not taken.
func toColumn(n *int) *int64 {
	if n == nil {
		return nil
	}
	v := int64(*n)
	return &v
}

// fromColumn is a score the database kept, nil when it was not taken.
func fromColumn(n *int64) *int {
	if n == nil {
		return nil
	}
	v := int(*n)
	return &v
}

// listed makes each list of a detail a list, also where the stored text has
// none.
func (d *SampleDetail) listed() {
	if d.Mutated == nil {
		d.Mutated = []string{}
	}
	if d.Worst == nil {
		d.Worst = []quality.Function{}
	}
	if d.Duplicates == nil {
		d.Duplicates = []quality.Duplicate{}
	}
	if d.Survivors == nil {
		d.Survivors = []quality.Form{}
	}
	if d.Commands == nil {
		d.Commands = []setup.Command{}
	}
	if d.Tools == nil {
		d.Tools = []ToolRun{}
	}
}

func fileExists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}
