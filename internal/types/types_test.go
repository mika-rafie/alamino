package types

import "testing"

func TestACPAliasFor(t *testing.T) {
	for _, tt := range []struct {
		name       AgentName
		target     string
		command    string
		commandBin string
	}{
		{name: AgentCursor, target: "cursor", command: "cursor-agent acp", commandBin: "cursor-agent"},
		{name: AgentDevin, target: "devin", command: "devin acp", commandBin: "devin"},
	} {
		t.Run(string(tt.name), func(t *testing.T) {
			alias, ok := ACPAliasFor(tt.name)
			if !ok {
				t.Fatalf("%s should be registered as an ACP alias", tt.name)
			}
			if alias.Target != tt.target {
				t.Fatalf("target = %q, want %s", alias.Target, tt.target)
			}
			if alias.DefaultCommand != tt.command {
				t.Fatalf("default command = %q, want %s", alias.DefaultCommand, tt.command)
			}
			if alias.DefaultCommandBinary() != tt.commandBin {
				t.Fatalf("default command binary = %q, want %s", alias.DefaultCommandBinary(), tt.commandBin)
			}
			targetAlias, ok := ACPAliasForTarget(tt.target)
			if !ok {
				t.Fatalf("%s target should resolve to an ACP alias", tt.target)
			}
			if targetAlias.Name != tt.name {
				t.Fatalf("target alias name = %q, want %q", targetAlias.Name, tt.name)
			}
		})
	}

	aliases := ACPAliases()
	if len(aliases) != 2 || aliases[0].Name != AgentCursor || aliases[1].Name != AgentDevin {
		t.Fatalf("aliases = %v, want cursor then devin", aliases)
	}
	aliases[0].Target = "mutated"
	alias, _ := ACPAliasFor(AgentCursor)
	if alias.Target != "cursor" {
		t.Fatalf("ACPAliases should return a copy, target = %q", alias.Target)
	}
}

func TestACPTargetFor(t *testing.T) {
	tests := []struct {
		name       string
		agent      AgentName
		wantTarget string
		wantOK     bool
	}{
		{name: "alias name", agent: AgentCursor, wantTarget: "cursor", wantOK: true},
		{name: "explicit acp alias target", agent: "acp:cursor", wantTarget: "cursor", wantOK: true},
		{name: "devin alias name", agent: AgentDevin, wantTarget: "devin", wantOK: true},
		{name: "explicit acp devin target", agent: "acp:devin", wantTarget: "devin", wantOK: true},
		{name: "explicit acp target", agent: "acp:gemini", wantTarget: "gemini", wantOK: true},
		{name: "native agent", agent: AgentClaude, wantTarget: "", wantOK: false},
		{name: "empty target", agent: "acp:", wantTarget: "", wantOK: false},
		{name: "whitespace in target", agent: "acp:foo bar", wantTarget: "", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target, ok := ACPTargetFor(tt.agent)
			if target != tt.wantTarget || ok != tt.wantOK {
				t.Fatalf("ACPTargetFor(%q) = (%q, %v), want (%q, %v)", tt.agent, target, ok, tt.wantTarget, tt.wantOK)
			}
		})
	}
}

func TestACPRawCommand(t *testing.T) {
	tests := []struct {
		name      string
		target    string
		overrides map[string]string
		want      string
	}{
		{name: "alias default without overrides", target: "cursor", overrides: nil, want: "cursor-agent acp"},
		{name: "override wins over alias default", target: "cursor", overrides: map[string]string{"cursor": "/opt/cursor/cursor-agent acp"}, want: "/opt/cursor/cursor-agent acp"},
		{name: "override is trimmed", target: "cursor", overrides: map[string]string{"cursor": "  cursor-agent acp  "}, want: "cursor-agent acp"},
		{name: "blank override falls back to alias default", target: "cursor", overrides: map[string]string{"cursor": " \t"}, want: "cursor-agent acp"},
		{name: "devin alias default without overrides", target: "devin", overrides: nil, want: "devin acp"},
		{name: "override wins over devin alias default", target: "devin", overrides: map[string]string{"devin": "devin acp --model claude-opus-5-5-high"}, want: "devin acp --model claude-opus-5-5-high"},
		{name: "blank override falls back to devin alias default", target: "devin", overrides: map[string]string{"devin": " \t"}, want: "devin acp"},
		{name: "unknown target without override", target: "gemini", overrides: nil, want: ""},
		{name: "blank override for unknown target", target: "gemini", overrides: map[string]string{"gemini": "   "}, want: ""},
		{name: "override for unknown target", target: "gemini", overrides: map[string]string{"gemini": "node /tmp/mock-acp.mjs"}, want: "node /tmp/mock-acp.mjs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ACPRawCommand(tt.target, tt.overrides); got != tt.want {
				t.Fatalf("ACPRawCommand(%q, %v) = %q, want %q", tt.target, tt.overrides, got, tt.want)
			}
		})
	}
}
