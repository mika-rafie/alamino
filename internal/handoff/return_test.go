package handoff

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/pack/packtest"
)

// down takes a card down the roles of its pack from the role given: each
// takes its item, commits a line, and hands on, and the last role hands off
// to the entry role, which is the terminal broadcast. It returns the commit
// the card ends at.
func down(f *fixture, card db.Card, p *pack.Pack, from, line string) string {
	f.t.Helper()
	role, _ := p.Role(from)
	for {
		s := f.seat(card, role.Name)
		f.receive(s)
		next, more := p.Next(role.Name)
		to := next.Name
		if !more {
			to = p.Entry().Name
		}
		f.commit(card, role.Name+".txt", role.Name+" "+line)
		f.handOff(s, f.draft(card, "handoff.txt", "type: git_handoff\nto: "+to+"\n"))
		if !more {
			return gitIn(f.t, f.e.CardDir(card.ID), "rev-parse", "HEAD")
		}
		role = next
	}
}

func TestASendBackGivesTheCardToTheEntryRoleAndReopensEveryRole(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	p := packtest.Pack(t, "relay")
	card := f.card("Relay", "relay")
	all := map[string]bool{"scout": true, "maker": true, "Polisher": true, "warden": true, "closer": true}

	head := down(f, card, p, p.Entry().Name, "first\n")
	facts := f.facts(card)
	if !facts.FullyRun || !reflect.DeepEqual(handedOn(facts), all) {
		t.Fatalf("down the pack, the card is fully run %v with %v handed on", facts.FullyRun, handedOn(facts))
	}

	// The comment is the person's, as typed.
	comment := "Keep the <b>total</b> & run $(rm -rf /); `echo no`\nSecond line."
	if err := f.e.SendBack(f.ctx, card.ID, comment, head); err != nil {
		t.Fatalf("SendBack: %v", err)
	}
	facts = f.facts(card)
	if facts.FullyRun || len(handedOn(facts)) != 0 {
		t.Errorf("sent back, the card is fully run %v with %v handed on", facts.FullyRun, handedOn(facts))
	}
	next, ok := facts.Next()
	if !ok || next.Role != p.Entry().Name || next.Resume {
		t.Fatalf("sent back, the role that runs next is %+v, %v", next, ok)
	}
	if facts.Base() != card.BaseCommit {
		t.Errorf("a send back moved the base to %s", facts.Base())
	}

	// A second return waits until the card is through.
	if err := f.e.SendBack(f.ctx, card.ID, "Again.", head); !errors.Is(err, ErrCardBusy) {
		t.Errorf("a send back while the entry role has work: %v, want ErrCardBusy", err)
	}

	got := f.receive(f.seat(card, p.Entry().Name))
	if len(got.Items) != 1 || got.Items[0].Return == nil || got.Items[0].Return.Comment != comment {
		t.Fatalf("the entry role received %+v", got.Items)
	}
	text := got.Text()
	for _, want := range []string{
		"FROM: " + SendBackSender + "\nTYPE: note\n",
		"The person sent this card back from its pull request",
		"The comment:\n" + comment + "\n",
		"The task:\nRelay\n\nThe body of Relay.\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the item does not say %q:\n%s", want, text)
		}
	}

	// The card goes down the whole pack again and is fully run at its new
	// head.
	f.commit(card, "scout.txt", "again\n")
	s := f.seat(card, p.Entry().Name)
	next2, _ := p.Next(p.Entry().Name)
	f.handOff(s, f.draft(card, "handoff.txt", "type: git_handoff\nto: "+next2.Name+"\n"))
	if got := handedOn(f.facts(card)); !reflect.DeepEqual(got, map[string]bool{"scout": true}) {
		t.Errorf("once the entry role handed on again, %v have handed on", got)
	}
	again := down(f, card, p, next2.Name, "second\n")
	facts = f.facts(card)
	if !facts.FullyRun || facts.Head != again || again == head || !reflect.DeepEqual(handedOn(facts), all) {
		t.Errorf("down the pack again, the card is fully run %v at %s with %v handed on", facts.FullyRun, facts.Head, handedOn(facts))
	}
}

