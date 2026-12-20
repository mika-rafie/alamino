package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/clone"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/result"
	"github.com/mika-rafie/alamino/internal/scm"
	"github.com/mika-rafie/alamino/internal/scm/github"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
	"github.com/mika-rafie/alamino/internal/survey"
	"github.com/mika-rafie/alamino/internal/title"
)

// PullRequest is the pull request of the card of a task: what the app
// recorded of it, and what GitHub said of it when it was asked.
type PullRequest struct {
	Task    int64  `json:"task"`
	Project string `json:"project"`
	// Repo is the repository on GitHub, as owner/name.
	Repo string `json:"repo"`
	// Branch is the card's branch, which the pull request merges from. It
	// is empty for a task that was not started with a pack.
	Branch string `json:"branch"`
	// Number is 0 until the app opened a pull request for the card, and URL
	// is its address on GitHub.
	Number int    `json:"number"`
	URL    string `json:"url"`
	// Base is the branch it merges into.
	Base     string     `json:"base"`
	OpenedAt *time.Time `json:"openedAt"`
	// Shown is the head commit the app showed and tested, the only one
	// Approve merges.
	Shown string `json:"shown"`
	// TestRun is the app's own run of the recipe on Shown, with the scores
	// the quality tools took there, and nil before there is one.
	TestRun *Sample `json:"testRun"`
	// Subject is the subject Approve gives the squash commit: the title the
	// pull request has on GitHub, with its number. It is empty until GitHub
	// was asked.
	Subject string `json:"subject"`
	// MergedAt and MergeCommit are recorded once it was merged, and ClosedAt
	// when it was last seen closed on GitHub without a merge.
	MergedAt    *time.Time `json:"mergedAt"`
	MergeCommit string     `json:"mergeCommit"`
	ClosedAt    *time.Time `json:"closedAt"`
	// GitHub is what GitHub says of the pull request now, and nil when it
	// was not asked.
	GitHub *OnGitHub `json:"github"`
	// Status is derived from the rest: where the pull request stands, and
	// every control with whether it is enabled.
	Status status.PullRequestStatus `json:"status"`
	// Unfinished says what was left undone after a merge that worked, and
	// why, and is empty when nothing was: the card's cleanup, the closing
	// of its task or the look at GitHub that follows. The next
	// ShowPullRequest finishes it.
	Unfinished string `json:"unfinished"`
	// Waits says why the end of a card whose pull request was merged or
	// closed on GitHub waits, and is empty when it does not: a turn of the
	// card runs in the program that runs the cards. Nothing failed, and
	// the first look at the pull request once the turn ended ends the
	// card, which the program that runs the cards does by itself.
	Waits string `json:"waits"`
}

// OnGitHub is what GitHub said of a pull request, read at one moment. All
// of it is text from outside.
type OnGitHub struct {
	State scm.PRState `json:"state"`
	Title string      `json:"title"`
	Body  string      `json:"body"`
	// Head is the commit the pull request is at.
	Head      string             `json:"head"`
	Mergeable scm.MergeableState `json:"mergeable"`
	// Files are the paths it changes, as GitHub lists them, and
	// ChangedFiles counts them all.
	Files        []string `json:"files"`
	ChangedFiles int      `json:"changedFiles"`
	// Checks are the checks GitHub reports on Head, while the pull request
	// is open.
	Checks []Check `json:"checks"`
	// Runs are the workflow runs GitHub started for the merge commit, once
	// it is merged.
	Runs []WorkflowRun `json:"runs"`
}

// Check is one check GitHub reports on a commit.
type Check struct {
	Name string `json:"name"`
	// Bucket is pass, fail, pending, cancel or skipping, and State GitHub's
	// own word for the outcome.
	Bucket      scm.CheckBucket `json:"bucket"`
	State       string          `json:"state"`
	Link        string          `json:"link"`
	StartedAt   *time.Time      `json:"startedAt"`
	CompletedAt *time.Time      `json:"completedAt"`
}

// WorkflowRun is one run of a workflow of GitHub Actions.
type WorkflowRun struct {
	ID int64 `json:"id"`
	// Name is the name of the workflow, and Title what the run shows.
	Name  string `json:"name"`
	Title string `json:"title"`
	Event string `json:"event"`
	// Status is queued, in_progress, completed and the like, Conclusion is
	// set once it completed, and Bucket gathers both.
	Status     string          `json:"status"`
	Conclusion string          `json:"conclusion"`
	Bucket     scm.CheckBucket `json:"bucket"`
	URL        string          `json:"url"`
	StartedAt  *time.Time      `json:"startedAt"`
}

// Approval is what a person approved: the head commit and the subject of
// the squash commit they were shown.
type Approval struct {
	Head    string
	Subject string
}

// OpenProgress is told how an opening of a pull request goes. Begun is
// told first, once the opening is noted, so the status says it opens, and
// before any measurement: a retry that takes the run of its first try
// measures nothing. Measure is told each measurement as it goes, the commit the card started from when
// it is measured, then the final commit, each from its Started, and
// Pushing once the measurements ended, before the branch is pushed. Any of
// them can be nil, and the options of a measurement other than what it is
// told are not read.
type OpenProgress struct {
	Begun   func()
	Measure MeasureOptions
	Pushing func(branch string)
}

// cardEnd is what is read of the card of a task to say where its pull
// request stands.
type cardEnd struct {
	task    db.Task
	project db.Project
	// card is nil for a task that was not started with a pack.
	card *db.Card
	// pr is nil until the app opened a pull request for the card, and
	// testRun is the sample of the commit it showed.
	pr      *db.PullRequest
	testRun *db.QualitySample
	// work is what the handoff engine recorded of the card, read for an open
	// task whose pull request is not merged, and recipe the recipe a person
	// stored for the project, read only when the card has no pull request
	// yet or an open one. It is the zero recipe when none is stored or the
	// stored one cannot be read, and then the status refuses what runs it.
	work   *handoff.Facts
	recipe ProjectRecipe
	facts  status.CardEndFacts
}

// subject names the card in a refusal.
func (e cardEnd) subject() string { return fmt.Sprintf("task %d", e.task.ID) }

// allows returns nil when the status has the control of an action enabled,
// and the refusal otherwise.
func (e cardEnd) allows(action status.Action) error {
	control, _ := status.OfPullRequest(e.facts).Control(action)
	if !control.Enabled {
		return &Refusal{Subject: e.subject(), Control: control}
	}
	return nil
}

