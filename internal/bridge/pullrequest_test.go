package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

// startedShop registers the shop with a recipe of the commands given,
// confirmed with the command, has the fake gh answer for it from the
// repository that stands in for it on GitHub, adds a task and starts it in
// the window. It returns the service, its core, and the fake.
func startedShop(t *testing.T, install string, told func(OpenStep)) (*Service, *core.Core, *fakegh.Fake) {
	t.Helper()
	service, c, fake, _ := startedShopOn(t, install, told)
	return service, c, fake
}

// startedShopOn is startedShop that returns the repository that stands in
// for the shop on GitHub too.
func startedShopOn(t *testing.T, install string, told func(OpenStep)) (*Service, *core.Core, *fakegh.Fake, *gittest.Repo) {
	t.Helper()
	origin := confirmedShop(t, install, printsTheSecret(), marked)
	fake := fakegh.Install(t, "github.com", "acme/shop")
	fake.Over(origin.Dir)
	command(t, "task", "add", "--project", "shop", "Keep the total")
	c := openCore(t)
	service := New(Options{Core: c, Opening: told})
	if _, err := service.StartTask(context.Background(), 1, ""); err != nil {
		t.Fatalf("StartTask: %v", err)
	}
	return service, c, fake, origin
}

// roleIdentity is who makes a commit of a role.
var roleIdentity = []string{"-c", "user.name=Role", "-c", "user.email=role@example.invalid"}

// downThePack takes the card of a task down the two-pack through the
// handoff engine, as its roles do with their helper commands: each role
// commits a change and hands it on through the audit gate, and the last
// one hands back to the first, which is the terminal broadcast.
func downThePack(t *testing.T, c *core.Core, dir string) {
	t.Helper()
	downThePackPrinting(t, c, dir, "1")
}

