package status

import (
	"encoding/json"
	"slices"
	"testing"
)

// every is the facts of every kind of task there is.
var every = map[string]Facts{
	"open":    {Closed: NotClosed},
	"done":    {Closed: ClosedDone},
	"dropped": {Closed: ClosedDropped},
}

func TestAnOpenTaskIsInTheBacklogAndCanBeClosedEitherWay(t *testing.T) {
	got := Of(Facts{})
	if got.State != Backlog || got.Label != "Backlog" || got.Lane != BacklogLane {
		t.Errorf("an open task is %+v, want the backlog", got)
	}
	for _, action := range []Action{MarkDone, Drop} {
		if c, known := got.Control(action); !known || !c.Enabled || c.Reason != "" {
			t.Errorf("%s on an open task is %+v, want it enabled with no reason", action, c)
		}
	}
}

func TestAClosedTaskHasNoEnabledControlAndSaysWhy(t *testing.T) {
	for _, tc := range []struct {
		closed Closing
		state  State
		label  string
		lane   Lane
		reason string
	}{
		{ClosedDone, Done, "Done", DoneLane, "This task is already done."},
		{ClosedDropped, Dropped, "Dropped", NoLane, "This task was dropped."},
	} {
		got := Of(Facts{Closed: tc.closed})
		if got.State != tc.state || got.Label != tc.label || got.Lane != tc.lane {
			t.Errorf("closed as %q: %+v, want state %q, label %q, lane %q", tc.closed, got, tc.state, tc.label, tc.lane)
		}
		if enabled := got.Enabled(); len(enabled) != 0 {
			t.Errorf("closed as %q: %v can still be used", tc.closed, enabled)
		}
		for _, c := range got.Controls {
			if c.Reason != tc.reason {
				t.Errorf("closed as %q: %s is disabled because %q, want %q", tc.closed, c.Action, c.Reason, tc.reason)
			}
		}
	}
}

// A screen draws the controls it is given, so the list must be the same for
// every task: a control that came and went would move the others.
func TestEveryStatusListsEveryControlInTheSameOrder(t *testing.T) {
	want := []Action{MarkDone, Drop}
	for name, facts := range every {
		var got []Action
		for _, c := range Of(facts).Controls {
			got = append(got, c.Action)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: the controls are %v, want %v", name, got, want)
		}
	}
}

func TestAControlIsEnabledOrSaysWhyItIsNot(t *testing.T) {
	for name, facts := range every {
		for _, c := range Of(facts).Controls {
			if c.Label == "" {
				t.Errorf("%s: %s has no label", name, c.Action)
			}
			if c.Enabled == (c.Reason != "") {
				t.Errorf("%s: %s is enabled=%v with the reason %q", name, c.Action, c.Enabled, c.Reason)
			}
		}
	}
}

func TestATaskOnTheBoardIsInALaneTheBoardHas(t *testing.T) {
	var lanes []Lane
	for _, lane := range Lanes() {
		if lane.Label == "" {
			t.Errorf("the lane %q has no label", lane.ID)
		}
		lanes = append(lanes, lane.ID)
	}
	if want := []Lane{BacklogLane, DoneLane}; !slices.Equal(lanes, want) {
		t.Errorf("the lanes are %v, want %v", lanes, want)
	}
	for name, facts := range every {
		if lane := Of(facts).Lane; lane != NoLane && !slices.Contains(lanes, lane) {
			t.Errorf("%s: the lane %q is not a lane of the board", name, lane)
		}
	}
}

func TestAnActionNobodyKnowsHasNoControl(t *testing.T) {
	if c, known := Of(Facts{}).Control("approve"); known {
		t.Errorf("an unknown action has the control %+v", c)
	}
}

// The window reads a status as JSON, and a list it can loop over must never
// arrive as null.
func TestAStatusIsWrittenWithListsThatAreNeverNull(t *testing.T) {
	for name, facts := range every {
		text, err := json.Marshal(Of(facts))
		if err != nil {
			t.Fatal(err)
		}
		var read map[string]any
		if err := json.Unmarshal(text, &read); err != nil {
			t.Fatal(err)
		}
		if _, isList := read["controls"].([]any); !isList {
			t.Errorf("%s: controls is written as %v", name, read["controls"])
		}
	}
	if text, _ := json.Marshal(Of(Facts{Closed: ClosedDone}).Enabled()); string(text) != "[]" {
		t.Errorf("no enabled control is written as %s, want []", text)
	}
}

