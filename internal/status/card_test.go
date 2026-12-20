package status

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/pack/packtest"
)

// PackRoles is a pack the tests start cards of, with the names of its roles
// in order.
type PackRoles struct {
	Name  string
	Roles []string
}

// packs are the packs the status of a card is tested with: a carried one,
// and the fixture packs, whose roles have names of their own. Nothing here
// names a role: each test takes the names from the pack.
func packs(t *testing.T) []PackRoles {
	t.Helper()
	carried, err := pack.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	two, ok := carried.Pack("two-pack")
	if !ok {
		t.Fatal("the programs carry no two-pack")
	}
	return []PackRoles{
		{Name: two.Name(), Roles: two.RoleNames()},
		{Name: "pair", Roles: packtest.Pack(t, "pair").RoleNames()},
		{Name: "relay", Roles: packtest.Pack(t, "relay").RoleNames()},
	}
}

// card is the facts of a card of a pack whose first roles handed it on, and
// that the role named has now.
func card(p PackRoles, handedOn int, next string) CardFacts {
	c := CardFacts{Pack: p.Name, Next: next}
	for i, role := range p.Roles {
		c.Roles = append(c.Roles, RoleFacts{Name: role, HandedOn: i < handedOn})
	}
	return c
}

// with returns the facts of a card changed in some way.
func with(c CardFacts, change func(*CardFacts)) CardFacts {
	change(&c)
	return c
}

// line writes the states of the steps of a status on one line, such as
// "done current not-reached not-reached".
func line(s Status) string {
	states := make([]string, len(s.Steps))
	for i, step := range s.Steps {
		states[i] = string(step.State)
	}
	return strings.Join(states, " ")
}

// lineOf writes the line a pack must have: so many steps done, then the
// state of the step the card is at, then the steps not reached.
func lineOf(p PackRoles, done int, at StepState) string {
	var states []string
	for i := range len(p.Roles) + 2 {
		switch {
		case i < done:
			states = append(states, string(StepDone))
		case i == done:
			states = append(states, string(at))
		default:
			states = append(states, string(StepNotReached))
		}
	}
	return strings.Join(states, " ")
}

// note returns the note of the step the card is at, and "" when every step
// is done.
func note(s Status) string {
	for _, step := range s.Steps {
		if step.State != StepDone {
			return step.Note
		}
	}
	return ""
}

