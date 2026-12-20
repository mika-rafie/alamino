package status

import (
	"slices"
	"strings"
	"testing"
)

const (
	shownHead = "0123456789abcdef0123456789abcdef01234567"
	movedHead = "fedcba9876543210fedcba9876543210fedcba98"
)

// openable is a card that went down its whole pack and can be opened.
func openable() CardEndFacts {
	return CardEndFacts{Started: true, FullyRun: true, HandedOff: true, RecipeConfirmed: true}
}

// approvable is an open pull request GitHub was asked about, with nothing
// that holds it back.
func approvable() CardEndFacts {
	f := openable()
	f.Number, f.Asked, f.Shown, f.Head = 7, true, shownHead, shownHead
	return f
}

func TestAPullRequestIsOpenedOnceForACardThatWentDownItsWholePack(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*CardEndFacts)
		reason string // empty for enabled
	}{
		{"fully run", func(*CardEndFacts) {}, ""},
		{"a setup of the tools elsewhere is idle here", func(f *CardEndFacts) { f.Tools = ToolsIdle }, ""},
		{"not started", func(f *CardEndFacts) { *f = CardEndFacts{} }, "not started with a pack"},
		{"opened already", func(f *CardEndFacts) { f.Number = 7 }, "its pull request already: #7"},
		{"being opened here", func(f *CardEndFacts) { f.Opening, f.Tools = true, MeasuringHere }, "is being opened"},
		{"task closed", func(f *CardEndFacts) { f.TaskClosed = true }, "This task is closed."},
		{"running", func(f *CardEndFacts) { f.Running = true }, "A role of this card is running."},
		{"last role not handed off", func(f *CardEndFacts) { f.FullyRun, f.HandedOff = false, false }, "its last role has not handed off yet"},
		{"work waiting", func(f *CardEndFacts) { f.FullyRun, f.Busy = false, true }, "a role has work waiting or in process"},
		{"commit after the last handoff", func(f *CardEndFacts) { f.FullyRun = false }, "a commit after its last role handed off"},
		{"a copied file", func(f *CardEndFacts) { f.Copied = "api/.env" }, "adds api/.env, a file the recipe copies"},
		{"recipe not confirmed", func(f *CardEndFacts) { f.RecipeConfirmed = false }, "recipe of this project is not confirmed"},
		{"setting up here", func(f *CardEndFacts) { f.Tools = SettingUpHere }, "A setup of the quality tools is running."},
		{"measuring here", func(f *CardEndFacts) { f.Tools = MeasuringHere }, "A measurement is running."},
		{"tools used elsewhere", func(f *CardEndFacts) { f.Tools = ToolsUsedElsewhere }, "another alamino program"},
	} {
		f := openable()
		c.change(&f)
		got, _ := OfPullRequest(f).Control(OpenPullRequest)
		if c.reason == "" {
			if !got.Enabled {
				t.Errorf("%s: Open is disabled: %s", c.name, got.Reason)
			}
			continue
		}
		if got.Enabled || !strings.Contains(got.Reason, c.reason) {
			t.Errorf("%s: Open is %+v, want it disabled because %q", c.name, got, c.reason)
		}
	}
}

func TestApproveMergesOnlyTheCommitShownWithNothingHoldingItBack(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*CardEndFacts)
		reason string // empty for enabled
	}{
		{"clean", func(*CardEndFacts) {}, ""},
		// No check at all holds nothing back, and a check that passed or
		// was skipped is not counted.
		{"no check", func(f *CardEndFacts) { f.ChecksFailing, f.ChecksPending = 0, 0 }, ""},
		{"no pull request", func(f *CardEndFacts) { f.Number = 0 }, "has no pull request"},
		{"merged", func(f *CardEndFacts) { f.Merged = true }, "is merged"},
		{"closed", func(f *CardEndFacts) { f.Closed = true }, "closed on GitHub without a merge"},
		{"task closed", func(f *CardEndFacts) { f.TaskClosed = true }, "This task is closed."},
		{"running again", func(f *CardEndFacts) { f.Running = true }, "has it again"},
		{"own run failed", func(f *CardEndFacts) { f.CommandsFailed = 2 }, "did not pass: 2 test or lint commands failed"},
		{"GitHub not asked", func(f *CardEndFacts) { f.Asked = false }, "show it first"},
		{"head moved", func(f *CardEndFacts) { f.Head = movedHead }, "moved to fedcba987654, and the commit the app showed and tested is 0123456789ab"},
		{"conflict", func(f *CardEndFacts) { f.Conflict = true }, "conflicts with its base"},
		{"unsettled", func(f *CardEndFacts) { f.Unsettled = true }, "has not worked out yet"},
		{"behind", func(f *CardEndFacts) { f.Behind = true }, "up to date with its base"},
		{"a check failing", func(f *CardEndFacts) { f.ChecksFailing = 1 }, "On GitHub 1 check did not pass."},
		{"checks pending", func(f *CardEndFacts) { f.ChecksPending = 3 }, "On GitHub 3 checks have not finished yet."},
		{"a check pending", func(f *CardEndFacts) { f.ChecksPending = 1 }, "On GitHub 1 check has not finished yet."},
	} {
		f := approvable()
		c.change(&f)
		got, _ := OfPullRequest(f).Control(Approve)
		if c.reason == "" {
			if !got.Enabled {
				t.Errorf("%s: Approve is disabled: %s", c.name, got.Reason)
			}
			continue
		}
		if got.Enabled || !strings.Contains(got.Reason, c.reason) {
			t.Errorf("%s: Approve is %+v, want it disabled because %q", c.name, got, c.reason)
		}
	}
}

