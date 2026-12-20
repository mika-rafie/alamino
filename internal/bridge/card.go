package bridge

import (
	"context"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/setup"
)

// OpenBegun is the first step of an opening of a pull request, told once
// the core began it and its status says it opens, before any measurement:
// a retry that takes the run of its first try measures nothing. Every
// opening told begun is told ended.
const OpenBegun = "begun"

// OpenPushing is the step of an opening of a pull request told once its
// measurements ended, as the branch is pushed and the pull request opened
// on GitHub. The other steps are those of a measurement.
const OpenPushing = "pushing"

// OpenStep is one step of an opening of a pull request the window started,
// or of an update of a card from its base, told to the page as it happens:
// its beginning, each measurement, the commit the card started from when it
// is measured and then its final commit, as it starts, each command of the
// recipe and each run of a tool as it starts and ends, then the push, then
// the end. Nothing a command or a tool printed is in it: that stays in the
// logs of the measurements.
type OpenStep struct {
	// Task is the task whose pull request is opened, as the page named it.
	Task int64 `json:"task"`
	// FromBase says the step is of an update of the card from its base
	// (UpdateFromBase): it merges the default branch into the card before
	// its measurement brings the pull request up to date.
	FromBase bool `json:"fromBase"`
	// Kind is OpenBegun, StepStarted, told as each measurement starts,
	// StepRunning, StepRan, OpenPushing or StepEnded.
	Kind string `json:"kind"`
	// Commit is the commit the working tree of a measurement holds, and Log
	// the file its commands and tools print to, told when it started.
	Commit string `json:"commit"`
	Log    string `json:"log"`
	// Index is the place of the command or the run in the order they run
	// in one measurement, the commands first, counted from 0. Each is told
	// running, then ran, at one index.
	Index int `json:"index"`
	// Command is the command of the recipe that is running or ran, and Tool
	// the run of a tool, with the outcome "running" while it runs. Both are
	// nil for the other kinds, and one of them is nil for the others.
	Command *setup.Command `json:"command"`
	Tool    *core.ToolRun  `json:"tool"`
	// Branch is the branch pushed, told when the push starts.
	Branch string `json:"branch"`
	// Error is why the pull request was not opened, or the card not updated,
	// told when it ended, and empty when it was.
	Error string `json:"error"`
}

// Starting returns what a person is shown before they start a task: the
// packs this program carries, the one alamino task start takes when none is
// named, and the notice it prints, sentence by sentence.
func (s *Service) Starting() (core.Starting, error) {
	c, err := s.opened()
	if err != nil {
		return core.Starting{}, err
	}
	return c.Starting()
}

// StartTask starts a task with a pack, as alamino task start does with
// --pack: its card goes down the roles of the pack, run by the app. An empty
// pack is the one the command takes when none is named. The core refuses it
// when the status of the task has Start disabled.
func (s *Service) StartTask(ctx context.Context, id int64, pack string) (core.Task, error) {
	c, err := s.opened()
	if err != nil {
		return core.Task{}, err
	}
	return c.StartTask(ctx, id, pack)
}

// AnswerTask gives the answer of the person to the first question a role of
// a started task asked, as alamino card answer does. The core checks the
// text, and refuses it when the status of the task has Answer disabled.
func (s *Service) AnswerTask(ctx context.Context, id int64, answer string) (core.Task, error) {
	c, err := s.opened()
	if err != nil {
		return core.Task{}, err
	}
	return c.AnswerTask(ctx, id, answer)
}

// RetryTask runs again the step of a started task that failed, as alamino
// card retry does. The core refuses it when the status of the task has
// Retry disabled.
func (s *Service) RetryTask(ctx context.Context, id int64) (core.Task, error) {
	c, err := s.opened()
	if err != nil {
		return core.Task{}, err
	}
	return c.RetryTask(ctx, id)
}

// ShowPullRequest returns the pull request of the card of a task as GitHub
// has it now, as alamino pr show --json prints it. It asks GitHub once the
// pull request is opened, so the page calls it when the screen opens and
// when the person asks, and never on a change. A merge or a closing GitHub
// reports is recorded and the card ended, as the command does.
func (s *Service) ShowPullRequest(ctx context.Context, task int64) (core.PullRequest, error) {
	c, err := s.opened()
	if err != nil {
		return core.PullRequest{}, err
	}
	return c.ShowPullRequest(ctx, task)
}