// downThePackPrinting is downThePack with the roles writing a main that
// prints what is given, so a card can go down its pack again with commits
// of its own.
func downThePackPrinting(t *testing.T, c *core.Core, dir, printed string) {
	t.Helper()
	ctx := context.Background()
	engine, err := c.Handoffs()
	if err != nil {
		t.Fatal(err)
	}
	for _, turn := range []struct{ role, to, text string }{
		{"coder", "cleaner", "package main\n\nfunc main() { println(" + printed + ") }\n"},
		{"cleaner", "coder", "package main\n\nfunc main() {\n\tprintln(" + printed + ")\n}\n"},
	} {
		seat, err := engine.SeatAt(ctx, dir, turn.role)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := engine.Receive(ctx, seat); err != nil {
			t.Fatalf("Receive(%s): %v", turn.role, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(turn.text), 0o644); err != nil {
			t.Fatal(err)
		}
		gittest.Run(t, dir, "add", "--all")
		gittest.Run(t, dir, append(roleIdentity, "commit", "--quiet", "-m", "a commit of "+turn.role)...)
		sendThroughTheGate(t, engine, seat, dir, "type: git_handoff\nto: "+turn.to+"\n")
	}
}

// sendThroughTheGate sends a handoff twice, as a role does when the audit
// gate challenges the first.
func sendThroughTheGate(t *testing.T, engine *handoff.Engine, seat handoff.Seat, dir, text string) {
	t.Helper()
	draft := filepath.Join(dir, "tmp", "handoff.txt")
	for range 2 {
		if err := os.MkdirAll(filepath.Dir(draft), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(draft, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		sent, err := engine.Send(context.Background(), seat, draft)
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		if sent.Handoff != 0 {
			return
		}
	}
	t.Fatal("the handoff was not queued")
}

// refusedFor fails unless err is the refusal of the control of an action
// with the reason given.
func refusedFor(t *testing.T, what string, err error, action status.Action, reason string) {
	t.Helper()
	var refusal *core.Refusal
	if !errors.As(err, &refusal) || refusal.Control.Action != action || !strings.Contains(refusal.Control.Reason, reason) {
		t.Errorf("%s answered %v, want %s refused because %q", what, err, action, reason)
	}
}

// The window starts a task, answers the question of its role and runs a
// failed step again as the command does, because both call the same
// functions, and the core refuses what the status of the task disables.
func TestTheWindowStartsAnswersAndRetriesATaskAsTheCommandDoes(t *testing.T) {
	useHome(t)
	confirmedShop(t, "echo installed> made.txt", printsTheSecret(), marked)
	command(t, "task", "add", "--project", "shop", "Keep the total")
	command(t, "task", "add", "--project", "shop", "Show the total")
	c := openCore(t)
	service := New(Options{Core: c})
	ctx := context.Background()
	show := func() string { return command(t, "task", "show", "1", "--json") }

	starting, err := service.Starting()
	if err != nil {
		t.Fatalf("Starting: %v", err)
	}
	if !slices.Equal(starting.Notice, core.StartNotice) || starting.DefaultPack != core.DefaultPack || !slices.Contains(starting.Packs, core.DefaultPack) {
		t.Errorf("the window is shown %+v before a start, want the packs, the default pack and the notice the command prints", starting)
	}
	if _, err := service.StartTask(ctx, 2, "no-such-pack"); err == nil {
		t.Error("the window started a task with a pack this program does not carry")
	}
	refusedFor(t, "Answer before the start", func() error { _, err := service.AnswerTask(ctx, 1, "yes"); return err }(),
		status.Answer, "This task was not started, so no role asked anything.")

	// An empty pack is the one the command takes when none is named.
	started, err := service.StartTask(ctx, 1, "")
	if err != nil {
		t.Fatalf("StartTask: %v", err)
	}
	sameAsPrinted(t, "the started task", started, show())
	if started.Card == nil || started.Card.Pack != core.DefaultPack {
		t.Fatalf("the started task is %+v, want a card of the default pack", started)
	}
	refusedFor(t, "a second start", func() error { _, err := service.StartTask(ctx, 1, ""); return err }(),
		status.Start, "This task was started with the two-pack pack.")
	refusedFor(t, "Retry with nothing failed", func() error { _, err := service.RetryTask(ctx, 1); return err }(),
		status.Retry, "No step of this task failed.")

	// The first role asks a question, which is text from outside.
	engine, err := c.Handoffs()
	if err != nil {
		t.Fatal(err)
	}
	dir := started.Card.Worktree
	seat, err := engine.SeatAt(ctx, dir, "coder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Receive(ctx, seat); err != nil {
		t.Fatal(err)
	}
	question := filepath.Join(dir, "tmp", "question.txt")
	if err := os.MkdirAll(filepath.Dir(question), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(question, []byte(`Which total? <img src=x onerror="alert(1)">`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Ask(ctx, seat, question); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AnswerTask(ctx, 1, "  \n"); err == nil {
		t.Error("the window gave an answer that says nothing")
	}
	answer := "The one with tax. <b>Not markup</b> $(rm -rf ~)"
	answered, err := service.AnswerTask(ctx, 1, answer)
	if err != nil {
		t.Fatalf("AnswerTask: %v", err)
	}
	sameAsPrinted(t, "the answered task", answered, show())
	if answer, _ := answered.Status.Control(status.Answer); answer.Enabled || len(answered.Status.Waits) != 0 {
		t.Errorf("the answered task is %+v, want nothing waiting on the person", answered.Status)
	}
	refusedFor(t, "a second answer", func() error { _, err := service.AnswerTask(ctx, 1, "again"); return err }(),
		status.Answer, "No role of this task waits for an answer.")

	// The preparation of the worktree failed, as a recipe that does not
	// install does. The task has the first card of the home.
	records, err := db.Open(home(t).DB())
	if err != nil {
		t.Fatal(err)
	}
	defer records.Close()
	at := time.Now()
	if err := records.SetCardSetup(ctx, db.CardSetup{CardID: 1, StartedAt: at, EndedAt: at, Reason: "the install failed"}); err != nil {
		t.Fatal(err)
	}
	failed, err := service.Task(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if retry, _ := failed.Status.Control(status.Retry); !retry.Enabled {
		t.Fatalf("Retry of a failed preparation is %+v, want it enabled", retry)
	}
	retried, err := service.RetryTask(ctx, 1)
	if err != nil {
		t.Fatalf("RetryTask: %v", err)
	}
	sameAsPrinted(t, "the retried task", retried, show())
	refusedFor(t, "a second retry", func() error { _, err := service.RetryTask(ctx, 1); return err }(),
		status.Retry, "No step of this task failed.")
}

// The window opens, shows and approves the pull request of a card as the
// command does. The page is told each step of the opening, and Approve
// merges only the head and the subject the page was shown: a pull request
// changed behind its confirmation is refused, and nothing is merged.
func TestTheWindowOpensShowsAndApprovesThePullRequestAsTheCommandDoes(t *testing.T) {
	useHome(t)
	told := newTold(func(OpenStep) bool { return false })
	service, c, fake := startedShop(t, "echo installed> made.txt", told.tell)
	ctx := context.Background()
	show := func() string { return command(t, "pr", "show", "1", "--json") }

	before, err := service.ShowPullRequest(ctx, 1)
	if err != nil {
		t.Fatalf("ShowPullRequest: %v", err)
	}
	sameAsPrinted(t, "the pull request of a card not run", before, show())
	refusedFor(t, "Open before the card went down its pack", func() error { _, err := service.OpenPullRequest(ctx, 1); return err }(),
		status.OpenPullRequest, "has not gone down its whole pack")
	refusedFor(t, "Approve with no pull request", func() error { _, err := service.ApprovePullRequest(ctx, 1, "", ""); return err }(),
		status.Approve, "This card has no pull request.")
	refusedFor(t, "Stop opening with none running", func() error { _, err := service.StopOpening(ctx, 1); return err }(),
		status.StopOpening, "not opening the pull request of this card")
	if len(told.all()) != 0 {
		t.Errorf("a refused opening told the page %+v", told.all())
	}

	card, err := c.Task(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	downThePack(t, c, card.Card.Worktree)
	head := gittest.Run(t, card.Card.Worktree, "rev-parse", "HEAD")

	opened, err := service.OpenPullRequest(ctx, 1)
	if err != nil {
		t.Fatalf("OpenPullRequest: %v", err)
	}
	if opened.Number != 1 || opened.Shown != head || opened.Status.Opening || opened.Branch != card.Card.Branch {
		t.Errorf("the opened pull request is %+v, want #1 at %s", opened, head)
	}
	var steps []string
	for _, step := range told.all() {
		line := step.Kind
		switch {
		case step.Command != nil:
			line += " " + string(step.Command.Step) + " " + step.Command.Command + ": " + string(step.Command.Outcome)
		case step.Tool != nil:
			line += " " + step.Tool.Tool + ": " + string(step.Tool.Outcome)
		case step.Kind == StepStarted:
			line += " " + step.Commit
		case step.Kind == OpenPushing:
			line += " " + step.Branch
		}
		if step.Kind == StepEnded {
			line += " " + step.Error
		}
		steps = append(steps, line)
	}
	want := []string{
		"begun",
		"started " + head,
		"running install echo installed> made.txt: running", "ran install echo installed> made.txt: passed",
		"running test " + printsTheSecret() + ": running", "ran test " + printsTheSecret() + ": passed",
		"running lint " + marked + ": running", "ran lint " + marked + ": passed",
	}
	for _, tool := range []string{"crapper", "dryer", "mutator"} {
		want = append(want, "ran "+tool+": skipped")
	}
	want = append(want, "pushing "+card.Card.Branch, "ended ")
	if strings.Join(steps, "\n") != strings.Join(want, "\n") {
		t.Errorf("the page was told\n%s\nwant\n%s", strings.Join(steps, "\n"), strings.Join(want, "\n"))
	}
	for _, step := range told.all() {
		if text, _ := json.Marshal(step); strings.Contains(string(text), "not-a-real-one") {
			t.Errorf("the page was told what a command printed: %s", text)
		}
	}

	shown, err := service.ShowPullRequest(ctx, 1)
	if err != nil {
		t.Fatalf("ShowPullRequest: %v", err)
	}
	sameAsPrinted(t, "the open pull request", shown, show())
	if approve, _ := shown.Status.Control(status.Approve); !approve.Enabled || shown.GitHub == nil || shown.Subject == "" {
		t.Fatalf("the open pull request is %+v, want it shown from GitHub and Approve enabled", shown)
	}

	// The page sends what it showed: anything else is refused.
	if _, err := service.ApprovePullRequest(ctx, 1, shown.Shown, shown.Subject+" and more"); err == nil || !strings.Contains(err.Error(), "show it again") {
		t.Errorf("an approval of another subject answered %v, want it refused", err)
	}
	if _, err := service.ApprovePullRequest(ctx, 1, strings.Repeat("0", 40), shown.Subject); err == nil || !strings.Contains(err.Error(), "show it again") {
		t.Errorf("an approval of another head answered %v, want it refused", err)
	}
	// The title changes on GitHub while the confirmation is open.
	fake.Change(func(f *fakegh.Forge) { f.PR(1).Title = "fix: Keep the total right" })
	if _, err := service.ApprovePullRequest(ctx, 1, shown.Shown, shown.Subject); err == nil || !strings.Contains(err.Error(), "show it again") {
		t.Errorf("an approval of a pull request whose title changed answered %v, want it refused", err)
	}
	if _, merged := fake.Last("pr", "merge"); merged {
		t.Fatal("a refused approval merged")
	}

	again, err := service.ShowPullRequest(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := service.ApprovePullRequest(ctx, 1, again.Shown, again.Subject)
	if err != nil {
		t.Fatalf("ApprovePullRequest: %v", err)
	}
	if merged.Status.State != status.PullRequestMerged || merged.Unfinished != "" {
		t.Fatalf("the approved pull request is %+v, want it merged with nothing left", merged)
	}
	call, _ := fake.Last("pr", "merge")
	if !slices.Contains(call.Args, "--match-head-commit="+head) || !slices.Contains(call.Args, "--subject="+again.Subject) {
		t.Errorf("gh pr merge was given %q, want the head and the subject shown", call.Args)
	}
	sameAsPrinted(t, "the merged pull request", merged, show())
}

// An opening that measures nothing, a retry after a push or a gh pr create
// that failed, which takes the run of the first try, is told to the page as
// any other: it begins while the status says it opens, so its stop shows,
// and it ends, with why when it failed.
func TestARetryOfAnOpeningThatMeasuresNothingIsToldFromItsBeginningToItsEnd(t *testing.T) {
	useHome(t)
	var c *core.Core
	var stops []bool
	told := newTold(func(OpenStep) bool { return false })
	tell := func(step OpenStep) {
		if step.Kind == OpenBegun {
			// What the page reads again when it is told the opening began.
			shown, err := c.PullRequest(context.Background(), step.Task)
			stop, _ := shown.Status.Control(status.StopOpening)
			stops = append(stops, err == nil && shown.Status.Opening && stop.Enabled)
		}
		told.tell(step)
	}
	service, opened, fake := startedShop(t, "echo installed> made.txt", tell)
	c = opened
	ctx := context.Background()
	card, err := c.Task(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	downThePack(t, c, card.Card.Worktree)
	kinds := func(from int) string {
		var kinds []string
		for _, step := range told.all()[from:] {
			line := step.Kind
			if step.Kind == StepEnded && step.Error != "" {
				line += " with an error"
			}
			kinds = append(kinds, line)
		}
		return strings.Join(kinds, ", ")
	}

	fake.Change(func(f *fakegh.Forge) { f.Fail = map[string]string{"pr create": "HTTP 502: Bad Gateway"} })
	if _, err := service.OpenPullRequest(ctx, 1); err == nil {
		t.Fatal("a failure of gh opened a pull request")
	}
	first := told.all()
	if len(first) < 3 || first[0].Kind != OpenBegun || first[1].Kind != StepStarted || first[len(first)-1].Kind != StepEnded {
		t.Fatalf("the first try was told %s, want it to begin, measure and end", kinds(0))
	}

	for _, tc := range []struct {
		fail map[string]string
		want string
	}{
		{map[string]string{"pr create": "HTTP 502: Bad Gateway"}, "begun, pushing, ended with an error"},
		{nil, "begun, pushing, ended"},
	} {
		fake.Change(func(f *fakegh.Forge) { f.Fail = tc.fail })
		from := len(told.all())
		_, err := service.OpenPullRequest(ctx, 1)
		if (err == nil) != (tc.fail == nil) {
			t.Fatalf("the retry with gh failing %v answered %v", tc.fail, err)
		}
		if got := kinds(from); got != tc.want {
			t.Errorf("the retry with gh failing %v was told %q, want %q", tc.fail, got, tc.want)
		}
	}
	if !slices.Equal(stops, []bool{true, true, true}) {
		t.Errorf("as each opening began, its stop was enabled %v, want every time", stops)
	}
}

// The window stops the opening it started, and quitting the app stops one
// too: neither leaves the working tree of its measurement, and neither
// pushes.
func TestTheWindowStopsTheOpeningItStartedAndQuittingEndsOne(t *testing.T) {
	for _, how := range []string{"stop", "quit"} {
		t.Run(how, func(t *testing.T) {
			useHome(t)
			told := newTold(func(s OpenStep) bool { return s.Kind == StepRunning })
			service, c, fake := startedShop(t, waits(), told.tell)
			ctx := context.Background()
			card, err := c.Task(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			downThePack(t, c, card.Card.Worktree)

			ended := make(chan error, 1)
			go func() {
				_, err := service.OpenPullRequest(ctx, 1)
				ended <- err
			}()
			told.waitRunning(t)
			if how == "stop" {
				running, err := service.ShowPullRequest(ctx, 1)
				if err != nil {
					t.Fatal(err)
				}
				if stop, _ := running.Status.Control(status.StopOpening); !running.Status.Opening || !stop.Enabled {
					t.Fatalf("the pull request while the window opens it is %+v, want Stop opening enabled", running.Status)
				}
				stopped, err := service.StopOpening(ctx, 1)
				if err != nil {
					t.Fatalf("StopOpening: %v", err)
				}
				if open, _ := stopped.Status.Control(status.OpenPullRequest); stopped.Status.Opening || !open.Enabled {
					t.Errorf("the pull request after the stop is %+v, want Open enabled again", stopped.Status)
				}
			} else if err := c.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if err := <-ended; !errors.Is(err, context.Canceled) {
				t.Errorf("the opening ended with %v, want the stop", err)
			}
			if _, err := os.Stat(home(t).MeasureDir("1")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the working tree of the measurement is still there: %v", err)
			}
			all := told.all()
			if last := all[len(all)-1]; last.Kind != StepEnded || !strings.Contains(last.Error, "was stopped") {
				t.Errorf("the page was last told %+v, want the end of the opening and that it was stopped", last)
			}
			if _, pushed := fake.Forge().Branches["alamino/1-keep-the-total"]; pushed {
				t.Error("a stopped opening pushed the branch")
			}
		})
	}
}

// The page types the step of an opening by hand in frontend/src/core.ts, as
// the bindings do not see an event, so its shape is pinned here.
func TestAnOpenStepIsWrittenAsThePageReadsIt(t *testing.T) {
	for _, tc := range []struct {
		step OpenStep
		want string
	}{
		{
			OpenStep{Task: 3, Kind: OpenBegun},
			`{"task":3,"fromBase":false,"kind":"begun","commit":"","log":"","index":0,"command":null,"tool":null,"branch":"","error":""}`,
		},
		{
			OpenStep{Task: 3, Kind: StepStarted, Commit: "c0ffee", Log: "/home/logs/card-1-final.log"},
			`{"task":3,"fromBase":false,"kind":"started","commit":"c0ffee","log":"/home/logs/card-1-final.log","index":0,"command":null,"tool":null,"branch":"","error":""}`,
		},
		{
			OpenStep{Task: 3, Kind: StepRan, Index: 1, Command: &setup.Command{Folder: ".", Step: "test", Command: "go test ./...", Outcome: setup.Passed}},
			`{"task":3,"fromBase":false,"kind":"ran","commit":"","log":"","index":1,"command":{"folder":".","step":"test","command":"go test ./...","outcome":"passed","exitCode":0,"millis":0,"note":""},"tool":null,"branch":"","error":""}`,
		},
		{
			OpenStep{Task: 3, Kind: OpenPushing, Branch: "alamino/3-keep-the-total"},
			`{"task":3,"fromBase":false,"kind":"pushing","commit":"","log":"","index":0,"command":null,"tool":null,"branch":"alamino/3-keep-the-total","error":""}`,
		},
		{
			OpenStep{Task: 3, FromBase: true, Kind: OpenBegun},
			`{"task":3,"fromBase":true,"kind":"begun","commit":"","log":"","index":0,"command":null,"tool":null,"branch":"","error":""}`,
		},
		{
			OpenStep{Task: 3, Kind: StepEnded, Error: "stopped"},
			`{"task":3,"fromBase":false,"kind":"ended","commit":"","log":"","index":0,"command":null,"tool":null,"branch":"","error":"stopped"}`,
		},
	} {
		if text, err := json.Marshal(tc.step); err != nil || string(text) != tc.want {
			t.Errorf("a step is written as\n%s (err %v)\nwant\n%s", text, err, tc.want)
		}
	}
}
