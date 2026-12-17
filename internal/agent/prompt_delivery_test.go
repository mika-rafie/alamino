package agent

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// deliveryTestPrompt is a multi-line prompt with the characters that a wrong
// delivery path damages: newlines, backticks, quotes, a dollar sign and an
// absolute path. The adapter tests send it and assert the agent received it
// whole.
func deliveryTestPrompt(workDir string) string {
	return "Do the assigned work.\n" +
		"- Work only under this exact path: " + workDir + "\n" +
		"- The worktree's `.git` is a pointer file, not a directory.\n" +
		"- Keep \"quoted\" text, 'single quotes' and $HOME as they are.\n"
}

// assertDeliveredPrompt checks that got still carries the lines of
// deliveryTestPrompt an adapter is most likely to mangle.
func assertDeliveredPrompt(t *testing.T, got string) {
	t.Helper()
	for _, want := range []string{
		"Do the assigned work.",
		"The worktree's `.git` is a pointer file, not a directory.",
		"Keep \"quoted\" text, 'single quotes' and $HOME as they are.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("delivered prompt is missing %q", want)
		}
	}
}

// Exercise stdin, argv, and prompt-file delivery through real adapter spawns
// with synthetic CLI responses. HTTP delivery is covered by the OpenCode and
// RovoDev full-flow tests.
func TestPromptDelivery_Native(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixtures require POSIX sh")
	}
	for _, tc := range []struct {
		name     string
		newAgent func(string) Agent
		capture  string
		response string
	}{
		{"claude", func(bin string) Agent { return &claudeAgent{bin: bin} }, "cat > captured", `{"type":"result","subtype":"success","is_error":false,"result":"done"}`},
		{"codex", func(bin string) Agent { return &codexAgent{bin: bin} }, "cat > captured", `{"type":"item.completed","item":{"type":"agent_message","text":"done"}}`},
		{"grok", func(bin string) Agent { return &grokAgent{bin: bin} }, `previous=""
for arg do
  if [ "$previous" = "--prompt-file" ]; then cat "$arg" > captured; fi
  previous="$arg"
done`, `{"type":"result","subtype":"success","is_error":false,"result":"done"}`},
		{"pi", func(bin string) Agent { return &piAgent{bin: bin} }, "cat > captured", `{"type":"agent_end","messages":[{"role":"assistant","content":[{"type":"text","text":"done"}]}]}`},
		{"copilot", func(bin string) Agent { return &copilotAgent{bin: bin} }, "cat > captured", `{"type":"assistant.message","data":{"content":"done"}}`},
		{"antigravity", func(bin string) Agent { return &antigravityAgent{bin: bin} }, `printf '%s\n' "$@" > captured`, `{"event":"result","result":{"status":"SUCCESS","response":"done"}}`},
		{"acp", func(bin string) Agent { return &acpxAgent{bin: bin, target: "gemini"} }, "cat > captured", `{"method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","text":"done"}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "fake-agent")
			script := "#!/bin/sh\nset -eu\n" + tc.capture + "\nprintf '%s\\n' '" + tc.response + "'\n"
			if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			prompt := deliveryTestPrompt(dir)
			a := WithSteering(tc.newAgent(bin))
			t.Cleanup(func() { _ = a.Close() })
			if _, err := a.Run(context.Background(), RunOpts{Prompt: prompt, CWD: dir}); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "captured"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(got), WorktreeSteering()+prompt) {
				t.Fatal("adapter did not deliver the complete steered prompt")
			}
			assertDeliveredPrompt(t, string(got))
		})
	}
}

func TestPromptDelivery_OpenCodeV2(t *testing.T) {
	f := &opencodeV2Fixture{pages: []string{v2Page(`{"summary":"done"}`)}, defaultModel: true}
	a := v2Agent(f.server(t))
	dir := t.TempDir()
	prompt := deliveryTestPrompt(dir)
	if _, err := a.Run(context.Background(), RunOpts{Prompt: prompt, CWD: dir}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.prompt, prompt) {
		t.Fatal("OpenCode V2 did not receive the complete prompt")
	}
	assertDeliveredPrompt(t, f.prompt)
}