// PullRequest returns the pull request of the card of a task as the app
// recorded it, and what can be done with it, without asking GitHub.
// ShowPullRequest asks GitHub too.
func (c *Core) PullRequest(ctx context.Context, taskID int64) (PullRequest, error) {
	e, err := c.cardEnd(ctx, taskID)
	if err != nil {
		return PullRequest{}, err
	}
	return c.pullRequestView(e, nil)
}

// cardEnd reads what the status of the pull request of a task's card is
// derived from, with GitHub not asked.
func (c *Core) cardEnd(ctx context.Context, taskID int64) (cardEnd, error) {
	task, err := c.taskRow(ctx, taskID)
	if err != nil {
		return cardEnd{}, err
	}
	project, err := c.db.Project(ctx, task.ProjectID)
	if err != nil {
		return cardEnd{}, err
	}
	e := cardEnd{task: task, project: project}
	e.facts.TaskClosed = task.ClosedAs != ""
	card, err := c.db.CardOfTask(ctx, task.ID)
	if errors.Is(err, db.ErrNotFound) {
		return e, nil
	}
	if err != nil {
		return cardEnd{}, err
	}
	e.card = &card
	e.facts.Started = true
	e.facts.Opening, e.facts.FromBase = c.openingHere(card.ID)
	pr, opened, err := c.db.PullRequestOfCard(ctx, card.ID)
	if err != nil {
		return cardEnd{}, err
	}
	if opened {
		e.pr = &pr
		e.facts.Number, e.facts.Shown = pr.Number, pr.ShownCommit
		e.facts.Merged, e.facts.Closed = pr.Merged(), pr.Closed()
		sample, err := c.db.QualitySample(ctx, pr.SampleID)
		if err != nil {
			return cardEnd{}, err
		}
		e.testRun = &sample
		e.facts.CommandsFailed = commandsFailed(sampleOf(sample))
	}
	if e.facts.TaskClosed || e.facts.Merged {
		return e, nil
	}
	engine, err := c.Handoffs()
	if err != nil {
		return cardEnd{}, err
	}
	read, err := c.readCard(ctx, engine.Reader(), card)
	if err != nil {
		return cardEnd{}, err
	}
	work := read.facts
	e.work = &work
	e.facts.Running = read.running()
	e.facts.FullyRun = work.FullyRun
	e.facts.HandedOff = work.Terminal != nil
	e.facts.Busy = busy(work)
	if e.facts.Updating, err = c.updating(card); err != nil {
		return cardEnd{}, err
	}
	if e.facts.Closed {
		return e, nil
	}
	if opened {
		e.facts.CardHead = work.Head
		if e.facts.Merging, e.facts.Changed, err = c.worktreeHeld(ctx, project.ID, work); err != nil {
			return cardEnd{}, err
		}
	}
	stored, unreadable, err := c.cardRecipe(ctx, project)
	if err != nil {
		return cardEnd{}, err
	}
	if stored != nil {
		e.recipe = *stored
	}
	e.facts.RecipeUnreadable = unreadable
	e.facts.RecipeConfirmed = stored != nil && stored.Status.State == status.RecipeConfirmed
	e.facts.Tools, _ = c.toolsUse()
	if work.FullyRun {
		if e.facts.Copied, err = copiedIn(ctx, c.cloneOf(project.ID), work.Base(), work.Head, e.recipe.Recipe.Copy); err != nil {
			return cardEnd{}, err
		}
	}
	return e, nil
}

// worktreeHeld reads what the worktree of a card holds that no role
// committed: a merge in progress that a conflicting update gave a role, and
// the first tracked file with a change (status.CardEndFacts.Merging and
// Changed). A merge in progress that no return covers was left by an update
// that stopped before it recorded it: it holds nothing back, since Update
// from base and Send back undo it first (undoStray), and the changes it
// made are its own. A worktree that is gone holds nothing.
func (c *Core) worktreeHeld(ctx context.Context, projectID int64, work handoff.Facts) (merging bool, changed string, err error) {
	w, err := c.worktreeState(ctx, projectID, work)
	if err != nil || w.MergeHead != "" && !covered(work, w.MergeHead) {
		return false, "", err
	}
	if len(w.Changed) > 0 {
		changed = w.Changed[0]
	}
	return w.MergeHead != "", changed, nil
}

// worktreeState reads what the worktree of a card holds besides its
// commit. A worktree that is gone holds nothing.
func (c *Core) worktreeState(ctx context.Context, projectID int64, work handoff.Facts) (clone.WorkState, error) {
	dir := c.home.CardDir(strconv.FormatInt(work.Records.Card.ID, 10))
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return clone.WorkState{}, nil
	}
	return c.cloneOf(projectID).WorkState(ctx, dir)
}

// covered says a merge in progress in the worktree of a card, of the commit
// given, is one a conflicting update recorded and gave a role: a return of
// the card merged that commit into the head the branch is still at.
func covered(work handoff.Facts, mergeHead string) bool {
	return slices.ContainsFunc(work.Records.Returns, func(r db.Return) bool {
		return r.Kind == db.ReturnUpdate && r.Made == "" && r.Merged == mergeHead && r.Head == work.Head
	})
}

// updating says a program opens the pull request of a card, brings it up to
// date or updates the card from its base now (lockPullRequest).
func (c *Core) updating(card db.Card) (bool, error) {
	return filelock.Held(c.home.PullRequestRunning(strconv.FormatInt(card.ID, 10)))
}

