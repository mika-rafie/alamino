package handoff

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/clone"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/pack/packtest"
	"github.com/mika-rafie/alamino/internal/paths"
)

func TestMain(m *testing.M) {
	// The test binary stands in for the alamino program a helper command
	// runs, and says what it was given.
	if os.Getenv(standIn) != "" {
		fmt.Printf("home=%s\n", os.Getenv("ALAMINO_HOME"))
		for _, arg := range os.Args[1:] {
			fmt.Printf("arg=%s\n", arg)
		}
		os.Exit(0)
	}
	gittest.Main(m)
}

const standIn = "ALAMINO_HANDOFF_TEST_STAND_IN"

var start = time.Date(2026, 6, 15, 14, 5, 31, 0, time.UTC)

// fixture is a home with one project, whose origin is a repository of the
// test, and an engine on it.
type fixture struct {
	t       *testing.T
	ctx     context.Context
	e       *Engine
	db      *db.DB
	home    *paths.Paths
	origin  *gittest.Repo
	project db.Project
	ticks   atomic.Int64
}

func newFixture(t *testing.T, packs *pack.Library) *fixture {
	t.Helper()
	t.Parallel()
	ctx := context.Background()
	home := paths.WithRoot(filepath.Join(t.TempDir(), "home"))
	if err := home.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(home.DB())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	origin := gittest.NewRepo(t)
	origin.Write("README.md", "# widgets\n")
	origin.Commit("start the widgets")
	project, err := database.CreateProject(ctx, db.NewProject{
		Name: "widgets", Host: "github.com", Repo: "owner/widgets", Origin: origin.Dir, Checkout: origin.Dir, CreatedAt: start,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetProjectSurvey(ctx, project.ID, db.ProjectSurvey{DefaultBranch: "main", Survey: []byte("{}"), At: start}); err != nil {
		t.Fatal(err)
	}
	if err := clone.At(home.CloneDir("1")).Ensure(ctx, origin.Dir); err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, ctx: ctx, db: database, home: home, origin: origin, project: project}
	f.e = New(database, home, packs, func() time.Time { return start.Add(time.Duration(f.ticks.Add(1)) * time.Second) })
	return f
}

// card starts a card of a new task with a pack.
func (f *fixture) card(title, packName string) db.Card {
	f.t.Helper()
	task, err := f.db.CreateTask(f.ctx, db.NewTask{ProjectID: f.project.ID, Title: title, Body: "The body of " + title + ".", CreatedAt: start})
	if err != nil {
		f.t.Fatal(err)
	}
	card, err := f.e.Start(f.ctx, task.ID, packName)
	if err != nil {
		f.t.Fatalf("Start: %v", err)
	}
	return card
}

func (f *fixture) seat(card db.Card, role string) Seat {
	f.t.Helper()
	s, err := f.e.SeatAt(f.ctx, f.e.CardDir(card.ID), role)
	if err != nil {
		f.t.Fatalf("SeatAt(%s): %v", role, err)
	}
	return s
}

// commit commits a change of a file in a card's worktree, as a role does.
func (f *fixture) commit(card db.Card, file, text string) string {
	f.t.Helper()
	dir := f.e.CardDir(card.ID)
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
	gittest.Run(f.t, dir, "add", "--all")
	gittest.Run(f.t, dir, append(identity, "commit", "--quiet", "--allow-empty", "-m", "change "+file)...)
	return gittest.Run(f.t, dir, "rev-parse", "HEAD")
}

// identity is who makes a commit in a test, as a role does.
var identity = []string{"-c", "user.name=Role", "-c", "user.email=role@example.invalid"}

// draft writes a draft under tmp in a card's worktree and returns its path.
func (f *fixture) draft(card db.Card, name, text string) string {
	f.t.Helper()
	path := filepath.Join(f.e.CardDir(card.ID), "tmp", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
	return path
}

func (f *fixture) receive(s Seat) Received {
	f.t.Helper()
	got, err := f.e.Receive(f.ctx, s)
	if err != nil {
		f.t.Fatalf("Receive(%s): %v", s.Role.Name, err)
	}
	return got
}

// handOff sends a draft through the audit gate: the first call is
// challenged, and the second queues it.
func (f *fixture) handOff(s Seat, path string) Sent {
	f.t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	first, err := f.e.Send(f.ctx, s, path)
	if err != nil {
		f.t.Fatalf("Send: %v", err)
	}
	if first.Challenge == nil {
		return first
	}
	if err := os.WriteFile(path, text, 0o644); err != nil {
		f.t.Fatal(err)
	}
	sent, err := f.e.Send(f.ctx, s, path)
	if err != nil {
		f.t.Fatalf("Send again: %v", err)
	}
	if sent.Handoff == 0 {
		f.t.Fatalf("the unchanged candidate was not queued: %+v", sent)
	}
	return sent
}

func (f *fixture) records(card db.Card) db.CardRecords {
	f.t.Helper()
	r, err := f.db.CardRecords(f.ctx, card.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fixture) facts(card db.Card) Facts {
	f.t.Helper()
	facts, err := f.e.Facts(f.ctx, card.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return facts
}

func roleFacts(t *testing.T, facts Facts, name string) RoleFacts {
	t.Helper()
	for _, r := range facts.Roles {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no role %s in %+v", name, facts.Roles)
	return RoleFacts{}
}

// refusal asserts err is a Refusal with that code whose text holds want.
func refusal(t *testing.T, err error, code int, want string) {
	t.Helper()
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("err = %v, want a refusal holding %q", err, want)
	}
	if r.Code != code || !strings.Contains(r.Error(), want) {
		t.Errorf("refusal %d %q, want %d holding %q", r.Code, r.Error(), code, want)
	}
}

// invalid asserts err is an invalid draft with an error holding want.
func invalid(t *testing.T, err error, want string) {
	t.Helper()
	var inv *Invalid
	if !errors.As(err, &inv) {
		t.Fatalf("err = %v, want an invalid draft holding %q", err, want)
	}
	if !strings.Contains(strings.Join(inv.Errors, "\n"), want) {
		t.Errorf("errors %q, want one holding %q", inv.Errors, want)
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return gittest.Run(t, dir, args...)
}

func TestACardStartsOnABranchOfTheCloneWithItsTaskWaitingForTheEntryRole(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	originHead := f.origin.Git("rev-parse", "HEAD")
	card := f.card("Show the total in the cart", "pair")

	if card.Branch != "alamino/1-show-the-total-in-the-cart" || card.BaseCommit != originHead || card.Pack != "pair" {
		t.Errorf("card = %+v", card)
	}
	dir := f.e.CardDir(card.ID)
	if !paths.Contains(f.home.CardsDir(), dir) {
		t.Errorf("the worktree %s is not under the home", dir)
	}
	if got := gitIn(t, dir, "symbolic-ref", "HEAD"); got != "refs/heads/"+card.Branch {
		t.Errorf("the worktree is on %s", got)
	}
	if got := gitIn(t, dir, "rev-parse", "HEAD"); got != originHead {
		t.Errorf("the worktree is at %s, want origin's %s", got, originHead)
	}
	turn, ok, err := f.e.Next(f.ctx, card.ID)
	if err != nil || !ok || turn.Role != "maker" || turn.Resume {
		t.Errorf("Next = %+v, %v, %v, want maker", turn, ok, err)
	}
	if items := f.records(card).Items; len(items) != 1 || turn.Item != items[0].ID {
		t.Errorf("Next names item %d, want the task's item of %+v", turn.Item, items)
	}

	// A task has one card, and a pack the program does not carry starts
	// none.
	if _, err := f.e.Start(f.ctx, card.TaskID, "pair"); !errors.Is(err, db.ErrCardExists) {
		t.Errorf("a second card of the task: %v", err)
	}
	other, _ := f.db.CreateTask(f.ctx, db.NewTask{ProjectID: f.project.ID, Title: "Other", CreatedAt: start})
	if _, err := f.e.Start(f.ctx, other.ID, "no-such-pack"); !errors.Is(err, ErrNoPack) {
		t.Errorf("a card of a pack not carried: %v", err)
	}
}

func TestTheBranchOfACardIsNamedAfterItsTask(t *testing.T) {
	for title, want := range map[string]string{
		"Show the total":                               "alamino/7-show-the-total",
		"Fix: <b>login</b> && rm -rf ~":                "alamino/7-fix-b-login-b-rm-rf",
		"Affiche le total à côté":                      "alamino/7-affiche-le-total-c-t",
		"日本語":                                          "alamino/7",
		"a very long title that goes on and on and on": "alamino/7-a-very-long-title-that-goes-on-and-on-an",
	} {
		if got := BranchName(db.Task{ID: 7, Title: title}); got != want {
			t.Errorf("BranchName(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestAWorktreeThatWentMissingComesBackWithWhatWasCommitted(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Keep the work", "pair")
	worked := f.commit(card, "work.txt", "work\n")
	dir := f.e.CardDir(card.ID)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil { // a folder left half made
		t.Fatal(err)
	}
	if err := f.e.EnsureWorktree(f.ctx, card); err != nil {
		t.Fatalf("EnsureWorktree: %v", err)
	}
	if got := gitIn(t, dir, "rev-parse", "HEAD"); got != worked {
		t.Errorf("the worktree came back at %s, want %s", got, worked)
	}
	// A worktree that is there is left as it is.
	if err := os.WriteFile(filepath.Join(dir, "unsaved.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := f.e.EnsureWorktree(f.ctx, card); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "unsaved.txt")); err != nil {
		t.Errorf("a worktree that was there lost a file: %v", err)
	}
}

// The program that starts a card and the one that runs the cards both make
// sure the worktree is there, and may do so at the same moment.
func TestTwoThatMakeTheWorktreeOfACardAtOnceMakeItOnce(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Make it once", "pair")
	worked := f.commit(card, "work.txt", "work\n")
	dir := f.e.CardDir(card.ID)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 4)
	for range cap(errs) {
		go func() { errs <- f.e.EnsureWorktree(f.ctx, card) }()
	}
	for range cap(errs) {
		if err := <-errs; err != nil {
			t.Errorf("EnsureWorktree: %v", err)
		}
	}
	if got := gitIn(t, dir, "rev-parse", "HEAD"); got != worked {
		t.Errorf("the worktree is at %s, want %s", got, worked)
	}
}

func TestAHelperActsForTheRoleNamedOrTheRoleThatHasWorkInProcess(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Seats", "pair")
	dir := f.e.CardDir(card.ID)

	_, err := f.e.SeatAt(f.ctx, dir, "ghost")
	refusal(t, err, 1, "Unknown role: ghost")
	_, err = f.e.SeatAt(f.ctx, dir, "")
	refusal(t, err, 1, "Set SWARMFORGE_ROLE")
	_, err = f.e.SeatAt(f.ctx, t.TempDir(), "maker")
	refusal(t, err, 1, "is not one")
	_, err = f.e.SeatAt(f.ctx, f.home.CardsDir(), "maker")
	refusal(t, err, 1, "is not one")

	f.receive(f.seat(card, "maker"))
	sub := filepath.Join(dir, "deep", "inside")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := f.e.SeatAt(f.ctx, sub, "")
	if err != nil || s.Role.Name != "maker" || s.Card.ID != card.ID {
		t.Errorf("SeatAt with no role named = %+v, %v, want maker of card %d", s, err, card.ID)
	}
}

func TestReadyGivesTheEntryRoleTheTaskOfTheCard(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Holy Hand Grenade", "pair")
	got := f.receive(f.seat(card, "maker"))
	if len(got.Items) != 1 || got.Batch || got.Resumed {
		t.Fatalf("Receive = %+v", got)
	}
	item := got.Items[0]
	if item.From != "" || item.Type != db.HandoffTask || item.TaskName != "Holy Hand Grenade" || item.Priority != 50 {
		t.Errorf("item = %+v", item)
	}
	if !strings.Contains(item.Payload, "The body of Holy Hand Grenade.") {
		t.Errorf("the payload %q does not carry the task", item.Payload)
	}
	r := f.records(card)
	if r.Items[0].BaseCommit != card.BaseCommit || !r.Items[0].InProcess() {
		t.Errorf("the item is %+v, want in process from %s", r.Items[0], card.BaseCommit)
	}
}

func TestReadyResumesWorkInProcessBeforeTakingMore(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Resume", "pair")
	maker := f.seat(card, "maker")
	first := f.receive(maker)
	// A note from the other role waits at a higher priority.
	f.queue(card, "checker", db.HandoffNote, 10, "maker")

	again := f.receive(maker)
	if !again.Resumed || len(again.Items) != 1 || again.Items[0].ID != first.Items[0].ID {
		t.Errorf("Receive again = %+v, want the item in process, %d", again, first.Items[0].ID)
	}
	if waiting := waiting(f.records(card), "maker"); len(waiting) != 1 {
		t.Errorf("the note no longer waits: %+v", waiting)
	}
}

// queue stores a handoff as if a role had sent it, for a test of how it is
// received.
func (f *fixture) queue(card db.Card, from, kind string, priority int, to ...string) int64 {
	f.t.Helper()
	var id int64
	err := f.db.ChangeCard(f.ctx, card.ID, func(_ db.CardRecords, c *db.CardChange) (err error) {
		h := db.NewHandoff{Sender: from, Type: kind, Recipients: to, Priority: priority, Message: "a note"}
		if kind == db.HandoffGit {
			h.Commit = gitIn(f.t, f.e.CardDir(card.ID), "rev-parse", "HEAD")
			h.Message = ""
		}
		for _, role := range to {
			h.Items = append(h.Items, db.NewItem{Role: role})
		}
		id, err = c.Send(h, start)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func TestABatchRoleTakesEveryItemOfTheFirstPriorityOfItsCardOnly(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Batch", "pair")
	other := f.card("Other card", "pair")
	f.queue(card, "maker", db.HandoffGit, 10, "checker")
	f.queue(card, "maker", db.HandoffGit, 10, "checker")
	f.queue(card, "maker", db.HandoffGit, 20, "checker")
	f.queue(other, "maker", db.HandoffGit, 10, "checker")

	got := f.receive(f.seat(card, "checker"))
	if !got.Batch || len(got.Items) != 2 {
		t.Fatalf("Receive = %+v, want a batch of the two items at priority 10", got)
	}
	for _, item := range got.Items {
		if item.Priority != 10 || item.Type != db.HandoffGit || item.From != "maker" {
			t.Errorf("batch item %+v", item)
		}
	}
	if w := waiting(f.records(card), "checker"); len(w) != 1 {
		t.Errorf("%d items wait, want the one at priority 20", len(w))
	}
	if w := waiting(f.records(other), "checker"); len(w) != 1 {
		t.Errorf("the batch took an item of another card: %d wait there", len(w))
	}
	// The batch is resumed whole.
	again := f.receive(f.seat(card, "checker"))
	if !again.Resumed || len(again.Items) != 2 {
		t.Errorf("Receive again = %+v", again)
	}
}

func TestDoneCompletesTheWorkInProcessAndTakesNothingNew(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Done", "pair")
	maker := f.seat(card, "maker")
	_, err := f.e.Done(f.ctx, maker)
	refusal(t, err, 1, "NO_CURRENT_TASK")

	f.receive(maker)
	f.queue(card, "checker", db.HandoffNote, 50, "maker")
	done, err := f.e.Done(f.ctx, maker)
	if err != nil || len(done.Items) != 1 || done.Batch || !done.MailWaiting {
		t.Errorf("Done = %+v, %v, want one item and mail waiting", done, err)
	}
	if w := waiting(f.records(card), "maker"); len(w) != 1 {
		t.Errorf("Done took the next item: %d wait", len(w))
	}
	f.receive(maker)
	if done, err := f.e.Done(f.ctx, maker); err != nil || done.MailWaiting {
		t.Errorf("Done = %+v, %v, want no mail waiting", done, err)
	}

	checker := f.seat(card, "checker")
	_, err = f.e.Done(f.ctx, checker)
	refusal(t, err, 1, "NO_CURRENT_BATCH")
	f.queue(card, "maker", db.HandoffGit, 10, "checker")
	f.queue(card, "maker", db.HandoffGit, 10, "checker")
	f.queue(card, "maker", db.HandoffGit, 20, "checker")
	f.receive(checker)
	done, err = f.e.Done(f.ctx, checker)
	if err != nil || len(done.Items) != 2 || !done.Batch || !done.MailWaiting {
		t.Errorf("Done of a batch = %+v, %v", done, err)
	}
}

func TestARoleWaitsWhileAnotherWorksInTheSameWorktree(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Busy", "pair")
	f.receive(f.seat(card, "maker"))
	f.queue(card, "maker", db.HandoffNote, 0, "checker")
	_, err := f.e.Receive(f.ctx, f.seat(card, "checker"))
	refusal(t, err, 2, "BUSY: maker")
	if w := waiting(f.records(card), "checker"); len(w) != 1 {
		t.Errorf("the note was taken while maker works: %d wait", len(w))
	}
}

func TestReadyWithNothingWaitingGivesNothing(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Empty", "pair")
	got := f.receive(f.seat(card, "checker"))
	if len(got.Items) != 0 {
		t.Errorf("Receive = %+v, want nothing", got)
	}
}

func TestReadyPrintsTheSameItemTheAppGaveTheRun(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Same item", "pair")
	// The app takes the item of a run before it starts, and the role takes
	// it again with ready_for_next.sh in that run.
	given := f.receive(f.seat(card, "maker"))
	again := f.receive(f.seat(card, "maker"))
	if given.Text() != again.Text() || !again.Resumed {
		t.Errorf("the run was given\n%s\nand ready_for_next.sh printed\n%s", given.Text(), again.Text())
	}
	want := "TASK: 1\nFROM: (New Task)\nTYPE: note\nPRIORITY: 50\nTASK_NAME: Same item\nPAYLOAD:\n" +
		"Re-read your role and constitution.\n\nSame item\n\nThe body of Same item.\n"
	if given.Text() != want {
		t.Errorf("the task prints\n%s\nwant\n%s", given.Text(), want)
	}

	f.queue(card, "maker", db.HandoffGit, 10, "checker")
	f.queue(card, "maker", db.HandoffGit, 10, "checker")
	if _, err := f.e.Done(f.ctx, f.seat(card, "maker")); err != nil {
		t.Fatal(err)
	}
	batch := f.receive(f.seat(card, "checker"))
	if again := f.receive(f.seat(card, "checker")); batch.Text() != again.Text() {
		t.Errorf("the batch was given\n%s\nand ready_for_next.sh printed\n%s", batch.Text(), again.Text())
	}
	if text := batch.Text(); !strings.HasPrefix(text, "BATCH: ") || strings.Count(text, "BATCH_ITEM: ") != 2 {
		t.Errorf("the batch prints\n%s", text)
	}
	if text := (Received{}).Text(); text != "NO_TASK\n" {
		t.Errorf("nothing prints %q", text)
	}
}
