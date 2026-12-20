package pack_test

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/pack/packtest"
)

func roleNames(roles []pack.Role) []string {
	out := make([]string, len(roles))
	for i, r := range roles {
		out[i] = r.Name
	}
	return out
}

func file(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }

// library returns a library of one pack with the roles of conf, each with a
// role file, and one shared article.
func library(conf string, roles ...string) fstest.MapFS {
	fsys := fstest.MapFS{
		"shared/constitution/articles/common.prompt": file("shared\n"),
		"packs/line/swarmforge.conf":                 file(conf),
		"packs/line/constitution.prompt":             file("constitution\n"),
	}
	for _, r := range roles {
		fsys["packs/line/roles/"+r+".prompt"] = file("role " + r + "\n")
	}
	return fsys
}

func open(t *testing.T, fsys fstest.MapFS) *pack.Pack {
	t.Helper()
	lib, err := pack.Open(fsys)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	p, ok := lib.Pack("line")
	if !ok {
		t.Fatalf("no pack line in %v", lib.Names())
	}
	return p
}

func TestEveryPackOfALibraryIsFoundByItsName(t *testing.T) {
	lib := packtest.Library(t)
	if got, want := lib.Names(), []string{"pair", "relay"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Names = %v, want %v", got, want)
	}
	if p, ok := lib.Pack("relay"); !ok || p.Name() != "relay" {
		t.Errorf("Pack(relay) = %v, %v", p, ok)
	}
	if _, ok := lib.Pack("six"); ok {
		t.Error("a pack the library does not hold was found")
	}
}

func TestTheRolesOfAPackComeInTheOrderOfItsConfiguration(t *testing.T) {
	p := packtest.Pack(t, "relay")
	want := []string{"scout", "maker", "Polisher", "warden", "closer"}
	if got := p.RoleNames(); !reflect.DeepEqual(got, want) {
		t.Errorf("RoleNames = %v, want %v", got, want)
	}
	if got := roleNames(p.Roles()); !reflect.DeepEqual(got, want) {
		t.Errorf("Roles = %v, want %v", got, want)
	}
	warden, ok := p.Role("warden")
	if !ok || warden.Agent != "codex" || warden.Receive != pack.ReceiveBatch || warden.Propagation != pack.BackAll ||
		!reflect.DeepEqual(warden.ExtraArgs, []string{"--sandbox", "workspace-write"}) {
		t.Errorf("Role(warden) = %+v, %v", warden, ok)
	}
}

func TestANewCardStartsWithTheRoleOfTheMasterWorktree(t *testing.T) {
	if got := packtest.Pack(t, "pair").Entry().Name; got != "maker" {
		t.Errorf("pair starts with %q, want maker", got)
	}
	p := open(t, library("window planner codex planner\nwindow lead codex master\n", "planner", "lead"))
	if got := p.Entry().Name; got != "lead" {
		t.Errorf("Entry = %q, want lead, the role with master even when it is not the first", got)
	}
}

func TestAHandoffGoesToTheNextRoleAndTheLastRoleIsTheEnd(t *testing.T) {
	p := packtest.Pack(t, "relay")
	for from, want := range map[string]string{"scout": "maker", "maker": "Polisher", "Polisher": "warden", "warden": "closer"} {
		if next, ok := p.Next(from); !ok || next.Name != want {
			t.Errorf("Next(%s) = %q, %v, want %s", from, next.Name, ok, want)
		}
	}
	if next, ok := p.Next("closer"); ok {
		t.Errorf("the last role hands off to %q", next.Name)
	}
	if got := p.Last().Name; got != "closer" {
		t.Errorf("Last = %q, want closer", got)
	}
}

func TestTheCopiesBackFollowThePropagationOfTheSender(t *testing.T) {
	relay := packtest.Pack(t, "relay")
	for from, want := range map[string][]string{
		"scout":    {},
		"maker":    {},
		"Polisher": {"maker"},
		"warden":   {"scout", "maker", "Polisher"},
		"closer":   {},
	} {
		if got := roleNames(relay.CopiesBack(from)); !reflect.DeepEqual(got, want) {
			t.Errorf("relay CopiesBack(%s) = %v, want %v", from, got, want)
		}
	}
	if got := roleNames(packtest.Pack(t, "pair").CopiesBack("checker")); !reflect.DeepEqual(got, []string{"maker"}) {
		t.Errorf("pair CopiesBack(checker) = %v, want [maker]", got)
	}

	p := open(t, library("window first codex master back-all\nwindow second codex second back-one\nwindow third codex third batch back-all\n",
		"first", "second", "third"))
	if got := roleNames(p.CopiesBack("third")); !reflect.DeepEqual(got, []string{"first", "second"}) {
		t.Errorf("a last role on back-all copies %v, want every earlier role", got)
	}
	if got := p.CopiesBack("first"); len(got) != 0 {
		t.Errorf("the first role copies back to %v", roleNames(got))
	}
}