// pullRequestSummary is what the line of steps of an open card shows of its
// pull request, from the records alone and without asking GitHub, since the
// board is read on every change (status.CardEndFacts.Summary says what that
// leaves out). It reads the record of the pull request, and the sample of
// the app's own test run when there is one; for a fully run card whose pull
// request is not merged or closed, it looks at the commits of its branch for
// a file the stored recipe copies, as cardEnd does.
func (c *Core) pullRequestSummary(ctx context.Context, read cardRead) (status.PullRequestFacts, error) {
	card, work := read.card, read.facts
	f := status.CardEndFacts{
		Started: true, FullyRun: work.FullyRun, HandedOff: work.Terminal != nil, Busy: busy(work), Running: read.running(),
	}
	f.Opening, f.FromBase = c.openingHere(card.ID)
	pr, opened, err := c.db.PullRequestOfCard(ctx, card.ID)
	if err != nil {
		return status.PullRequestFacts{}, err
	}
	switch {
	case opened:
		f.Number, f.Shown, f.Merged, f.Closed = pr.Number, pr.ShownCommit, pr.Merged(), pr.Closed()
		sample, err := c.db.QualitySample(ctx, pr.SampleID)
		if err != nil {
			return status.PullRequestFacts{}, err
		}
		f.CommandsFailed = commandsFailed(sampleOf(sample))
		if f.Merged || f.Closed {
			break
		}
		// What Send back and Update from base are derived from, as cardEnd
		// reads it, but for the worktree of the card: the board is read on
		// every change, often while a role works there, so Update from base
		// checks what the worktree holds when it is pressed, and pr show
		// says it (status.CardEndFacts.Summary).
		f.CardHead = work.Head
		f.Opening, f.FromBase = c.openingHere(card.ID)
		if f.Updating, err = c.updating(card); err != nil {
			return status.PullRequestFacts{}, err
		}
		task, err := c.taskRow(ctx, card.TaskID)
		if err != nil {
			return status.PullRequestFacts{}, err
		}
		project, err := c.db.Project(ctx, task.ProjectID)
		if err != nil {
			return status.PullRequestFacts{}, err
		}
		stored, unreadable, err := c.cardRecipe(ctx, project)
		if err != nil {
			return status.PullRequestFacts{}, err
		}
		f.RecipeUnreadable = unreadable
		f.RecipeConfirmed = stored != nil && stored.Status.State == status.RecipeConfirmed
		f.Tools, _ = c.toolsUse()
		// A card that went down its pack again can have added a copied file,
		// which holds its pull request back from being brought up to date or
		// updated from its base, as cardEnd says.
		if work.FullyRun && stored != nil {
			if f.Copied, err = copiedIn(ctx, c.cloneOf(project.ID), work.Base(), work.Head, stored.Recipe.Copy); err != nil {
				return status.PullRequestFacts{}, err
			}
		}
	case work.FullyRun:
		task, err := c.taskRow(ctx, card.TaskID)
		if err != nil {
			return status.PullRequestFacts{}, err
		}
		project, err := c.db.Project(ctx, task.ProjectID)
		if err != nil {
			return status.PullRequestFacts{}, err
		}
		// A recipe that cannot be read copies nothing the line can name: the
		// Open control says why it is refused.
		stored, _, err := c.cardRecipe(ctx, project)
		if err != nil || stored == nil {
			return f.Summary(), err
		}
		if f.Copied, err = copiedIn(ctx, c.cloneOf(task.ProjectID), work.Base(), work.Head, stored.Recipe.Copy); err != nil {
			return status.PullRequestFacts{}, err
		}
	}
	return f.Summary(), nil
}

// cardRecipe returns the recipe a person stored for a project, or nil when
// nobody did, and why a stored one cannot be read, which disables only what
// runs it (status.CardEndFacts.RecipeUnreadable): a card at its end is read
// and shown whatever became of the recipe. A recipe nobody stored is never
// confirmed and copies nothing, so the proposed one, which needs the
// survey, is not read.
func (c *Core) cardRecipe(ctx context.Context, project db.Project) (*ProjectRecipe, string, error) {
	stored, err := c.storedRecipe(ctx, project)
	var unreadable *unreadableError
	if errors.As(err, &unreadable) {
		return nil, unreadable.Error(), nil
	}
	return stored, "", err
}

// storedCopies is the files the stored recipe of a project copies. A recipe
// nobody changed is the proposed one, which copies none, and one that cannot
// be read copies none either, as cardRecipe says.
func (c *Core) storedCopies(ctx context.Context, projectID int64) ([]string, error) {
	project, err := c.db.Project(ctx, projectID)
	if err != nil {
		return nil, err
	}
	stored, _, err := c.cardRecipe(ctx, project)
	if err != nil || stored == nil {
		return nil, err
	}
	return stored.Recipe.Copy, nil
}

// busy says a role of a card has work waiting or in process.
func busy(work handoff.Facts) bool {
	for _, role := range work.Roles {
		if role.Waiting > 0 || role.InProcess > 0 {
			return true
		}
	}
	return false
}

// copiedIn returns the first file the recipe copies that a commit from base
// to head adds, changes or removes, or empty. Every commit counts and not
// only the final diff: a push sends each of them, so a file one commit adds
// and a later one removes still leaves the machine.
func copiedIn(ctx context.Context, repo clone.Clone, base, head string, copied []string) (string, error) {
	if len(copied) == 0 {
		return "", nil
	}
	touched, err := repo.Touched(ctx, base, head)
	if err != nil {
		return "", err
	}
	slices.Sort(touched)
	for _, file := range touched {
		if slices.Contains(copied, file) {
			return file, nil
		}
	}
	return "", nil
}

// commandsFailed counts the test and lint commands of a run of the recipe
// that did not pass.
func commandsFailed(s Sample) int {
	n := 0
	for _, command := range s.Detail.Commands {
		if (command.Step == lang.StepTest || command.Step == lang.StepLint) && command.Outcome != setup.Passed {
			n++
		}
	}
	return n
}

// roleRun is what was recorded of the runs of one role of a card: the agent
// it ran with, as resolved for the run, the tokens they spent and the time
// they took.
type roleRun struct {
	agent  string
	tokens result.Tokens
	wall   time.Duration
}

// roleRuns returns what was recorded of the runs of each role of a card, by
// the name of the role, from its turns: the agent of its last turn as it was
// resolved, the tokens of the turns that ended, reported only when every one
// of them reported its tokens, and the time their agents ran. A role with no
// turn that ended has its agent alone, or nothing, and the text of the pull
// request says what is not recorded.
func (c *Core) roleRuns(ctx context.Context, card db.Card) (map[string]roleRun, error) {
	turns, err := c.db.RoleTurns(ctx, card.ID)
	if err != nil {
		return nil, err
	}
	runs := map[string]roleRun{}
	for _, sum := range db.SumByRole(turns) {
		runs[sum.Role] = roleRun{
			agent: resolvedAgent(sum),
			tokens: result.Tokens{
				Input: sum.Tokens.Input, Output: sum.Tokens.Output, Reported: sum.Calls > 0 && sum.Unreported == 0,
			},
			wall: sum.Wall,
		}
	}
	return runs, nil
}

// resolvedAgent names the agent of a role's last turn with the model and the
// effort it was resolved to, when they were: "claude (opus, high)".
func resolvedAgent(sum db.RoleSum) string {
	var with []string
	for _, part := range []string{sum.Model, sum.Effort} {
		if part != "" {
			with = append(with, part)
		}
	}
	if len(with) == 0 {
		return sum.Agent
	}
	return fmt.Sprintf("%s (%s)", sum.Agent, strings.Join(with, ", "))
}

// hostOf is the repository of a project on GitHub. gh runs in the home of
// the app, which is no checkout.
func (c *Core) hostOf(project db.Project) (*github.Host, error) {
	return github.New(project.Host, project.Repo, c.home.Root())
}