func TestALaneOfTheBoardIsTheBacklogARoleOfAPackOrDone(t *testing.T) {
	if got, want := Lanes(), []LaneInfo{{ID: BacklogLane, Label: "Backlog"}, {ID: DoneLane, Label: "Done"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("with no pack the lanes are %+v, want %+v", got, want)
	}
	all := packs(t)
	// The cards of a board come in any order, and two go down one pack.
	var cards []CardFacts
	for _, p := range all {
		cards = append(cards, card(p, 0, p.Roles[0]), card(p, 1, p.Roles[1]))
	}
	slices.Reverse(cards)
	lanes := Lanes(cards...)
	// The packs come once each, by their names.
	slices.SortFunc(all, func(a, b PackRoles) int { return strings.Compare(a.Name, b.Name) })
	var want []string
	want = append(want, "backlog")
	for _, p := range all {
		for _, role := range p.Roles {
			want = append(want, p.Name+"/"+role)
		}
	}
	want = append(want, "done")
	var got []string
	for _, lane := range lanes {
		got = append(got, string(lane.ID))
		if lane.Label == "" {
			t.Errorf("the lane %q has no label", lane.ID)
		}
		if role := lane.ID != BacklogLane && lane.ID != DoneLane; role != (lane.Pack != "") {
			t.Errorf("the lane %q names the pack %q", lane.ID, lane.Pack)
		}
		if lane.Pack != "" && RoleLane(lane.Pack, lane.Label) != lane.ID {
			t.Errorf("the lane %q is not the lane of %s of %s", lane.ID, lane.Label, lane.Pack)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the lanes are %q, want %q", got, want)
	}
	// Two packs give a role the same name, and each has its own lane.
	slices.Sort(got)
	if len(slices.Compact(got)) != len(want) {
		t.Errorf("two lanes have one id: %q", want)
	}
}

// Every state a started task can be in, from facts set by hand, for a
// carried pack and for packs with other role names.
func TestAStartedTaskStandsWhereItsCardDoes(t *testing.T) {
	for _, p := range packs(t) {
		first, second, last := p.Roles[0], p.Roles[1], p.Roles[len(p.Roles)-1]
		roles, pull, approve := len(p.Roles), len(p.Roles), len(p.Roles)+1
		question := Question{ID: 7, Role: first, Text: `Is <b>three</b> the number; $(rm -rf ~)?`}
		asked := Wait{Kind: WaitQuestion, Label: "Question", What: first + " asks a question.", Text: question.Text, Question: 7}

		for name, tc := range map[string]struct {
			card  CardFacts
			state State
			label string
			lane  Lane
			line  string
			note  string
			waits []Wait
		}{
			"just started": {
				card:  card(p, 0, first),
				state: Queued, label: "Queued", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepCurrent), note: "No turn of " + first + " is running.",
			},
			"a turn runs here": {
				card:  with(card(p, 0, first), func(c *CardFacts) { c.Run.Running = RunningHere }),
				state: Working, label: "Working", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepCurrent),
			},
			"a turn runs in another program": {
				card:  with(card(p, 0, first), func(c *CardFacts) { c.Run.Running = RunningElsewhere }),
				state: Working, label: "Working", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepCurrent), note: "A turn of " + first + " is running in another alamino program.",
			},
			"queued behind the cap": {
				card:  with(card(p, 0, first), func(c *CardFacts) { c.Run.Queued = "2 turns are running, and 2 run at a time." }),
				state: Queued, label: "Queued", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepCurrent), note: "2 turns are running, and 2 run at a time.",
			},
			"a question waits": {
				card:  with(card(p, 0, first), func(c *CardFacts) { c.Questions = []Question{question} }),
				state: WaitingOnYou, label: "Waiting on you", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepWaiting), note: "1 question waits for your answer.",
				waits: []Wait{asked},
			},
			"two questions wait while the turn still runs": {
				card: with(card(p, 0, first), func(c *CardFacts) {
					c.Questions = []Question{question, {ID: 8, Role: first, Text: "And five?"}}
					c.Run.Running = RunningHere
				}),
				state: WaitingOnYou, label: "Waiting on you", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepWaiting), note: "2 questions wait for your answer.",
				waits: []Wait{asked, {Kind: WaitQuestion, Label: "Question", What: first + " asks a question.", Text: "And five?", Question: 8}},
			},
			"the last turn failed": {
				card: with(card(p, 0, first), func(c *CardFacts) {
					c.Run.Failed = &FailedTurn{Role: first, Reason: "it ran longer than 30 minutes"}
				}),
				state: Failed, label: "Failed", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepFailed), note: "The last turn of " + first + " failed: it ran longer than 30 minutes",
				waits: []Wait{{Kind: WaitFailed, Label: "Failed", What: "The last turn of " + first + " failed.", Text: "it ran longer than 30 minutes"}},
			},
			"the last turn failed and nobody says why": {
				card:  with(card(p, 0, first), func(c *CardFacts) { c.Run.Failed = &FailedTurn{Role: first} }),
				state: Failed, label: "Failed", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepFailed), note: "The last turn of " + first + " failed.",
				waits: []Wait{{Kind: WaitFailed, Label: "Failed", What: "The last turn of " + first + " failed."}},
			},
			"a turn failed for a role whose work went on": {
				card:  with(card(p, 1, second), func(c *CardFacts) { c.Run.Failed = &FailedTurn{Role: first, Reason: "exit status 1"} }),
				state: Queued, label: "Queued", lane: RoleLane(p.Name, second),
				line: lineOf(p, 1, StepCurrent), note: "No turn of " + second + " is running.",
			},
			"a turn runs again after a failure": {
				card: with(card(p, 0, first), func(c *CardFacts) {
					c.Run.Failed = &FailedTurn{Role: first, Reason: "exit status 1"}
					c.Run.Running = RunningHere
				}),
				state: Working, label: "Working", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepCurrent),
			},
			"the worktree could not be prepared": {
				card:  with(card(p, 0, first), func(c *CardFacts) { c.Run.Preparation = "pnpm install ended with status 1" }),
				state: Failed, label: "Failed", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepFailed), note: "The worktree of the card could not be prepared: pnpm install ended with status 1",
				waits: []Wait{{Kind: WaitFailed, Label: "Failed", What: "The worktree of the card could not be prepared.", Text: "pnpm install ended with status 1"}},
			},
			"a question waits and the turn that asked it failed": {
				card: with(card(p, 0, first), func(c *CardFacts) {
					c.Questions = []Question{question}
					c.Run.Failed = &FailedTurn{Role: first, Reason: "exit status 1"}
				}),
				state: WaitingOnYou, label: "Waiting on you", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepWaiting), note: "1 question waits for your answer.",
				waits: []Wait{asked, {Kind: WaitFailed, Label: "Failed", What: "The last turn of " + first + " failed.", Text: "exit status 1"}},
			},
			"the card could not be read": {
				card:  with(card(p, 0, ""), func(c *CardFacts) { c.Unreadable = "the branch of the card is not in the clone" }),
				state: Failed, label: "Failed", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepFailed), note: "The card could not be read: the branch of the card is not in the clone",
				waits: []Wait{{Kind: WaitFailed, Label: "Failed", What: "The card could not be read.", Text: "the branch of the card is not in the clone"}},
			},
			"the card of a pack this program does not carry": {
				card:  CardFacts{Pack: "gone", Unreadable: `the pack "gone" is not carried`},
				state: Failed, label: "Failed", lane: BacklogLane,
				line: "failed not-reached", note: `The card could not be read: the pack "gone" is not carried`,
				waits: []Wait{{Kind: WaitFailed, Label: "Failed", What: "The card could not be read.", Text: `the pack "gone" is not carried`}},
			},
			"handed on to the second role": {
				card:  card(p, 1, second),
				state: Queued, label: "Queued", lane: RoleLane(p.Name, second),
				line: lineOf(p, 1, StepCurrent), note: "No turn of " + second + " is running.",
			},
			"handed back to the first role": {
				card:  with(card(p, 1, first), func(c *CardFacts) { c.Run.Running = RunningHere }),
				state: Working, label: "Working", lane: RoleLane(p.Name, first),
				line: lineOf(p, 1, StepCurrent), note: first + " has the card again.",
			},
			"handed back to the first role, whose turn failed": {
				card:  with(card(p, 1, first), func(c *CardFacts) { c.Run.Failed = &FailedTurn{Role: first, Reason: "exit status 1"} }),
				state: Failed, label: "Failed", lane: RoleLane(p.Name, first),
				line: lineOf(p, 1, StepFailed), note: first + " has the card again. The last turn of " + first + " failed: exit status 1",
				waits: []Wait{{Kind: WaitFailed, Label: "Failed", What: "The last turn of " + first + " failed.", Text: "exit status 1"}},
			},
			"no role has work and the pack is not run": {
				card:  card(p, 1, ""),
				state: Failed, label: "Failed", lane: RoleLane(p.Name, second),
				line: lineOf(p, 1, StepFailed), note: "No role has work on this card, and " + second + " has not handed it on.",
				waits: []Wait{{Kind: WaitFailed, Label: "Failed", What: "No role has work on this card, and " + second + " has not handed it on."}},
			},
			"the role that runs next is no role of the pack": {
				card:  card(p, 0, "nobody"),
				state: Failed, label: "Failed", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepFailed), note: "No role has work on this card, and " + first + " has not handed it on.",
				waits: []Wait{{Kind: WaitFailed, Label: "Failed", What: "No role has work on this card, and " + first + " has not handed it on."}},
			},
			"every role handed on and the branch moved since": {
				card:  card(p, roles, ""),
				state: Failed, label: "Failed", lane: RoleLane(p.Name, last),
				line: lineOf(p, pull, StepFailed), note: "The last handoff is not the head of the card's branch, so the pack is not fully run.",
				waits: []Wait{{Kind: WaitFailed, Label: "Failed", What: "The last handoff is not the head of the card's branch, so the pack is not fully run."}},
			},
			"every role handed on and the first has the card again": {
				card:  card(p, roles, first),
				state: Queued, label: "Queued", lane: RoleLane(p.Name, first),
				line: lineOf(p, pull, StepCurrent), note: first + " has the card again. No turn of " + first + " is running.",
			},
			"fully run": {
				card:  with(card(p, roles, ""), func(c *CardFacts) { c.FullyRun = true }),
				state: FullyRun, label: "Fully run", lane: DoneLane,
				line: lineOf(p, pull, StepCurrent), note: "The pack is fully run, and its pull request is not open yet.",
			},
			"fully run, and the pull request could not be opened": {
				card: with(card(p, roles, ""), func(c *CardFacts) {
					c.FullyRun = true
					c.PullRequest.NotOpened = "the diff adds .env, a file the recipe copies"
				}),
				state: Failed, label: "Failed", lane: DoneLane,
				line: lineOf(p, pull, StepFailed), note: "The pull request could not be opened: the diff adds .env, a file the recipe copies",
				waits: []Wait{{Kind: WaitFailed, Label: "Failed", What: "The pull request could not be opened.", Text: "the diff adds .env, a file the recipe copies"}},
			},
			"in review, and a check is pending": {
				card: with(card(p, roles, ""), func(c *CardFacts) {
					c.FullyRun = true
					c.PullRequest = PullRequestFacts{State: PullRequestOpen, Number: 12, ApproveBlocked: "A check of GitHub is still running."}
				}),
				state: InReview, label: "In review", lane: DoneLane,
				line: lineOf(p, approve, StepCurrent), note: "A check of GitHub is still running.",
			},
			"in review, waiting for approval": {
				card: with(card(p, roles, ""), func(c *CardFacts) {
					c.FullyRun = true
					c.PullRequest = PullRequestFacts{State: PullRequestOpen, Number: 12}
				}),
				state: InReview, label: "In review", lane: DoneLane,
				line: lineOf(p, approve, StepWaiting), note: "Pull request #12 waits for your approval.",
				waits: []Wait{{Kind: WaitApproval, Label: "Approval", What: "Pull request #12 waits for your approval."}},
			},
			"in review, with a number nobody recorded": {
				card: with(card(p, roles, ""), func(c *CardFacts) {
					c.FullyRun = true
					c.PullRequest.State = PullRequestOpen
				}),
				state: InReview, label: "In review", lane: DoneLane,
				line: lineOf(p, approve, StepWaiting), note: "The pull request waits for your approval.",
				waits: []Wait{{Kind: WaitApproval, Label: "Approval", What: "The pull request waits for your approval."}},
			},
			"in review, and a role has the card again": {
				card: with(card(p, roles, first), func(c *CardFacts) {
					c.PullRequest = PullRequestFacts{State: PullRequestOpen, Number: 12}
					c.Run.Running = RunningHere
				}),
				state: Working, label: "Working", lane: RoleLane(p.Name, first),
				line: lineOf(p, pull, StepCurrent), note: first + " has the card again.",
			},
			"in review, and sent back to the first role": {
				card: with(card(p, 0, first), func(c *CardFacts) {
					c.PullRequest = PullRequestFacts{State: PullRequestOpen, Number: 12}
				}),
				state: Queued, label: "Queued", lane: RoleLane(p.Name, first),
				line: lineOf(p, 0, StepCurrent), note: "No turn of " + first + " is running.",
			},
			"in review, and fully run again to a head the pull request does not show": {
				card: with(card(p, roles, ""), func(c *CardFacts) {
					c.FullyRun = true
					c.PullRequest = PullRequestFacts{State: PullRequestOpen, Number: 12, Outdated: true}
				}),
				state: InReview, label: "In review", lane: DoneLane,
				line: lineOf(p, pull, StepWaiting), note: "Pull request #12 waits to be updated with the card's new commits.",
				waits: []Wait{{Kind: WaitUpdate, Label: "Update", What: "Pull request #12 waits to be updated with the card's new commits."}},
			},
			"in review, fully run again, and its pull request cannot be updated now": {
				card: with(card(p, roles, ""), func(c *CardFacts) {
					c.FullyRun = true
					c.PullRequest = PullRequestFacts{State: PullRequestOpen, Number: 12, Outdated: true, OpenBlocked: "A measurement is running."}
				}),
				state: InReview, label: "In review", lane: DoneLane,
				line: lineOf(p, pull, StepCurrent), note: "Pull request #12 does not show the card's new commits yet. A measurement is running.",
			},
			"the pull request was closed": {
				card: with(card(p, roles, ""), func(c *CardFacts) {
					c.FullyRun = true
					c.PullRequest = PullRequestFacts{State: PullRequestClosed, Number: 12}
				}),
				state: NotMerged, label: "Pull request closed", lane: DoneLane,
				line: lineOf(p, approve, StepNotReached), note: "Pull request #12 was closed without being merged.",
			},
			"merged": {
				card:  with(card(p, roles, ""), func(c *CardFacts) { c.PullRequest = PullRequestFacts{State: PullRequestMerged, Number: 12} }),
				state: Merged, label: "Merged", lane: DoneLane,
				line: lineOf(p, roles+2, StepDone),
			},
		} {
			got := Of(Facts{Card: &tc.card})
			if got.State != tc.state || got.Label != tc.label || got.Lane != tc.lane {
				t.Errorf("%s, %s: state %q, label %q, lane %q, want %q, %q, %q", p.Name, name, got.State, got.Label, got.Lane, tc.state, tc.label, tc.lane)
			}
			if line(got) != tc.line {
				t.Errorf("%s, %s: the line is %q, want %q", p.Name, name, line(got), tc.line)
			}
			if note(got) != tc.note {
				t.Errorf("%s, %s: the step the card is at says %q, want %q", p.Name, name, note(got), tc.note)
			}
			if want := append([]Wait{}, tc.waits...); !reflect.DeepEqual(got.Waits, want) {
				t.Errorf("%s, %s: what waits is %+v, want %+v", p.Name, name, got.Waits, want)
			}
		}
	}
}

