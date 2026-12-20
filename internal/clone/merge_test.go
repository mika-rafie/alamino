package clone

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mika-rafie/alamino/internal/gittest"
)

// merging is a clone with a card's branch checked out in a working tree,
// one commit past where origin's main was fetched, and main moved on at
// origin with a commit that changes the file given.
func merging(t *testing.T, mainChanges string) (c Clone, dir, card, main string) {
	t.Helper()
	// The person's identity, which the merge commits are made under.
	for _, key := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(key, "Person")
	}
	for _, key := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(key, "person@example.invalid")
	}
	ctx := context.Background()
	c, repo, head := fetched(t)
	dir = filepath.Join(t.TempDir(), "card")
	if err := c.AddBranchWorktree(ctx, dir, "alamino/card", head); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# widgets, by the card\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, dir, "commit", "--quiet", "--all", "-m", "the card")
	card = gittest.Run(t, dir, "rev-parse", "HEAD")
	repo.Write(mainChanges, "# changed on main\n")
	repo.Commit("on main")
	main, err := c.Fetch(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	return c, dir, card, main
}

func TestACleanMergeIsMadeInTheCloneBeforeTheWorktreeMoves(t *testing.T) {
	ctx := context.Background()
	c, dir, card, main := merging(t, "api/main.py")
	if ok, err := c.IsAncestor(ctx, main, card); err != nil || ok {
		t.Fatalf("IsAncestor(main, card) = %v, %v, want false", ok, err)
	}
	tree, err := c.MergeTree(ctx, card, main)
	if err != nil || tree == "" {
		t.Fatalf("MergeTree = %q, %v, want a tree", tree, err)
	}
	made, err := c.CommitMerge(ctx, tree, card, main, "Merge main into alamino/card")
	if err != nil {
		t.Fatalf("CommitMerge: %v", err)
	}
	// Nothing moved yet.
	if got := gittest.Run(t, dir, "rev-parse", "HEAD"); got != card {
		t.Errorf("the working tree moved to %s before it was told", got)
	}
	if w, err := c.WorkState(ctx, dir); err != nil || w.MergeHead != "" || len(w.Changed)+len(w.Untracked) != 0 {
		t.Errorf("WorkState = %+v, %v, want nothing", w, err)
	}
	if err := c.FastForward(ctx, dir, made); err != nil {
		t.Fatalf("FastForward: %v", err)
	}
	if got := gittest.Run(t, dir, "rev-parse", "HEAD"); got != made {
		t.Errorf("the working tree is at %s, want %s", got, made)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "api", "main.py")); string(got) != "# changed on main\n" {
		t.Errorf("the file main changed holds %q", got)
	}
	if parents := gittest.Run(t, dir, "log", "-1", "--format=%P %an"); parents != card+" "+main+" Person" {
		t.Errorf("the merge commit has %q", parents)
	}
	for _, ancestor := range []string{card, main} {
		if ok, err := c.IsAncestor(ctx, ancestor, made); err != nil || !ok {
			t.Errorf("IsAncestor(%s, merge) = %v, %v", ancestor, ok, err)
		}
	}
}

func TestAConflictIsLeftInTheWorktreeAndCanBeAborted(t *testing.T) {
	ctx := context.Background()
	c, dir, card, main := merging(t, "README.md")
	if tree, err := c.MergeTree(ctx, card, main); err != nil || tree != "" {
		t.Fatalf("MergeTree = %q, %v, want a conflict", tree, err)
	}
	conflicts, err := c.MergeInto(ctx, dir, main, "Merge main into alamino/card")
	if err != nil || !slices.Equal(conflicts, []string{"README.md"}) {
		t.Fatalf("MergeInto = %q, %v, want README.md", conflicts, err)
	}
	if ok, err := c.Merging(ctx, dir); err != nil || !ok {
		t.Errorf("Merging = %v, %v, want a merge in progress", ok, err)
	}
	if w, err := c.WorkState(ctx, dir); err != nil || w.MergeHead != main || !slices.Equal(w.Changed, []string{"README.md"}) {
		t.Errorf("WorkState = %+v, %v, want the merge of %s with README.md changed", w, err, main)
	}
	if err := c.AbortMerge(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if w, err := c.WorkState(ctx, dir); err != nil || w.MergeHead != "" || len(w.Changed)+len(w.Untracked) != 0 {
		t.Errorf("after the abort WorkState = %+v, %v", w, err)
	}
	if got := gittest.Run(t, dir, "rev-parse", "HEAD"); got != card {
		t.Errorf("after the abort the working tree is at %s", got)
	}
	// A file nobody committed is untracked, and a change nobody committed
	// is changed, whether it is staged or not.
	for file, text := range map[string]string{"stray dir/stray.txt": "x", "README.md": "changed\n", "api/main.py": "staged\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gittest.Run(t, dir, "add", "api/main.py")
	w, err := c.WorkState(ctx, dir)
	if err != nil || w.MergeHead != "" || !slices.Equal(w.Changed, []string{"README.md", "api/main.py"}) || !slices.Equal(w.Untracked, []string{"stray dir/stray.txt"}) {
		t.Errorf("with changes WorkState = %+v, %v", w, err)
	}
}

// What a merge of the default branch brings in is the default branch's,
// whose own commits are not in the range: the merge commit counts only for
// what it wrote that is in neither of its parents, as a resolution is.
func TestTouchedCountsAMergeForWhatItWroteItself(t *testing.T) {
	ctx := context.Background()
	c, dir, card, main := merging(t, "api/main.py")
	tree, err := c.MergeTree(ctx, card, main)
	if err != nil || tree == "" {
		t.Fatalf("MergeTree = %q, %v", tree, err)
	}
	made, err := c.CommitMerge(ctx, tree, card, main, "Merge main into alamino/card")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.Touched(ctx, main, made); err != nil || !slices.Equal(got, []string{"README.md"}) {
		t.Errorf("after a clean merge Touched = %q, %v, want only the card's README.md", got, err)
	}

	// A merge made by hand that writes a file of its own.
	if conflicts, err := c.MergeInto(ctx, dir, main, "Merge main by hand"); err != nil || len(conflicts) != 0 {
		t.Fatalf("MergeInto = %q, %v", conflicts, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resolved.txt"), []byte("written by the merge\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, dir, "add", "resolved.txt")
	gittest.Run(t, dir, "commit", "--quiet", "--no-edit")
	byHand := gittest.Run(t, dir, "rev-parse", "HEAD")
	got, err := c.Touched(ctx, main, byHand)
	slices.Sort(got)
	if err != nil || !slices.Equal(got, []string{"README.md", "resolved.txt"}) {
		t.Errorf("after a merge by hand Touched = %q, %v, want the card's README.md and resolved.txt", got, err)
	}
}