// pullRequestView is the pull request of a card as the command prints it
// and the window draws it.
func (c *Core) pullRequestView(e cardEnd, gh *OnGitHub) (PullRequest, error) {
	v := PullRequest{
		Task: e.task.ID, Project: e.project.Name, Repo: e.project.Repo, GitHub: gh,
		Status: status.OfPullRequest(e.facts),
	}
	if e.card != nil {
		v.Branch = e.card.Branch
	}
	if e.pr == nil {
		return v, nil
	}
	host, err := c.hostOf(e.project)
	if err != nil {
		return PullRequest{}, err
	}
	v.Number, v.URL, v.Base = e.pr.Number, host.PRURL(e.pr.Number), e.pr.Base
	v.OpenedAt, v.Shown = moment(e.pr.OpenedAt), e.pr.ShownCommit
	v.MergedAt, v.MergeCommit, v.ClosedAt = moment(e.pr.MergedAt), e.pr.MergeCommit, moment(e.pr.ClosedAt)
	if e.testRun != nil {
		run := sampleOf(*e.testRun)
		v.TestRun = &run
	}
	if gh != nil {
		v.Subject = squashSubject(gh.Title, e.pr.Number)
	}
	return v, nil
}

// squashSubject is the subject a squash commit of a pull request gets: its
// title, with its number as GitHub writes it.
func squashSubject(title string, number int) string {
	return fmt.Sprintf("%s (#%d)", title, number)
}

// ShowPullRequest returns the pull request of the card of a task as GitHub
// has it now: its state, title, text, head, whether it can be merged and
// the checks on its head, and once it is merged, the workflow runs GitHub
// started for the merge commit. What can be done with it is derived from
// that and from what the app recorded.
//
// A merge, or a closing without one, that GitHub reports is recorded, so it
// is known after a restart and with GitHub out of reach, and the card ends
// (finishEnd): its task is closed, as done for a merge and as dropped for a
// closing, and the card cleaned up, which is nothing when that was done
// already.
func (c *Core) ShowPullRequest(ctx context.Context, taskID int64) (PullRequest, error) {
	e, err := c.cardEnd(ctx, taskID)
	if err != nil {
		return PullRequest{}, err
	}
	if e.pr == nil {
		return c.pullRequestView(e, nil)
	}
	host, err := c.hostOf(e.project)
	if err != nil {
		return PullRequest{}, err
	}
	gh, read, err := c.ask(ctx, host, &e)
	if err != nil {
		return PullRequest{}, err
	}
	if err := c.recordEnd(ctx, &e, read); err != nil {
		return PullRequest{}, err
	}
	var waits *endWaits
	if err := c.finishEnd(ctx, e, true); err != nil && !errors.As(err, &waits) {
		return PullRequest{}, err
	}
	if e.pr.Merged() {
		runs, err := host.WorkflowRuns(ctx, e.pr.MergeCommit)
		if err != nil {
			return PullRequest{}, err
		}
		gh.Runs = runsView(runs)
	}
	view, err := c.pullRequestView(e, gh)
	if waits != nil {
		view.Waits = waits.reason
	}
	return view, err
}

// ask reads the pull request of a card on GitHub, and the checks on its
// head while it is open, and adds what they say to the facts of its status.
func (c *Core) ask(ctx context.Context, host scm.Host, e *cardEnd) (*OnGitHub, scm.PullRequest, error) {
	read, err := host.PR(ctx, e.pr.Number)
	if err != nil {
		return nil, scm.PullRequest{}, err
	}
	gh := &OnGitHub{
		State: read.State, Title: read.Title, Body: read.Body, Head: read.HeadCommit, Mergeable: read.Mergeable,
		Files: read.Files, ChangedFiles: read.ChangedFiles, Checks: []Check{}, Runs: []WorkflowRun{},
	}
	if gh.Files == nil {
		gh.Files = []string{}
	}
	f := &e.facts
	f.Asked, f.Head = true, read.HeadCommit
	// The end recorded once the card ended stays: a pull request reopened,
	// or reopened and merged, on GitHub after a closing ended its card is
	// not taken up again (recordEnd).
	if ended := f.TaskClosed && (f.Merged || f.Closed); !ended {
		f.Merged = f.Merged || read.State == scm.PRStateMerged
		f.Closed = !f.Merged && read.State == scm.PRStateClosed
	}
	f.Conflict, f.Behind, f.Unsettled = read.Mergeable.Conflict(), read.Mergeable.Behind(), !read.Mergeable.Resolved()
	if read.State != scm.PRStateOpen {
		return gh, read, nil
	}
	checks, err := host.Checks(ctx, read.HeadCommit)
	if err != nil {
		return nil, scm.PullRequest{}, err
	}
	for _, check := range checks {
		gh.Checks = append(gh.Checks, Check{
			Name: check.Name, Bucket: check.Bucket, State: check.State, Link: check.Link,
			StartedAt: moment(check.StartedAt), CompletedAt: moment(check.CompletedAt),
		})
		switch check.Bucket {
		case scm.CheckBucketPending:
			f.ChecksPending++
		case scm.CheckBucketFail, scm.CheckBucketCancel:
			// A check that was cancelled did not pass either.
			f.ChecksFailing++
		}
	}
	return gh, read, nil
}

// underAskedLock is underLookedLock for an action that comments on or
// pushes to the open pull request of a card: GitHub is asked how the pull
// request stands first (askedEnd), so one merged or closed there is refused
// for that. The end it reports is recorded, and once the lock is let go the
// card ends as a show ends it (finishEnd): the end takes the same lock.
func (c *Core) underAskedLock(ctx context.Context, taskID int64, action status.Action, do func(cardEnd) error) error {
	ended := false
	err := c.underLookedLock(ctx, taskID, action, c.askedEnd(ctx, &ended), do)
	if !ended {
		return err
	}
	e, read := c.cardEnd(ctx, taskID)
	if read != nil {
		return errors.Join(err, read)
	}
	// A turn of the card that runs keeps its task open: the next look at the
	// pull request ends it, and the refusal says why the action was not done.
	var waits *endWaits
	if finished := c.finishEnd(ctx, e, true); finished != nil && !errors.As(finished, &waits) {
		return errors.Join(err, finished)
	}
	return err
}

