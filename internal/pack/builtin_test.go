package pack_test

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/pack"
)

func builtin(t *testing.T) *pack.Library {
	t.Helper()
	lib, err := pack.Builtin()
	if err != nil {
		t.Fatalf("the packs both programs carry do not open: %v", err)
	}
	return lib
}

// The roles of each pack, as its swarmforge.conf at the pin names them.
func TestTheCarriedPacksGiveTheRolesOfTheirConfigurations(t *testing.T) {
	type role struct {
		name        string
		receive     pack.Receive
		propagation pack.Propagation
	}
	want := map[string][]role{
		"two-pack": {
			{"coder", pack.ReceiveTask, pack.ForwardOnly},
			{"cleaner", pack.ReceiveBatch, pack.BackOne},
		},
		"four-pack": {
			{"specifier", pack.ReceiveTask, pack.ForwardOnly},
			{"coder", pack.ReceiveTask, pack.ForwardOnly},
			{"refactorer", pack.ReceiveTask, pack.BackOne},
			{"architect", pack.ReceiveBatch, pack.BackAll},
		},
		"six-pack": {
			{"specifier", pack.ReceiveTask, pack.ForwardOnly},
			{"coder", pack.ReceiveTask, pack.ForwardOnly},
			{"cleaner", pack.ReceiveBatch, pack.BackOne},
			{"architect", pack.ReceiveBatch, pack.BackAll},
			{"hardender", pack.ReceiveBatch, pack.ForwardOnly},
			{"QA", pack.ReceiveBatch, pack.BackAll},
		},
	}
	entry := map[string]string{"two-pack": "coder", "four-pack": "specifier", "six-pack": "specifier"}

	lib := builtin(t)
	if got := lib.Names(); !reflect.DeepEqual(got, []string{"four-pack", "six-pack", "two-pack"}) {
		t.Fatalf("Names = %v", got)
	}
	for name, roles := range want {
		p, _ := lib.Pack(name)
		var got []role
		for _, r := range p.Roles() {
			got = append(got, role{r.Name, r.Receive, r.Propagation})
			if r.Agent != pack.DefaultAgent || len(r.ExtraArgs) != 0 || r.Provider != "" {
				t.Errorf("%s %s: agent %q, provider %q, extra %v, want the default agent alone", name, r.Name, r.Agent, r.Provider, r.ExtraArgs)
			}
			if text, ok := p.RolePrompt(r.Name); !ok || strings.TrimSpace(text) == "" {
				t.Errorf("%s %s has no role file", name, r.Name)
			}
		}
		if !reflect.DeepEqual(got, roles) {
			t.Errorf("%s roles = %v, want %v", name, got, roles)
		}
		if got := p.Entry().Name; got != entry[name] {
			t.Errorf("%s starts with %q, want %q", name, got, entry[name])
		}
	}
}

func TestEveryCarriedPackHasTheSharedArticlesAndItsProjectArticle(t *testing.T) {
	lib := builtin(t)
	for _, name := range lib.Names() {
		p, _ := lib.Pack(name)
		shared, own := []string{}, []string{}
		for _, a := range p.Articles() {
			if a.Shared {
				shared = append(shared, a.Name)
			} else {
				own = append(own, a.Name)
			}
		}
		if !reflect.DeepEqual(shared, []string{"engineering.prompt", "handoffs.prompt", "workflow.prompt"}) {
			t.Errorf("%s shared articles = %v", name, shared)
		}
		if !strings.Contains(strings.Join(own, " "), "project.prompt") {
			t.Errorf("%s has no project.prompt of its own: %v", name, own)
		}
		if strings.TrimSpace(p.Constitution()) == "" {
			t.Errorf("%s has no constitution", name)
		}
	}
}

func TestEachSourceIsPinnedToAWholeCommitAndWrittenWhereTheLibraryReads(t *testing.T) {
	commit := regexp.MustCompile(`^[0-9a-f]{40}$`)
	lib := builtin(t)
	packs := 0
	for _, s := range pack.Sources {
		if !commit.MatchString(s.Commit) {
			t.Errorf("%s is pinned to %q, which is not a whole commit", s.Into, s.Commit)
		}
		if name, ok := strings.CutPrefix(s.Into, pack.PacksDir+"/"); ok {
			packs++
			if _, found := lib.Pack(name); !found {
				t.Errorf("%s is copied, and the library has no pack %s", s.Into, name)
			}
		} else if s.Into != pack.SharedDir+"/"+pack.ArticlesDir {
			t.Errorf("%s is neither a pack nor the shared articles", s.Into)
		}
	}
	if packs != len(lib.Names()) {
		t.Errorf("%d packs are copied and the library holds %v", packs, lib.Names())
	}
}
