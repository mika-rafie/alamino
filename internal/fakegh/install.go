package fakegh

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

var (
	root string
	// module is a folder of the module the fake is built from: the folder
	// of the package under test, which go test starts in. environ is the
	// environment the tests started with. The fake is built with both, so
	// a test that changes its folder or its HOME still builds it, with the
	// caches of the person who runs the tests.
	module  string
	environ []string
	build   sync.Once
	bin     string
	built   error
)

// Main runs the tests of a package that installs the fake gh, and removes
// the fake when they end. Call it from TestMain.
func Main(m *testing.M) {
	os.Exit(With(m.Run))
}

// With is Main for a package whose TestMain prepares more, such as
// gittest.With: it runs the tests, given as run (m.Run, or a function that
// calls it), with the fake gh ready to install, removes the fake when they
// end, and returns their exit code.
func With(run func() int) int {
	dir, err := os.MkdirTemp("", "alamino-fakegh-")
	if err != nil {
		panic(err)
	}
	root = dir
	defer os.RemoveAll(dir)
	if module, err = os.Getwd(); err != nil {
		panic(err)
	}
	environ = os.Environ()
	return run()
}

// Fake is the fake gh of one test and the forge it answers for.
type Fake struct {
	t     testing.TB
	forge string
	log   string
}

// Install builds cmd/fakeagent as gh once for the test process, puts it
// first on the PATH of the test, and gives it a forge of its own holding the
// repository owner/name on host, with nothing in it yet.
func Install(t testing.TB, host, repo string) *Fake {
	t.Helper()
	if root == "" {
		t.Fatal("fakegh: call fakegh.Main from the TestMain of the package")
	}
	build.Do(func() {
		name := "gh"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		bin = filepath.Join(root, "bin")
		cmd := exec.Command("go", "build", "-o", filepath.Join(bin, name), "github.com/mika-rafie/alamino/cmd/fakeagent")
		cmd.Dir = module
		cmd.Env = append(slices.Clone(environ), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			built = &buildError{err: err, out: string(out)}
		}
	})
	if built != nil {
		t.Fatal(built)
	}
	dir := t.TempDir()
	f := &Fake{t: t, forge: filepath.Join(dir, "forge.json"), log: filepath.Join(dir, "calls.jsonl")}
	if err := (&Forge{Host: host, Repo: repo}).Save(f.forge); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(ForgeEnv, f.forge)
	t.Setenv(LogEnv, f.log)
	return f
}

type buildError struct {
	err error
	out string
}

func (e *buildError) Error() string {
	return "fakegh: build the fake gh: " + e.err.Error() + "\n" + e.out
}

// Over makes the forge answer for a git repository on this machine, which
// stands in for the one on GitHub: what is pushed there is on the forge.
func (f *Fake) Over(repository string) {
	f.t.Helper()
	f.Change(func(forge *Forge) { forge.Git = repository })
}

// Forge reads the forge as the fake left it.
func (f *Fake) Forge() *Forge {
	f.t.Helper()
	forge, err := Load(f.forge)
	if err != nil {
		f.t.Fatal(err)
	}
	return forge
}

// Change changes the forge, as a person or GitHub would on the site.
func (f *Fake) Change(change func(*Forge)) {
	f.t.Helper()
	forge := f.Forge()
	change(forge)
	if err := forge.Save(f.forge); err != nil {
		f.t.Fatal(err)
	}
}

// Calls returns every call the fake was given, in order.
func (f *Fake) Calls() []Call {
	f.t.Helper()
	file, err := os.Open(f.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		f.t.Fatal(err)
	}
	defer file.Close()
	var calls []Call
	lines := bufio.NewScanner(file)
	lines.Buffer(make([]byte, 0, 1<<16), 1<<24)
	for lines.Scan() {
		var c Call
		if err := json.Unmarshal(lines.Bytes(), &c); err != nil {
			f.t.Fatal(err)
		}
		calls = append(calls, c)
	}
	if err := lines.Err(); err != nil {
		f.t.Fatal(err)
	}
	return calls
}

// Last returns the last call whose arguments start with the words given.
func (f *Fake) Last(words ...string) (Call, bool) {
	f.t.Helper()
	calls := f.Calls()
	for i := len(calls) - 1; i >= 0; i-- {
		if len(calls[i].Args) >= len(words) && strings.Join(calls[i].Args[:len(words)], " ") == strings.Join(words, " ") {
			return calls[i], true
		}
	}
	return Call{}, false
}

// Hang makes every later call of the fake wait until it is stopped.
func (f *Fake) Hang() {
	f.t.Setenv(HangEnv, "1")
}