// askedEnd is the look of underAskedLock: it asks GitHub how the pull request
// of the card stands, and records a merge or a closing it reports, or a
// closing undone, as a show does (recordEnd), and says in ended that the
// pull request ended. The record alone can still say open, as only a look
// at GitHub notices what was done there. A card whose task is closed has
// ended already, and is refused by its status.
func (c *Core) askedEnd(ctx context.Context, ended *bool) func(*cardEnd) error {
	return func(e *cardEnd) error {
		if e.pr == nil || e.task.ClosedAs != "" {
			return nil
		}
		if !e.pr.Merged() {
			host, err := c.hostOf(e.project)
			if err != nil {
				return err
			}
			read, err := host.PR(ctx, e.pr.Number)
			if err != nil {
				return err
			}
			if err := c.recordEnd(ctx, e, read); err != nil {
				return err
			}
		}
		f := &e.facts
		f.Merged, f.Closed = e.pr.Merged(), e.pr.Closed()
		*ended = *ended || f.Merged || f.Closed
		return nil
	}
}

// recordEnd records how GitHub says the pull request of a card ended: a
// merge, which is kept as it was first recorded, or a closing without one,
// which a pull request opened again on GitHub clears while the task is open.
// Once the task is closed the card has ended, and a pull request opened
// again is no longer the app's.
func (c *Core) recordEnd(ctx context.Context, e *cardEnd, read scm.PullRequest) error {
	var err error
	switch {
	// A card ends once, so what GitHub reports after its task was closed
	// changes nothing: a pull request reopened, or reopened and merged,
	// after a closing ended its card is not taken up again.
	case e.task.ClosedAs != "":
		return nil
	case read.State == scm.PRStateMerged && !e.pr.Merged():
		err = c.db.MarkPullRequestMerged(ctx, e.card.ID, read.MergeCommit, c.now())
	case read.State == scm.PRStateClosed && !e.pr.Closed() && !e.pr.Merged():
		err = c.db.SetPullRequestClosed(ctx, e.card.ID, c.now())
	case read.State == scm.PRStateOpen && e.pr.Closed():
		err = c.db.SetPullRequestClosed(ctx, e.card.ID, time.Time{})
	default:
		return nil
	}
	if err != nil {
		return err
	}
	pr, _, err := c.db.PullRequestOfCard(ctx, e.card.ID)
	if err != nil {
		return err
	}
	e.pr = &pr
	return nil
}

func runsView(runs []scm.WorkflowRun) []WorkflowRun {
	list := make([]WorkflowRun, 0, len(runs))
	for _, run := range runs {
		list = append(list, WorkflowRun{
			ID: run.ID, Name: run.Name, Title: run.Title, Event: run.Event, Status: run.Status,
			Conclusion: run.Conclusion, Bucket: run.Bucket, URL: run.URL, StartedAt: moment(run.StartedAt),
		})
	}
	return list
}

// OpenPullRequest opens the pull request of a card that went down its whole
// pack.
//
// It runs the recipe on the final commit and measures it there, in a
// working tree of the app's clone that goes when the measurement ends, and
// measures the commit the card started from too when no sample of it was
// taken by the same tools and the tools are set up. Then it writes the
// title and the text from what was recorded of the card (internal/result),
// pushes the final commit from the app's clone to the card's branch on
// origin, and opens the pull request on GitHub into the default branch.
//
// It is refused when the status disables it, and so for a branch one of
// whose commits adds a file the recipe copies: then nothing is pushed.
//
// The open pull request of a card that went down its pack again, or was
// updated from its base, is brought up to date instead (bringUpToDate).
//
// progress is told how it goes. StopOpening stops it, and so does closing
// the core: the working tree of a measurement goes, and what was pushed or
// opened before the stop is taken up by the next opening.
func (c *Core) OpenPullRequest(ctx context.Context, taskID int64, progress OpenProgress) (PullRequest, error) {
	// Close waits for the answer, which is read once the opening ended.
	answered := func() {}
	defer func() { answered() }()
	if err := c.underAskedLock(ctx, taskID, status.OpenPullRequest, func(e cardEnd) (err error) {
		opening, end, done, err := c.startOpening(ctx, e.card.ID, false)
		if err != nil {
			return err
		}
		answered = done
		// The opening has ended before its answer is read, so the answer
		// says so.
		defer func() {
			if err != nil && opening.Err() != nil && !errors.As(err, new(*stopped)) {
				err = &stopped{what: fmt.Sprintf("opening the pull request of task %d was stopped", taskID), stop: opening.Err()}
			}
			end()
		}()
		if progress.Begun != nil {
			progress.Begun()
		}
		if e.pr != nil {
			return c.bringUpToDate(opening, e, progress)
		}
		return c.openNew(opening, e, progress)
	}); err != nil {
		return PullRequest{}, err
	}
	return c.PullRequest(ctx, taskID)
}

// openNew opens the pull request of a card that has none, with its lock
// held, in the context of its opening (OpenPullRequest).
func (c *Core) openNew(ctx context.Context, e cardEnd, progress OpenProgress) error {
	project, card, head := e.project, *e.card, e.work.Head
	composed, after, err := c.measuredText(ctx, e, progress.Measure, fmt.Sprintf("opening the pull request of task %d", e.task.ID))
	if err != nil {
		return err
	}
	if progress.Pushing != nil {
		progress.Pushing(card.Branch)
	}
	if err := c.cloneOf(project.ID).Push(ctx, card.Branch, head); err != nil {
		return err
	}
	host, err := c.hostOf(project)
	if err != nil {
		return err
	}
	number, err := c.createPR(ctx, host, scm.NewPR{Title: composed.Title, Body: composed.Body, Base: project.DefaultBranch, Head: card.Branch}, head)
	if err != nil {
		return err
	}
	now := c.now()
	// The pull request is open on GitHub, so it is recorded whatever stops
	// the opening now: a record missed would leave it to the next opening.
	if err := c.db.RecordPullRequest(context.WithoutCancel(ctx), db.PullRequest{
		CardID: card.ID, Number: number, Base: project.DefaultBranch,
		OpenedAt: now, OpenedCommit: head, ShownCommit: head, ShownAt: now, SampleID: after.ID,
	}); err != nil {
		return fmt.Errorf("pull request #%d was opened, and recording it failed: %w", number, err)
	}
	return nil
}

