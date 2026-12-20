package handoff

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/pack/packtest"
)

// The cases of this file port what swarm-forge's handoff_test.clj and
// script_test.clj observe of a handoff, with one worktree per card.

const toChecker = "type: git_handoff\nto: checker\npriority: 50\n"

// working starts a card of the pair pack whose maker has its task in
// process and a commit made.
func working(t *testing.T) (*fixture, db.Card, Seat) {
	t.Helper()
	f := newFixture(t, packtest.Library(t))
	card := f.card("Holy Hand Grenade", "pair")
	maker := f.seat(card, "maker")
	f.receive(maker)
	f.commit(card, "grenade.txt", "count to three\n")
	return f, card, maker
}

func TestAHandoffCarriesTheCommitOfTheWorktreeAndNotTheOneDrafted(t *testing.T) {
	f, card, maker := working(t)
	path := f.draft(card, "handoff.txt", toChecker+"commit: 0123456789abcdef\ntask: Something else\n")
	sent := f.handOff(maker, path)

	r := f.records(card)
	h, _ := r.Handoff(sent.Handoff)
	if want := gitIn(t, maker.Dir, "rev-parse", "HEAD"); h.Commit != want || h.Sender != "maker" || h.Type != db.HandoffGit {
		t.Errorf("handoff = %+v, want maker's git_handoff of %s", h, want)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the draft of a queued handoff is still there: %v", err)
	}
	if sent.Completed == nil || len(sent.Completed.Items) != 1 {
		t.Errorf("the handoff completed %+v, want the task maker had in process", sent.Completed)
	}
	if len(inProcess(r, "maker")) != 0 || len(waiting(r, "checker")) != 1 {
		t.Errorf("maker still works, or checker has nothing waiting: %+v", r.Items)
	}
	got := f.receive(f.seat(card, "checker"))
	if len(got.Items) != 1 || got.Items[0].TaskName != "Holy Hand Grenade" {
		t.Errorf("checker received %+v, want the card's task name", got)
	}
}

func TestADraftOutsideTmpOfTheWorktreeIsRefused(t *testing.T) {
	f, card, maker := working(t)
	inside := f.draft(card, "handoff.txt", toChecker)
	root := filepath.Join(maker.Dir, "handoff.txt")
	if err := os.WriteFile(root, []byte(toChecker), 0o644); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "tmp", "handoff.txt")
	for _, path := range []string{root, elsewhere, filepath.Dir(inside), "tmp/handoff.txt", filepath.Join(maker.Dir, "tmp", "..", "handoff.txt")} {
		_, err := f.e.Send(f.ctx, maker, path)
		refusal(t, err, 1, "Draft must live in ./tmp/")
	}
	if audits := len(f.records(card).Audits); audits != 0 {
		t.Errorf("a refused draft was audited %d times", audits)
	}
}

func TestTheAuditGateChallengesTheFirstCallAndQueuesTheSameHandoffOnTheSecond(t *testing.T) {
	f, card, maker := working(t)
	path := f.draft(card, "handoff.txt", toChecker)

	first, err := f.e.Send(f.ctx, maker, path)
	if err != nil {
		t.Fatal(err)
	}
	commit := gitIn(t, maker.Dir, "rev-parse", "HEAD")
	if first.Challenge == nil || first.Handoff != 0 || first.Challenge.Commit != commit[:10] || first.Challenge.TaskName != "Holy Hand Grenade" {
		t.Fatalf("first call = %+v, want a challenge of %s", first, commit[:10])
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("a challenged draft is gone: %v", err)
	}
	facts := f.facts(card)
	if m := roleFacts(t, facts, "maker"); m.Audits != 1 || !m.PendingAudit || m.InProcess != 1 || m.Handoffs != 0 {
		t.Errorf("after the challenge maker is %+v", m)
	}

	second, err := f.e.Send(f.ctx, maker, path)
	if err != nil || second.Challenge != nil || second.Handoff == 0 || second.Completed == nil {
		t.Fatalf("second call = %+v, %v, want it queued and maker's task completed", second, err)
	}
	if m := roleFacts(t, f.facts(card), "maker"); m.Audits != 1 || m.PendingAudit || m.InProcess != 0 || m.Handoffs != 1 {
		t.Errorf("after the handoff maker is %+v", m)
	}
}

