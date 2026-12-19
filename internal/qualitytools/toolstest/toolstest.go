// Package toolstest stands in for the places a setup of the quality tools
// fetches from, as gittest stands a folder in for GitHub: a folder of wheels
// in the place of PyPI, and a grammar file on the disk in the place of the
// releases of tree-sitter-language-pack. No test fetches from the network.
//
// The wheels are made by the test. They hold a tree_sitter that does nothing
// and a tree_sitter_language_pack whose download copies the grammar file the
// manifest names into the folder it is told to keep grammars in, which is
// what the real one does over the network.
package toolstest

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/qualitytools"
)

// Python skips the test when no Python the tools run on is on the machine.
// CI installs one on every system, so the tests that need it run there.
func Python(t testing.TB) qualitytools.Python {
	t.Helper()
	py, err := qualitytools.FindPython(context.Background())
	if errors.Is(err, qualitytools.ErrNoPython) {
		t.Skipf("this test runs Python: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return py
}

// GrammarMark is what the stand-in grammar file of a language holds, so a
// test can tell it was copied from the stand-in and not fetched.
func GrammarMark(name string) string {
	return "a stand-in grammar of " + name + "\n"
}

// Sources returns stand-ins for the places a setup fetches from: a folder of
// the two wheels, a manifest that names a grammar file on the disk for each
// grammar, and requirements that pin the two wheels by their hashes.
func Sources(t testing.TB) qualitytools.Sources {
	t.Helper()
	dir := t.TempDir()
	wheels := filepath.Join(dir, "wheels")
	if err := os.Mkdir(wheels, 0o755); err != nil {
		t.Fatal(err)
	}

	grammars := map[string]string{}
	for _, name := range []string{"python", "javascript", "typescript", "tsx", "go"} {
		file := filepath.Join(dir, "grammar-"+name)
		if err := os.WriteFile(file, []byte(GrammarMark(name)), 0o644); err != nil {
			t.Fatal(err)
		}
		grammars[name] = file
	}
	manifest := filepath.Join(dir, "parsers.json")
	text, err := json.Marshal(map[string]any{"grammars": grammars})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, text, 0o644); err != nil {
		t.Fatal(err)
	}

	var requirements strings.Builder
	for _, w := range []struct{ name, module, version, init string }{
		{"tree-sitter", "tree_sitter", "0.27.0", treeSitter},
		{"tree-sitter-language-pack", "tree_sitter_language_pack", "1.29.0", languagePack},
	} {
		sum := writeWheel(t, wheels, w.name, w.module, w.version, w.init)
		fmt.Fprintf(&requirements, "%s==%s --hash=sha256:%s\n", w.name, w.version, sum)
	}
	return qualitytools.Sources{Wheels: wheels, Grammars: manifest, Requirements: []byte(requirements.String())}
}

// Waiting returns the sources given, with grammars that take half a minute to
// come, for a test that stops a setup while it runs.
func Waiting(t testing.TB, sources qualitytools.Sources) qualitytools.Sources {
	t.Helper()
	text, err := os.ReadFile(sources.Grammars)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(text, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["wait"] = 30
	if text, err = json.Marshal(manifest); err != nil {
		t.Fatal(err)
	}
	waiting := filepath.Join(t.TempDir(), "parsers.json")
	if err := os.WriteFile(waiting, text, 0o644); err != nil {
		t.Fatal(err)
	}
	sources.Grammars = waiting
	return sources
}

// treeSitter is the stand-in tree_sitter: the tools never import it
// themselves.
const treeSitter = `"""A stand-in for tree-sitter, made by a test."""
`

// languagePack is the stand-in tree_sitter_language_pack: download reads
// the manifest it is told and copies the grammar file of each name into the
// folder it keeps grammars in.
const languagePack = `"""A stand-in for tree-sitter-language-pack, made by a test."""
import json
import os
import shutil
import time


def _libs():
    return os.path.join(os.environ["TREE_SITTER_LANGUAGE_PACK_CACHE_DIR"], "libs")


def download(names):
    with open(os.environ["TREE_SITTER_LANGUAGE_PACK_MANIFEST_URL"], encoding="utf-8") as f:
        manifest = json.load(f)
    time.sleep(manifest.get("wait", 0))
    grammars = manifest["grammars"]
    os.makedirs(_libs(), exist_ok=True)
    for name in names:
        shutil.copyfile(grammars[name], os.path.join(_libs(), name))
    return len(names)


def downloaded_languages():
    if not os.path.isdir(_libs()):
        return []
    return sorted(os.listdir(_libs()))
`

// writeWheel writes a wheel of one module and returns the hex sha256 of the
// file.
func writeWheel(t testing.TB, dir, name, module, version, init string) string {
	t.Helper()
	info := module + "-" + version + ".dist-info"
	files := []struct{ name, content string }{
		{module + "/__init__.py", init},
		{info + "/METADATA", fmt.Sprintf("Metadata-Version: 2.1\nName: %s\nVersion: %s\n", name, version)},
		{info + "/WHEEL", "Wheel-Version: 1.0\nGenerator: alamino-test\nRoot-Is-Purelib: true\nTag: py3-none-any\n"},
	}
	var record strings.Builder
	for _, f := range files {
		sum := sha256.Sum256([]byte(f.content))
		fmt.Fprintf(&record, "%s,sha256=%s,%d\n", f.name, base64.RawURLEncoding.EncodeToString(sum[:]), len(f.content))
	}
	record.WriteString(info + "/RECORD,,\n")
	files = append(files, struct{ name, content string }{info + "/RECORD", record.String()})

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(f.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, module+"-"+version+"-py3-none-any.whl")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:])
}