// The line has one step per role of the pack, in the pack's order and under
// the pack's names, then the pull request, then the approval.
func TestTheLineHasAStepPerRoleThenThePullRequestThenTheApproval(t *testing.T) {
	for _, p := range packs(t) {
		c := card(p, 0, p.Roles[0])
		steps := Of(Facts{Card: &c}).Steps
		var got, ids []string
		for _, step := range steps {
			got = append(got, string(step.Kind)+" "+step.Label)
			ids = append(ids, step.ID)
		}
		var want []string
		for _, role := range p.Roles {
			want = append(want, "role "+role)
		}
		want = append(want, "pull-request Pull request", "approve Approve")
		if !slices.Equal(got, want) {
			t.Errorf("%s: the steps are %q, want %q", p.Name, got, want)
		}
		slices.Sort(ids)
		if len(slices.Compact(ids)) != len(want) {
			t.Errorf("%s: two steps have one id: %q", p.Name, ids)
		}
	}
}

// A closed task has ended its card, so its closing says where it stands, and
// nothing of it waits on anybody. Only a merge says more than the closing.
func TestAClosedTaskStandsWhereItsClosingSays(t *testing.T) {
	p := packs(t)[0]
	asking := with(card(p, 0, p.Roles[0]), func(c *CardFacts) {
		c.Questions = []Question{{ID: 1, Role: p.Roles[0], Text: "Still there?"}}
	})
	merged := with(card(p, len(p.Roles), ""), func(c *CardFacts) { c.PullRequest.State = PullRequestMerged })
	for name, tc := range map[string]struct {
		facts Facts
		state State
		label string
		lane  Lane
	}{
		"dropped while a question waited": {Facts{Closed: ClosedDropped, Card: &asking}, Dropped, "Dropped", NoLane},
		"done by hand":                    {Facts{Closed: ClosedDone, Card: &asking}, Done, "Done", DoneLane},
		"done by a merge":                 {Facts{Closed: ClosedDone, Card: &merged}, Merged, "Merged", DoneLane},
		"dropped after a merge":           {Facts{Closed: ClosedDropped, Card: &merged}, Dropped, "Dropped", NoLane},
	} {
		got := Of(tc.facts)
		if got.State != tc.state || got.Label != tc.label || got.Lane != tc.lane {
			t.Errorf("%s: state %q, label %q, lane %q, want %q, %q, %q", name, got.State, got.Label, got.Lane, tc.state, tc.label, tc.lane)
		}
		if len(got.Steps) != 0 || len(got.Waits) != 0 || len(got.Enabled()) != 0 {
			t.Errorf("%s: steps %+v, waits %+v, enabled %+v, want none", name, got.Steps, got.Waits, got.Enabled())
		}
	}
}

