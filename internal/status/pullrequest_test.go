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
func openable() PullRequestFacts {
	return PullRequestFacts{Started: true, FullyRun: true, HandedOff: true, RecipeConfirmed: true}
}

// approvable is an open pull request GitHub was asked about, with nothing
// that holds it back.
func approvable() PullRequestFacts {
	f := openable()
	f.Number, f.Asked, f.Shown, f.Head = 7, true, shownHead, shownHead
	return f
}

func TestAPullRequestIsOpenedOnceForACardThatWentDownItsWholePack(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*PullRequestFacts)
		reason string // empty for enabled
	}{
		{"fully run", func(*PullRequestFacts) {}, ""},
		{"a setup of the tools elsewhere is idle here", func(f *PullRequestFacts) { f.Tools = ToolsIdle }, ""},
		{"not started", func(f *PullRequestFacts) { *f = PullRequestFacts{} }, "not started with a pack"},
		{"opened already", func(f *PullRequestFacts) { f.Number = 7 }, "its pull request already: #7"},
		{"task closed", func(f *PullRequestFacts) { f.TaskClosed = true }, "This task is closed."},
		{"running", func(f *PullRequestFacts) { f.Running = true }, "A role of this card is running."},
		{"last role not handed off", func(f *PullRequestFacts) { f.FullyRun, f.HandedOff = false, false }, "its last role has not handed off yet"},
		{"work waiting", func(f *PullRequestFacts) { f.FullyRun, f.Busy = false, true }, "a role has work waiting or in process"},
		{"commit after the last handoff", func(f *PullRequestFacts) { f.FullyRun = false }, "a commit after its last role handed off"},
		{"a copied file", func(f *PullRequestFacts) { f.Copied = "api/.env" }, "adds api/.env, a file the recipe copies"},
		{"recipe not confirmed", func(f *PullRequestFacts) { f.RecipeConfirmed = false }, "recipe of this project is not confirmed"},
		{"setting up here", func(f *PullRequestFacts) { f.Tools = SettingUpHere }, "A setup of the quality tools is running."},
		{"measuring here", func(f *PullRequestFacts) { f.Tools = MeasuringHere }, "A measurement is running."},
		{"tools used elsewhere", func(f *PullRequestFacts) { f.Tools = ToolsUsedElsewhere }, "another alamino program"},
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
		change func(*PullRequestFacts)
		reason string // empty for enabled
	}{
		{"clean", func(*PullRequestFacts) {}, ""},
		// No check at all holds nothing back, and a check that passed or
		// was skipped is not counted.
		{"no check", func(f *PullRequestFacts) { f.ChecksFailing, f.ChecksPending = 0, 0 }, ""},
		{"no pull request", func(f *PullRequestFacts) { f.Number = 0 }, "has no pull request"},
		{"merged", func(f *PullRequestFacts) { f.Merged = true }, "is merged"},
		{"closed", func(f *PullRequestFacts) { f.Closed = true }, "closed on GitHub without a merge"},
		{"running again", func(f *PullRequestFacts) { f.Running = true }, "running again"},
		{"own run failed", func(f *PullRequestFacts) { f.CommandsFailed = 2 }, "did not pass: 2 test or lint commands failed"},
		{"GitHub not asked", func(f *PullRequestFacts) { f.Asked = false }, "show it first"},
		{"head moved", func(f *PullRequestFacts) { f.Head = movedHead }, "moved to fedcba987654, and the commit the app showed and tested is 0123456789ab"},
		{"conflict", func(f *PullRequestFacts) { f.Conflict = true }, "conflicts with its base"},
		{"unsettled", func(f *PullRequestFacts) { f.Unsettled = true }, "has not worked out yet"},
		{"behind", func(f *PullRequestFacts) { f.Behind = true }, "up to date with its base"},
		{"a check failing", func(f *PullRequestFacts) { f.ChecksFailing = 1 }, "On GitHub 1 check did not pass."},
		{"checks pending", func(f *PullRequestFacts) { f.ChecksPending = 3 }, "On GitHub 3 checks have not finished yet."},
		{"a check pending", func(f *PullRequestFacts) { f.ChecksPending = 1 }, "On GitHub 1 check has not finished yet."},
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

func TestThePullRequestOfACardIsNoneOpenMergedOrClosed(t *testing.T) {
	for _, c := range []struct {
		facts    PullRequestFacts
		state    PullRequestState
		awaiting bool
	}{
		{openable(), NoPullRequest, false},
		{approvable(), PullRequestOpen, true},
		// Open on GitHub while Approve waits for checks: it still waits for
		// the person.
		{func() PullRequestFacts { f := approvable(); f.ChecksPending = 1; return f }(), PullRequestOpen, true},
		{func() PullRequestFacts { f := approvable(); f.Merged = true; return f }(), PullRequestMerged, false},
		{func() PullRequestFacts { f := approvable(); f.Closed = true; return f }(), PullRequestClosed, false},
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
		if want := []Action{OpenPullRequest, Approve}; !slices.Equal(actions, want) {
			t.Errorf("%s: the controls are %v, want %v", c.state, actions, want)
		}
		if _, ok := got.Control(Measure); ok {
			t.Errorf("%s: a pull request has a control to measure", c.state)
		}
	}
}