func TestTheAuthorIsTheRoleBeforeTheFirstThatSendsItsCommitsBack(t *testing.T) {
	for name, want := range map[string]string{"pair": "maker", "relay": "maker"} {
		if got := packtest.Pack(t, name).Author().Name; got != want {
			t.Errorf("the author of %s is %q, want %s", name, got, want)
		}
	}
	// Every carried pack has one, and it is never a role that sends back.
	carried, err := pack.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	for _, name := range carried.Names() {
		p, _ := carried.Pack(name)
		author := p.Author()
		if _, ok := p.Role(author.Name); !ok {
			t.Errorf("the author of %s, %q, is no role of it", name, author.Name)
		}
		if got := p.CopiesBack(author.Name); len(got) != 0 {
			t.Errorf("the author of %s sends its commits back to %v", name, roleNames(got))
		}
		if next, ok := p.Next(author.Name); !ok || len(p.CopiesBack(next.Name)) == 0 {
			t.Errorf("the role after the author of %s, %q, sends nothing back", name, next.Name)
		}
	}
	// A pack in which nothing is sent back is written by the role a card
	// starts with, wherever its line is.
	p := open(t, library("window planner codex planner\nwindow lead codex master\nwindow last codex last\n", "planner", "lead", "last"))
	if got := p.Author().Name; got != "lead" {
		t.Errorf("Author = %q, want lead", got)
	}
	// The first role is never before another, so a second role that sends
	// back makes the first the author.
	p = open(t, library("window lead codex master\nwindow second codex second back-all\n", "lead", "second"))
	if got := p.Author().Name; got != "lead" {
		t.Errorf("Author = %q, want lead", got)
	}
}

func TestANameThatIsNoRoleOfThePackHasNothing(t *testing.T) {
	p := packtest.Pack(t, "pair")
	if _, ok := p.Role("ghost"); ok {
		t.Error("Role(ghost) was found")
	}
	if _, ok := p.Next("ghost"); ok {
		t.Error("Next(ghost) was found")
	}
	if got := p.CopiesBack("ghost"); got != nil {
		t.Errorf("CopiesBack(ghost) = %v", got)
	}
	if _, ok := p.RolePrompt("ghost"); ok {
		t.Error("RolePrompt(ghost) was found")
	}
	if _, ok := p.Role("Maker"); ok {
		t.Error("a role was found by a name in another case")
	}
}

func TestEachPackGivesARoleItsOwnRoleFile(t *testing.T) {
	pair, relay := packtest.Pack(t, "pair"), packtest.Pack(t, "relay")
	pairMaker, ok1 := pair.RolePrompt("maker")
	relayMaker, ok2 := relay.RolePrompt("maker")
	if !ok1 || !ok2 || pairMaker == relayMaker {
		t.Fatalf("the maker of both packs got %q and %q", pairMaker, relayMaker)
	}
	if !strings.Contains(pairMaker, "pair pack") || !strings.Contains(relayMaker, "relay pack") {
		t.Errorf("a maker got the role file of another pack: %q, %q", pairMaker, relayMaker)
	}
	if _, ok := pair.RolePrompt("warden"); ok {
		t.Error("the pair pack gave a role file of the relay pack")
	}
	for _, r := range relay.RoleNames() {
		if text, ok := relay.RolePrompt(r); !ok || !strings.Contains(text, " "+r+" ") {
			t.Errorf("RolePrompt(%s) = %q", r, text)
		}
	}
	if !strings.Contains(pair.Constitution(), "pair pack") || !strings.Contains(relay.Constitution(), "relay pack") {
		t.Errorf("constitutions = %q, %q", pair.Constitution(), relay.Constitution())
	}
}

