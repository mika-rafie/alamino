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

// The vendored folder is what the step writes: each file is the git blob
// MANIFEST names, nothing is there that MANIFEST does not name, and the
// README and MANIFEST are written as the step writes them.
func TestTheVendoredPacksAreWhatTheStepWrote(t *testing.T) {
	files := readTree(t, filepath.Join("..", packsFolder))
	manifest, ok := files[packsManifest]
	if !ok {
		t.Fatalf("%s has no %s", packsFolder, packsManifest)
	}
	var listed []vendoredFile
	for _, line := range strings.Split(strings.TrimSuffix(string(manifest), "\n"), "\n") {
		blob, name, ok := strings.Cut(line, "  ")
		if !ok {
			t.Fatalf("%s holds %q", packsManifest, line)
		}
		listed = append(listed, vendoredFile{path: name, blob: blob})
	}
	if got := packsManifestText(listed); !bytes.Equal(got, manifest) {
		t.Errorf("%s is not written as the step writes it", packsManifest)
	}
	if got := packsReadmeText(pack.Sources); !bytes.Equal(got, files[packsReadme]) {
		t.Errorf("%s is not what the step writes from pack.Sources:\n%s", packsReadme, got)
	}
	for _, f := range listed {
		data, ok := files[f.path]
		switch {
		case !ok:
			t.Errorf("%s names %s, which is not there", packsManifest, f.path)
		case gitBlob(data) != f.blob:
			t.Errorf("%s is not the file that was copied (blob %s, want %s): run go run ./build vendorpacks", f.path, gitBlob(data), f.blob)
		}
		if !slices.ContainsFunc(pack.Sources, func(s pack.Source) bool { return strings.HasPrefix(f.path, s.Into+"/") }) {
			t.Errorf("%s is in no folder of pack.Sources", f.path)
		}
	}
	for name := range files {
		if name != packsManifest && name != packsReadme && !slices.ContainsFunc(listed, func(f vendoredFile) bool { return f.path == name }) {
			t.Errorf("%s is in %s and %s does not name it", name, packsFolder, packsManifest)
		}
	}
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

// With ALAMINO_SWARMFORGE naming a swarm-forge repository that holds the
// pins, the step writes exactly what is vendored. CI has none, and the
// blobs of MANIFEST stand in for it there.
func TestTheStepWritesTheVendoredPacksAgain(t *testing.T) {
	repo := os.Getenv("ALAMINO_SWARMFORGE")
	if repo == "" {
		t.Skip("ALAMINO_SWARMFORGE names no swarm-forge repository")
	}
	dest := filepath.Join(t.TempDir(), "builtin")
	if err := writeBuiltin(repo, pack.Sources, dest); err != nil {
		t.Fatal(err)
	}
	got, want := readTree(t, dest), readTree(t, filepath.Join("..", packsFolder))
	if len(got) != len(want) {
		t.Errorf("the step writes %d files, and %d are vendored", len(got), len(want))
	}
	for name, data := range want {
		if !bytes.Equal(got[name], data) {
			t.Errorf("%s differs from what the step writes", name)
		}
	}
}
