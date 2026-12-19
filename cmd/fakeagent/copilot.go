package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// runCopilot speaks the copilot CLI's non-interactive wire: the prompt on
// standard input and JSONL events on standard output, an assistant message
// and a result with the exit code. Copilot keeps no session alamino can
// resume, so the fake has none either.
func runCopilot(args []string, promptReader io.Reader, scenario *Scenario) int {
	prompt, err := io.ReadAll(promptReader)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fakeagent: copilot prompt: %v\n", err)
		return 1
	}
	logInvocation("copilot", string(prompt), args)

	action := scenario.Match(string(prompt))
	if err := applyAction(action); err != nil {
		return 1
	}

	enc := json.NewEncoder(os.Stdout)
	text := action.textOrDefault()
	if action.hasStructuredOutput() {
		text = string(action.structuredJSON())
	}
	_ = enc.Encode(map[string]any{
		"type": "assistant.message",
		"data": map[string]any{"content": text, "outputTokens": 50},
	})
	_ = enc.Encode(map[string]any{"type": "result", "exitCode": 0})
	return 0
}
