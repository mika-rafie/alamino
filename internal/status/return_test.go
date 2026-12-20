package status

import (
	"strings"
	"testing"
)

// Send back and Update from base act on the card of an open pull request
// while no role has it and no program opens or updates its pull request.
// Update from base pushes a clean merge, so it needs a card that went down
// its whole pack, a confirmed recipe and the tools free, as Open does.
func TestACardIsGivenBackFromItsOpenPullRequestOnlyWhileNothingHasIt(t *testing.T) {
	for _, c := range []struct {
		name             string
		change           func(*CardEndFacts)
		sendBack, update string // empty for enabled
	}{
		{"open and settled", func(*CardEndFacts) {}, "", ""},
		{"not started", func(f *CardEndFacts) { *f = CardEndFacts{} }, "not started with a pack", "not started with a pack"},
		{"no pull request", func(f *CardEndFacts) { f.Number = 0 }, "has no pull request", "has no pull request"},
		{"merged", func(f *CardEndFacts) { f.Merged = true }, "is merged", "is merged"},
		{"closed", func(f *CardEndFacts) { f.Closed = true }, "closed on GitHub", "closed on GitHub"},
		{"task closed", func(f *CardEndFacts) { f.TaskClosed = true }, "This task is closed.", "This task is closed."},
		{"a role runs", func(f *CardEndFacts) { f.Running = true }, "A role of this card has it now", "A role of this card has it now"},
		{"a role has work", func(f *CardEndFacts) { f.Busy, f.FullyRun = true, false }, "A role of this card has it now", "A role of this card has it now"},
		{"an update runs", func(f *CardEndFacts) { f.Updating = true }, "by an alamino program", "by an alamino program"},
		{"stopped short of the end of the pack", func(f *CardEndFacts) { f.FullyRun = false }, "", "has not gone down its whole pack"},
		{"recipe not confirmed", func(f *CardEndFacts) { f.RecipeConfirmed = false }, "", "recipe of this project is not confirmed"},
		{"a copied file on the branch", func(f *CardEndFacts) { f.Copied = "api/.env" }, "", "adds api/.env, a file the recipe copies"},
		{"the recipe cannot be read", func(f *CardEndFacts) { f.RecipeConfirmed, f.RecipeUnreadable = false, "unexpected end of JSON input" }, "", "as it was stored cannot be read (unexpected end of JSON input)"},
		{"a merge in progress in the worktree", func(f *CardEndFacts) { f.Merging = true }, "", "A merge is in progress in the worktree"},
		{"a change no role committed", func(f *CardEndFacts) { f.Changed = "api/main.py" }, "", "holds a change to api/main.py that no role committed"},
		{"a measurement runs", func(f *CardEndFacts) { f.Tools = MeasuringHere }, "", "A measurement is running"},
		{"the tools are used elsewhere", func(f *CardEndFacts) { f.Tools = ToolsUsedElsewhere }, "", elsewhereRuns},
		// What GitHub says is no reason: a conflict is what an update is for.
		{"a conflict on GitHub", func(f *CardEndFacts) { f.Conflict, f.Behind = true, true }, "", ""},
		{"checks failing", func(f *CardEndFacts) { f.ChecksFailing = 2 }, "", ""},
	} {
		f := approvable()
		c.change(&f)
		s := OfPullRequest(f)
		for _, want := range []struct {
			action Action
			reason string
		}{{SendBack, c.sendBack}, {UpdateFromBase, c.update}} {
			got, ok := s.Control(want.action)
			switch {
			case !ok:
				t.Errorf("%s: there is no %s control", c.name, want.action)
			case want.reason == "" && !got.Enabled:
				t.Errorf("%s: %s is disabled: %s", c.name, want.action, got.Reason)
			case want.reason != "" && (got.Enabled || !strings.Contains(got.Reason, want.reason)):
				t.Errorf("%s: %s is %+v, want it disabled with %q", c.name, want.action, got, want.reason)
			}
		}
	}
}