func TestAConflictGivesTheCardToTheAuthorAndReopensTheRolesFromIt(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	p := packtest.Pack(t, "relay")
	card := f.card("Relay", "relay")
	head := down(f, card, p, p.Entry().Name, "first\n")
	merged := f.origin.Git("rev-parse", "HEAD")

	if err := f.e.Conflicted(f.ctx, card.ID, head, merged); err != nil {
		t.Fatalf("Conflicted: %v", err)
	}
	facts := f.facts(card)
	author := p.Author().Name
	if author == p.Entry().Name {
		t.Fatal("the fixture pack's author is its first role, which proves nothing")
	}
	// The roles before the author stay behind the card.
	if facts.FullyRun || !reflect.DeepEqual(handedOn(facts), map[string]bool{"scout": true}) {
		t.Errorf("conflicted, the card is fully run %v with %v handed on", facts.FullyRun, handedOn(facts))
	}
	if next, ok := facts.Next(); !ok || next.Role != author {
		t.Errorf("conflicted, the role that runs next is %+v, %v, want %s", next, ok, author)
	}
	if facts.Base() != merged {
		t.Errorf("the base is %s, want the commit merged %s", facts.Base(), merged)
	}
	got := f.receive(f.seat(card, author)).Text()
	for _, want := range []string{
		"FROM: " + UpdateSender + "\nTYPE: note\n",
		"The app merged commit " + merged[:10] + " of the default branch",
		"run git merge " + merged + " first",
		"The task:\nRelay\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the item does not say %q:\n%s", want, got)
		}
	}
	again := down(f, card, p, author, "resolved\n")
	if facts := f.facts(card); !facts.FullyRun || facts.Head != again || len(handedOn(facts)) != 5 {
		t.Errorf("down the pack from the author, the card is fully run %v at %s with %v handed on", facts.FullyRun, facts.Head, handedOn(facts))
	}
}

func TestACleanUpdateLeavesTheCardFullyRunAtTheMergeCommitTheAppMade(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	p := packtest.Pack(t, "pair")
	card := f.card("Pair", "pair")
	head := down(f, card, p, p.Entry().Name, "first\n")
	dir := f.e.CardDir(card.ID)

	// The default branch moved on, and the app merged it into the card's
	// branch with a commit no role made.
	merged := gitIn(t, dir, append(identity, "commit-tree", "-p", card.BaseCommit, "-m", "on the default branch", card.BaseCommit+"^{tree}")...)
	made := gitIn(t, dir, append(identity, "commit-tree", "-p", head, "-p", merged, "-m", "merge", head+"^{tree}")...)
	gitIn(t, dir, "merge", "--quiet", "--ff-only", made)
	if f.facts(card).FullyRun {
		t.Fatal("a commit nothing recorded is taken for the end of the card")
	}
	if err := f.e.Updated(f.ctx, card.ID, head, merged, made); err != nil {
		t.Fatalf("Updated: %v", err)
	}
	facts := f.facts(card)
	if !facts.FullyRun || facts.Head != made || len(handedOn(facts)) != 2 || facts.Base() != merged {
		t.Errorf("updated, the card is fully run %v at %s with %v handed on from %s", facts.FullyRun, facts.Head, handedOn(facts), facts.Base())
	}
	if _, ok := facts.Next(); ok {
		t.Error("a clean update gave the card to a role")
	}
}

