package handoff

import (
	"slices"
	"strings"
)

// catalog are the tools swarm_tool.sh knows in swarm-forge, which the
// articles of a pack may name.
var catalog = []string{
	"clj-mutate", "cloverage", "crap4clj", "crap4go", "crap4java", "dry4clj", "dry4go", "dry4java",
	"gherkin-mutator", "gherkin-parser", "ir-dry-checker", "mutate4go", "mutate4java", "speclj",
	"speclj-structure-check",
}

// ToolUsage is how swarm_tool.sh is called.
const ToolUsage = "Usage:\n  swarm_tool.sh require <tool>\n  swarm_tool.sh ensure <tool>"

// Tool answers swarm_tool.sh require and ensure. In swarm-forge they fetch
// a tool's source from its host and build it in the project. alamino
// fetches nothing for a role, and measures the quality of a card itself, so
// every tool of the catalog is missing and ensure makes none.
func Tool(action, tool string) error {
	name := strings.ToLower(tool)
	if !slices.Contains(catalog, name) {
		return refuse(1, "Unknown tool: %s\n\n%s\n\nTools: %s", tool, ToolUsage, strings.Join(catalog, ", "))
	}
	if action == "ensure" {
		return refuse(1, "UNAVAILABLE: %s\nalamino installs no tool for a role and fetches nothing: work with the tools the project's own setup provides.", name)
	}
	return refuse(1, "MISSING: %s\nalamino installs no tool for a role: work with the tools the project's own setup provides.", name)
}