// measuredText runs the recipe on the head of the card of e and measures
// it, in a working tree of the app's clone that goes when the measurement
// ends, measures the commit of the default branch its work is counted from
// too (handoff.Facts.Base) when no sample of it was taken by the same tools
// and the tools are set up, and writes the title and the text of its pull
// request from what was recorded of the card (internal/result). It returns
// them with the sample of the head. what names what it does in a stop.
func (c *Core) measuredText(ctx context.Context, e cardEnd, opts MeasureOptions, what string) (composed result.PullRequest, after Sample, err error) {
	project, card, head, base := e.project, *e.card, e.work.Head, e.work.Base()
	surveyed, _, err := survey.Stored(project.Survey)
	if err != nil {
		return result.PullRequest{}, Sample{}, err
	}
	library, err := c.packs()
	if err != nil {
		return result.PullRequest{}, Sample{}, err
	}
	p, ok := library.Pack(card.Pack)
	if !ok {
		return result.PullRequest{}, Sample{}, fmt.Errorf("%w: %q", handoff.ErrNoPack, card.Pack)
	}
	facts, err := c.tools().Inspect(ctx)
	if err != nil {
		return result.PullRequest{}, Sample{}, err
	}

	run, release, err := c.lockTools(ctx, &runningTools{use: status.MeasuringHere, projectID: project.ID, project: project.Name})
	if errors.Is(err, errToolsTaken) {
		// One started between the look of the status and the lock, so the
		// refusal is the one the status gives now.
		e.facts.Tools, _ = c.usedNow()
		return result.PullRequest{}, Sample{}, e.allows(status.OpenPullRequest)
	}
	if err != nil {
		return result.PullRequest{}, Sample{}, err
	}
	before, err := func() (before *Sample, err error) {
		defer func() {
			if err != nil && run.Err() != nil {
				err = &stopped{what: what + " was stopped, and nothing was pushed", stop: run.Err()}
			}
			err = errors.Join(err, release())
		}()
		repo := c.cloneOf(project.ID)
		changed, err := repo.Between(run, base, head)
		if err != nil {
			return nil, err
		}
		measured := c.measurer(run, e, surveyed, changed, opts)
		// The scores before are those of the commit the work of the card is
		// counted from, whoever measured it with the same tools, as long as
		// its mutation ran on the files of the card, the only ones whose
		// mutation the head has. They are taken now only when they were not
		// and the tools can.
		listing, err := repo.Files(run, base)
		if err != nil {
			return nil, err
		}
		mutated, err := mutatedAt(listing, changed, surveyed)
		if err != nil {
			return nil, err
		}
		if kept, ok, err := c.db.SampleOfCommit(run, project.ID, base, c.tools().Digest()); err != nil {
			return nil, err
		} else if s := sampleOf(kept); ok && slices.Equal(s.Detail.Mutated, mutated) {
			before = &s
		} else if facts.Ready() {
			// The base is only what the scores are compared with: one that
			// cannot be measured, an install broken at that commit say, is
			// not taken, and its log says why. Only a stop ends the opening.
			s, err := measured(base, true, "base")
			switch {
			case run.Err() != nil:
				return nil, err
			case err == nil:
				before = &s
			}
		}
		after, err = c.finalRun(run, card, head, facts.Ready(), e.recipe.Recipe, func() (Sample, error) {
			return measured(head, facts.Ready(), "final")
		})
		return before, err
	}()
	if err != nil {
		return result.PullRequest{}, Sample{}, err
	}
	composed, err = c.compose(ctx, e, p.RoleNames(), p.Author().Name, before, &after)
	return composed, after, err
}

// measurer measures commits of the card of e, with the tools held by this
// program in run, as changing the files given. The base and the final
// commit are measured into logs of their own (which), so the second does
// not write over the first.
func (c *Core) measurer(run context.Context, e cardEnd, surveyed survey.Survey, changed []string, opts MeasureOptions) func(commit string, tools bool, which string) (Sample, error) {
	return func(commit string, tools bool, which string) (Sample, error) {
		return c.measure(run, e.project, e.recipe.Recipe, surveyed, target{
			commit: commit, cardID: e.card.ID, tools: tools, log: c.home.CardMeasureLog(strconv.FormatInt(e.card.ID, 10), which),
			changed: func(context.Context) ([]string, error) { return changed, nil },
		}, MeasureOptions{Started: opts.Started, Running: opts.Running, Ran: opts.Ran, ToolRunning: opts.ToolRunning, Tool: opts.Tool})
	}
}

// runningOpening is an opening of a pull request that this program runs.
type runningOpening struct {
	runningCheck
	// fromBase says it is an update of the card from its base
	// (UpdateFromBase).
	fromBase bool
}

// startOpening notes that this program opens the pull request of a card,
// or updates the card from its base when fromBase is true. It returns the
// context the opening runs in, which StopOpening and Close cancel, the
// function to call once it has ended, after which the status says no
// opening runs, and the one to call once its answer was read, which Close
// waits for, so the database is not closed under that read. No opening
// starts once the core is closing.
func (c *Core) startOpening(ctx context.Context, cardID int64, fromBase bool) (context.Context, func(), func(), error) {
	c.runs.Lock()
	defer c.runs.Unlock()
	if c.closing {
		if fromBase {
			return nil, nil, nil, errors.New("alamino is closing, so the card is not updated from its base")
		}
		return nil, nil, nil, errors.New("alamino is closing, so the pull request is not opened")
	}
	ctx, stop := context.WithCancel(ctx)
	running := &runningOpening{runningCheck: runningCheck{stop: stop, ended: make(chan struct{})}, fromBase: fromBase}
	c.openings[cardID] = running
	c.running.Add(1)
	return ctx, func() {
		c.runs.Lock()
		delete(c.openings, cardID)
		c.runs.Unlock()
		stop()
		close(running.ended)
	}, c.running.Done, nil
}

// openingHere says this program opens the pull request of a card now, and
// whether that is an update of the card from its base.
func (c *Core) openingHere(cardID int64) (here, fromBase bool) {
	c.runs.Lock()
	defer c.runs.Unlock()
	running, here := c.openings[cardID]
	return here, here && running.fromBase
}

// StopOpening stops the opening of the pull request of the card of a task
// that this program runs, or its update from its base, and returns once it
// has ended and the working tree of its measurement is gone. It is refused
// when this program opens no pull request of the card, as the status says:
// an opening is stopped by the program that runs it.
//
// A stop during the measurements pushes nothing. A stop after the push
// leaves the branch on GitHub, and one after GitHub opened the pull request
// leaves it open there: the next opening takes it up. What a stop leaves of
// an update is said by UpdateFromBase.
func (c *Core) StopOpening(ctx context.Context, taskID int64) (PullRequest, error) {
	e, err := c.cardEnd(ctx, taskID)
	if err != nil {
		return PullRequest{}, err
	}
	if err := e.allows(status.StopOpening); err != nil {
		return PullRequest{}, err
	}
	c.runs.Lock()
	running := c.openings[e.card.ID]
	c.runs.Unlock()
	// An opening that ended since the status was read has nothing left to
	// stop.
	if running != nil {
		running.stop()
		select {
		case <-running.ended:
		case <-ctx.Done():
			return PullRequest{}, ctx.Err()
		}
	}
	return c.PullRequest(ctx, taskID)
}