// OpenPullRequest opens the pull request of a card that went down its whole
// pack, as alamino pr open does: it runs the recipe on the final commit and
// measures it, pushes the branch from the app's clone, and opens the pull
// request on GitHub. It returns when the opening ends, and the page is told
// each step as it happens. The core refuses it when the status disables
// Open.
//
// What the commands and the tools print goes to the logs of the
// measurements only, and never to the page. It is stopped by StopOpening or
// by quitting the app, and not by the page going away.
func (s *Service) OpenPullRequest(ctx context.Context, task int64) (core.PullRequest, error) {
	c, err := s.opened()
	if err != nil {
		return core.PullRequest{}, err
	}
	var opened core.PullRequest
	err = s.told(task, false, func(progress core.OpenProgress) (err error) {
		opened, err = c.OpenPullRequest(context.WithoutCancel(ctx), task, progress)
		return err
	})
	return opened, err
}

// UpdateFromBase brings the default branch into the card of an open pull
// request, as alamino pr update does: a clean merge is tested, measured and
// pushed, and the pull request shows it; a conflict is given to the role of
// the pack that writes the change. It returns when the update ends, with
// what it did, and the page is told each step as an opening's is, marked
// FromBase. The core refuses it when the status disables Update from base.
//
// It is stopped by StopOpening or by quitting the app, and not by the page
// going away; the core lets a stop in only where it leaves nothing half
// done.
func (s *Service) UpdateFromBase(ctx context.Context, task int64) (core.Update, error) {
	c, err := s.opened()
	if err != nil {
		return core.Update{}, err
	}
	var done core.Update
	err = s.told(task, true, func(progress core.OpenProgress) (err error) {
		done, err = c.UpdateFromBase(context.WithoutCancel(ctx), task, progress)
		return err
	})
	return done, err
}

// told runs an opening of the pull request of a task, or an update of its
// card from its base when fromBase is true, with a progress that tells the
// page each step. One refused before it began is the refusal of the call
// alone, and every one that began is told ended, with why when it failed.
func (s *Service) told(task int64, fromBase bool, run func(core.OpenProgress) error) error {
	tell := func(step OpenStep) {
		step.Task, step.FromBase = task, fromBase
		s.opening(step)
	}
	begun := false
	next := 0
	err := run(core.OpenProgress{
		Begun: func() {
			begun = true
			tell(OpenStep{Kind: OpenBegun})
		},
		Measure: core.MeasureOptions{
			Started: func(commit, log string) {
				next = 0
				tell(OpenStep{Kind: StepStarted, Commit: commit, Log: log})
			},
			Running: func(command setup.Command) {
				tell(OpenStep{Kind: StepRunning, Index: next, Command: &command})
			},
			Ran: func(command setup.Command) {
				tell(OpenStep{Kind: StepRan, Index: next, Command: &command})
				next++
			},
			ToolRunning: func(run core.ToolRun) {
				tell(OpenStep{Kind: StepRunning, Index: next, Tool: &run})
			},
			Tool: func(run core.ToolRun) {
				tell(OpenStep{Kind: StepRan, Index: next, Tool: &run})
				next++
			},
		},
		Pushing: func(branch string) {
			tell(OpenStep{Kind: OpenPushing, Branch: branch})
		},
	})
	if begun {
		ended := OpenStep{Kind: StepEnded}
		if err != nil {
			ended.Error = err.Error()
		}
		tell(ended)
	}
	return err
}

// StopOpening stops the opening of the pull request of a task that the
// window started, or the update of its card from its base, and returns once
// it has ended and the working tree of its measurement is gone. The core
// refuses it when the status disables it: when this program opens no pull
// request of the card, and for one the alamino command opens, which only
// the command stops.
func (s *Service) StopOpening(ctx context.Context, task int64) (core.PullRequest, error) {
	c, err := s.opened()
	if err != nil {
		return core.PullRequest{}, err
	}
	return c.StopOpening(ctx, task)
}

// ApprovePullRequest merges the pull request of the card of a task, as
// alamino pr approve --yes does. head and subject are the head commit and
// the subject of the squash commit that ShowPullRequest gave and the page
// showed in its confirmation, so a pull request that changed since is
// refused by the core, which asks GitHub again first, and so is one whose
// status disables Approve.
func (s *Service) ApprovePullRequest(ctx context.Context, task int64, head, subject string) (core.PullRequest, error) {
	c, err := s.opened()
	if err != nil {
		return core.PullRequest{}, err
	}
	return c.ApprovePullRequest(ctx, task, core.Approval{Head: head, Subject: subject})
}

// SendBack gives the card of an open pull request back to its pack with the
// person's comment, as alamino pr send-back does: the comment is posted on
// the pull request, on gh's standard input, then given to the first role of
// the pack as data. The core checks the comment, refuses an empty one, and
// refuses it all when the status disables Send back.
//
// It is not cut by the page going away, as an opening or an update is not:
// a comment posted on the pull request is then given to the role too.
func (s *Service) SendBack(ctx context.Context, task int64, comment string) (core.SentBack, error) {
	c, err := s.opened()
	if err != nil {
		return core.SentBack{}, err
	}
	return c.SendBack(context.WithoutCancel(ctx), task, comment)
}
