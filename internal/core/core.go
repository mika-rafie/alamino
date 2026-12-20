// Package core is what the two programs do. The alamino command and the
// window of the app call the same functions here and print or draw what they
// return, so the two never give different answers and neither holds a rule of
// its own.
package core

import (
	"context"
	"fmt"
	"maps"
	"strconv"
	"sync"
	"time"

	"github.com/mika-rafie/alamino/internal/agentsession"
	"github.com/mika-rafie/alamino/internal/clone"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/runenv"
	"github.com/mika-rafie/alamino/internal/types"
)

// Core is the open state of a program: the database and the app's home.
type Core struct {
	db   *db.DB
	home *paths.Paths
	now  func() time.Time
	// readers finds the sessions of the agents, and sessions says where the
	// agents keep them.
	readers  []agentsession.Reader
	sessions agentsession.Options
	// toolSources is where a setup of the quality tools fetches from: the
	// real places, which tests replace with folders of their own.
	toolSources qualitytools.Sources
	// packs opens the packs a card can go down: the ones the programs
	// carry, which tests replace with packs of their own.
	packs func() (*pack.Library, error)
	// agentPrograms gives the program an agent of a role is started as, in
	// the place of the one found on the PATH: nil for the programs, and the
	// fake agent in tests.
	agentPrograms map[types.AgentName]string
	// scanned is called by the run of the cards each time it has read
	// every card, with whether it started a step and a look at whether a
	// card has a step running. It is nil for the programs: a test sets it
	// to end a step at a moment of its choosing.
	scanned func(started bool, busy func(cardID int64) bool)
	// reading is called by the run of the cards with each card it read from
	// the list of the cards, before it reads that card. Only tests set it.
	reading func(card db.Card)
	// releasing is called when the lock of the run of the cards that
	// endLeftGoing took is let go, and what it returns is joined to the
	// answer. Only tests set it, to make letting go fail.
	releasing func() error
	// stopping stops the processes that stand in the worktree of a card in
	// the place of stopProcesses, and returns how many it stopped. Only
	// tests set it, to make the stop fail.
	stopping func(dir string) (int, error)
	// updated is called by an update from base once its merge is recorded,
	// before the worktree of the card moves to it. Only tests set it, to
	// stop the update or make the move fail at that moment.
	updated func(cardID int64)

	// runs guards checks, tooling and closing.
	runs sync.Mutex
	// checks is the checks of a recipe this program runs, by the id of the
	// project.
	checks map[int64]*runningCheck
	// tooling is the setup of the tools or the measurement this program
	// runs, and nil when it runs none. One runs at a time, in either
	// program.
	tooling *runningTools
	// openings is the openings of a pull request this program runs, by the
	// id of the card, its bringing up to date and the updates of a card from
	// its base among them.
	openings map[int64]*runningOpening
	// cards is the run of the cards in this program, and nil when it runs
	// none, and cardsHere says it holds the lock of the run, so the cards
	// are run here.
	cards     *runningCheck
	cardsHere bool
	// closing says the core is closing, so nothing starts.
	closing bool
	// running counts the checks, setups and measurements of this program
	// that have not ended.
	running sync.WaitGroup
}

// Open makes the folders of the app's home, opens the database and brings
// its schema up to date. Close it when the program ends.
func Open(home *paths.Paths) (*Core, error) {
	if err := home.EnsureDirs(); err != nil {
		return nil, fmt.Errorf("create the folders under %s: %w", home.Root(), err)
	}
	database, err := db.Open(home.DB())
	if err != nil {
		return nil, err
	}
	return &Core{
		db: database, home: home, now: time.Now,
		packs:   pack.Builtin,
		readers: agentsession.Readers(),
		// Where the agents keep their sessions is settled once, here, from
		// the environment the program was started in.
		sessions: agentsession.Options{Homes: runenv.CaptureTranscriptHomes()},
		checks:   map[int64]*runningCheck{},
		openings: map[int64]*runningOpening{},
	}, nil
}

// OpenWithSources is Open with the places a setup of the quality tools
// fetches from given in the place of PyPI and the host of the grammars. The
// programs call Open: this is for the tests of the packages that drive a
// core, which set the tools up from toolstest.Sources.
func OpenWithSources(home *paths.Paths, sources qualitytools.Sources) (*Core, error) {
	c, err := Open(home)
	if err != nil {
		return nil, err
	}
	c.toolSources = sources
	return c, nil
}

// UsePacks makes the core carry the packs of lib in the place of the packs
// built into the programs. The programs never call it: it is for the tests
// that run a card down a fixture pack of internal/pack/packtest, and for
// cmd/fixturealamino, which those tests give the roles of such a card.
func (c *Core) UsePacks(lib *pack.Library) {
	c.packs = func() (*pack.Library, error) { return lib, nil }
}

// changeCheck is how often WatchChanges looks at the database. A change made
// by the other program shows in the window within about this long.
const changeCheck = 500 * time.Millisecond

// WatchChanges calls changed soon after anything is written to the database,
// by this program or by the other one, and soon after a check of a recipe, a
// setup of the tools or a measurement starts or ends in either, and returns
// when ctx ends. The window reads again what it shows when it is told, so a
// task added on the command line appears there without a restart, and so
// does a check or a measurement started there. changed is called once at a
// time.
func (c *Core) WatchChanges(ctx context.Context, changed func()) error {
	var once sync.Mutex
	tell := func() {
		once.Lock()
		defer once.Unlock()
		changed()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	checks := make(chan struct{})
	go func() {
		defer close(checks)
		c.watchRuns(ctx, changeCheck, tell)
	}()
	err := c.db.Watch(ctx, changeCheck, tell)
	cancel()
	<-checks
	return err
}

// watchRuns calls changed soon after a check of a recipe, a setup of the
// tools or a measurement starts or ends, in this program or the other one,
// until ctx ends. None writes to the database before it ends, and a stopped
// one or a setup nothing at all, so the lock each holds while it runs is
// what tells of it.
func (c *Core) watchRuns(ctx context.Context, every time.Duration, changed func()) {
	last := c.runningNow()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if now := c.runningNow(); !maps.Equal(now, last) {
			last = now
			changed()
		}
	}
}

// Close stops the checks, the setup of the tools, the measurement, the
// openings of a pull request, the updates of a card from its base and the
// run of the cards this program runs, waits until each has ended, its
// working tree is gone and no process of a turn is left, and closes the
// database.
func (c *Core) Close() error {
	c.stopRuns()
	return c.db.Close()
}

// cloneOf is the app's clone of a project. Its folder is named after the id,
// which is never given to another project.
func (c *Core) cloneOf(projectID int64) clone.Clone {
	return clone.At(c.home.CloneDir(strconv.FormatInt(projectID, 10)))
}