func TestAnItemOfAPlanBecomesATaskOnceAtATime(t *testing.T) {
	for name, tc := range map[string]struct {
		facts   PlanItemFacts
		enabled bool
		reason  string
	}{
		"an item nobody touched":     {PlanItemFacts{}, true, ""},
		"an item with an open task":  {PlanItemFacts{OpenTask: 12}, false, "Task 12 was made from this item and is still open."},
		"an item that left its file": {PlanItemFacts{Gone: true}, false, "This item is no longer in the plan file."},
		"gone, and its task open":    {PlanItemFacts{Gone: true, OpenTask: 12}, false, "This item is no longer in the plan file."},
	} {
		controls := OfPlanItem(tc.facts)
		if len(controls) != 1 || controls[0].Action != AddToBacklog || controls[0].Label != "Add to backlog" {
			t.Fatalf("%s: the controls are %+v, want the one that adds to the backlog", name, controls)
		}
		if got := controls[0]; got.Enabled != tc.enabled || got.Reason != tc.reason {
			t.Errorf("%s: enabled=%v because %q, want enabled=%v because %q", name, got.Enabled, got.Reason, tc.enabled, tc.reason)
		}
	}
}

func TestARecipeIsCheckedOnlyAsAPersonConfirmedIt(t *testing.T) {
	const (
		unconfirmed = "This recipe is not confirmed. A shell runs its commands, so you read them and confirm them first."
		confirmed   = "This recipe is confirmed as it is."
		empty       = "This recipe has no command to run and no file to copy."
		running     = "A check of this recipe is running. One check runs at a time."
		elsewhere   = "A check of this recipe is running in another alamino program. One check runs at a time."
		none        = "No check of this recipe is running."
		notHere     = "The check of this recipe runs in another alamino program, and only that program can stop it."
	)
	for name, tc := range map[string]struct {
		facts                RecipeFacts
		state                RecipeState
		label                string
		confirm, check, stop string
	}{
		"a recipe nobody confirmed":        {RecipeFacts{}, RecipeUnconfirmed, "Not confirmed", "", unconfirmed, none},
		"an empty recipe nobody confirmed": {RecipeFacts{Empty: true}, RecipeUnconfirmed, "Not confirmed", "", unconfirmed, none},
		"a confirmed recipe":               {RecipeFacts{Confirmed: true}, RecipeConfirmed, "Confirmed", confirmed, "", none},
		"a confirmed recipe with nothing":  {RecipeFacts{Confirmed: true, Empty: true}, RecipeConfirmed, "Confirmed", confirmed, empty, none},
		"a recipe this program checks": {
			RecipeFacts{Confirmed: true, Checking: CheckingHere}, RecipeConfirmed, "Confirmed", confirmed, running, "",
		},
		"a recipe another program checks": {
			RecipeFacts{Confirmed: true, Checking: CheckingElsewhere}, RecipeConfirmed, "Confirmed", confirmed, elsewhere, notHere,
		},
		// A recipe changed while it is checked asks for the confirmation
		// again, and the check that runs is still the one to wait for.
		"a recipe changed while this program checks it": {
			RecipeFacts{Checking: CheckingHere}, RecipeUnconfirmed, "Not confirmed", "", running, "",
		},
		"a recipe changed while another program checks it": {
			RecipeFacts{Checking: CheckingElsewhere}, RecipeUnconfirmed, "Not confirmed", "", elsewhere, notHere,
		},
	} {
		got := OfRecipe(tc.facts)
		if got.State != tc.state || got.Label != tc.label || got.Checking != tc.facts.Checking {
			t.Errorf("%s: %+v, want the state %q called %q, checking %q", name, got, tc.state, tc.label, tc.facts.Checking)
		}
		// The same controls in the same order for every recipe, so a screen
		// that draws them never moves one.
		var actions []Action
		for _, c := range got.Controls {
			actions = append(actions, c.Action)
		}
		if !slices.Equal(actions, []Action{ConfirmRecipe, CheckRecipe, StopCheck}) {
			t.Fatalf("%s: the controls are %+v, want confirm, check then stop", name, got.Controls)
		}
		for action, reason := range map[Action]string{ConfirmRecipe: tc.confirm, CheckRecipe: tc.check, StopCheck: tc.stop} {
			c, known := got.Control(action)
			if !known || c.Label == "" || c.Reason != reason || c.Enabled != (reason == "") {
				t.Errorf("%s: %s is %+v, want enabled=%v because %q", name, action, c, reason == "", reason)
			}
		}
		if _, known := got.Control(MarkDone); known {
			t.Errorf("%s: a recipe has a control that closes a task", name)
		}
	}
	if text, err := json.Marshal(OfRecipe(RecipeFacts{})); err != nil || string(text) !=
		`{"state":"unconfirmed","label":"Not confirmed","checking":"","controls":[{"action":"confirm","label":"Confirm","enabled":true,"reason":""},`+
			`{"action":"check","label":"Check","enabled":false,"reason":"This recipe is not confirmed. A shell runs its commands, so you read them and confirm them first."},`+
			`{"action":"stop","label":"Stop the check","enabled":false,"reason":"No check of this recipe is running."}]}` {
		t.Errorf("a status is written as %s (err %v)", text, err)
	}
}
