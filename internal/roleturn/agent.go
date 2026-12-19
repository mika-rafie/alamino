package roleturn

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/mika-rafie/alamino/internal/agent"
	"github.com/mika-rafie/alamino/internal/agentcfg"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/types"
)

// Agent is the agent a role runs on, with the settings of that role.
type Agent struct {
	// Name is the agent, never pack.DefaultAgent: ForRole resolves that.
	Name types.AgentName
	// Model and Effort are the role's settings. Empty leaves the agent on
	// its own default, and a knob the agent cannot express is refused.
	Model  string
	Effort agentcfg.Effort
	// ExtraArgs are the arguments the pack's line gives the agent. They
	// reach it as arguments, never through a shell.
	ExtraArgs []string
	// Provider is the NAME of the line's provider=NAME token. Only claude
	// takes one: it runs with --settings .claude/providers/NAME.json of the
	// card's worktree, which must be there.
	Provider string
}

// ForRole gives the agent a role of a pack runs on. A role on
// pack.DefaultAgent runs on defaultAgent, the agent the app is set to use by
// default. A role that names a provider is refused when its agent is not
// claude, because only claude takes a provider's settings file.
func ForRole(role pack.Role, defaultAgent types.AgentName) (Agent, error) {
	name := role.Agent
	if name == pack.DefaultAgent {
		if defaultAgent == "" {
			return Agent{}, fmt.Errorf("the role %s runs on the default agent, and no default agent is set", role.Name)
		}
		if defaultAgent == pack.DefaultAgent || !agentcfg.Known(defaultAgent) {
			return Agent{}, fmt.Errorf("the default agent %q is not an agent alamino knows", defaultAgent)
		}
		name = defaultAgent
	}
	a := Agent{Name: name, ExtraArgs: slices.Clone(role.ExtraArgs), Provider: role.Provider}
	if err := a.check(); err != nil {
		return Agent{}, fmt.Errorf("the role %s: %w", role.Name, err)
	}
	return a, nil
}

// providerName is the grammar of a provider's name in internal/pack.
var providerName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// check refuses an agent alamino cannot run as a role.
func (a Agent) check() error {
	switch {
	case a.Name == "" || a.Name == pack.DefaultAgent:
		return errors.New("no agent is named")
	case !agentcfg.Known(a.Name):
		return fmt.Errorf("%q is not an agent alamino knows", a.Name)
	case a.Provider != "" && a.Name != types.AgentClaude:
		return fmt.Errorf("provider=%s is set, which only claude takes, and the agent is %s", a.Provider, a.Name)
	case a.Provider != "" && !providerName.MatchString(a.Provider):
		return fmt.Errorf("%q is not the name of a provider", a.Provider)
	}
	return agentcfg.Validate(a.Name, agentcfg.Profile{Model: a.Model, Effort: a.Effort})
}

// ProviderSettings is the settings file of a provider in a card's worktree,
// as swarm-forge names it: .claude/providers/NAME.json.
func ProviderSettings(worktree, provider string) string {
	return filepath.Join(worktree, ".claude", "providers", provider+".json")
}

// providerError is a provider whose settings file is not in the worktree.
// It is the person's to fix, so the run fails with it as its reason.
type providerError struct{ reason string }

func (e *providerError) Error() string { return e.reason }

// args are the arguments the agent is started with besides the ones its
// adapter adds: the pack's, then --settings for a provider.
func (a Agent) args(worktree string) ([]string, error) {
	args := slices.Clone(a.ExtraArgs)
	if a.Provider == "" {
		return args, nil
	}
	file := ProviderSettings(worktree, a.Provider)
	info, err := os.Stat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, &providerError{fmt.Sprintf("the settings file .claude/providers/%s.json of the provider %s is not in the card's worktree", a.Provider, a.Provider)}
	case err != nil:
		return nil, &providerError{fmt.Sprintf("the settings file .claude/providers/%s.json of the provider %s cannot be read: %v", a.Provider, a.Provider, err)}
	case !info.Mode().IsRegular():
		return nil, &providerError{fmt.Sprintf(".claude/providers/%s.json of the provider %s is not a file", a.Provider, a.Provider)}
	}
	return append(args, "--settings", file), nil
}

// Resumes reports whether an agent can continue a session in a later run, as
// its adapter in internal/agent says. A run of an agent that cannot is
// continued by a new run with the prompt the caller gives for that.
func Resumes(name types.AgentName) bool {
	a, err := agent.New(name, Program(name), nil)
	if err != nil {
		return false
	}
	defer a.Close()
	return agent.SupportsSessionResume(a)
}

// AgentInfo is what the settings show of an agent a role can run on.
type AgentInfo struct {
	Name    types.AgentName
	Program string
	Resumes bool
}

// Agents lists every agent a role can name, with the program it is started
// as and whether it resumes a session. ACP targets, which are named as
// acp:<target>, are not listed.
func Agents() []AgentInfo {
	names := agentcfg.Agents()
	out := make([]AgentInfo, 0, len(names))
	for _, name := range names {
		out = append(out, AgentInfo{Name: name, Program: Program(name), Resumes: Resumes(name)})
	}
	return out
}

// programs are the programs the agents are started as, when the runner is
// given no other.
var programs = map[types.AgentName]string{
	types.AgentClaude:      "claude",
	types.AgentCodex:       "codex",
	types.AgentGrok:        "grok",
	types.AgentRovoDev:     "acli",
	types.AgentOpenCode:    "opencode",
	types.AgentPi:          "pi",
	types.AgentCopilot:     "copilot",
	types.AgentAntigravity: "agy",
}

// Program is the program an agent is started as, found on the PATH of the
// program that runs it. Every ACP target is started through acpx.
func Program(name types.AgentName) string {
	if _, ok := types.ACPTargetFor(name); ok {
		return "acpx"
	}
	if program, ok := programs[name]; ok {
		return program
	}
	return string(name)
}