// underLock does what an action on the pull request of a card does, with
// the end of the card read and the lock of its pull request held
// (lockedCardEnd), and lets the lock go once it ended, so what is read of
// the pull request after it does not see this program's own lock.
func (c *Core) underLock(ctx context.Context, taskID int64, action status.Action, do func(cardEnd) error) error {
	return c.underLookedLock(ctx, taskID, action, nil, do)
}

// underLookedLock is underLock with look run on the end of the card each
// time it is read, before the status is asked whether the action can be
// done: Approve asks GitHub there, which its control needs.
func (c *Core) underLookedLock(ctx context.Context, taskID int64, action status.Action, look func(*cardEnd) error, do func(cardEnd) error) (err error) {
	e, unlock, err := c.lockedCardEnd(ctx, taskID, action, look)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	return do(e)
}

// lockedCardEnd reads the end of the card of a task, refused when the
// status disables an action on it, and takes the lock of its pull request
// (lockPullRequest). It reads it again once the lock is held, since another
// program can have acted between the look and the lock. look, when it is
// not nil, is run on each read before the status is asked.
func (c *Core) lockedCardEnd(ctx context.Context, taskID int64, action status.Action, look func(*cardEnd) error) (cardEnd, func() error, error) {
	read := func() (cardEnd, error) {
		e, err := c.cardEnd(ctx, taskID)
		if err == nil && look != nil {
			err = look(&e)
		}
		return e, err
	}
	e, err := read()
	if err != nil {
		return cardEnd{}, nil, err
	}
	if err := e.allows(action); err != nil {
		return cardEnd{}, nil, err
	}
	unlock, err := c.lockPullRequest(ctx, e.card.ID, taskID)
	if err != nil {
		return cardEnd{}, nil, err
	}
	if e, err = read(); err == nil {
		// This program is the one that holds it.
		e.facts.Updating = false
		err = e.allows(action)
	}
	if err != nil {
		return cardEnd{}, nil, errors.Join(err, unlock())
	}
	return e, unlock, nil
}

// lockPullRequest takes the lock of the pull request of a card, and is
// refused while another program, or this one, holds it. One program at a
// time opens it, brings it up to date, sends its card back, updates its
// card from its base or approves it, from the first look until what it did
// is recorded: the tools are let go before a push, and two programs would
// each push and open, or take the same pull request and record it twice,
// or one would merge a card the other just gave back to its pack.
//
// It holds paths.PullRequestRunning too, which a look of the status
// (updating) sees.
func (c *Core) lockPullRequest(ctx context.Context, cardID, taskID int64) (unlock func() error, err error) {
	id := strconv.FormatInt(cardID, 10)
	name := c.home.PullRequestLock(id)
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return nil, err
	}
	lock, held, err := filelock.TryLock(name)
	if err != nil {
		return nil, err
	}
	if !held {
		return nil, fmt.Errorf("the pull request of task %d is being opened, brought up to date or approved, or its card sent back or updated from its base, by another alamino program: show it once that ends", taskID)
	}
	running, err := filelock.Wait(ctx, c.home.PullRequestRunning(id))
	if err != nil {
		return nil, errors.Join(err, lock.Unlock())
	}
	return func() error { return errors.Join(running.Unlock(), lock.Unlock()) }, nil
}

// finalRun is the measurement of the final commit of a card: the one an
// earlier try took, when a push or the opening on GitHub failed after it,
// and measure otherwise. An earlier one is taken only when it was of the
// same commit for the card, by the same tools or as surely without them,
// ran the recipe as it is now, and every command of it passed, so that a
// run that failed, which can be a flaky test, is run again.
func (c *Core) finalRun(ctx context.Context, card db.Card, head string, tools bool, r recipe.Recipe, measure func() (Sample, error)) (Sample, error) {
	digest := ""
	if tools {
		digest = c.tools().Digest()
	}
	kept, ok, err := c.db.SampleOfCard(ctx, card.ID, head, digest)
	if err != nil {
		return Sample{}, err
	}
	if s := sampleOf(kept); ok && commandsFailed(s) == 0 && ranAsRecipe(s.Detail.Commands, r) {
		return s, nil
	}
	return measure()
}

// ranAsRecipe says commands are those a run of a recipe runs, in the order
// setup.Run runs them: the installs of every folder, then the tests and the
// lints of each folder.
func ranAsRecipe(commands []setup.Command, r recipe.Recipe) bool {
	var want []setup.Command
	for _, folder := range r.Folders {
		for _, command := range folder.Install {
			want = append(want, setup.Command{Folder: folder.Path, Step: lang.StepInstall, Command: command})
		}
	}
	for _, folder := range r.Folders {
		for _, step := range []lang.Step{lang.StepTest, lang.StepLint} {
			for _, command := range folder.Commands(step) {
				want = append(want, setup.Command{Folder: folder.Path, Step: step, Command: command})
			}
		}
	}
	return slices.EqualFunc(commands, want, func(a, b setup.Command) bool {
		return a.Folder == b.Folder && a.Step == b.Step && a.Command == b.Command
	})
}

// createPR opens a pull request on GitHub, or takes the one that is open
// from the same branch at the same commit and into the same base, which a
// program that stopped after it opened one and before it recorded it left.
// Another one from the branch is not the app's to take.
func (c *Core) createPR(ctx context.Context, host scm.Host, pr scm.NewPR, head string) (int, error) {
	number, open, err := host.OpenPR(ctx, pr.Head)
	if err != nil {
		return 0, err
	}
	if !open {
		return host.CreatePR(ctx, pr)
	}
	there, err := host.PR(ctx, number)
	if err != nil {
		return 0, err
	}
	if there.HeadCommit != head || there.Base != pr.Base {
		return 0, fmt.Errorf("pull request #%d from the branch %s is open on GitHub at another commit or into another branch, and the app did not record it: close it on GitHub first", number, pr.Head)
	}
	return number, nil
}

