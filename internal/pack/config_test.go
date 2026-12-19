package pack

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/types"
)

func parse(t *testing.T, conf string) []Role {
	t.Helper()
	roles, err := ParseConfig([]byte(conf))
	if err != nil {
		t.Fatalf("ParseConfig: %v\n%s", err, conf)
	}
	return roles
}

func names(roles []Role) []string {
	out := make([]string, len(roles))
	for i, r := range roles {
		out[i] = r.Name
	}
	return out
}

func TestTheRolesAreReadInTheOrderOfTheirLines(t *testing.T) {
	roles := parse(t, "# a comment\n"+
		"\n"+
		"window drafter codex master\n"+
		"   # an indented comment\n"+
		"window Lint-Bot codex lint batch\n"+
		"window-invisible reviewer claude reviewer\n")
	if got, want := names(roles), []string{"drafter", "Lint-Bot", "reviewer"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("roles = %v, want %v", got, want)
	}
	if roles[1].Receive != ReceiveBatch || roles[0].Receive != ReceiveTask {
		t.Errorf("receive modes = %q, %q", roles[0].Receive, roles[1].Receive)
	}
}

func TestALineThatNamesNoModesTakesTaskAndForwardOnly(t *testing.T) {
	roles := parse(t, "window drafter grok master\n"+
		"window builder grok builder task --yolo\n"+
		"window polisher grok polisher task back-one\n"+
		"window keeper grok keeper batch back-all --allow-all-tools\n"+
		"window tail grok tail --flag value\n")
	want := []struct {
		receive     Receive
		propagation Propagation
		extra       []string
	}{
		{ReceiveTask, ForwardOnly, nil},
		{ReceiveTask, ForwardOnly, []string{"--yolo"}},
		{ReceiveTask, BackOne, nil},
		{ReceiveBatch, BackAll, []string{"--allow-all-tools"}},
		{ReceiveTask, ForwardOnly, []string{"--flag", "value"}},
	}
	for i, w := range want {
		r := roles[i]
		if r.Receive != w.receive || r.Propagation != w.propagation || !reflect.DeepEqual(r.ExtraArgs, w.extra) {
			t.Errorf("%s = %q %q %q, want %q %q %q", r.Name, r.Receive, r.Propagation, r.ExtraArgs, w.receive, w.propagation, w.extra)
		}
	}
}

func TestEachFieldOfALineIsKept(t *testing.T) {
	roles := parse(t, "window-invisible drafter Claude master provider=deepseek batch back-one --yolo\n"+
		"window builder default builder\n"+
		"window idle codex none\n")
	want := []Role{
		{Name: "drafter", Agent: types.AgentClaude, Provider: "deepseek", Worktree: "master", Receive: ReceiveBatch, Propagation: BackOne, ExtraArgs: []string{"--yolo"}},
		{Name: "builder", Agent: DefaultAgent, Worktree: "builder", Visible: true, Receive: ReceiveTask, Propagation: ForwardOnly},
		{Name: "idle", Agent: types.AgentCodex, Worktree: "none", Visible: true, Receive: ReceiveTask, Propagation: ForwardOnly},
	}
	if !reflect.DeepEqual(roles, want) {
		t.Fatalf("roles =\n%+v\nwant\n%+v", roles, want)
	}
}

func TestAProviderMayStandBeforeTheModes(t *testing.T) {
	roles := parse(t, "window drafter claude master\n"+
		"window builder claude builder provider=deepseek batch back-one\n"+
		"window keeper default keeper batch --yolo provider=local.v2\n")
	if r := roles[1]; r.Provider != "deepseek" || r.Receive != ReceiveBatch || r.Propagation != BackOne || r.ExtraArgs != nil {
		t.Errorf("builder = %+v", r)
	}
	if r := roles[2]; r.Provider != "local.v2" || !reflect.DeepEqual(r.ExtraArgs, []string{"--yolo"}) {
		t.Errorf("keeper = %+v", r)
	}
}

func TestLineEndingsAndTabsDoNotChangeTheRoles(t *testing.T) {
	unix := parse(t, "window drafter codex master\nwindow builder codex builder batch back-all\n")
	windows := parse(t, "window drafter codex master\r\n\twindow\tbuilder  codex\tbuilder batch\tback-all \r\n")
	if !reflect.DeepEqual(unix, windows) {
		t.Fatalf("CRLF and tabs read as %+v, want %+v", windows, unix)
	}
}

func TestWhatTheGrammarDoesNotAllowIsRefusedWithItsLine(t *testing.T) {
	for _, c := range []struct {
		name, conf, says string
		line             int
	}{
		{"empty", "# only a comment\n\n", "names no role", 0},
		{"no master", "window drafter codex drafter\n", "master", 0},
		{"two masters", "window drafter codex master\nwindow builder codex master\n", "master", 2},
		{"duplicate role", "window drafter codex master\nwindow drafter codex other\n", `role "drafter" is already named on line 1`, 2},
		{"duplicate role in another case", "window drafter codex master\nwindow Drafter codex other\n", "already named", 2},
		{"duplicate worktree", "window drafter codex master\nwindow a codex shared\nwindow b codex shared\n", `worktree "shared"`, 3},
		{"short line", "window drafter codex\n", "a role line is", 1},
		{"unknown directive", "pane drafter codex master\n", `unknown directive "pane"`, 1},
		{"underscore in role", "window draft_er codex master\n", `role name "draft_er"`, 1},
		{"slash in role", "window ../drafter codex master\n", "role name", 1},
		{"unknown agent", "window drafter gpt master\n", `unknown agent "gpt"`, 1},
		{"worktree with a slash", "window drafter codex master\nwindow builder codex a/b\n", `worktree "a/b"`, 2},
		{"dot worktree", "window drafter codex master\nwindow builder codex ..\n", `worktree ".."`, 2},
		{"receive after propagation", "window drafter codex master back-one batch\n", `"batch" is out of place`, 1},
		{"receive twice", "window drafter codex master task batch\n", `"batch" is out of place`, 1},
		{"propagation twice", "window drafter codex master back-one back-all\n", `"back-all" is out of place`, 1},
		{"mode after an extra argument", "window drafter codex master --yolo batch\n", `"batch" is out of place`, 1},
		{"trailing comment", "window drafter codex master # the first role\n", "comment must be on a line of its own", 1},
		{"two providers", "window drafter claude master provider=a provider=b\n", "one provider at most", 1},
		{"empty provider", "window drafter claude master provider=\n", `provider ""`, 1},
		{"provider with a slash", "window drafter claude master provider=../x\n", `provider "../x"`, 1},
		{"provider on another agent", "window drafter codex master provider=deepseek\n", "only for claude", 1},
		{"not text", "window drafter codex master \xff\n", "not UTF-8", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseConfig([]byte(c.conf))
			var ce *ConfigError
			if !errors.As(err, &ce) {
				t.Fatalf("err = %v, want a ConfigError", err)
			}
			if ce.Line != c.line || !strings.Contains(ce.Message, c.says) {
				t.Errorf("err = line %d %q, want line %d and %q", ce.Line, ce.Message, c.line, c.says)
			}
		})
	}
}

func TestTheWorktreeNoneMayBeGivenToManyRoles(t *testing.T) {
	roles := parse(t, "window drafter codex master\nwindow a codex none\nwindow b codex none\n")
	if len(roles) != 3 {
		t.Fatalf("roles = %v", names(roles))
	}
}