// cardCase is the facts of a card, and the facts of its end that the core
// reads from the same records, which give the line what it shows of the pull
// request (CardEndFacts.Summary).
type cardCase struct {
	card CardFacts
	end  CardEndFacts
}

// everyCard is the facts of a card in every combination this package tells
// apart, for one pack.
func everyCard(p PackRoles) map[string]cardCase {
	all := map[string]cardCase{}
	nexts := append([]string{"", "nobody"}, p.Roles...)
	for handedOn := 0; handedOn <= len(p.Roles); handedOn++ {
		for _, next := range nexts {
			for _, running := range []Running{NotRunning, RunningHere, RunningElsewhere} {
				for _, pr := range []struct {
					name string
					end  CardEndFacts
				}{
					{"none", CardEndFacts{}},
					{"a copied file", CardEndFacts{Copied: ".env"}},
					{"open", CardEndFacts{Number: 3, Shown: "c1", CardHead: "c1"}},
					{"open and failing", CardEndFacts{Number: 3, Shown: "c1", CardHead: "c1", CommandsFailed: 1}},
					{"open at another head", CardEndFacts{Number: 3, Shown: "c1", CardHead: "c2"}},
					{"open at another head with a copied file", CardEndFacts{Number: 3, Shown: "c1", CardHead: "c2", Copied: ".env"}},
					{"open and updating", CardEndFacts{Number: 3, Shown: "c1", CardHead: "c1", Updating: true}},
					{"open and brought up to date here", CardEndFacts{Number: 3, Shown: "c1", CardHead: "c2", Updating: true, Opening: true}},
					{"closed", CardEndFacts{Number: 3, Shown: "c1", Closed: true}},
					{"merged", CardEndFacts{Number: 3, Shown: "c1", Merged: true}},
				} {
					for bits := range 32 {
						c := card(p, handedOn, next)
						c.Run.Running = running
						if bits&1 != 0 {
							c.Questions = []Question{{ID: 1, Role: p.Roles[0], Text: "Why?"}}
						}
						if bits&2 != 0 {
							c.Run.Failed = &FailedTurn{Role: p.Roles[0], Reason: "exit status 1"}
						}
						if bits&4 != 0 {
							c.Run.Preparation = "install failed"
						}
						if bits&8 != 0 {
							c.Run.Queued = "The cap is reached."
						}
						// A card is fully run only with nothing left to do.
						c.FullyRun = bits&16 != 0 && next == "" && handedOn == len(p.Roles)
						// A role with a question, a failed turn or a failed
						// preparation has its item still, and a queued turn
						// waits to run.
						end := pr.end
						end.Started, end.RecipeConfirmed, end.FullyRun = true, true, c.FullyRun
						end.Busy = next != "" || bits&7 != 0
						end.Running = running != NotRunning || bits&8 != 0
						c.PullRequest = end.Summary()
						name := fmt.Sprintf("%d handed on, next %q, running %q, pull request %s, bits %05b", handedOn, next, running, pr.name, bits)
						all[name] = cardCase{card: c, end: end}
					}
				}
			}
		}
	}
	return all
}