// byMerge is why Done is disabled for a started task when nothing else
// holds it.
const byMerge = "A started task is done when its pull request is merged: approve it, or drop the task."

// Only the program that opens a pull request stops the opening, and only
// while it runs.
func TestTheOpeningOfAPullRequestIsStoppedOnlyByTheProgramThatRunsIt(t *testing.T) {
	for _, c := range []struct {
		name    string
		facts   CardEndFacts
		enabled bool
	}{
		{"opening here", func() CardEndFacts { f := openable(); f.Opening, f.Tools = true, MeasuringHere; return f }(), true},
		{"fully run", openable(), false},
		{"measured elsewhere", func() CardEndFacts { f := openable(); f.Tools = ToolsUsedElsewhere; return f }(), false},
		{"opened", approvable(), false},
		// Bringing an open pull request up to date is an opening too, and
		// holds the lock that Updating sees.
		{"brought up to date here", func() CardEndFacts {
			f := approvable()
			f.CardHead, f.Opening, f.Updating, f.Tools = "fedcba", true, true, MeasuringHere
			return f
		}(), true},
		// So is an update of the card from its base, which this program
		// stops as it stops an opening.
		{"updated from its base here", func() CardEndFacts {
			f := approvable()
			f.Opening, f.FromBase, f.Updating = true, true, true
			return f
		}(), true},
		// What another program does is never this program's to stop.
		{"updated from its base elsewhere", func() CardEndFacts {
			f := approvable()
			f.FromBase, f.Updating = true, true
			return f
		}(), false},
	} {
		got := OfPullRequest(c.facts)
		stop, _ := got.Control(StopOpening)
		if stop.Enabled != c.enabled || got.Opening != c.enabled {
			t.Errorf("%s: the status is %+v, want Stop opening enabled %v", c.name, got, c.enabled)
		}
		fromBase := c.enabled && c.facts.FromBase
		if label := map[bool]string{true: "Stop the update", false: "Stop opening"}[fromBase]; stop.Label != label || got.FromBase != fromBase {
			t.Errorf("%s: the status is %+v, want Stop labelled %q", c.name, got, label)
		}
		if !c.enabled && !strings.Contains(stop.Reason, "not opening the pull request of this card") {
			t.Errorf("%s: Stop opening is disabled because %q", c.name, stop.Reason)
		}
	}
}

// While this program opens the pull request of a card, or brings it up to
// date, every other control says so once, and not that another program
// holds it.
func TestWhatThisProgramOpensIsSaidOnceByEveryControl(t *testing.T) {
	for _, c := range []struct {
		name  string
		facts CardEndFacts
		want  string
	}{
		{"opening", func() CardEndFacts {
			f := openable()
			f.Opening, f.Updating, f.Tools = true, true, MeasuringHere
			return f
		}(),
			"The pull request of this card is being opened."},
		{"bringing up to date", func() CardEndFacts {
			f := approvable()
			f.CardHead, f.Opening, f.Updating, f.Tools = "fedcba", true, true, MeasuringHere
			return f
		}(), "The pull request of this card is being brought up to date."},
		{"updating from its base", func() CardEndFacts {
			f := approvable()
			f.Opening, f.FromBase, f.Updating = true, true, true
			return f
		}(), "The default branch is being merged into this card, and then its pull request brought up to date."},
	} {
		for _, control := range OfPullRequest(c.facts).Controls {
			if control.Action == StopOpening || control.Action == Approve && c.facts.Number == 0 ||
				(control.Action == SendBack || control.Action == UpdateFromBase) && c.facts.Number == 0 {
				continue
			}
			if control.Enabled || control.Reason != c.want {
				t.Errorf("%s: %s is %+v, want disabled because %q", c.name, control.Action, control, c.want)
			}
		}
	}
	// Another program, or this one sending the card back, says it is held.
	held := approvable()
	held.CardHead, held.Updating = "fedcba", true
	for _, control := range OfPullRequest(held).Controls {
		if control.Action != StopOpening && !strings.Contains(control.Reason, "by an alamino program") {
			t.Errorf("held elsewhere: %s is %+v", control.Action, control)
		}
	}
}

