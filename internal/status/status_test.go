package status

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// ready is what starting a task with the default pack needs, all there.
var ready = StartFacts{Pack: "two-pack", PackCarried: true, Surveyed: true, DefaultBranchKnown: true, RecipeConfirmed: true}

// The cards of a started two-pack task: one its first role works on, one
// whose last turn failed, one whose worktree could not be prepared, one a
// role asks a question on, and one whose failed turn runs again elsewhere.
var (
	working   = CardFacts{Pack: "two-pack", Roles: []RoleFacts{{Name: "coder"}, {Name: "cleaner"}}, Next: "coder"}
	failing   = withRun(working, RunFacts{Failed: &FailedTurn{Role: "coder", Reason: "The agent exited with code 1."}})
	unready   = withRun(working, RunFacts{Preparation: "1 of the 1 installs of the recipe did not pass."})
	asking    = CardFacts{Pack: "two-pack", Roles: working.Roles, Next: "coder", Questions: []Question{{ID: 3, Role: "coder", Text: "How many?"}}}
	rerunning = withRun(working, RunFacts{Running: RunningElsewhere, Failed: failing.Run.Failed})
)

func withRun(c CardFacts, run RunFacts) CardFacts {
	c.Run = run
	return c
}

// every is the facts of every kind of task there is.
var every = map[string]Facts{
	"open":             {Closed: NotClosed},
	"ready to start":   {Start: ready},
	"started":          {Start: ready, Card: &working},
	"started, failed":  {Card: &failing},
	"started, unready": {Card: &unready},
	"started, asking":  {Card: &asking},
	"done":             {Closed: ClosedDone},
	"dropped":          {Closed: ClosedDropped},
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
	want := []Action{Start, Answer, Retry, MarkDone, Drop}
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
	for _, lane := range Lanes(working) {
		if lane.Label == "" {
			t.Errorf("the lane %q has no label", lane.ID)
		}
		lanes = append(lanes, lane.ID)
	}
	if want := []Lane{BacklogLane, RoleLane("two-pack", "coder"), RoleLane("two-pack", "cleaner"), DoneLane}; !slices.Equal(lanes, want) {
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

func TestTheToolsAreSetUpOnlyWhereThereIsAPythonAndOnlyWhenSomethingIsMissing(t *testing.T) {
	const (
		noPython  = "Python 3.11 or later was not found (python3 is Python 3.7.13)"
		nothing   = "The tools are set up, and nothing is missing."
		settingUp = "A setup of the tools is running. One runs at a time."
		measuring = "A measurement is running, and the tools are not changed under it. One setup or measurement runs at a time."
		elsewhere = "A setup of the tools or a measurement is running in another alamino program. One runs at a time."
		none      = "No setup of the tools is running."
		notHere   = "A setup of the tools or a measurement runs in another alamino program, and only that program can stop it."
	)
	ready := ToolsFacts{PythonFound: true, Environment: true, Tools: true}
	missing := []string{
		"The Python environment of the tools is not made with the packages they need.",
		"The tools are not written out as this program carries them.",
	}
	for name, tc := range map[string]struct {
		facts       ToolsFacts
		state       ToolsState
		label       string
		missing     []string
		setup, stop string
	}{
		"nothing and no Python": {ToolsFacts{PythonProblem: noPython, MissingGrammars: []string{"go"}}, ToolsNoPython, "No Python", []string{
			noPython + ": install it, then set up the tools.",
			"The Python environment of the tools is not made with the packages they need.",
			"The tools are not written out as this program carries them.",
			"The grammars of go are not fetched.",
		}, noPython + ": install it first.", none},
		"nothing, with a Python": {ToolsFacts{PythonFound: true, MissingGrammars: []string{"python", "go"}}, ToolsIncomplete, "Not set up", []string{
			"The Python environment of the tools is not made with the packages they need.",
			"The tools are not written out as this program carries them.",
			"The grammars of python, go are not fetched.",
		}, "", none},
		"tools of another program": {ToolsFacts{PythonFound: true, Environment: true}, ToolsIncomplete, "Not set up", []string{
			"The tools are not written out as this program carries them.",
		}, "", none},
		"everything": {ready, ToolsReady, "Set up", []string{}, nothing, none},
		// What is there is said before what is running, which ends on its own.
		"everything, while a measurement runs here": {
			ToolsFacts{PythonFound: true, Environment: true, Tools: true, Use: MeasuringHere}, ToolsReady, "Set up", []string{}, nothing, none,
		},
		"everything, while another program runs one": {
			ToolsFacts{PythonFound: true, Environment: true, Tools: true, Use: ToolsUsedElsewhere}, ToolsReady, "Set up", []string{}, nothing, notHere,
		},
		"something missing, while this program sets up": {
			ToolsFacts{PythonFound: true, Use: SettingUpHere}, ToolsIncomplete, "Not set up", missing, settingUp, "",
		},
		"something missing, while this program measures": {
			ToolsFacts{PythonFound: true, Use: MeasuringHere}, ToolsIncomplete, "Not set up", missing, measuring, none,
		},
		"something missing, while another program runs one": {
			ToolsFacts{PythonFound: true, Use: ToolsUsedElsewhere}, ToolsIncomplete, "Not set up", missing, elsewhere, notHere,
		},
	} {
		got := OfTools(tc.facts)
		if got.State != tc.state || got.Label != tc.label || !slices.Equal(got.Missing, tc.missing) || got.Use != tc.facts.Use {
			t.Errorf("%s: %+v, want %q called %q missing %q", name, got, tc.state, tc.label, tc.missing)
		}
		// The same controls in the same order every time, so a screen that
		// draws them never moves one.
		var actions []Action
		for _, c := range got.Controls {
			actions = append(actions, c.Action)
		}
		if !slices.Equal(actions, []Action{SetUpTools, StopSetup}) {
			t.Fatalf("%s: the controls are %+v, want setup then stop", name, got.Controls)
		}
		for action, reason := range map[Action]string{SetUpTools: tc.setup, StopSetup: tc.stop} {
			c, known := got.Control(action)
			if !known || c.Label == "" || c.Reason != reason || c.Enabled != (reason == "") {
				t.Errorf("%s: %s is %+v, want enabled=%v because %q", name, action, c, reason == "", reason)
			}
		}
	}
	if text, err := json.Marshal(OfTools(ready)); err != nil || string(text) !=
		`{"state":"ready","label":"Set up","missing":[],"use":"","controls":[{"action":"setup","label":"Set up the tools","enabled":false,"reason":"The tools are set up, and nothing is missing."},`+
			`{"action":"stop-setup","label":"Stop the setup","enabled":false,"reason":"No setup of the tools is running."}]}` {
		t.Errorf("a status of the tools is written as %s (err %v)", text, err)
	}
}

func TestAProjectIsMeasuredOnlyWithItsToolsAndItsConfirmedRecipe(t *testing.T) {
	const (
		running   = "A measurement of this project is running. One setup or measurement runs at a time."
		other     = "A measurement of blog is running. One setup or measurement runs at a time."
		settingUp = "A setup of the tools is running. One setup or measurement runs at a time."
		elsewhere = "A setup of the tools or a measurement is running in another alamino program. One runs at a time."
		none      = "No measurement of this project is running."
		notHere   = "A setup of the tools or a measurement runs in another alamino program, and only that program can stop it."
		noTools   = "The quality tools are not set up: set them up first."
	)
	ready := MeasurementFacts{Project: "shop", ToolsReady: true, RecipeConfirmed: true, Surveyed: true, Measurable: true}
	with := func(use ToolsUse, measured string) MeasurementFacts {
		f := ready
		f.Use, f.Measured = use, measured
		return f
	}
	for name, tc := range map[string]struct {
		facts         MeasurementFacts
		measure, stop string
		measured      string
	}{
		"everything":         {ready, "", none, ""},
		"no tools":           {MeasurementFacts{Project: "shop", RecipeConfirmed: true, Surveyed: true, Measurable: true}, noTools, none, ""},
		"not read":           {MeasurementFacts{Project: "shop", ToolsReady: true, RecipeConfirmed: true}, "The structure of this project was not read: refresh the project first.", none, ""},
		"nothing to measure": {MeasurementFacts{Project: "shop", ToolsReady: true, RecipeConfirmed: true, Surveyed: true}, "No part of this project is written in a language the quality tools read.", none, ""},
		"not confirmed": {MeasurementFacts{Project: "shop", ToolsReady: true, Surveyed: true, Measurable: true},
			"The recipe of this project is not confirmed. A measurement runs its commands first, so you read them and confirm them.", none, ""},
		"while this program measures it":       {with(MeasuringHere, "shop"), running, "", "shop"},
		"while this program measures another":  {with(MeasuringHere, "blog"), other, none, "blog"},
		"while this program sets the tools up": {with(SettingUpHere, ""), settingUp, none, ""},
		"while another program runs one":       {with(ToolsUsedElsewhere, ""), elsewhere, notHere, ""},
		// What is missing is said before what is running, which ends on its
		// own, unless what runs is what makes it.
		"no tools, while another program runs one": {
			MeasurementFacts{Project: "shop", Use: ToolsUsedElsewhere, RecipeConfirmed: true, Surveyed: true, Measurable: true}, noTools, notHere, "",
		},
		"no tools, while this program sets them up": {
			MeasurementFacts{Project: "shop", Use: SettingUpHere, RecipeConfirmed: true, Surveyed: true, Measurable: true},
			"The quality tools are being set up. A measurement can start once the setup ends.", none, "",
		},
		// A project measured here is named only while it is measured.
		"a name left with nothing running": {with(ToolsIdle, "blog"), "", none, ""},
	} {
		got := OfMeasurement(tc.facts)
		if got.Use != tc.facts.Use || got.Measured != tc.measured {
			t.Errorf("%s: %+v, want the use %q measuring %q", name, got, tc.facts.Use, tc.measured)
		}
		var actions []Action
		for _, c := range got.Controls {
			actions = append(actions, c.Action)
		}
		if !slices.Equal(actions, []Action{Measure, StopMeasurement}) {
			t.Fatalf("%s: the controls are %+v, want measure then stop", name, got.Controls)
		}
		for action, reason := range map[Action]string{Measure: tc.measure, StopMeasurement: tc.stop} {
			c, known := got.Control(action)
			if !known || c.Label == "" || c.Reason != reason || c.Enabled != (reason == "") {
				t.Errorf("%s: %s is %+v, want enabled=%v because %q", name, action, c, reason == "", reason)
			}
		}
	}
	if text, err := json.Marshal(OfMeasurement(ready)); err != nil || string(text) !=
		`{"use":"","measured":"","controls":[{"action":"measure","label":"Measure","enabled":true,"reason":""},`+
			`{"action":"stop-measurement","label":"Stop the measurement","enabled":false,"reason":"No measurement of this project is running."}]}` {
		t.Errorf("a measurement status is written as %s (err %v)", text, err)
	}
}

func TestATaskStartsOnceWithWhatAStartNeeds(t *testing.T) {
	if c, _ := Of(Facts{Start: ready}).Control(Start); !c.Enabled {
		t.Errorf("a task with everything a start needs cannot start: %s", c.Reason)
	}
	for name, tc := range map[string]struct {
		facts  Facts
		reason string
	}{
		"not surveyed":     {Facts{Start: StartFacts{Pack: "two-pack", PackCarried: true, DefaultBranchKnown: true, RecipeConfirmed: true}}, "structure of this project was not read"},
		"no default":       {Facts{Start: StartFacts{Pack: "two-pack", PackCarried: true, Surveyed: true, RecipeConfirmed: true}}, "default branch"},
		"not confirmed":    {Facts{Start: StartFacts{Pack: "two-pack", PackCarried: true, Surveyed: true, DefaultBranchKnown: true}}, StartWithoutRecipe},
		"a pack not there": {Facts{Start: StartFacts{Pack: "nine-pack", Surveyed: true, DefaultBranchKnown: true, RecipeConfirmed: true}}, `"nine-pack"`},
		"unreadable":       {Facts{Start: StartFacts{Pack: "two-pack", PackCarried: true, DefaultBranchKnown: true, Unreadable: "The recipe cannot be read."}}, "The recipe cannot be read."},
		"started":          {Facts{Start: ready, Card: &working}, "started with the two-pack pack"},
		"closed":           {Facts{Closed: ClosedDone, Start: ready}, "already done"},
	} {
		c, _ := Of(tc.facts).Control(Start)
		if c.Enabled || !strings.Contains(c.Reason, tc.reason) {
			t.Errorf("%s: Start is %+v, want it disabled because of %q", name, c, tc.reason)
		}
	}
}

func TestAStartedTaskIsAnsweredAndRetriedOnlyWhenItWaitsForIt(t *testing.T) {
	enabled := func(f Facts, action Action) bool {
		c, _ := Of(f).Control(action)
		return c.Enabled
	}
	for name, tc := range map[string]struct {
		facts         Facts
		answer, retry bool
	}{
		"not started":          {Facts{Start: ready}, false, false},
		"working":              {Facts{Card: &working}, false, false},
		"asking":               {Facts{Card: &asking}, true, false},
		"a turn failed":        {Facts{Card: &failing}, false, true},
		"not prepared":         {Facts{Card: &unready}, false, true},
		"running again":        {Facts{Card: &rerunning}, false, false},
		"failed, passed":       {Facts{Card: ptr(withRun(working, RunFacts{Failed: &FailedTurn{Role: "cleaner", Reason: "old"}}))}, false, false},
		"resumed to the bound": {Facts{Card: ptr(withRun(working, RunFacts{Resumes: &Resumes{Role: "coder", Count: 5, Bound: 5}}))}, false, true},
		"resumed below it":     {Facts{Card: ptr(withRun(working, RunFacts{Resumes: &Resumes{Role: "coder", Count: 4, Bound: 5}}))}, false, false},
	} {
		if got := enabled(tc.facts, Answer); got != tc.answer {
			t.Errorf("%s: Answer is enabled=%v, want %v", name, got, tc.answer)
		}
		if got := enabled(tc.facts, Retry); got != tc.retry {
			t.Errorf("%s: Retry is enabled=%v, want %v", name, got, tc.retry)
		}
	}
}

// The status, not the program that runs the cards, says that a role resumed
// on its own as often as the bound allows failed, and why.
func TestARoleResumedAsOftenAsTheBoundAllowsFailed(t *testing.T) {
	for _, tc := range []struct {
		count  int
		failed bool
	}{{0, false}, {4, false}, {5, true}, {6, true}} {
		run := RunFacts{Resumes: &Resumes{Role: "coder", Count: tc.count, Bound: 5}}
		failure := run.Failure()
		if (failure != nil) != tc.failed {
			t.Errorf("%d resumes of 5: the failure is %+v, want failed=%v", tc.count, failure, tc.failed)
			continue
		}
		if failure == nil {
			continue
		}
		want := fmt.Sprintf("The coder role was resumed %d times in a row on its item and did not hand it off, complete it or ask a question.", tc.count)
		if failure.Role != "coder" || failure.Reason != want {
			t.Errorf("the failure is %+v, want the coder with %q", failure, want)
		}
		st := Of(Facts{Card: ptr(withRun(working, run))})
		if st.State != Failed || len(st.Waits) != 1 || st.Waits[0].Kind != WaitFailed || st.Waits[0].Text != want {
			t.Errorf("the status of the card is %+v, want it failed with %q", st, want)
		}
	}
	if (RunFacts{}).Failure() != nil {
		t.Error("a card nothing is recorded of failed")
	}
}

// A started task is dropped when nothing of its card holds it open, and is
// done only by the merge of its pull request. Of the reasons, the first that
// holds is given: a turn that runs, then the pull request.
func TestAStartedTaskIsDroppedWhenNothingHoldsItAndDoneOnlyByAMerge(t *testing.T) {
	const running, byMerge = "A turn of this task is running", "A started task is done when its pull request is merged"
	const queued = "A turn of this task waits for a slot"
	const unreadable = "What is recorded of the card of this task cannot be read"
	broken := working
	broken.Unreadable = "read the handoffs of card 1: disk I/O error"
	const opening = "The pull request of this card is being opened"
	opened := working
	opened.FullyRun = true
	opened.PullRequest.Opening = true
	for name, tc := range map[string]struct {
		card       CardFacts
		done, drop string
	}{
		"waiting":   {working, byMerge, ""},
		"failed":    {failing, byMerge, ""},
		"asking":    {asking, byMerge, ""},
		"unready":   {unready, byMerge, ""},
		"running":   {withRun(working, RunFacts{Running: RunningHere}), running, running},
		"elsewhere": {rerunning, running, running},
		"queued":    {withRun(working, RunFacts{Queued: "2 turns are running, and 2 run at a time."}), queued, queued},
		// Whether a turn runs or its pull request is open is not known.
		"unreadable": {broken, unreadable, unreadable},
		// This program opens its pull request, which a drop would end under it.
		"opening": {opened, opening, opening},
		// A turn left going on by a program that stopped runs nowhere, and
		// the drop ends it.
		"left by a stopped program": {withRun(working, RunFacts{}), byMerge, ""},
	} {
		s := Of(Facts{Card: &tc.card})
		for action, want := range map[Action]string{MarkDone: tc.done, Drop: tc.drop} {
			c, _ := s.Control(action)
			switch {
			case want == "" && !c.Enabled:
				t.Errorf("%s: %s is %+v, want it enabled", name, action, c)
			case want != "" && (c.Enabled || !strings.Contains(c.Reason, want)):
				t.Errorf("%s: %s is %+v, want it refused with %q", name, action, c, want)
			}
		}
	}
}

// The step a card is at holds the controls of the task that act on the
// card, as the task says them, so the window draws them at the step.
func TestTheStepACardIsAtHoldsItsStartAnswerAndRetry(t *testing.T) {
	for name, card := range map[string]CardFacts{"working": working, "failed": failing, "unready": unready, "asking": asking} {
		s := Of(Facts{Card: &card})
		var want []Control
		for _, action := range []Action{Start, Answer, Retry} {
			c, _ := s.Control(action)
			want = append(want, c)
		}
		for _, step := range s.Steps {
			switch {
			case step.Kind == ApproveStep:
				// The approve step holds Approve, whatever the card does.
			case step.State == StepNotReached || step.State == StepDone:
				if len(step.Controls) != 0 {
					t.Errorf("%s: the step %s, %s, holds %+v", name, step.ID, step.State, step.Controls)
				}
			case !slices.Equal(step.Controls, want):
				t.Errorf("%s: the step %s holds %+v, want %+v", name, step.ID, step.Controls, want)
			}
		}
	}
}
