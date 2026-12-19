package roleturn

import (
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/agent"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/types"
)

func TestARoleOnTheDefaultAgentRunsOnTheAppsDefault(t *testing.T) {
	role := pack.Role{Name: "maker", Agent: pack.DefaultAgent, ExtraArgs: []string{"--verbose"}}
	a, err := ForRole(role, types.AgentCodex)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != types.AgentCodex || len(a.ExtraArgs) != 1 || a.ExtraArgs[0] != "--verbose" {
		t.Errorf("ForRole = %+v, want codex with the role's arguments", a)
	}

	named, err := ForRole(pack.Role{Name: "maker", Agent: types.AgentCopilot}, types.AgentCodex)
	if err != nil || named.Name != types.AgentCopilot {
		t.Errorf("a role that names its agent runs on %s (%v), want copilot", named.Name, err)
	}
}

func TestARoleOnTheDefaultAgentNeedsADefault(t *testing.T) {
	role := pack.Role{Name: "maker", Agent: pack.DefaultAgent}
	for _, def := range []types.AgentName{"", pack.DefaultAgent, "unknown"} {
		if _, err := ForRole(role, def); err == nil {
			t.Errorf("ForRole with the default %q took the role", def)
		}
	}
}

func TestOnlyClaudeTakesAProvider(t *testing.T) {
	role := pack.Role{Name: "maker", Agent: pack.DefaultAgent, Provider: "other"}
	if a, err := ForRole(role, types.AgentClaude); err != nil || a.Provider != "other" {
		t.Errorf("a provider on the default agent claude: %+v, %v", a, err)
	}
	_, err := ForRole(role, types.AgentCodex)
	if err == nil || !strings.Contains(err.Error(), "only claude") {
		t.Errorf("a provider on the default agent codex: %v, want it refused", err)
	}
}

func TestResumesSaysWhatTheAdaptersSay(t *testing.T) {
	for _, info := range Agents() {
		a, err := agent.New(info.Name, info.Program, nil)
		if err != nil {
			t.Fatal(err)
		}
		if want := agent.SupportsSessionResume(a); info.Resumes != want {
			t.Errorf("%s resumes %t, its adapter says %t", info.Name, info.Resumes, want)
		}
		_ = a.Close()
	}
	for name, want := range map[types.AgentName]bool{
		types.AgentClaude:      true,
		types.AgentCodex:       true,
		types.AgentGrok:        true,
		types.AgentPi:          true,
		types.AgentAntigravity: true,
		types.AgentCopilot:     false,
		types.AgentOpenCode:    false,
		types.AgentRovoDev:     false,
		"acp:gemini":           false,
	} {
		if got := Resumes(name); got != want {
			t.Errorf("Resumes(%s) = %t, want %t", name, got, want)
		}
	}
}

func TestTheTokensOfAResumedCallAreItsOwn(t *testing.T) {
	prior := agent.TokenUsage{InputTokens: 100, OutputTokens: 40, Reported: true}
	resumed := call{resumed: true, prior: prior}

	var each Outcome
	tokens(&each, &agent.Result{Usage: agent.TokenUsage{InputTokens: 30, OutputTokens: 10, Reported: true}, UsageReported: true}, resumed)
	if each.Tokens.InputTokens != 30 || each.SessionTokens.InputTokens != 130 || each.SessionTokens.OutputTokens != 50 {
		t.Errorf("an agent that counts each call: %+v of %+v", each.Tokens, each.SessionTokens)
	}

	var whole Outcome
	tokens(&whole, &agent.Result{Usage: agent.TokenUsage{InputTokens: 130, OutputTokens: 50, Reported: true}, UsageReported: true, SessionUsageCumulative: true}, resumed)
	if whole.Tokens.InputTokens != 30 || whole.Tokens.OutputTokens != 10 || whole.SessionTokens.InputTokens != 130 {
		t.Errorf("an agent that counts the session: %+v of %+v", whole.Tokens, whole.SessionTokens)
	}

	var none Outcome
	tokens(&none, nil, resumed)
	if none.TokensReported || none.SessionTokens != prior {
		t.Errorf("an agent that reported nothing: %+v, reported %t", none.SessionTokens, none.TokensReported)
	}
}