func TestATaskWhoseCardHasAnOpenPullRequestIsNotClosed(t *testing.T) {
	const (
		open   = "Pull request #7 of this card is open: approve it, or close it on GitHub, and the card ends once the app sees it closed."
		merged = "Pull request #7 of this card was merged, so the task is done: show the pull request to finish what follows the merge."
	)
	for _, p := range packs(t) {
		for _, c := range []struct {
			state      PullRequestState
			done, drop string
		}{
			// A card with no pull request, or whose pull request was closed
			// on GitHub, is dropped, and its worktree with it.
			{NoPullRequest, byMerge, ""},
			{PullRequestOpen, open, open},
			{PullRequestClosed, byMerge, ""},
			// A merge whose cleanup was cut short is finished by the next
			// look at the pull request, as done.
			{PullRequestMerged, merged, merged},
		} {
			fully := with(card(p, len(p.Roles), ""), func(f *CardFacts) {
				f.FullyRun = true
				f.PullRequest = PullRequestFacts{State: c.state, Number: 7}
			})
			s := Of(Facts{Card: &fully})
			for action, want := range map[Action]string{MarkDone: c.done, Drop: c.drop} {
				got, _ := s.Control(action)
				if got.Enabled != (want == "") || got.Reason != want {
					t.Errorf("%s, pull request %q: %s is %+v, want the reason %q", p.Name, c.state, action, got, want)
				}
			}
		}
	}
}

// A closed task says what became of its pull request: merged when it was
// done by the merge, and closed when it was dropped as its pull request was
// closed on GitHub. A task dropped with no pull request says dropped.
func TestAClosedTaskSaysWhatBecameOfItsPullRequest(t *testing.T) {
	for _, c := range []struct {
		closing Closing
		pr      PullRequestState
		state   State
		label   string
	}{
		{ClosedDone, PullRequestMerged, Merged, "Merged"},
		{ClosedDropped, PullRequestClosed, NotMerged, "Pull request closed"},
		{ClosedDropped, NoPullRequest, Dropped, "Dropped"},
	} {
		s := Of(Facts{Closed: c.closing, Card: &CardFacts{Pack: "two-pack", PullRequest: PullRequestFacts{State: c.pr, Number: 3}}})
		if s.State != c.state || s.Label != c.label || len(s.Steps) != 0 || len(s.Enabled()) != 0 {
			t.Errorf("%s with a pull request %q: %+v, want %s labelled %q with no line and nothing enabled", c.closing, c.pr, s, c.state, c.label)
		}
	}
}

func TestThePullRequestOfACardIsNoneOpenMergedOrClosed(t *testing.T) {
	for _, c := range []struct {
		facts    CardEndFacts
		state    PullRequestState
		awaiting bool
	}{
		{openable(), NoPullRequest, false},
		{approvable(), PullRequestOpen, true},
		// Open on GitHub while Approve waits for checks: it still waits for
		// the person.
		{func() CardEndFacts { f := approvable(); f.ChecksPending = 1; return f }(), PullRequestOpen, true},
		{func() CardEndFacts { f := approvable(); f.Merged = true; return f }(), PullRequestMerged, false},
		{func() CardEndFacts { f := approvable(); f.Closed = true; return f }(), PullRequestClosed, false},
	} {
		got := OfPullRequest(c.facts)
		if got.State != c.state || got.AwaitsApproval != c.awaiting || got.Label == "" {
			t.Errorf("%+v: the status is %+v, want %s awaiting approval %v", c.facts, got, c.state, c.awaiting)
		}
		var actions []Action
		for _, control := range got.Controls {
			actions = append(actions, control.Action)
			if control.Label == "" || control.Enabled == (control.Reason != "") {
				t.Errorf("%s: %+v is enabled or says why it is not", c.state, control)
			}
		}
		if want := []Action{OpenPullRequest, Approve, SendBack, UpdateFromBase, StopOpening}; !slices.Equal(actions, want) {
			t.Errorf("%s: the controls are %v, want %v", c.state, actions, want)
		}
		if _, ok := got.Control(Measure); ok {
			t.Errorf("%s: a pull request has a control to measure", c.state)
		}
	}
}

