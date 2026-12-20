// Package paths names every location under the app's home, so the layout is
// decided in one place and no other package joins a path under it by hand.
package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Paths gives access to the locations under the app's home. The home is
// ALAMINO_HOME when it is set and ~/.alamino otherwise. Tests use WithRoot.
type Paths struct {
	root string
}

// New returns Paths rooted at ALAMINO_HOME or ~/.alamino.
//
// Under go test it refuses the default home unless
// ALAMINO_ALLOW_DEFAULT_ROOT_IN_TESTS is 1, so a test that forgets to set
// ALAMINO_HOME can never write into the home of the person running it.
func New() (*Paths, error) {
	if env := os.Getenv("ALAMINO_HOME"); env != "" {
		return &Paths{root: env}, nil
	}
	if testing.Testing() && os.Getenv("ALAMINO_ALLOW_DEFAULT_ROOT_IN_TESTS") != "1" {
		return nil, fmt.Errorf("ALAMINO_HOME must be set under go test to avoid touching the real alamino home")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &Paths{root: filepath.Join(home, ".alamino")}, nil
}

// WithRoot returns Paths rooted at a directory of the caller's choice.
func WithRoot(root string) *Paths {
	return &Paths{root: root}
}

// Root is the app's home.
func (p *Paths) Root() string { return p.root }

// DB is the app's one database. It is a different file from the
// state.sqlite of the push gate this app replaced, which is never opened.
func (p *Paths) DB() string { return filepath.Join(p.root, "alamino.sqlite") }

// ClonesDir holds the app's own bare clone of each project.
func (p *Paths) ClonesDir() string { return filepath.Join(p.root, "clones") }

// CloneDir is the bare clone of one project.
func (p *Paths) CloneDir(projectID string) string {
	return filepath.Join(p.root, "clones", projectID+".git")
}

// ExcludeLock is the file held while the list of files git passes over in
// the clone of one project is read and written, so two programs, or two
// cards made ready at once, never write it both and never lose a file the
// other added.
func (p *Paths) ExcludeLock(projectID string) string {
	return filepath.Join(p.root, "clones", projectID+".exclude.lock")
}

// CardsDir holds one worktree per card.
func (p *Paths) CardsDir() string { return filepath.Join(p.root, "cards") }

// CardDir is the worktree of one card.
func (p *Paths) CardDir(cardID string) string {
	return filepath.Join(p.root, "cards", cardID)
}

// CardLock is the file held while the worktree of one card is made, so that
// the program that starts a card and the one that runs the cards never make
// it both.
func (p *Paths) CardLock(cardID string) string {
	return filepath.Join(p.root, "cards", cardID+".lock")
}

// CardSetupLog is what the commands of the recipe printed when the worktree
// of one card was last made ready. Each setup writes it anew.
func (p *Paths) CardSetupLog(cardID string) string {
	return filepath.Join(p.root, "logs", "card-"+cardID+"-setup.log")
}

// EngineLock is the file the program that runs the cards holds a lock on
// while it does, so that one program runs them at a time and no card is run
// twice. Only a program that runs the cards takes it.
func (p *Paths) EngineLock() string { return filepath.Join(p.root, "engine.lock") }

// EngineRunning is the file the program that runs the cards also holds a
// lock on, for a program to look at. A look holds a share of it for a
// moment, which would turn a program away from EngineLock, so the two are
// apart.
func (p *Paths) EngineRunning() string { return filepath.Join(p.root, "engine.running") }

// HelpersDir holds the helper commands a role of a card runs, under the
// names its role files give them, each calling the alamino program. A role
// runner puts it first on the PATH of a role.
func (p *Paths) HelpersDir() string { return filepath.Join(p.root, "helpers") }

// ChecksDir holds the working trees in which recipes are checked, one per
// project, each with the lock that lets one check of the project run at a
// time.
func (p *Paths) ChecksDir() string { return filepath.Join(p.root, "checks") }

// CheckDir is the working tree in which the recipe of one project is checked.
// It exists only while a check runs.
func (p *Paths) CheckDir(projectID string) string {
	return filepath.Join(p.root, "checks", projectID)
}

// CheckLock is the file a check of one project holds a lock on while it runs.
// Only a check takes it, so a check that finds it held knows that another one
// runs.
func (p *Paths) CheckLock(projectID string) string {
	return filepath.Join(p.root, "checks", projectID+".lock")
}

// CheckRunning is the file a check of one project also holds a lock on while
// it runs, for a program to look at. A look holds a share of it for a moment,
// which would turn a check away from CheckLock, so the two are apart.
func (p *Paths) CheckRunning(projectID string) string {
	return filepath.Join(p.root, "checks", projectID+".running")
}

// CheckLog is what the commands of the last check of one project's recipe
// printed. Each check writes it anew.
func (p *Paths) CheckLog(projectID string) string {
	return filepath.Join(p.root, "logs", "check-"+projectID+".log")
}

// ToolsDir holds the quality tools and the Python environment they run in,
// which a setup of the tools makes. Nothing a measurement runs downloads
// anything into it.
func (p *Paths) ToolsDir() string { return filepath.Join(p.root, "tools") }

// ToolsEnvironment is the Python environment of the quality tools: the
// interpreter and the packages they need, pinned.
func (p *Paths) ToolsEnvironment() string { return filepath.Join(p.root, "tools", "env") }

// ToolsSource holds the sources of the quality tools, written out of the
// program, and the script that starts one of them.
func (p *Paths) ToolsSource() string { return filepath.Join(p.root, "tools", "src") }

// ToolsGrammars is where the grammars the quality tools parse with are kept.
// It is in the place of the cache folder of the person, where the tools
// would otherwise fetch them on first use.
func (p *Paths) ToolsGrammars() string { return filepath.Join(p.root, "tools", "grammars") }

// ToolsCommands holds a command named after each quality tool, which runs
// the tool as a measurement does. A role runner puts it on the PATH of a
// role.
func (p *Paths) ToolsCommands() string { return filepath.Join(p.root, "tools", "bin") }

// ToolsState records what the last setup of the tools made.
func (p *Paths) ToolsState() string { return filepath.Join(p.root, "tools", "state.json") }

// ToolsLock is the file a setup of the tools, or a measurement, holds a lock
// on while it runs, so that one of them runs at a time in either program.
// Only a setup or a measurement takes it, so one that finds it held knows
// that another one runs.
func (p *Paths) ToolsLock() string { return filepath.Join(p.root, "tools", "busy.lock") }

// ToolsRunning is the file a setup of the tools, or a measurement, also holds
// a lock on while it runs, for a program to look at. A look holds a share of
// it for a moment, which would turn a setup away from ToolsLock, so the two
// are apart.
func (p *Paths) ToolsRunning() string { return filepath.Join(p.root, "tools", "busy.running") }

// ToolsLog is what the last setup of the tools printed. Each setup writes it
// anew.
func (p *Paths) ToolsLog() string { return filepath.Join(p.root, "logs", "tools.log") }

// MeasuresDir holds the working trees of the measurements that run.
func (p *Paths) MeasuresDir() string { return filepath.Join(p.root, "measures") }

// MeasureDir is the working tree in which the quality of one project is
// measured. It exists only while a measurement runs.
func (p *Paths) MeasureDir(projectID string) string {
	return filepath.Join(p.root, "measures", projectID)
}

// MeasureLog holds what the commands and the tools of the last measurement
// of one project printed.
func (p *Paths) MeasureLog(projectID string) string {
	return filepath.Join(p.root, "logs", "measure-"+projectID+".log")
}

// CardMeasureLog holds what the commands and the tools printed when one
// commit of a card was last measured to open its pull request: which is
// "base" for the commit the card started from and "final" for its final
// commit, so neither measurement writes over the other.
func (p *Paths) CardMeasureLog(cardID, which string) string {
	return filepath.Join(p.root, "logs", "card-"+cardID+"-"+which+".log")
}

// PullRequestLock is the file the opening of the pull request of one card
// holds a lock on, from the measurement until the pull request is
// recorded, so that one program at a time opens it, brings it up to date or
// updates the card from its base.
func (p *Paths) PullRequestLock(cardID string) string {
	return filepath.Join(p.root, "locks", "pull-request-"+cardID+".lock")
}

// PullRequestRunning is the file what holds PullRequestLock also holds a
// lock on, for a program to look at. A look holds a share of it for a
// moment, which would turn the next one away from PullRequestLock, so the
// two are apart.
func (p *Paths) PullRequestRunning(cardID string) string {
	return filepath.Join(p.root, "locks", "pull-request-"+cardID+".running")
}

// QualityDir holds what the measurements of one project keep from one to
// the next outside its working tree: the record mutator compares a run with,
// and the list of the files a tool is given.
func (p *Paths) QualityDir(projectID string) string {
	return filepath.Join(p.root, "quality", projectID)
}

// LogsDir holds the logs of the two programs and of the role runs.
func (p *Paths) LogsDir() string { return filepath.Join(p.root, "logs") }

// CLILog is the log of the alamino command.
func (p *Paths) CLILog() string { return filepath.Join(p.root, "logs", "cli.log") }

// AppLog is the log of the desktop app.
func (p *Paths) AppLog() string { return filepath.Join(p.root, "logs", "app.log") }

// TurnLogsDir holds the live logs of the role runs.
func (p *Paths) TurnLogsDir() string { return filepath.Join(p.root, "logs", "turns") }

// TurnLog is the live log of one role run: what the agent printed as it
// worked, and how the run ended. A second call of the same run, its audit
// step or the answer to its question, writes on after the first.
func (p *Paths) TurnLog(turnID string) string {
	return filepath.Join(p.root, "logs", "turns", turnID+".log")
}

// ServerPIDsDir holds one file per agent server the app started (opencode,
// rovodev), so a later start can stop the ones a crash left behind.
func (p *Paths) ServerPIDsDir() string { return filepath.Join(p.root, "servers") }

// EnsureDirs creates the home and its directories. They are readable by
// their owner only, because a card's worktree can hold copied secrets.
func (p *Paths) EnsureDirs() error {
	dirs := []string{
		p.root,
		p.ClonesDir(),
		p.CardsDir(),
		p.ChecksDir(),
		p.ToolsDir(),
		p.LogsDir(),
		p.ServerPIDsDir(),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	return nil
}