// Once the card of an open pull request went down its pack again, or was
// updated from its base, its branch is at a head the pull request does not
// show. Approve is disabled until the pull request is brought up to date,
// and Open does that, under its own label.
func TestAPullRequestIsBroughtUpToDateBeforeItIsApproved(t *testing.T) {
	moved := approvable()
	moved.CardHead = movedHead
	for _, c := range []struct {
		name    string
		facts   CardEndFacts
		label   string
		open    string // empty for enabled
		approve string // empty for enabled
	}{
		{"up to date", func() CardEndFacts { f := approvable(); f.CardHead = shownHead; return f }(),
			"Update the pull request", "it shows the head of the card's branch", ""},
		{"the head not read", approvable(), "Update the pull request", "it shows the head of the card's branch", ""},
		{"fully run again", moved, "Update the pull request", "", "fedcba987654, which the pull request does not show yet"},
		{"fully run again while an update runs", func() CardEndFacts { f := moved; f.Updating = true; return f }(),
			"Update the pull request", "by an alamino program", "by an alamino program"},
		{"fully run again with a copied file", func() CardEndFacts { f := moved; f.Copied = "api/.env"; return f }(),
			"Update the pull request", "adds api/.env", "which the pull request does not show yet"},
		{"fully run again, recipe not confirmed", func() CardEndFacts { f := moved; f.RecipeConfirmed = false; return f }(),
			"Update the pull request", "recipe of this project is not confirmed", "which the pull request does not show yet"},
		{"going down the pack again", func() CardEndFacts { f := moved; f.FullyRun, f.Busy = false, true; return f }(),
			"Update the pull request", "a role has work waiting or in process", "A role of this card has it again"},
		{"merged", func() CardEndFacts { f := moved; f.Merged = true; return f }(),
			"Open the pull request", "its pull request already: #7", "is merged"},
	} {
		s := OfPullRequest(c.facts)
		open, _ := s.Control(OpenPullRequest)
		approve, _ := s.Control(Approve)
		if open.Label != c.label {
			t.Errorf("%s: Open is called %q, want %q", c.name, open.Label, c.label)
		}
		for _, check := range []struct {
			control Control
			reason  string
		}{{open, c.open}, {approve, c.approve}} {
			if check.reason == "" && !check.control.Enabled || check.reason != "" && (check.control.Enabled || !strings.Contains(check.control.Reason, check.reason)) {
				t.Errorf("%s: %s is %+v, want disabled with %q (empty for enabled)", c.name, check.control.Action, check.control, check.reason)
			}
		}
		got := c.facts.Summary()
		if got.Outdated != strings.HasPrefix(c.name, "fully run again") {
			t.Errorf("%s: the summary says outdated %v", c.name, got.Outdated)
		}
		// The line of the card says why an outdated pull request cannot be
		// updated, as Open does, or that it waits to be updated.
		wantBlocked := ""
		if got.Outdated && !open.Enabled {
			wantBlocked = open.Reason
		}
		if got.OpenBlocked != wantBlocked {
			t.Errorf("%s: the summary says Open is held by %q, want %q", c.name, got.OpenBlocked, wantBlocked)
		}
	}
}

// The step a card is at holds Send back and Update from base while its pull
// request is open: the first role's step once it was sent back, the pull
// request step while the pull request does not show its head, and the
// approval while it waits there.
func TestTheStepACardIsAtHoldsSendBackAndUpdateFromBase(t *testing.T) {
	for _, p := range packs(t) {
		roles := len(p.Roles)
		open := PullRequestFacts{State: PullRequestOpen, Number: 7}
		for _, c := range []struct {
			name     string
			card     CardFacts
			at       int
			sendBack string // empty for enabled
		}{
			{"in review", with(card(p, roles, ""), func(c *CardFacts) { c.FullyRun, c.PullRequest = true, open }), roles + 1, ""},
			{"outdated", with(card(p, roles, ""), func(c *CardFacts) {
				c.FullyRun, c.PullRequest = true, open
				c.PullRequest.Outdated = true
			}), roles, ""},
			{"sent back", with(card(p, 0, p.Roles[0]), func(c *CardFacts) { c.PullRequest = open }), 0, "A role of this card has it again"},
			{"an update runs", with(card(p, roles, ""), func(c *CardFacts) {
				c.FullyRun, c.PullRequest = true, open
				c.PullRequest.SendBackBlocked = "An update runs."
			}), roles + 1, "An update runs."},
		} {
			s := Of(Facts{Card: &c.card})
			for i, step := range s.Steps {
				var held []Action
				for _, control := range step.Controls {
					if control.Action == SendBack || control.Action == UpdateFromBase {
						held = append(held, control.Action)
					}
					if control.Action != SendBack {
						continue
					}
					if c.sendBack == "" && !control.Enabled || c.sendBack != "" && (control.Enabled || !strings.Contains(control.Reason, c.sendBack)) {
						t.Errorf("%s/%s: Send back is %+v, want disabled with %q (empty for enabled)", p.Name, c.name, control, c.sendBack)
					}
				}
				if want := i == c.at; want != (len(held) == 2) || len(held) != 0 && len(held) != 2 {
					t.Errorf("%s/%s: the step %s holds %v, and the card is at the step %d", p.Name, c.name, step.ID, held, c.at)
				}
			}
		}
		// A card with no open pull request holds neither.
		fully := with(card(p, roles, ""), func(c *CardFacts) { c.FullyRun = true })
		for _, step := range Of(Facts{Card: &fully}).Steps {
			for _, control := range step.Controls {
				if control.Action == SendBack || control.Action == UpdateFromBase {
					t.Errorf("%s: the step %s of a card with no pull request holds %s", p.Name, step.ID, control.Action)
				}
			}
		}
	}
}
