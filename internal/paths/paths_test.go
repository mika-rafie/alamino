package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEveryLocationSitsUnderTheRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "home")
	p := WithRoot(root)

	if p.Root() != root {
		t.Errorf("Root() = %q, want %q", p.Root(), root)
	}
	for name, got := range map[string]string{
		"DB":                 p.DB(),
		"ClonesDir":          p.ClonesDir(),
		"CloneDir":           p.CloneDir("project1"),
		"CardsDir":           p.CardsDir(),
		"CardDir":            p.CardDir("card1"),
		"CardLock":           p.CardLock("card1"),
		"CardSetupLog":       p.CardSetupLog("card1"),
		"EngineLock":         p.EngineLock(),
		"EngineRunning":      p.EngineRunning(),
		"HelpersDir":         p.HelpersDir(),
		"ToolsCommands":      p.ToolsCommands(),
		"ChecksDir":          p.ChecksDir(),
		"CheckDir":           p.CheckDir("project1"),
		"CheckLock":          p.CheckLock("project1"),
		"CheckRunning":       p.CheckRunning("project1"),
		"CheckLog":           p.CheckLog("project1"),
		"ToolsDir":           p.ToolsDir(),
		"ToolsEnvironment":   p.ToolsEnvironment(),
		"ToolsSource":        p.ToolsSource(),
		"ToolsGrammars":      p.ToolsGrammars(),
		"ToolsState":         p.ToolsState(),
		"ToolsLock":          p.ToolsLock(),
		"ToolsRunning":       p.ToolsRunning(),
		"ToolsLog":           p.ToolsLog(),
		"MeasuresDir":        p.MeasuresDir(),
		"MeasureDir":         p.MeasureDir("project1"),
		"MeasureLog":         p.MeasureLog("project1"),
		"CardMeasureLog":     p.CardMeasureLog("card1", "final"),
		"PullRequestLock":    p.PullRequestLock("card1"),
		"PullRequestRunning": p.PullRequestRunning("card1"),
		"QualityDir":         p.QualityDir("project1"),
		"LogsDir":            p.LogsDir(),
		"CLILog":             p.CLILog(),
		"AppLog":             p.AppLog(),
		"ServerPIDsDir":      p.ServerPIDsDir(),
		"TurnLogsDir":        p.TurnLogsDir(),
		"TurnLog":            p.TurnLog("turn1"),
	} {
		if !Contains(root, got) || got == root {
			t.Errorf("%s = %q, want a path below %q", name, got, root)
		}
	}
}

// The push gate this app replaced kept its state in state.sqlite under the
// same home. The app must never open that file.
func TestDBIsNotTheOldGateDatabase(t *testing.T) {
	p := WithRoot(t.TempDir())
	if got := filepath.Base(p.DB()); got == "state.sqlite" {
		t.Errorf("DB() = %q, which is the old gate's database", got)
	}
}

func TestCloneAndCardPathsAreKeyedByID(t *testing.T) {
	p := WithRoot("/home")
	if got, want := p.CloneDir("abc"), filepath.Join("/home", "clones", "abc.git"); got != want {
		t.Errorf("CloneDir = %q, want %q", got, want)
	}
	if got, want := p.CardDir("card9"), filepath.Join("/home", "cards", "card9"); got != want {
		t.Errorf("CardDir = %q, want %q", got, want)
	}
	if p.CardDir("a") == p.CardDir("b") {
		t.Error("two cards share one worktree directory")
	}
}

func TestNewWithEnvOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ALAMINO_HOME", dir)

	p, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if p.Root() != dir {
		t.Errorf("Root() = %q, want %q", p.Root(), dir)
	}
}

func TestNewRejectsDefaultRootInTests(t *testing.T) {
	t.Setenv("ALAMINO_HOME", "")
	t.Setenv("ALAMINO_ALLOW_DEFAULT_ROOT_IN_TESTS", "")

	if _, err := New(); err == nil {
		t.Fatal("New() should reject the default root under go test")
	}
}

func TestNewDefault(t *testing.T) {
	t.Setenv("ALAMINO_HOME", "")
	t.Setenv("ALAMINO_ALLOW_DEFAULT_ROOT_IN_TESTS", "1")

	p, err := New()
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if want := filepath.Join(home, ".alamino"); p.Root() != want {
		t.Errorf("Root() = %q, want %q", p.Root(), want)
	}
}

func TestEnsureDirsCreatesOwnerOnlyDirectories(t *testing.T) {
	p := WithRoot(filepath.Join(t.TempDir(), "home"))
	if err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{p.Root(), p.ClonesDir(), p.CardsDir(), p.ChecksDir(), p.ToolsDir(), p.LogsDir(), p.ServerPIDsDir()} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("%s was not created: %v", dir, err)
		}
		if !info.IsDir() {
			t.Errorf("%s is not a directory", dir)
		}
		// Windows does not report Unix permission bits.
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
			t.Errorf("%s has mode %o, want 700", dir, info.Mode().Perm())
		}
	}
	// A second call on an existing home is not an error.
	if err := p.EnsureDirs(); err != nil {
		t.Errorf("second EnsureDirs: %v", err)
	}
}
