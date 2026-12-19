package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/paths"
)

// startedCard registers the shop with one task, starts a card of the task
// with the two-pack, and returns the card's worktree.
func startedCard(t *testing.T) string {
	t.Helper()
	checkout := registered(t)
	t.Chdir(checkout.Dir)
	ok(t, "task", "add", "Holy Hand Grenade")
	home, err := paths.New()
	if err != nil {
		t.Fatal(err)
	}
	c, err := core.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	e, err := c.Handoffs()
	if err != nil {
		t.Fatal(err)
	}
	card, err := e.Start(context.Background(), 1, "two-pack")
	if err != nil {
		t.Fatal(err)
	}
	return e.CardDir(card.ID)
}

// roleCommit commits a change of a file in the card's worktree, as a role
// does, and returns the first ten characters of the commit.
func roleCommit(t *testing.T, dir, file, text string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, dir, "add", "--all")
	gittest.Run(t, dir, "-c", "user.name=Role", "-c", "user.email=role@example.invalid", "commit", "--quiet", "-m", "change "+file)
	return gittest.Run(t, dir, "rev-parse", "HEAD")[:10]
}

func writeDraft(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tmp", name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// failed runs a helper command that must fail with a code, and returns what
// it printed on stderr.
func failed(t *testing.T, code int, args ...string) string {
	t.Helper()
	got, stdout, stderr := run(t, args...)
	if got != code || stdout != "" {
		t.Fatalf("alamino %s: code %d, stdout %q, want code %d and nothing there", strings.Join(args, " "), got, stdout, code)
	}
	if strings.HasPrefix(stderr, "alamino:") {
		t.Errorf("alamino %s: a helper's failure %q is prefixed", strings.Join(args, " "), stderr)
	}
	return stderr
}

func TestTheRolesOfACardHandItDownThePackWithTheHelperCommands(t *testing.T) {
	dir := startedCard(t)
	t.Chdir(dir)
	t.Setenv("SWARMFORGE_ROLE", "coder")

	same(t, "ready for the task", ok(t, "handoff", "ready"),
		"TASK: 1\nFROM: (New Task)\nTYPE: note\nPRIORITY: 50\nTASK_NAME: Holy Hand Grenade\nPAYLOAD:\n"+
			"Re-read your role and constitution.\n\nHoly Hand Grenade\n")
	same(t, "ready again", ok(t, "handoff", "ready"),
		"TASK: 1\nFROM: (New Task)\nTYPE: note\nPRIORITY: 50\nTASK_NAME: Holy Hand Grenade\nPAYLOAD:\n"+
			"Re-read your role and constitution.\n\nHoly Hand Grenade\n")

	coded := roleCommit(t, dir, "grenade.txt", "count to three\n")
	writeDraft(t, dir, "handoff.txt", "type: git_handoff\nto: cleaner\npriority: 50\ntask: grenade\n\nCounted to three.\n")
	audit := ok(t, "handoff", "send", "tmp/handoff.txt")
	if !strings.HasPrefix(audit, "AUDIT_REQUIRED\nHANDOFF_NOT_QUEUED\nTASK_ID: 1\nCOMMIT: "+coded+"\n\n") {
		t.Errorf("the first send printed\n%s", audit)
	}
	same(t, "the second send", ok(t, "handoff", "send", "tmp/handoff.txt"), "HANDOFF QUEUED: 2\nCOMPLETED: 1\nNO_TASK\n")
	if _, err := os.Stat(filepath.Join(dir, "tmp", "handoff.txt")); !os.IsNotExist(err) {
		t.Errorf("the draft of a queued handoff is still there: %v", err)
	}
	if status := gittest.Run(t, dir, "status", "--porcelain", "--untracked-files=all"); status != "" {
		t.Errorf("what a role writes for its helpers shows in the worktree:\n%s", status)
	}
	same(t, "done with nothing in process", failed(t, 1, "handoff", "done"), "NO_CURRENT_TASK\n")

	t.Setenv("SWARMFORGE_ROLE", "cleaner")
	same(t, "ready for the batch", ok(t, "handoff", "ready"),
		"BATCH: 2\nCOUNT: 1\nTASK_NAME: Holy Hand Grenade\nPRIORITY: 50\n\nBATCH_ITEM: 1\n"+
			"TASK: 2\nFROM: coder\nTYPE: git_handoff\nPRIORITY: 50\nTASK_NAME: Holy Hand Grenade\nPAYLOAD:\n"+
			"Re-read your role and constitution.\n\nmerge_and_process.sh coder "+coded+"\n")
	same(t, "merge", ok(t, "handoff", "merge", "coder", coded), "MERGED: coder "+coded+"\n")
	writeDraft(t, dir, "question.txt", "Is three the number?\n")
	same(t, "clarify", ok(t, "handoff", "request", "clarify", "tmp/question.txt"), "clar-1\n")

	cleaned := roleCommit(t, dir, "grenade.txt", "count to three, no more, no less\n")
	writeDraft(t, dir, "handoff.txt", "type: git_handoff\nto: coder\n")
	if audit := ok(t, "handoff", "send", "tmp/handoff.txt"); !strings.Contains(audit, "COMMIT: "+cleaned+"\n") {
		t.Errorf("the cleaner's first send printed\n%s", audit)
	}
	same(t, "the terminal broadcast", ok(t, "handoff", "send", "tmp/handoff.txt"), "HANDOFF QUEUED: 3\nCOMPLETED: 2\nCOMPLETED_BATCH: 2\nNO_TASK\n")
	same(t, "done with no batch", failed(t, 1, "handoff", "done"), "NO_CURRENT_BATCH\n")

	// The terminal broadcast is merge-only: the coder has nothing to do.
	t.Setenv("SWARMFORGE_ROLE", "coder")
	same(t, "ready after the broadcast", ok(t, "handoff", "ready"), "NO_TASK\n")
}

func TestAHelperCommandFailsAsItsScriptDoes(t *testing.T) {
	dir := startedCard(t)
	t.Chdir(dir)
	t.Setenv("SWARMFORGE_ROLE", "coder")

	for _, args := range [][]string{{"ready", "--help"}, {"send", "tmp/x.txt", "-h"}, {"merge", "--help"}} {
		code, stdout, stderr := run(t, append([]string{"handoff"}, args...)...)
		if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "Usage") {
			t.Errorf("handoff %v: code %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
	if usage := failed(t, 1, "handoff", "send"); !strings.HasPrefix(usage, "Usage:\n  swarm_handoff.sh <draft-file>") {
		t.Errorf("send with no draft printed %q", usage)
	}
	failed(t, 1, "handoff", "merge", "coder")
	same(t, "a draft not there", failed(t, 1, "handoff", "send", "tmp/none.txt"), "Draft file not found: tmp/none.txt\n")

	writeDraft(t, dir, "bad.txt", "type: git_handoff\nto: ghost\ncoverage: 100\n")
	invalid := failed(t, 2, "handoff", "send", "tmp/bad.txt")
	for _, want := range []string{
		"HANDOFF INVALID: " + filepath.Join(dir, "tmp", "bad.txt") + "\n\nErrors:\n",
		"- Line 3: unknown header 'coverage'.\n",
		"- Unknown recipient role 'ghost'.\n",
		"\nUsage:\n",
	} {
		if !strings.Contains(invalid, want) {
			t.Errorf("the invalid draft printed\n%s\nwant it to hold %q", invalid, want)
		}
	}

	t.Setenv("SWARMFORGE_ROLE", "ghost")
	same(t, "an unknown role", failed(t, 1, "handoff", "ready"), "Unknown role: ghost\n")
	t.Setenv("SWARMFORGE_ROLE", "")
	same(t, "no role", failed(t, 1, "handoff", "done"), "Set SWARMFORGE_ROLE: no role of this card has work in process.\n")

	if missing := failed(t, 1, "handoff", "tool", "require", "speclj"); !strings.HasPrefix(missing, "MISSING: speclj\n") {
		t.Errorf("require printed %q", missing)
	}
	if unknown := failed(t, 1, "handoff", "tool", "ensure", "hammer"); !strings.HasPrefix(unknown, "Unknown tool: hammer\n") {
		t.Errorf("ensure of an unknown tool printed %q", unknown)
	}
	failed(t, 1, "handoff", "request", "list", "x")

	t.Chdir(t.TempDir())
	t.Setenv("SWARMFORGE_ROLE", "coder")
	if outside := failed(t, 1, "handoff", "ready"); !strings.HasPrefix(outside, "Run this in the worktree of a card:") {
		t.Errorf("ready outside a card printed %q", outside)
	}
}
