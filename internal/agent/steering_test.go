package agent

import (
	"context"
	"strings"
	"testing"
)

// recordingAgent captures the RunOpts it was invoked with.
type recordingAgent struct {
	name      string
	gotOpts   RunOpts
	runCalls  int
	closed    bool
	resumable bool
}

func (r *recordingAgent) Name() string { return r.name }

func (r *recordingAgent) Run(_ context.Context, opts RunOpts) (*Result, error) {
	r.runCalls++
	r.gotOpts = opts
	return &Result{Text: "ok"}, nil
}

func (r *recordingAgent) Close() error {
	r.closed = true
	return nil
}

func (r *recordingAgent) SupportsSessionResume() bool { return r.resumable }

func TestWithSteering_PrependsPreamble(t *testing.T) {
	inner := &recordingAgent{name: "claude"}
	steered := WithSteering(inner)

	const userPrompt = "Fix the failing test in foo_test.go"
	if _, err := steered.Run(context.Background(), RunOpts{Prompt: userPrompt, CWD: "/tmp/wt"}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if !strings.HasPrefix(inner.gotOpts.Prompt, WorktreeSteering()) {
		t.Errorf("prompt did not start with steering preamble:\n%q", inner.gotOpts.Prompt)
	}
	if !strings.HasSuffix(inner.gotOpts.Prompt, userPrompt) {
		t.Errorf("original prompt not preserved at end:\n%q", inner.gotOpts.Prompt)
	}
	// Other opts must pass through untouched.
	if inner.gotOpts.CWD != "/tmp/wt" {
		t.Errorf("CWD = %q, want /tmp/wt", inner.gotOpts.CWD)
	}
}

func TestWithSteering_PassesThroughNameAndClose(t *testing.T) {
	inner := &recordingAgent{name: "codex"}
	steered := WithSteering(inner)

	if steered.Name() != "codex" {
		t.Errorf("Name() = %q, want codex", steered.Name())
	}
	if err := steered.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !inner.closed {
		t.Error("Close() did not propagate to inner agent")
	}
}

func TestWithSteering_DoesNotDoubleWrap(t *testing.T) {
	inner := &recordingAgent{name: "pi"}
	once := WithSteering(inner)
	twice := WithSteering(once)

	const userPrompt = "do the thing"
	if _, err := twice.Run(context.Background(), RunOpts{Prompt: userPrompt}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := strings.Count(inner.gotOpts.Prompt, WorktreeSteering()); got != 1 {
		t.Errorf("steering preamble appeared %d times, want 1:\n%q", got, inner.gotOpts.Prompt)
	}
}

func TestWithSteering_ForwardsSessionCapability(t *testing.T) {
	steered := WithSteering(&recordingAgent{name: "codex", resumable: true})
	if !SupportsSessionResume(steered) {
		t.Fatal("steered resumable agent must remain resumable")
	}
}

// TestWorktreeSteering_NamesNoOutOfWorktreeWriteLocation pins that the
// preamble grants no out-of-worktree write location of its own: the only
// writes it allows outside the worktree are the toolchain's incidental temp
// and cache files.
func TestWorktreeSteering_NamesNoOutOfWorktreeWriteLocation(t *testing.T) {
	preamble := WorktreeSteering()
	if strings.Contains(preamble, "%!") || strings.Contains(preamble, "%s") {
		t.Fatalf("steering preamble carries an unfilled placeholder:\n%s", preamble)
	}
	if strings.Contains(preamble, "only allowed out-of-worktree writes") {
		t.Fatalf("steering preamble still grants a write location outside the worktree:\n%s", preamble)
	}
	if !strings.Contains(preamble, "every other intentional write must stay inside the worktree") {
		t.Fatalf("steering preamble dropped the write boundary:\n%s", preamble)
	}
}

func TestWorktreeSteering_AllowsEphemeralToolchainWrites(t *testing.T) {
	preamble := WorktreeSteering()
	prompt := strings.ToLower(preamble)
	for _, want := range []string{"ephemeral", "toolchain", "temp", "cache"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("steering preamble does not mention %q writes:\n%s", want, preamble)
		}
	}
}

func TestWorktreeSteering_DescribesSoftBoundary(t *testing.T) {
	preamble := WorktreeSteering()
	prompt := strings.ToLower(preamble)
	for _, want := range []string{"soft boundary", "prompt steering", "not true enforcement"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("steering preamble does not mention %q:\n%s", want, preamble)
		}
	}
}

// TestWorktreeSteering_BoundsHostFilesystemSearch pins the host-search boundary
// added after an agent-authored `find / -maxdepth 4` blocked in a macOS
// automount at 0% CPU until the run's time limit expired. The preamble that
// allows out-of-worktree reads must name whole-root searches as disallowed
// (including the exact `find /` shape and the `mdfind /` spotlight variant),
// keep bounded worktree and repo-local reads allowed, and spell out a
// missing-tool fallback that suits any role: report the missing tool in the
// role's own normal result.
func TestWorktreeSteering_BoundsHostFilesystemSearch(t *testing.T) {
	preamble := WorktreeSteering()
	normalized := strings.Join(strings.Fields(preamble), " ")
	for _, want := range []string{
		"Do not search the host filesystem",
		"Never run a filesystem-wide search such as `find /` or `mdfind /`",
		"never hunt the machine for an installed tool",
		"does not make a whole-root search bounded",
		"Bounded searches inside the worktree",
		"external path a prompt explicitly names",
		"repository-local path you were given remain fine",
		"not on PATH and no repository-local path is supplied",
		"report the missing tool and the work it blocked in your normal result",
		"with the concrete reason, and stop searching there",
		"A missing tool blocks only the search and any verification that needs it",
		"including any edits you were asked to make",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("steering preamble missing host-search boundary %q:\n%s", want, preamble)
		}
	}
	// The read allowance must survive: this narrows an unbounded host search,
	// it does not ban reading outside the worktree.
	if !strings.Contains(preamble, "You may read files outside the worktree and run read-only commands") {
		t.Errorf("steering preamble dropped the out-of-worktree read allowance:\n%s", preamble)
	}
}

// TestWithSteering_EveryAgentOnlyAddsNewCommits pins the append-only commit
// rule (no-mistakes issue #642): an agent that amends or squashes a commit moves the
// branch off the commit its caller last saw. The rule must reach the prompt
// the agent actually receives, including the case of an instruction asking to
// change a commit message and the one exception a prompt can grant (running
// or continuing a rebase or merge).
func TestWithSteering_EveryAgentOnlyAddsNewCommits(t *testing.T) {
	inner := &recordingAgent{name: "claude"}
	steered := WithSteering(inner)
	if _, err := steered.Run(context.Background(), RunOpts{Prompt: "Fix the failing test."}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	normalized := strings.Join(strings.Fields(inner.gotOpts.Prompt), " ")
	for _, want := range []string{
		"Only add new commits on top of the current HEAD",
		"Never amend, squash, reword, reorder, drop, or reset an existing commit",
		"even when an instruction asks you to change a commit message",
		"report that you left history unchanged",
		"unless your prompt explicitly asks you to run or continue a rebase or merge",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("steered prompt missing append-only commit rule %q:\n%s", want, inner.gotOpts.Prompt)
		}
	}
}