func TestAChangedCandidateIsChallengedAgain(t *testing.T) {
	for name, change := range map[string]func(f *fixture, card db.Card) string{
		"a new commit": func(f *fixture, card db.Card) string {
			f.commit(card, "grenade.txt", "count to three, not five\n")
			return f.draft(card, "handoff.txt", toChecker)
		},
		"another priority": func(f *fixture, card db.Card) string {
			return f.draft(card, "handoff.txt", "type: git_handoff\nto: checker\npriority: 40\n")
		},
		"another draft": func(f *fixture, card db.Card) string {
			return f.draft(card, "other.txt", toChecker)
		},
		"another text of the draft": func(f *fixture, card db.Card) string {
			return f.draft(card, "handoff.txt", toChecker+"\nThe pin is out.\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, card, maker := working(t)
			if sent, err := f.e.Send(f.ctx, maker, f.draft(card, "handoff.txt", toChecker)); err != nil || sent.Challenge == nil {
				t.Fatalf("first call = %+v, %v", sent, err)
			}
			sent, err := f.e.Send(f.ctx, maker, change(f, card))
			if err != nil || sent.Challenge == nil || sent.Handoff != 0 {
				t.Errorf("the changed candidate = %+v, %v, want a challenge", sent, err)
			}
			if m := roleFacts(t, f.facts(card), "maker"); m.Audits != 2 || !m.PendingAudit {
				t.Errorf("maker is %+v, want two audits, one pending", m)
			}
		})
	}
}

func TestOnlyTheLatestCandidateIsPending(t *testing.T) {
	f, card, maker := working(t)
	a := f.draft(card, "a.txt", toChecker)
	b := f.draft(card, "b.txt", "type: git_handoff\nto: checker\npriority: 40\n")
	for _, path := range []string{a, b, a} {
		sent, err := f.e.Send(f.ctx, maker, path)
		if err != nil || sent.Challenge == nil {
			t.Fatalf("Send(%s) = %+v, %v, want a challenge", filepath.Base(path), sent, err)
		}
	}
	if m := roleFacts(t, f.facts(card), "maker"); m.Audits != 3 || m.Handoffs != 0 {
		t.Errorf("maker is %+v, want three audits and nothing queued", m)
	}
}

func TestARefusedCallDropsTheChallengeBeforeItIsRefused(t *testing.T) {
	f, card, maker := working(t)
	worked := gitIn(t, maker.Dir, "rev-parse", "HEAD")
	path := f.draft(card, "handoff.txt", toChecker)
	if sent, _ := f.e.Send(f.ctx, maker, path); sent.Challenge == nil {
		t.Fatal("the first call was not challenged")
	}

	// Back where the card started, the handoff has nothing in it.
	gitIn(t, maker.Dir, "reset", "--quiet", "--hard", card.BaseCommit)
	_, err := f.e.Send(f.ctx, maker, path)
	refusal(t, err, 1, "has no changed files")
	if m := roleFacts(t, f.facts(card), "maker"); m.PendingAudit {
		t.Errorf("a refused candidate left the challenge pending: %+v", m)
	}
	// The work restored is a new invocation, challenged again.
	gitIn(t, maker.Dir, "reset", "--quiet", "--hard", worked)
	if sent, err := f.e.Send(f.ctx, maker, path); err != nil || sent.Challenge == nil {
		t.Errorf("the restored work = %+v, %v, want a challenge", sent, err)
	}

	// An invalid draft drops it too.
	_, err = f.e.Send(f.ctx, maker, f.draft(card, "handoff.txt", "type: git_handoff\nto: ghost\n"))
	invalid(t, err, "Unknown recipient role 'ghost'.")
	if m := roleFacts(t, f.facts(card), "maker"); m.PendingAudit || m.Audits != 2 {
		t.Errorf("after an invalid draft maker is %+v", m)
	}
}

func TestAChallengeOnOneCardLetsNothingThroughOnAnother(t *testing.T) {
	f, card, maker := working(t)
	other := f.card("Rabbit of Caerbannog", "pair")
	otherMaker := f.seat(other, "maker")
	f.receive(otherMaker)
	f.commit(other, "rabbit.txt", "run away\n")
	if sent, _ := f.e.Send(f.ctx, maker, f.draft(card, "handoff.txt", toChecker)); sent.Challenge == nil {
		t.Fatal("the first card's handoff was not challenged")
	}
	sent, err := f.e.Send(f.ctx, otherMaker, f.draft(other, "handoff.txt", toChecker))
	if err != nil || sent.Challenge == nil {
		t.Errorf("the other card's handoff = %+v, %v, want a challenge of its own", sent, err)
	}
	if m := roleFacts(t, f.facts(card), "maker"); !m.PendingAudit {
		t.Errorf("the other card's call dropped this card's challenge: %+v", m)
	}
}