// Whatever is recorded, the line only moves forward: steps that are done,
// then at most one step the card is at, then steps not reached. The status
// and the line say the same thing, and what waits on the person is listed.
func TestWhateverIsRecordedTheLineAndTheStatusAgree(t *testing.T) {
	plain := Of(Facts{})
	for _, p := range packs(t) {
		lanes := map[Lane]bool{}
		for _, lane := range Lanes(card(p, 0, p.Roles[0])) {
			lanes[lane.ID] = true
		}
		for name, cc := range everyCard(p) {
			c := cc.card
			s := Of(Facts{Card: &c})
			fail := func(format string, args ...any) {
				t.Helper()
				t.Errorf("%s, %s: %s\n%+v", p.Name, name, fmt.Sprintf(format, args...), s)
			}
			if s.Label == "" || s.State == Backlog || s.State == Done || s.State == Dropped {
				fail("a started task that is open is %q, called %q", s.State, s.Label)
			}
			if !lanes[s.Lane] {
				fail("the lane %q is no lane of the board", s.Lane)
			}
			if len(s.Steps) != len(p.Roles)+2 {
				fail("the line has %d steps", len(s.Steps))
			}

			// Done steps, then the step the card is at, then the rest.
			at, phase := -1, 0
			for i, step := range s.Steps {
				if step.StateLabel != stepStates[step.State] || step.StateLabel == "" || step.Label == "" || step.Controls == nil {
					fail("the step %d is not whole: %+v", i, step)
				}
				switch step.State {
				case StepDone:
					if phase != 0 {
						fail("the step %d is done after a step that is not", i)
					}
				case StepCurrent, StepWaiting, StepFailed:
					if phase != 0 {
						fail("the step %d is a second step the card is at", i)
					}
					at, phase = i, 1
				case StepNotReached:
					phase = 2
				default:
					fail("the step %d has the state %q", i, step.State)
				}
				if (step.State == StepWaiting || step.State == StepFailed) && step.Note == "" {
					fail("the step %d is %s and does not say why", i, step.State)
				}
				// Only the step the card is at can hold an enabled control.
				for _, control := range step.Controls {
					if control.Enabled && (step.State == StepDone || step.State == StepNotReached) {
						fail("%s is enabled on the step %d, which is %s", control.Action, i, step.State)
					}
				}
			}

			// A control of the pull request on the line is the one the
			// status of the pull request has, as it is once GitHub says
			// nothing holds it back: the line never offers what the core
			// refuses, nor holds back what it does.
			asked := cc.end
			asked.Asked, asked.Head = true, asked.Shown
			of := OfPullRequest(asked)
			approves := 0
			for i, step := range s.Steps {
				for _, control := range step.Controls {
					want, ok := of.Control(control.Action)
					if !ok {
						continue
					}
					if control.Action == Approve {
						approves++
					}
					if control.Enabled != want.Enabled {
						fail("%s is enabled %v on the step %d, and %v for the pull request: %q", control.Action, control.Enabled, i, want.Enabled, want.Reason)
					}
				}
			}
			if approves != 1 {
				fail("the line holds Approve %d times", approves)
			}

			mark := StepState("")
			if at >= 0 {
				mark = s.Steps[at].State
			}
			kinds := map[WaitKind]int{}
			for _, wait := range s.Waits {
				kinds[wait.Kind]++
				if wait.Label == "" || wait.What == "" || (wait.Kind == WaitQuestion) != (wait.Question != 0) {
					fail("a wait is not whole: %+v", wait)
				}
			}
			if s.Waits == nil {
				fail("what waits is null")
			}
			// What the state says, the step the card is at says too.
			want := map[State][]StepState{
				Queued: {StepCurrent}, Working: {StepCurrent}, FullyRun: {StepCurrent}, InReview: {StepCurrent, StepWaiting},
				WaitingOnYou: {StepWaiting}, Failed: {StepFailed}, NotMerged: {""}, Merged: {""},
			}[s.State]
			if !slices.Contains(want, mark) {
				fail("the state is %q and the step the card is at is %q", s.State, mark)
			}
			switch {
			case (s.State == WaitingOnYou) != (kinds[WaitQuestion] > 0):
				fail("the state is %q with %d questions listed", s.State, kinds[WaitQuestion])
			case s.State == Failed && kinds[WaitFailed] != 1:
				fail("a failed card lists %d failures", kinds[WaitFailed])
			case (mark == StepWaiting && s.State == InReview) != (kinds[WaitApproval]+kinds[WaitUpdate] == 1):
				fail("the step is %q and %d approvals and %d updates are listed", mark, kinds[WaitApproval], kinds[WaitUpdate])
			case (s.Lane == DoneLane) != slices.Contains([]State{FullyRun, InReview, NotMerged, Merged}, s.State) && !(s.State == Failed && c.FullyRun):
				fail("the state is %q in the lane %q", s.State, s.Lane)
			}
			// A turn that runs is never shown as queued or failed.
			if c.Run.Running != NotRunning && (s.State == Queued || s.State == Failed) {
				fail("a turn runs and the state is %q", s.State)
			}

			// The card changes no control of the task.
			var controls, plainControls []Action
			for _, control := range s.Controls {
				controls = append(controls, control.Action)
				if control.Label == "" || control.Enabled == (control.Reason != "") {
					fail("the control %+v is neither enabled nor explained", control)
				}
			}
			for _, control := range plain.Controls {
				plainControls = append(plainControls, control.Action)
			}
			if !slices.Equal(controls, plainControls) {
				fail("the controls are %v, want those of every task, %v", controls, plainControls)
			}
		}
	}
}

