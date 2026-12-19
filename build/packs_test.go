package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/pack"
)

// readTree returns every file under root, by its slash path from root.
func readTree(t *testing.T, root string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(name)
		files[filepath.ToSlash(rel)] = data
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestTheStepCopiesEachFolderAtItsPinUnchanged(t *testing.T) {
	repo := gittest.NewRepo(t)
	repo.Write("swarmforge/constitution/articles/common.prompt", "shared at the pin\n")
	repo.Write("swarmforge/roles/lead.prompt", "a role of the main branch\n")
	shared := repo.Commit("shared")
	repo.Git("checkout", "--quiet", "-b", "duo")
	// A pack's branch does not carry the shared articles.
	repo.Git("rm", "-r", "--quiet", "swarmforge/constitution")
	repo.Write("swarmforge/swarmforge.conf", "window-invisible lead default master\r\n")
	repo.Write("swarmforge/roles/lead.prompt", "lead\n")
	repo.Write("swarmforge/notes.md", "kept with the pack\n")
	duo := repo.Commit("duo")
	repo.Write("swarmforge/roles/lead.prompt", "changed after the pin\n")
	repo.Commit("later")
	repo.Git("checkout", "--quiet", "main")
	repo.Write("swarmforge/constitution/articles/common.prompt", "changed after the pin\n")
	repo.Commit("later")

	sources := []pack.Source{
		{Into: "shared/constitution/articles", Branch: "main", Commit: shared, From: "swarmforge/constitution/articles"},
		{Into: "packs/duo", Branch: "duo", Commit: duo, From: "swarmforge"},
	}
	dest := filepath.Join(t.TempDir(), "builtin")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "stale.prompt"), []byte("gone after the step\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := repo.Git("status", "--porcelain")
	if err := writeBuiltin(repo.Dir, sources, dest); err != nil {
		t.Fatal(err)
	}
	if after := repo.Git("status", "--porcelain"); after != before {
		t.Errorf("the step changed the repository it read: %q", after)
	}

	want := map[string]string{
		"shared/constitution/articles/common.prompt": "shared at the pin\n",
		"packs/duo/swarmforge.conf":                  "window-invisible lead default master\r\n",
		"packs/duo/roles/lead.prompt":                "lead\n",
		"packs/duo/notes.md":                         "kept with the pack\n",
	}
	got := readTree(t, dest)
	if !bytes.Equal(got[packsReadme], packsReadmeText(sources)) {
		t.Errorf("README = %s", got[packsReadme])
	}
	for _, line := range strings.Split(strings.TrimSpace(string(got[packsManifest])), "\n") {
		blob, name, _ := strings.Cut(line, "  ")
		if gitBlob([]byte(want[name])) != blob {
			t.Errorf("MANIFEST names %s as %s", name, blob)
		}
	}
	delete(got, packsReadme)
	delete(got, packsManifest)
	if len(got) != len(want) {
		t.Errorf("the step wrote %d files, want %d", len(got), len(want))
	}
	for name, text := range want {
		if string(got[name]) != text {
			t.Errorf("%s = %q, want %q", name, got[name], text)
		}
	}

	missing := append(slices.Clone(sources), pack.Source{Into: "packs/gone", Branch: "gone", Commit: strings.Repeat("0", 40), From: "swarmforge"})
	if err := writeBuiltin(repo.Dir, missing, dest); err == nil || !strings.Contains(err.Error(), "does not hold the pinned commit") {
		t.Errorf("a commit the repository does not hold gave %v", err)
	}
	empty := []pack.Source{{Into: "packs/none", Branch: "duo", Commit: duo, From: "nothing-here"}}
	if err := writeBuiltin(repo.Dir, empty, dest); err == nil || !strings.Contains(err.Error(), "holds no file") {
		t.Errorf("a folder with no file gave %v", err)
	}
}
