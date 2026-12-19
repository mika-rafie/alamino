package handoff

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/shim"
)

func TestTheHelperCommandsAreWrittenUnderTheNamesTheRoleFilesGive(t *testing.T) {
	home := paths.WithRoot(filepath.Join(t.TempDir(), "it's home"))
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteShims(home, "alamino"); err == nil {
		t.Error("a program not given whole was taken")
	}
	dir, err := WriteShims(home, program)
	if err != nil {
		t.Fatal(err)
	}
	if dir != home.HelpersDir() {
		t.Errorf("written in %s, want %s", dir, home.HelpersDir())
	}
	// Written again, they replace what was there.
	if _, err := WriteShims(home, program); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := []string{
		"done_with_current.sh", "merge_and_process.sh", "pack_dashboard_request.sh",
		"ready_for_next.sh", "swarm_handoff.sh", "swarm_tool.sh",
	}
	if !slices.Equal(names, want) {
		t.Errorf("the helpers folder holds %v, want %v", names, want)
	}
	if runtime.GOOS != "windows" {
		for _, name := range append(want, "") {
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if perm := info.Mode().Perm(); perm != 0o700 {
				t.Errorf("%s has mode %v, want it its owner's only", info.Name(), perm)
			}
		}
	}

	sh, err := exec.LookPath("sh")
	switch {
	case err != nil && os.Getenv("CI") != "":
		// Every runner of CI has a POSIX shell, Git Bash on Windows, so a
		// run there proves the helpers run through one.
		t.Fatalf("no POSIX shell to run the helper commands with in CI: %v", err)
	case err != nil:
		t.Skip("no POSIX shell to run the helper commands with")
	}
	for _, h := range Helpers {
		cmd := exec.Command(sh, filepath.Join(dir, h.Name), "tmp/it's a draft.txt", "$HOME", "")
		cmd.Env = append(os.Environ(), standIn+"=1", "ALAMINO_HOME=elsewhere")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", h.Name, err, out)
		}
		lines := []string{"home=" + shim.Path(home.Root())}
		for _, arg := range append(slices.Clone(h.Args), "tmp/it's a draft.txt", "$HOME", "") {
			lines = append(lines, "arg="+arg)
		}
		if got := strings.TrimSpace(strings.ReplaceAll(string(out), "\r\n", "\n")); got != strings.Join(lines, "\n") {
			t.Errorf("%s ran\n%s\nwant\n%s", h.Name, got, strings.Join(lines, "\n"))
		}
	}
}