// The window loops over the steps and over what waits, so neither is ever
// null, whatever the task.
func TestTheStepsAndTheWaitsAreNeverWrittenAsNull(t *testing.T) {
	p := packs(t)[0]
	started := card(p, 0, p.Roles[0])
	for name, facts := range map[string]Facts{
		"not started": {}, "done": {Closed: ClosedDone}, "dropped": {Closed: ClosedDropped},
		"started": {Card: &started}, "started and dropped": {Closed: ClosedDropped, Card: &started},
	} {
		text, err := json.Marshal(Of(facts))
		if err != nil {
			t.Fatal(err)
		}
		var read struct {
			Steps []struct {
				Controls any `json:"controls"`
			} `json:"steps"`
			Waits any `json:"waits"`
		}
		if err := json.Unmarshal(text, &read); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(text), "null") || read.Steps == nil || read.Waits == nil {
			t.Errorf("%s is written as %s", name, text)
		}
	}
	text, _ := json.Marshal(Of(Facts{Card: &started}).Steps[0])
	if want := `{"id":"role/` + p.Roles[0] + `","kind":"role","label":"` + p.Roles[0] + `","state":"current","stateLabel":"Current","note":"No turn of ` + p.Roles[0] + ` is running.","controls":[` +
		`{"action":"start","label":"Start","enabled":false,"reason":"This task was started with the ` + started.Pack + ` pack."},` +
		`{"action":"answer","label":"Answer","enabled":false,"reason":"No role of this task waits for an answer."},` +
		`{"action":"retry","label":"Retry","enabled":false,"reason":"No step of this task failed."}]}`; string(text) != want {
		t.Errorf("a step is written as\n%s\nwant\n%s", text, want)
	}
}

