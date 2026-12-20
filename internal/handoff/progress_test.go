package handoff

import (
	"reflect"
	"testing"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/pack/packtest"
)

// handedOn returns which roles of a card have handed it on, by name.
func handedOn(facts Facts) map[string]bool {
	out := map[string]bool{}
	for _, role := range facts.Roles {
		if facts.HandedOn(role.Name) {
			out[role.Name] = true
		}
	}
	return out
}

// The status of a card is derived from one reading of its records, so the
// role that runs next comes with the facts, and is the one the engine names.
func TestTheFactsNameTheRoleTheEngineRunsNext(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Relay", "relay")
	p := packtest.Pack(t, "relay")

	same := func(when string) {
		t.Helper()
		want, wantOK, err := f.e.Next(f.ctx, card.ID)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := f.facts(card).Next()
		if ok != wantOK || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the facts name %+v (%v), and the engine runs %+v (%v)", when, got, ok, want, wantOK)
		}
	}
	same("a card just started")
	runDown(f, card, p, "Polisher")
	same("work in process")
	if _, err := f.e.Done(f.ctx, f.seat(card, "Polisher")); err != nil {
		t.Fatal(err)
	}
	same("nothing to do")
	f.queue(card, "Polisher", db.HandoffNote, 50, "warden")
	f.queue(card, "Polisher", db.HandoffNote, 10, "scout")
	same("two items waiting, the later one first by its priority")
}

func TestARoleHasHandedOnOnceItsHandoffWentDownThePack(t *testing.T) {
	f := newFixture(t, packtest.Library(t))
	card := f.card("Relay", "relay")
	p := packtest.Pack(t, "relay")

	expect := func(when string, want ...string) {
		t.Helper()
		wanted := map[string]bool{}
		for _, role := range want {
			wanted[role] = true
		}
		if got := handedOn(f.facts(card)); !reflect.DeepEqual(got, wanted) {
			t.Errorf("%s: %v have handed on, want %v", when, got, wanted)
		}
	}
	expect("a card just started")
	runDown(f, card, p, "warden")
	expect("down to the fourth role", "scout", "maker", "Polisher")

	// A note is no handoff of the card, and a handoff back to an earlier
	// role moves the card nowhere down the pack.
	warden := f.seat(card, "warden")
	if _, err := f.e.Send(f.ctx, warden, f.draft(card, "note.txt", "type: note\nto: closer\nmessage: Nearly there.\n")); err != nil {
		t.Fatal(err)
	}
	expect("after a note to the next role", "scout", "maker", "Polisher")
	f.commit(card, "warden.txt", "not yet\n")
	f.handOff(warden, f.draft(card, "handoff.txt", "type: git_handoff\nto: maker\n"))
	expect("after a handoff back", "scout", "maker", "Polisher")

	// The role it was handed back to stays handed on, and the last role's
	// handoff is the terminal broadcast, whoever it names.
	f.receive(f.seat(card, "maker"))
	f.commit(card, "maker.txt", "again\n")
	f.handOff(f.seat(card, "maker"), f.draft(card, "handoff.txt", "type: git_handoff\nto: warden\n"))
	f.receive(f.seat(card, "warden"))
	f.commit(card, "warden.txt", "now\n")
	f.handOff(f.seat(card, "warden"), f.draft(card, "handoff.txt", "type: git_handoff\nto: closer\n"))
	// The note comes first by the order sent, then the handoff.
	closer := f.seat(card, "closer")
	f.receive(closer)
	expect("down to the last role", "scout", "maker", "Polisher", "warden")
	f.commit(card, "closer.txt", "closed\n")
	f.handOff(closer, f.draft(card, "handoff.txt", "type: git_handoff\nto: scout\n"))
	expect("after the terminal broadcast", "scout", "maker", "Polisher", "warden", "closer")

	if f.facts(card).HandedOn("nobody") {
		t.Error("a role the pack does not have has handed on")
	}
}

func TestTheUnansweredQuestionsAreTheOnesTheFactsCount(t *testing.T) {
	f, card, maker := working(t)
	first, err := f.e.Ask(f.ctx, maker, f.draft(card, "question.txt", "How many is the count?\n"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.e.Ask(f.ctx, maker, f.draft(card, "question.txt", "<b>Five</b> is right out; $(count)?\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Asked{
		{ID: first, Role: "maker", Text: "How many is the count?"},
		{ID: second, Role: "maker", Text: "<b>Five</b> is right out; $(count)?"},
	}
	facts := f.facts(card)
	if got := facts.Unanswered(); !reflect.DeepEqual(got, want) {
		t.Errorf("unanswered = %+v, want %+v", got, want)
	}
	if m := roleFacts(t, facts, "maker"); m.Questions != len(want) {
		t.Errorf("the facts count %d questions of maker, want %d", m.Questions, len(want))
	}

	if err := f.e.Answer(f.ctx, first, "Three."); err != nil {
		t.Fatal(err)
	}
	facts = f.facts(card)
	if got := facts.Unanswered(); !reflect.DeepEqual(got, want[1:]) {
		t.Errorf("after an answer, unanswered = %+v, want %+v", got, want[1:])
	}
	if m := roleFacts(t, facts, "maker"); m.Questions != 1 {
		t.Errorf("after an answer the facts count %d questions of maker, want 1", m.Questions)
	}
}