func TestAPackReadsTheSharedArticlesAndItsOwnAsOneFolder(t *testing.T) {
	type article struct {
		name   string
		shared bool
	}
	for name, want := range map[string][]article{
		"pair":  {{"common.prompt", true}, {"handing.prompt", true}, {"local-pair.prompt", false}},
		"relay": {{"common.prompt", true}, {"handing.prompt", true}, {"project.prompt", false}},
	} {
		var got []article
		for _, a := range packtest.Pack(t, name).Articles() {
			got = append(got, article{a.Name, a.Shared})
			if a.Text == "" {
				t.Errorf("%s: article %s has no text", name, a.Name)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s articles = %v, want %v", name, got, want)
		}
	}
}

func TestARoleGivenOutCannotChangeThePack(t *testing.T) {
	p := packtest.Pack(t, "relay")
	warden, _ := p.Role("warden")
	warden.ExtraArgs[0] = "--changed"
	p.Roles()[3].ExtraArgs[0] = "--changed"
	p.Articles()[0].Text = "changed"
	if again, _ := p.Role("warden"); again.ExtraArgs[0] != "--sandbox" {
		t.Errorf("the pack's role changed: %v", again.ExtraArgs)
	}
	if p.Articles()[0].Text == "changed" {
		t.Error("the pack's article changed")
	}
}

func TestWhatALibraryMayNotHoldIsRefusedWithItsFile(t *testing.T) {
	const conf = "window lead codex master\nwindow second codex second\n"
	for _, c := range []struct {
		name   string
		change func(fstest.MapFS)
		says   string
	}{
		{"no shared articles", func(f fstest.MapFS) { delete(f, "shared/constitution/articles/common.prompt") }, "shared/constitution/articles"},
		{"no packs", func(f fstest.MapFS) {
			for k := range f {
				if strings.HasPrefix(k, "packs/") {
					delete(f, k)
				}
			}
		}, "packs"},
		{"a file among the packs", func(f fstest.MapFS) { f["packs/notes.md"] = file("notes\n") }, "packs/notes.md"},
		{"a pack name in capitals", func(f fstest.MapFS) { f["packs/Big/swarmforge.conf"] = file(conf) }, "packs/Big"},
		{"no configuration", func(f fstest.MapFS) { delete(f, "packs/line/swarmforge.conf") }, "configuration of pack line"},
		{"a configuration the grammar refuses", func(f fstest.MapFS) {
			f["packs/line/swarmforge.conf"] = file(conf + "window third gpt third\n")
		}, `packs/line/swarmforge.conf: line 3: role "third": unknown agent "gpt"`},
		{"no constitution", func(f fstest.MapFS) { delete(f, "packs/line/constitution.prompt") }, "packs/line/constitution.prompt"},
		{"an empty constitution", func(f fstest.MapFS) { f["packs/line/constitution.prompt"] = file(" \n") }, "packs/line/constitution.prompt is empty"},
		{"a role without its file", func(f fstest.MapFS) { delete(f, "packs/line/roles/second.prompt") }, `packs/line/roles/second.prompt: role "second" has no role file`},
		{"a role file of no role", func(f fstest.MapFS) { f["packs/line/roles/third.prompt"] = file("third\n") }, "packs/line/roles/third.prompt: no role"},
		{"a role file in another case", func(f fstest.MapFS) {
			delete(f, "packs/line/roles/second.prompt")
			f["packs/line/roles/Second.prompt"] = file("second\n")
		}, "packs/line/roles/Second.prompt: no role"},
		{"a folder among the role files", func(f fstest.MapFS) { f["packs/line/roles/more/x.prompt"] = file("x\n") }, "packs/line/roles/more: no role"},
		{"a role file that is not text", func(f fstest.MapFS) { f["packs/line/roles/second.prompt"] = file("\xff\xfe\n") }, "packs/line/roles/second.prompt is not UTF-8"},
		{"a pack article of a shared name", func(f fstest.MapFS) {
			f["packs/line/constitution/articles/Common.prompt"] = file("mine\n")
		}, "packs/line/constitution/articles/Common.prompt: a pack may not carry"},
		{"an article that is no prompt", func(f fstest.MapFS) {
			f["packs/line/constitution/articles/readme.md"] = file("x\n")
		}, "packs/line/constitution/articles/readme.md: an article is a .prompt file"},
		{"an empty shared article", func(f fstest.MapFS) { f["shared/constitution/articles/common.prompt"] = file("") }, "shared/constitution/articles/common.prompt is empty"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fsys := library(conf, "lead", "second")
			c.change(fsys)
			_, err := pack.Open(fsys)
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("Open = %v, want an error that says %q", err, c.says)
			}
		})
	}
}

func TestAPackMayCarryNoArticleOfItsOwn(t *testing.T) {
	p := open(t, library("window lead codex master\n", "lead"))
	if got := p.Articles(); len(got) != 1 || got[0].Name != "common.prompt" || !got[0].Shared {
		t.Errorf("Articles = %+v, want the shared one alone", got)
	}
}
