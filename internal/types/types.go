// Package types holds the names shared by the agent adapters and their configuration.
package types

import "strings"

// AgentName identifies a supported agent backend. Explicit ACP targets use
// dynamic acp:<target> values; first-class ACP aliases have constants below.
type AgentName string

const (
	AgentAuto        AgentName = "auto"
	AgentClaude      AgentName = "claude"
	AgentCodex       AgentName = "codex"
	AgentGrok        AgentName = "grok"
	AgentRovoDev     AgentName = "rovodev"
	AgentOpenCode    AgentName = "opencode"
	AgentPi          AgentName = "pi"
	AgentCopilot     AgentName = "copilot"
	AgentCursor      AgentName = "cursor"
	AgentDevin       AgentName = "devin"
	AgentAntigravity AgentName = "antigravity"
)

// ACPAlias describes a first-class agent name that resolves to an ACP target.
type ACPAlias struct {
	Name           AgentName
	Target         string
	DefaultCommand string
}

var acpAliases = []ACPAlias{
	{Name: AgentCursor, Target: "cursor", DefaultCommand: "cursor-agent acp"},
	{Name: AgentDevin, Target: "devin", DefaultCommand: "devin acp"},
}

// ACPAliasFor returns the ACP alias metadata for a first-class agent name.
func ACPAliasFor(name AgentName) (ACPAlias, bool) {
	for _, alias := range acpAliases {
		if alias.Name == name {
			return alias, true
		}
	}
	return ACPAlias{}, false
}

// ACPAliasForTarget returns the ACP alias metadata for a raw ACP target.
func ACPAliasForTarget(target string) (ACPAlias, bool) {
	for _, alias := range acpAliases {
		if alias.Target == target {
			return alias, true
		}
	}
	return ACPAlias{}, false
}

// ACPAliases returns all first-class ACP aliases.
func ACPAliases() []ACPAlias {
	out := make([]ACPAlias, len(acpAliases))
	copy(out, acpAliases)
	return out
}

// DefaultCommandBinary returns the executable named by the alias default command.
func (a ACPAlias) DefaultCommandBinary() string {
	fields := strings.Fields(a.DefaultCommand)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// ACPTargetFor resolves the ACP target an agent name drives: the alias target
// for a first-class alias, or the parsed target of an explicit acp:<target>
// name. Returns false for non-ACP agent names.
func ACPTargetFor(name AgentName) (string, bool) {
	if alias, ok := ACPAliasFor(name); ok {
		return alias.Target, true
	}
	value := string(name)
	if !strings.HasPrefix(value, "acp:") {
		return "", false
	}
	target := strings.TrimPrefix(value, "acp:")
	if target == "" || strings.ContainsAny(target, " \t\r\n") {
		return "", false
	}
	return target, true
}

func CanonicalAgentName(name AgentName) AgentName {
	if target, ok := ACPTargetFor(name); ok {
		return AgentName("acp:" + target)
	}
	return name
}

// ACPRawCommand resolves the raw command acpx runs for an ACP target: a
// registry override is trimmed and wins when non-blank, otherwise the alias
// default command is used.
// Empty means acpx dispatches the target through its own registry.
func ACPRawCommand(target string, overrides map[string]string) string {
	if override := strings.TrimSpace(overrides[target]); override != "" {
		return override
	}
	if alias, ok := ACPAliasForTarget(target); ok {
		return alias.DefaultCommand
	}
	return ""
}