// The work of a card is counted from a merge of the default branch only
// once its branch holds it. An update recorded whose branch did not move
// (the fast-forward after the record failed) leaves the base where it was,
// and so does a merge the author dropped for a commit of its own, while a
// conflict still being resolved counts from what it merges.
func TestTheBaseIsAMergeOfTheDefaultBranchOnlyOnceTheBranchHoldsIt(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	p := packtest.Pack(t, "relay")
	card := f.card("Relay", "relay")
	head := down(f, card, p, p.Entry().Name, "first\n")
	dir := f.e.CardDir(card.ID)
	merged := gitIn(t, dir, append(identity, "commit-tree", "-p", card.BaseCommit, "-m", "on the default branch", card.BaseCommit+"^{tree}")...)
	made := gitIn(t, dir, append(identity, "commit-tree", "-p", head, "-p", merged, "-m", "merge", head+"^{tree}")...)

	if err := f.e.Updated(f.ctx, card.ID, head, merged, made); err != nil {
		t.Fatalf("Updated: %v", err)
	}
	if facts := f.facts(card); facts.Base() != card.BaseCommit {
		t.Errorf("an update whose branch did not move counts from %s, want where the card started %s", facts.Base(), card.BaseCommit)
	}

	later := gitIn(t, dir, append(identity, "commit-tree", "-p", merged, "-m", "later on the default branch", card.BaseCommit+"^{tree}")...)
	if err := f.e.Conflicted(f.ctx, card.ID, head, later); err != nil {
		t.Fatalf("Conflicted: %v", err)
	}
	if facts := f.facts(card); facts.Base() != later {
		t.Errorf("a conflict being resolved counts from %s, want the commit it merges %s", facts.Base(), later)
	}
	// The author commits something else without the merge.
	f.commit(card, "own.txt", "not the merge\n")
	if facts := f.facts(card); facts.Base() != card.BaseCommit {
		t.Errorf("a merge the branch dropped counts from %s, want where the card started %s", facts.Base(), card.BaseCommit)
	}
}

// The author given a conflict hands the card on only with the merge in
// its commit: a merge it aborted for a commit of its own would send the
// card down its pack as if it were updated from its base.
func TestTheAuthorHandsOnAConflictOnlyWithTheMergeInItsCommit(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	p := packtest.Pack(t, "relay")
	card := f.card("Relay", "relay")
	head := down(f, card, p, p.Entry().Name, "first\n")
	dir := f.e.CardDir(card.ID)
	merged := gitIn(t, dir, append(identity, "commit-tree", "-p", card.BaseCommit, "-m", "on the default branch", card.BaseCommit+"^{tree}")...)
	if err := f.e.Conflicted(f.ctx, card.ID, head, merged); err != nil {
		t.Fatalf("Conflicted: %v", err)
	}
	author := p.Author().Name
	next, _ := p.Next(author)
	s := f.seat(card, author)
	f.receive(s)
	f.commit(card, "own.txt", "not the merge\n")
	_, err := f.e.Send(f.ctx, s, f.draft(card, "handoff.txt", "type: git_handoff\nto: "+next.Name+"\n"))
	refusal(t, err, 1, "git merge "+merged)
	if facts := f.facts(card); roleFacts(t, facts, next.Name).Waiting != 0 {
		t.Errorf("a handoff without the merge gave %s work: %+v", next.Name, roleFacts(t, facts, next.Name))
	}

	gitIn(t, dir, append(identity, "merge", "--quiet", "--no-edit", merged)...)
	f.handOff(s, f.draft(card, "handoff.txt", "type: git_handoff\nto: "+next.Name+"\n"))
	if facts := f.facts(card); roleFacts(t, facts, next.Name).Waiting != 1 || facts.Base() != merged {
		t.Errorf("with the merge in its commit, the handoff gave %+v from %s", roleFacts(t, facts, next.Name), facts.Base())
	}
}

// A commit an update merged can be gone from the clone: the author dropped
// the merge, then the default branch was pushed over and git pruned it.
// The facts of the card are read all the same, and the base is where it
// was before that update.
func TestAMergedCommitGoneFromTheCloneIsNotHeld(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	p := packtest.Pack(t, "relay")
	card := f.card("Relay", "relay")
	head := down(f, card, p, p.Entry().Name, "first\n")
	gone := strings.Repeat("ab", 20)
	if err := f.e.Updated(f.ctx, card.ID, head, gone, strings.Repeat("cd", 20)); err != nil {
		t.Fatalf("Updated: %v", err)
	}
	facts, err := f.e.Facts(f.ctx, card.ID)
	if err != nil {
		t.Fatalf("Facts with a merged commit gone from the clone: %v", err)
	}
	if facts.Base() != card.BaseCommit {
		t.Errorf("the base is %s, want where the card started %s", facts.Base(), card.BaseCommit)
	}
}