func TestAHandoffOfNoChangeIsRefused(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Nothing", "pair")
	maker := f.seat(card, "maker")
	f.receive(maker)
	_, err := f.e.Send(f.ctx, maker, f.draft(card, "handoff.txt", toChecker))
	refusal(t, err, 1, "has no changed files")
	if audits := len(f.records(card).Audits); audits != 0 {
		t.Errorf("a handoff of no change was audited %d times", audits)
	}
}

func TestAMergeCommitIsHandedOff(t *testing.T) {
	f, card, maker := working(t)
	gitIn(t, maker.Dir, "checkout", "--quiet", "-b", "side", card.BaseCommit)
	f.commit(card, "side.txt", "side\n")
	gitIn(t, maker.Dir, "checkout", "--quiet", card.Branch)
	gitIn(t, maker.Dir, append(identity, "merge", "--quiet", "--no-ff", "--no-edit", "side")...)
	sent := f.handOff(maker, f.draft(card, "handoff.txt", toChecker))
	h, _ := f.records(card).Handoff(sent.Handoff)
	if h.Commit != gitIn(t, maker.Dir, "rev-parse", "HEAD") {
		t.Errorf("handed off %s, want the merge commit", h.Commit)
	}
}

func TestAHandoffFromAnotherBranchIsRefused(t *testing.T) {
	f, card, maker := working(t)
	gitIn(t, maker.Dir, "checkout", "--quiet", "-b", "elsewhere")
	_, err := f.e.Send(f.ctx, maker, f.draft(card, "handoff.txt", toChecker))
	refusal(t, err, 1, "is not on the card's branch")
}

func TestADraftIsValidatedWhole(t *testing.T) {
	for draft, want := range map[string]string{
		"to: checker\n":                                                       "Missing required header 'type'.",
		"type: email\nto: checker\n":                                          "Header 'type' must be one of git_handoff or note; got 'email'.",
		"type: git_handoff\n":                                                 "Missing required header 'to'.",
		"type: git_handoff\nto: checker,\n":                                   "Header 'to' contains an empty recipient.",
		"type: note\nto: checker,checker\nmessage: hi\n":                      "Duplicate recipient 'checker'.",
		"type: note\nto: maker\nmessage: hi\n":                                "Recipient 'maker' is the sender",
		"type: git_handoff\nto: ghost\n":                                      "Unknown recipient role 'ghost'.",
		"type: git_handoff\nto: checker\nfrom: maker\n":                       "Line 3: header 'from' is reserved and must not be written by agents.",
		"type: git_handoff\nto: checker\ntask_id: 7\n":                        "header 'task_id' is reserved",
		"type: git_handoff\nto: checker\nevidence: all\n":                     "Line 3: unknown header 'evidence'.",
		"type: git_handoff\nto: checker\nto: maker\n":                         "Line 3: duplicate header 'to'.",
		"type: git_handoff\nto: checker\nmessage: hi\n":                       "Header 'message' is not allowed for type 'git_handoff'.",
		"type: note\nto: checker\nmessage: hi\ncommit: x\n":                   "Header 'commit' is not allowed for type 'note'.",
		"type: note\nto: checker\ntask: x\nmessage: hi\n":                     "Header 'task' is not allowed for type 'note'.",
		"type: note\nto: checker\n":                                           "Missing required header 'message' for note.",
		"type: note\nto: checker\nmessage: " + strings.Repeat("é", 81) + "\n": "no longer than 80 characters; got 81",
		"type: note\nto: checker\nmessage:  \n":                               "Line 3: field and value must both be non-empty.",
	} {
		t.Run(want, func(t *testing.T) {
			f, card, maker := working(t)
			_, err := f.e.Send(f.ctx, maker, f.draft(card, "handoff.txt", draft))
			invalid(t, err, want)
			if r := f.records(card); len(r.Handoffs) != 1 || len(r.Audits) != 0 {
				t.Errorf("an invalid draft %q stored a handoff or an audit", draft)
			}
		})
	}
}

