package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mika-rafie/alamino/internal/pack"
)

// packsFolder is the folder the packs are vendored into, relative to the
// repository root.
var packsFolder = filepath.Join("internal", "pack", pack.BuiltinDir)

// The two files the step writes beside what it copies.
const (
	packsReadme   = "README.md"
	packsManifest = "MANIFEST"
)

// vendoredFile is one file copied from swarm-forge: its path in the library
// and the git blob it was at its pin.
type vendoredFile struct {
	path string
	blob string
}

// vendorPacks writes internal/pack/builtin from pack.Sources. It reads the
// files with git from the swarm-forge repository named as its one argument,
// a checkout or a clone that holds the pinned commits, and runs nothing in it
// that writes or takes a lock. With no argument it clones the fork into a
// temporary folder first.
func (b *builder) vendorPacks(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("vendorpacks takes one swarm-forge repository at most, and was given %d", len(args))
	}
	repo := ""
	if len(args) == 1 {
		repo = args[0]
	} else {
		scratch, err := os.MkdirTemp("", "alamino-vendor-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(scratch)
		repo = filepath.Join(scratch, "swarm-forge")
		if err := b.run(command{name: "git", args: []string{"clone", "--quiet", "--bare", pack.Fork, repo}}); err != nil {
			return err
		}
	}
	dest := b.path(packsFolder)
	if err := writeBuiltin(repo, pack.Sources, dest); err != nil {
		return err
	}
	fmt.Fprintln(b.stdout, "Vendored the packs into", packsFolder)
	return nil
}

// writeBuiltin writes dest again from scratch: the files of each source at
// its pin, unchanged, then the README and the MANIFEST.
func writeBuiltin(repo string, sources []pack.Source, dest string) error {
	var files []vendoredFile
	contents := map[string][]byte{}
	for _, s := range sources {
		listed, err := readSource(repo, s)
		if err != nil {
			return fmt.Errorf("%s at %s: %w", s.From, s.Commit, err)
		}
		if len(listed) == 0 {
			return fmt.Errorf("%s at %s holds no file", s.From, s.Commit)
		}
		for _, f := range listed {
			data, err := gitRead(repo, "cat-file", "blob", f.blob)
			if err != nil {
				return err
			}
			files = append(files, f)
			contents[f.path] = data
		}
	}
	slices.SortFunc(files, func(a, b vendoredFile) int { return strings.Compare(a.path, b.path) })

	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	write := func(name string, data []byte) error {
		target := filepath.Join(dest, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	}
	for _, f := range files {
		if err := write(f.path, contents[f.path]); err != nil {
			return err
		}
	}
	if err := write(packsReadme, packsReadmeText(sources)); err != nil {
		return err
	}
	return write(packsManifest, packsManifestText(files))
}

// readSource lists the files of a source at its pin, with the path each is
// written to in the library.
func readSource(repo string, s pack.Source) ([]vendoredFile, error) {
	if _, err := gitRead(repo, "cat-file", "-e", s.Commit+"^{commit}"); err != nil {
		return nil, fmt.Errorf("the repository does not hold the pinned commit: %w", err)
	}
	out, err := gitRead(repo, "ls-tree", "-r", "-z", "--full-tree", s.Commit, "--", s.From)
	if err != nil {
		return nil, err
	}
	var files []vendoredFile
	for _, entry := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if entry == "" {
			continue
		}
		meta, name, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 {
			return nil, fmt.Errorf("git ls-tree printed %q", entry)
		}
		mode, kind, blob := fields[0], fields[1], fields[2]
		if kind != "blob" || (mode != "100644" && mode != "100755") {
			return nil, fmt.Errorf("%s is not a plain file (%s %s)", name, mode, kind)
		}
		rel, ok := strings.CutPrefix(name, s.From+"/")
		if !ok {
			return nil, fmt.Errorf("git listed %s, which is not in %s", name, s.From)
		}
		files = append(files, vendoredFile{path: path.Join(s.Into, rel), blob: blob})
	}
	return files, nil
}

// gitRead runs a git command that only reads the repository, with no
// configuration of the person, so no filter or program the repository names
// runs.
func gitRead(repo string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", repo, "--no-pager"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_OPTIONAL_LOCKS=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// gitBlob is the name git gives a file of this content.
func gitBlob(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func packsReadmeText(sources []pack.Source) []byte {
	var b strings.Builder
	b.WriteString("# The packs of swarm-forge\n\n")
	b.WriteString("These files are copied from swarm-forge (" + pack.Upstream + "), written by Robert C. Martin, through the fork " + pack.Fork + ".\n")
	b.WriteString("alamino's maintainer decided that alamino copies these files and changes them as it needs.\n")
	b.WriteString("`go run ./build vendorpacks` writes this folder, and nothing in it is edited by hand.\n")
	b.WriteString("A change is a new pin in `internal/pack/sources.go` and a new run of the step.\n")
	b.WriteString("`" + packsManifest + "` names the git blob of every file copied, and the tests check each file against it.\n\n")
	b.WriteString("| Folder | Branch | Commit | Copied from |\n")
	b.WriteString("| --- | --- | --- | --- |\n")
	for _, s := range sources {
		fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | `%s` |\n", s.Into, s.Branch, s.Commit, s.From)
	}
	return []byte(b.String())
}

func packsManifestText(files []vendoredFile) []byte {
	var b strings.Builder
	for _, f := range files {
		fmt.Fprintf(&b, "%s  %s\n", f.blob, f.path)
	}
	return []byte(b.String())
}
