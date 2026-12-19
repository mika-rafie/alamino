// fakeagent is a deterministic stand-in for the real Claude, Codex, Grok,
// OpenCode, Pi, Copilot, and Antigravity CLIs, and for `gh`, for tests that must not
// reach a real agent or github.com. As gh it answers for the repository of
// internal/fakegh, and for nothing without one. One binary is compiled and
// then symlinked (or copied) under each dispatch name; Antigravity is linked as both
// `antigravity` and its probed binary name `agy`. argv[0]'s basename selects
// which wire protocol to speak.
//
// All agent invocations are appended to $FAKEAGENT_LOG (one JSON object per
// line) so tests can assert on exactly which prompts were issued.
//
// Behaviour is driven by $FAKEAGENT_SCENARIO (a YAML file). When unset the
// agent changes nothing and answers "done" (see defaultScenario).
//
// With $FAKEAGENT_FIXTURE set to a fixture root (the recordings checked in
// under cmd/fakeagent/fixtures), claude, codex, antigravity and opencode
// replay a recorded real wire envelope with the scenario's content spliced
// in, instead of a synthetic one.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mika-rafie/alamino/internal/fakegh"
)

// warmUp is standin.WarmUp. A test that builds fakeagent runs each copy once
// with it (standin.Copy), so macOS checks the new program before the test times
// anything. It is spelled out because a program does not link the testing
// helpers.
const warmUp = "--alamino-test-warm-up"

func main() {
	os.Exit(run(os.Args))
}

func run(argv []string) int {
	name := agentNameFromArgv0(argv[0])
	args := argv[1:]
	if len(args) == 1 && args[0] == warmUp {
		return 0
	}

	scenario, err := loadScenario(os.Getenv("FAKEAGENT_SCENARIO"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "fakeagent: scenario: %v\n", err)
		return 1
	}

	switch name {
	case "claude":
		return runClaude(args, os.Stdin, scenario)
	case "codex":
		return runCodex(args, os.Stdin, scenario)
	case "grok":
		return runGrok(args, scenario)
	case "pi":
		return runPi(args, os.Stdin, scenario)
	case "antigravity", "agy":
		return runAgy(args, scenario)
	case "opencode":
		return runOpencode(args, scenario)
	case "copilot":
		return runCopilot(args, os.Stdin, scenario)
	case backgroundName:
		return runBackground(args)
	case "gh":
		return fakegh.Run(args, os.Stdin, os.Stdout, os.Stderr)
	default:
		fmt.Fprintf(os.Stderr, "fakeagent: invoked under unknown name %q (argv[0]=%q)\n", name, argv[0])
		return 2
	}
}

func argAfter(args []string, flag string) string {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func agentNameFromArgv0(arg0 string) string {
	base := filepath.Base(arg0)
	base = strings.TrimSuffix(base, ".exe")
	return base
}