func TestTheHeadersEndAtTheFirstLineThatIsNotOne(t *testing.T) {
	f, card, maker := working(t)
	sent := f.handOff(maker, f.draft(card, "handoff.txt", toChecker+"\nfrom: anyone\nThe pin: out.\n"))
	if sent.Handoff == 0 {
		t.Fatal("not queued")
	}
	got := f.receive(f.seat(card, "checker"))
	if strings.Contains(got.Items[0].Payload, "pin") || strings.Contains(got.Items[0].Payload, "anyone") {
		t.Errorf("the payload %q holds the prose of the draft", got.Items[0].Payload)
	}
	if want := "merge_and_process.sh maker " + got.Items[0].Commit[:10]; !strings.Contains(got.Items[0].Payload, want) {
		t.Errorf("the payload %q does not ask for %q", got.Items[0].Payload, want)
	}
}

func TestANoteIsQueuedWithNoAuditAndCompletesNothing(t *testing.T) {
	f, card, maker := working(t)
	path := f.draft(card, "note.txt", "type: note\nto: checker\nmessage: The count is three.\n")
	sent, err := f.e.Send(f.ctx, maker, path)
	if err != nil || sent.Challenge != nil || sent.Handoff == 0 || sent.Completed != nil {
		t.Fatalf("Send of a note = %+v, %v", sent, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the note's draft is still there")
	}
	if m := roleFacts(t, f.facts(card), "maker"); m.InProcess != 1 || m.Audits != 0 {
		t.Errorf("after a note maker is %+v, want its task still in process", m)
	}
	if _, err := f.e.Done(f.ctx, maker); err != nil {
		t.Fatal(err)
	}
	got := f.receive(f.seat(card, "checker"))
	if len(got.Items) != 1 || got.Items[0].Type != db.HandoffNote || !strings.Contains(got.Items[0].Payload, "The count is three.") {
		t.Errorf("checker received %+v", got)
	}
}

func TestAPriorityThatIsNotTwoDigitsIsFifty(t *testing.T) {
	for header, want := range map[string]int{"": 50, "priority: 5\n": 50, "priority: high\n": 50, "priority: 00\n": 0, "priority: 40\n": 40} {
		t.Run(header, func(t *testing.T) {
			f, card, maker := working(t)
			sent := f.handOff(maker, f.draft(card, "handoff.txt", "type: git_handoff\nto: checker\n"+header))
			if h, _ := f.records(card).Handoff(sent.Handoff); h.Priority != want {
				t.Errorf("%q gave priority %d, want %d", header, h.Priority, want)
			}
		})
	}
}

func TestASecondHandoffOfTheSameCommitToTheSameRolesIsRefusedWhileActive(t *testing.T) {
	f, card, maker := working(t)
	f.handOff(maker, f.draft(card, "handoff.txt", toChecker))
	f.queue(card, "checker", db.HandoffNote, 50, "maker")
	f.receive(maker)
	_, err := f.e.Send(f.ctx, maker, f.draft(card, "handoff.txt", toChecker))
	invalid(t, err, "Duplicate active handoff for the same recipients and commit")
}

func TestAHandoffMustDescendFromWhereItsWorkStarted(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Diverge", "pair")
	maker := f.seat(card, "maker")
	f.commit(card, "first.txt", "first\n")
	f.receive(maker) // its base is the first commit
	gitIn(t, maker.Dir, "reset", "--quiet", "--hard", card.BaseCommit)
	f.commit(card, "other.txt", "other\n")
	_, err := f.e.Send(f.ctx, maker, f.draft(card, "handoff.txt", toChecker))
	invalid(t, err, "is not a descendant of task base")
}

func TestARoleWithNothingInProcessHandsNothingOff(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Idle", "pair")
	f.commit(card, "work.txt", "work\n")
	_, err := f.e.Send(f.ctx, f.seat(card, "maker"), f.draft(card, "note.txt", "type: note\nto: checker\nmessage: hi\n"))
	invalid(t, err, "Nothing is in process for maker")
}

func TestMergeAndProcessChecksTheWorktreeHoldsTheCommit(t *testing.T) {
	f, card, maker := working(t)
	sent := f.handOff(maker, f.draft(card, "handoff.txt", toChecker))
	checker := f.seat(card, "checker")
	got := f.receive(checker)
	commit := got.Items[0].Commit
	if h, _ := f.records(card).Handoff(sent.Handoff); h.Commit != commit {
		t.Fatalf("checker received %s, maker handed off %s", commit, h.Commit)
	}
	merged, err := f.e.Merged(f.ctx, checker, "maker", commit[:10])
	if err != nil || merged != commit[:10] {
		t.Errorf("Merged = %q, %v, want %s", merged, err, commit[:10])
	}

	// A commit the worktree does not hold, a sender no role is, and what is
	// not a commit are refused.
	stray := f.commit(card, "stray.txt", "stray\n")
	gitIn(t, maker.Dir, "reset", "--quiet", "--hard", "HEAD~1")
	_, err = f.e.Merged(f.ctx, checker, "maker", stray)
	refusal(t, err, 1, "does not hold")
	_, err = f.e.Merged(f.ctx, checker, "ghost", commit)
	refusal(t, err, 1, "Unknown role: ghost")
	for _, bad := range []string{"", "--all", "no-such-commit"} {
		_, err = f.e.Merged(f.ctx, checker, "maker", bad)
		refusal(t, err, 1, "commit")
	}
}

func TestReadyRefusesAnItemWhoseCommitTheWorktreeLost(t *testing.T) {
	f, card, maker := working(t)
	f.handOff(maker, f.draft(card, "handoff.txt", toChecker))
	gitIn(t, maker.Dir, "reset", "--quiet", "--hard", card.BaseCommit)
	_, err := f.e.Receive(f.ctx, f.seat(card, "checker"))
	refusal(t, err, 1, "does not hold")
	if w := waiting(f.records(card), "checker"); len(w) != 1 {
		t.Errorf("the refused item no longer waits: %d", len(w))
	}
}

// runDown takes a card of a pack down its roles from the entry role to the
// role named, each committing and handing off to the next.
func runDown(f *fixture, card db.Card, p *pack.Pack, until string) {
	f.t.Helper()
	for role := p.Entry(); ; {
		s := f.seat(card, role.Name)
		f.receive(s)
		if role.Name == until {
			return
		}
		next, _ := p.Next(role.Name)
		f.commit(card, role.Name+".txt", role.Name+"\n")
		f.handOff(s, f.draft(card, "handoff.txt", "type: git_handoff\nto: "+next.Name+"\n"))
		role = next
	}
}

// deliveredTo returns the roles a handoff reached, with whether each item is
// merge-only, stored completed when it was delivered.
func deliveredTo(r db.CardRecords, handoff int64) map[string]bool {
	out := map[string]bool{}
	for _, item := range r.Items {
		if item.HandoffID == handoff {
			out[item.Role] = !item.CompletedAt.IsZero() && item.DequeuedAt.Equal(item.CompletedAt)
		}
	}
	return out
}

func TestPropagationCopiesTheHandoffBackAsMergeOnly(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     map[string]bool // role: merge-only
	}{
		// Polisher is back-one: maker gets a copy.
		{"Polisher", "warden", map[string]bool{"warden": false, "maker": true}},
		// warden is back-all: every earlier role does.
		{"warden", "closer", map[string]bool{"closer": false, "Polisher": true, "maker": true, "scout": true}},
		// maker is forward-only.
		{"maker", "Polisher", map[string]bool{"Polisher": false}},
		// closer is last and forward-only: its handoff is the terminal
		// broadcast, merge-only, with no copy.
		{"closer", "scout", map[string]bool{"scout": true}},
	} {
		t.Run(c.from, func(t *testing.T) {
			f := newFixture(t, packtest.Library(t))
			card := f.card("Relay", "relay")
			p := packtest.Pack(t, "relay")
			runDown(f, card, p, c.from)
			f.commit(card, c.from+".txt", c.from+"\n")
			sent := f.handOff(f.seat(card, c.from), f.draft(card, "handoff.txt", "type: git_handoff\nto: "+c.to+"\n"))
			got := deliveredTo(f.records(card), sent.Handoff)
			if len(got) != len(c.want) {
				t.Errorf("delivered to %v, want %v", got, c.want)
			}
			for role, mergeOnly := range c.want {
				if m, ok := got[role]; !ok || m != mergeOnly {
					t.Errorf("%s: delivered %v merge-only %v, want merge-only %v", role, ok, m, mergeOnly)
				}
			}
			// A merge-only copy never reaches ready_for_next.
			for role, mergeOnly := range c.want {
				if !mergeOnly {
					continue
				}
				if got := f.receive(f.seat(card, role)); len(got.Items) != 0 {
					t.Errorf("%s received a merge-only copy: %+v", role, got)
				}
			}
		})
	}
}