func TestTheLineOfACardShowsItsPullRequestFromTheRecordsAlone(t *testing.T) {
	recorded := func(change func(*CardEndFacts)) CardEndFacts {
		f := openable()
		f.Number, f.Shown = 7, shownHead
		change(&f)
		return f
	}
	for _, c := range []struct {
		name  string
		facts CardEndFacts
		want  PullRequestFacts
	}{
		{"not opened", openable(), PullRequestFacts{}},
		{"a copied file", func() CardEndFacts { f := openable(); f.Copied = "api/.env"; return f }(),
			PullRequestFacts{NotOpened: copiedReason("api/.env")}},
		// What only GitHub knows is not read: the person looks before
		// approving.
		{"open", recorded(func(*CardEndFacts) {}), PullRequestFacts{State: PullRequestOpen, Number: 7}},
		{"open with its test run failed", recorded(func(f *CardEndFacts) { f.CommandsFailed = 1 }),
			PullRequestFacts{State: PullRequestOpen, Number: 7, ApproveBlocked: "The app's own run of the recipe on the commit shown did not pass: 1 test or lint command failed."}},
		{"open with a role on it again", recorded(func(f *CardEndFacts) { f.Busy = true }),
			PullRequestFacts{
				State: PullRequestOpen, Number: 7, ApproveBlocked: "A role of this card has it again, so what the pull request holds is not settled.",
				SendBackBlocked: "A role of this card has it now: it goes back to its pack only once that role is through.",
				UpdateBlocked:   "A role of this card has it now: it goes back to its pack only once that role is through.",
			}},
		{"merged", recorded(func(f *CardEndFacts) { f.Merged = true }), PullRequestFacts{State: PullRequestMerged, Number: 7}},
		{"closed", recorded(func(f *CardEndFacts) { f.Closed = true }), PullRequestFacts{State: PullRequestClosed, Number: 7}},
	} {
		if got := c.facts.Summary(); got != c.want {
			t.Errorf("%s: Summary = %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestTheApproveStepHoldsTheApproveControl(t *testing.T) {
	for _, p := range packs(t) {
		done := card(p, len(p.Roles), "")
		done.FullyRun = true
		for _, c := range []struct {
			name   string
			card   CardFacts
			enable bool
			reason string
		}{
			{"no pull request", done, false, "This card has no pull request."},
			{"waiting for approval", with(done, func(c *CardFacts) { c.PullRequest = PullRequestFacts{State: PullRequestOpen, Number: 7} }), true, ""},
			{"blocked", with(done, func(c *CardFacts) {
				c.PullRequest = PullRequestFacts{State: PullRequestOpen, Number: 7, ApproveBlocked: "Something holds it back."}
			}), false, "Something holds it back."},
			{"a role has it again", with(done, func(c *CardFacts) {
				c.Next = p.Roles[0]
				c.PullRequest = PullRequestFacts{State: PullRequestOpen, Number: 7}
			}), false, "A role of this card has it again, so what the pull request holds is not settled."},
			{"closed", with(done, func(c *CardFacts) { c.PullRequest = PullRequestFacts{State: PullRequestClosed, Number: 7} }), false, "This pull request was closed on GitHub without a merge."},
		} {
			s := Of(Facts{Card: &c.card})
			approve := s.Steps[len(s.Steps)-1]
			// Send back and Update from base follow Approve while the card
			// is at its approval.
			if approve.Kind != ApproveStep || len(approve.Controls) == 0 {
				t.Fatalf("%s/%s: the approve step is %+v", p.Name, c.name, approve)
			}
			got := approve.Controls[0]
			if got.Action != Approve || got.Enabled != c.enable || got.Reason != c.reason {
				t.Errorf("%s/%s: Approve is %+v, want enabled %v because %q", p.Name, c.name, got, c.enable, c.reason)
			}
			// Only the step the card is at holds controls, besides Approve.
			for _, step := range s.Steps[:len(s.Steps)-1] {
				if (step.State == StepDone || step.State == StepNotReached) && len(step.Controls) != 0 {
					t.Errorf("%s/%s: the step %s holds %+v", p.Name, c.name, step.ID, step.Controls)
				}
			}
			if got.Enabled && approve.State != StepWaiting {
				t.Errorf("%s/%s: Approve is enabled at a step that is %s", p.Name, c.name, approve.State)
			}
		}
	}
}