// compose writes the title and the text of the pull request of a card from
// what was recorded of it.
func (c *Core) compose(ctx context.Context, e cardEnd, roles []string, author string, before, after *Sample) (result.PullRequest, error) {
	card, project := *e.card, e.project
	repo := c.cloneOf(project.ID)
	// What the pull request changes is counted from the commit of the
	// default branch the card was last updated from, as GitHub shows it.
	diff, err := repo.Diff(ctx, e.work.Base(), e.work.Head)
	if err != nil {
		return result.PullRequest{}, err
	}
	commits, changedBy, err := roleWork(ctx, repo, card, e.work.Base(), e.work.Records)
	if err != nil {
		return result.PullRequest{}, err
	}
	runs, err := c.roleRuns(ctx, card)
	if err != nil {
		return result.PullRequest{}, err
	}
	audits := map[string]int{}
	for _, role := range e.work.Roles {
		audits[role.Name] = role.Audits
	}
	f := result.Facts{
		Task:       result.Task{Title: e.task.Title, Text: e.task.Body},
		Convention: title.Convention{Kind: title.Kind(project.TitleKind), Prefixes: project.TitlePrefixes},
		Pack:       result.Pack{Name: card.Pack},
		Author:     author,
		Updated:    e.work.Base() != card.BaseCommit,
		Before:     measurementOf(before),
		After:      measurementOf(after),
	}
	for _, name := range roles {
		run := runs[name]
		f.Roles = append(f.Roles, result.Role{
			Name: name, Agent: run.agent, Commits: commits[name], Audits: audits[name], Tokens: run.tokens, Wall: run.wall,
		})
	}
	for _, change := range diff {
		f.Changes = append(f.Changes, result.Change{
			Path: change.Path, Added: change.Added, Deleted: change.Deleted, Binary: change.Binary, Roles: changedBy[change.Path],
		})
	}
	return result.Compose(f)
}

// roleWork reads from the git_handoffs of a card which role made which
// commits of its branch: the roles of a card take turns in its worktree, so
// the commits from one handoff to the next are those of the role that
// handed off. It returns how many commits each role made, and the roles
// whose commits changed each file. The commits of the default branch up to
// base, which an update brought in, are no role's, nor is the merge commit
// of a clean update, which the app made, and a merge a role made counts for
// what it wrote itself.
func roleWork(ctx context.Context, repo clone.Clone, card db.Card, base string, records db.CardRecords) (map[string]int, map[string][]string, error) {
	made := map[string]bool{}
	for _, ret := range records.Returns {
		if ret.Made != "" {
			made[ret.Made] = true
		}
	}
	commits, changedBy := map[string]int{}, map[string][]string{}
	from := card.BaseCommit
	for _, h := range records.Handoffs {
		if h.Type != db.HandoffGit || h.Commit == from {
			continue
		}
		listed, err := repo.Commits(ctx, from, h.Commit, base)
		if err != nil {
			return nil, nil, err
		}
		own := slices.DeleteFunc(listed, func(id string) bool { return made[id] })
		commits[h.Sender] += len(own)
		files, err := repo.TouchedBy(ctx, own...)
		if err != nil {
			return nil, nil, err
		}
		for _, file := range files {
			if !slices.Contains(changedBy[file], h.Sender) {
				changedBy[file] = append(changedBy[file], h.Sender)
			}
		}
		from = h.Commit
	}
	return commits, changedBy, nil
}

// measurementOf is a sample as the text of a pull request shows it, or nil.
func measurementOf(s *Sample) *result.Measurement {
	if s == nil {
		return nil
	}
	m := &result.Measurement{
		Commit: s.Commit, Tools: s.Tools, Scores: s.Scores, Survivors: s.Detail.Survivors, Commands: s.Detail.Commands,
	}
	for _, run := range s.Detail.Tools {
		m.Runs = append(m.Runs, result.ToolRun{Tool: run.Tool, Outcome: run.Outcome, Note: run.Note})
	}
	return m
}

// ApprovePullRequest merges the pull request of the card of a task as one
// squashed commit, under the subject that was shown, and deletes its
// branch on GitHub. It merges the head commit the app showed and tested,
// and GitHub refuses the merge when the head is another by then.
//
// It asks GitHub first, and is refused when the status disables Approve, or
// when what was approved is not what the pull request is now. It holds the
// lock of the pull request from the look to the record of the merge, and
// reads the card and asks GitHub again once it is held: a send back or an
// update from the other program pushes nothing, so only the card says its
// pack has it again. A merge that
// GitHub queued and did not make is an error, and nothing is recorded then.
// Once it is merged, the merge is recorded, the card is cleaned up
// (endCard) and its task closed as done. Once the merge is recorded, a
// failure of what follows is said in Unfinished and is not an error.
func (c *Core) ApprovePullRequest(ctx context.Context, taskID int64, approval Approval) (PullRequest, error) {
	var (
		host *github.Host
		gh   *OnGitHub
	)
	// GitHub is asked each time the card is read, before and once the lock
	// is held, since the control of Approve needs what it says.
	look := func(e *cardEnd) (err error) {
		if e.pr == nil {
			return nil
		}
		if host, err = c.hostOf(e.project); err != nil {
			return err
		}
		gh, _, err = c.ask(ctx, host, e)
		return err
	}
	var (
		number int
		commit string
	)
	if err := c.underLookedLock(ctx, taskID, status.Approve, look, func(e cardEnd) (err error) {
		number = e.pr.Number
		subject := squashSubject(gh.Title, number)
		if approval.Head != e.pr.ShownCommit || approval.Subject != subject {
			return fmt.Errorf("what was approved is not what pull request #%d is now, at %s with the subject %q: show it again", number, short(e.pr.ShownCommit), subject)
		}
		if commit, err = host.Merge(ctx, scm.Approved{Number: number, Head: e.pr.ShownCommit, Base: e.pr.Base, Subject: subject}); err != nil {
			return fmt.Errorf("pull request #%d was not merged: %w", number, err)
		}
		if err := c.db.MarkPullRequestMerged(context.WithoutCancel(ctx), e.card.ID, commit, c.now()); err != nil {
			return fmt.Errorf("pull request #%d was merged as %s, and recording it failed: %w", number, short(commit), err)
		}
		return nil
	}); err != nil {
		return PullRequest{}, err
	}
	// The merge is done and recorded, so what follows failing does not
	// make the answer an error: the merged pull request is answered with
	// what was left undone, which the next show finishes.
	shown, err := c.ShowPullRequest(ctx, taskID)
	if err == nil {
		return shown, nil
	}
	unfinished := fmt.Sprintf("Pull request #%d was merged as %s, but what follows the merge was not finished: %v. Showing the pull request again finishes it.",
		number, short(commit), err)
	merged, viewErr := c.PullRequest(ctx, taskID)
	if viewErr != nil {
		return PullRequest{}, errors.New(unfinished)
	}
	merged.Unfinished = unfinished
	return merged, nil
}

// short is the start of a commit id, as people read one.
func short(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}