func TestACardIsFullyRunWhenTheLastRolesAuditedCommitIsTheHeadOfItsBranch(t *testing.T) {
	packs, err := pack.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, packs)
	card := f.card("Two roles", "two-pack")
	coder := f.seat(card, "coder")
	f.receive(coder)
	f.commit(card, "code.txt", "code\n")
	f.handOff(coder, f.draft(card, "handoff.txt", "type: git_handoff\nto: cleaner\n"))
	if f.facts(card).FullyRun {
		t.Fatal("fully run before the last role handed off")
	}

	cleaner := f.seat(card, "cleaner")
	got := f.receive(cleaner)
	if !got.Batch || len(got.Items) != 1 {
		t.Fatalf("cleaner received %+v, want a batch of one", got)
	}
	f.commit(card, "code.txt", "clean code\n")
	sent := f.handOff(cleaner, f.draft(card, "handoff.txt", "type: git_handoff\nto: coder\n"))
	if got := deliveredTo(f.records(card), sent.Handoff); len(got) != 1 || !got["coder"] {
		t.Errorf("the terminal broadcast reached %v, want coder merge-only", got)
	}
	facts := f.facts(card)
	if !facts.FullyRun || facts.Terminal == nil || facts.Terminal.ID != sent.Handoff || facts.Head != facts.Terminal.Commit {
		t.Errorf("facts = %+v, want the card fully run", facts)
	}
	if _, ok, _ := f.e.Next(f.ctx, card.ID); ok {
		t.Error("a role has a turn on a card fully run")
	}

	// A commit after the terminal broadcast is not audited.
	f.commit(card, "late.txt", "late\n")
	if f.facts(card).FullyRun {
		t.Error("fully run with a commit after the terminal broadcast")
	}
}

