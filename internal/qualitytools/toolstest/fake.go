package toolstest

import (
	"testing/fstest"
)

// RecordVariable names the folder the stand-in tools record each run in:
// <tool>.json holds the arguments, the folder and the environment of its
// last run. A test sets it.
const RecordVariable = "ALAMINO_FAKE_TOOLS_RECORD"

// recorder is the start of each stand-in tool: it reads the files it is
// given and records how it was run.
const recorder = `import json, os, sys

TOOL = os.path.basename(os.path.dirname(os.path.abspath(__file__)))
ARGS = sys.argv[1:]
FILES = [a for a in ARGS if not a.startswith("-") and os.path.isfile(a)]
WATCHED = ("PIP_NO_INDEX", "UV_OFFLINE", "npm_config_offline", "GOPROXY", "GOTOOLCHAIN",
           "GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GOSUMDB", "GOVCS",
           "TREE_SITTER_LANGUAGE_PACK_CACHE_DIR", "TREE_SITTER_LANGUAGE_PACK_MANIFEST_URL")


def record(extra=None):
    folder = os.environ.get("` + RecordVariable + `")
    if not folder:
        return
    os.makedirs(folder, exist_ok=True)
    seen = {"args": ARGS, "cwd": os.getcwd(), "env": {k: os.environ.get(k, "") for k in WATCHED}}
    seen.update(extra or {})
    with open(os.path.join(folder, TOOL + ".json"), "w", encoding="utf-8") as out:
        json.dump(seen, out)


def write(name, text):
    os.makedirs(os.path.dirname(name), exist_ok=True)
    with open(name, "w", encoding="utf-8") as out:
        out.write(text)
`

// crapper scores each file it is given as one function, complexity 12 with
// half of it covered, so CRAP 12²×0.5³+12 = 30. It writes an LCOV report
// that covers two of the four lines of each file, prints a line with a
// character a terminal obeys, and passes.
const fakeCrapper = recorder + `
entries = []
lcov = []
for i, name in enumerate(FILES):
    entries.append('  {:name "f%d", :namespace "%s", :complexity 12, :coverage 50.0, :crap 30.0}' % (i, name))
    lcov.append("SF:%s\nDA:1,1\nDA:2,3\nDA:3,0\nDA:4,0\nend_of_record\n" % os.path.abspath(name))
entries.append('  {:name "simple", :namespace "small", :complexity 1, :coverage 100.0, :crap 1.0}')
write(".metrics/crap.edn", "{:entries [\n" + "\n".join(entries) + "\n]}\n")
write("target/coverage/python/api/lcov.info", "".join(lcov))
print("crapper \x1b[31msays\x1b[0m SECRET-FROM-A-TOOL")
record()
`

// dryer finds the first two files it is given alike.
const fakeDryer = recorder + `
rows = []
if len(FILES) >= 2:
    rows.append(' {:score 0.9\n  :language "python"\n  :left {:file "%s", :start-line 1, :end-line 4}\n  :right {:file "%s", :start-line 2, :end-line 5}\n  :left-nodes 30\n  :right-nodes 31}' % (FILES[0], FILES[1]))
write(".metrics/dry.edn", "{:candidates [\n" + "\n".join(rows) + "\n]}\n" if rows else "{:candidates []}\n")
record()
`

// mutator writes a record for each file it is given: one function with two
// mutants killed, one lived and one place no test runs. It counts in the
// record how many runs came before, so a test sees the record of the last
// run brought back, and it exits with 3, as mutator does when a mutant
// lived.
const fakeMutator = recorder + `
import glob
before = sorted(glob.glob(".metrics/mutate/**/*.edn", recursive=True))
runs = 0
for name in before:
    with open(name, encoding="utf-8") as f:
        text = f.read()
    if ":runs " in text:
        runs = max(runs, int(text.split(":runs ")[1].split()[0].rstrip(",}")))
for i, name in enumerate(FILES):
    write(".metrics/mutate/ns%d.edn" % i,
          '{:version 1, :namespace "ns%d", :source "%s", :runs %d,\n :forms [{:id "defn/f", :kind "defn", :file "%s", :line 1, :end-line 4, :hash "h", :killed 2, :survived 1, :uncovered 1, :sites 4}],\n :outcomes {}}\n' % (i, name, runs + 1, name))
record({"before": [os.path.relpath(b) for b in before], "runs": runs + 1})
sys.exit(3)
`

// FakeTools are stand-ins for crapper, dryer and mutator, written out in the
// place of the tools the program carries (Sources.Tools). They need no
// grammar and run no test, and write what the real tools write, in the
// same shapes, from the files they are given.
func FakeTools() fstest.MapFS {
	tool := func(main string) map[string]*fstest.MapFile {
		return map[string]*fstest.MapFile{
			"__init__.py": {Data: []byte("")},
			"__main__.py": {Data: []byte(main)},
		}
	}
	fs := fstest.MapFS{}
	for name, main := range map[string]string{"crapper": fakeCrapper, "dryer": fakeDryer, "mutator": fakeMutator} {
		for file, content := range tool(main) {
			fs[name+"/"+file] = content
		}
	}
	return fs
}