// A role can hand the card on past the role after it. The card is then at
// the step of the role that has it, in that role's lane, and the steps it
// went past are behind it, so the line and the lane never disagree.
func TestACardHandedOnPastARoleIsAtTheStepOfTheRoleThatHasIt(t *testing.T) {
	for _, p := range packs(t) {
		if len(p.Roles) < 3 {
			continue
		}
		first, third := p.Roles[0], p.Roles[2]
		// The first role handed on, straight to the third.
		got := Of(Facts{Card: ptr(card(p, 1, third))})
		if want := RoleLane(p.Name, third); got.Lane != want {
			t.Errorf("%s: the lane is %q, want %q", p.Name, got.Lane, want)
		}
		if want := lineOf(p, 2, StepCurrent); line(got) != want {
			t.Errorf("%s: the line is %q, want %q", p.Name, line(got), want)
		}
		if want := "No turn of " + third + " is running."; got.Steps[2].Note != want || got.Steps[1].Note != "" {
			t.Errorf("%s: the steps say %q and %q, want the third to say %q", p.Name, got.Steps[1].Note, got.Steps[2].Note, want)
		}
		// Handed back to the first role, the card is at the furthest step.
		back := Of(Facts{Card: ptr(with(card(p, 1, first), func(c *CardFacts) { c.Roles[2].HandedOn = true }))})
		if want := lineOf(p, 3, StepCurrent); line(back) != want || back.Lane != RoleLane(p.Name, first) {
			t.Errorf("%s: handed back the line is %q in %q, want %q in the lane of %s", p.Name, line(back), back.Lane, want, first)
		}
	}
}

func ptr[T any](v T) *T { return &v }