func TestWorkInProcessSurvivesARestartAndIsDoneOnce(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Restart", "pair")
	first := f.receive(f.seat(card, "maker"))
	f.queue(card, "checker", db.HandoffNote, 10, "maker")

	// The program starts again on the same home.
	f.db.Close()
	reopened, err := db.Open(f.home.DB())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopened.Close() })
	f.db = reopened
	f.e = New(reopened, f.home, packtest.Library(t), f.e.now)

	turns, err := f.e.Turns(f.ctx)
	if err != nil || len(turns) != 1 || turns[0].Role != "maker" || !turns[0].Resume || turns[0].Card.ID != card.ID ||
		turns[0].Item != first.Items[0].ID {
		t.Fatalf("Turns = %+v, %v, want maker to resume item %d", turns, err, first.Items[0].ID)
	}
	again := f.receive(f.seat(card, "maker"))
	if !again.Resumed || again.Items[0].ID != first.Items[0].ID {
		t.Errorf("after a restart maker received %+v, want item %d again", again, first.Items[0].ID)
	}
	if _, err := f.e.Done(f.ctx, f.seat(card, "maker")); err != nil {
		t.Fatal(err)
	}
	_, err = f.e.Done(f.ctx, f.seat(card, "maker"))
	refusal(t, err, 1, "NO_CURRENT_TASK")
	r := f.records(card)
	done := 0
	for _, item := range r.Items {
		if !item.CompletedAt.IsZero() {
			done++
		}
	}
	if done != 1 {
		t.Errorf("%d items done, want the one", done)
	}
}

func TestAQuestionWaitsForItsAnswer(t *testing.T) {
	f, card, maker := working(t)
	path := f.draft(card, "question.txt", "  How many is the count?\n")
	id, err := f.e.Ask(f.ctx, maker, path)
	if err != nil {
		t.Fatal(err)
	}
	if m := roleFacts(t, f.facts(card), "maker"); m.Questions != 1 || m.InProcess != 1 {
		t.Errorf("maker is %+v, want one question and its work in process", m)
	}
	if q := f.records(card).Questions; len(q) != 1 || q[0].Text != "How many is the count?" {
		t.Errorf("questions = %+v", q)
	}
	if err := f.e.Answer(f.ctx, id, "Three."); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Answer(f.ctx, id, "Five."); !errors.Is(err, db.ErrAnswered) {
		t.Errorf("a second answer: %v", err)
	}
	if m := roleFacts(t, f.facts(card), "maker"); m.Questions != 0 {
		t.Errorf("an answered question still counts: %+v", m)
	}

	_, err = f.e.Ask(f.ctx, maker, f.draft(card, "blank.txt", " \n"))
	refusal(t, err, 1, "Missing clarification question")
	_, err = f.e.Ask(f.ctx, f.seat(card, "checker"), path)
	refusal(t, err, 1, "Nothing is in process for checker")
}
