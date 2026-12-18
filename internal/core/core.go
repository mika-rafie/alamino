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
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/runenv"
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

	// checking guards checks and closing.
	checking sync.Mutex
	// checks is the checks of a recipe this program runs, by the id of the
	// project.
	checks map[int64]*runningCheck
	// closing says the core is closing, so no check starts.
	closing bool
	// checksRunning counts the checks of this program that have not ended.
	checksRunning sync.WaitGroup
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
		readers: agentsession.Readers(),
		// Where the agents keep their sessions is settled once, here, from
		// the environment the program was started in.
		sessions: agentsession.Options{Homes: runenv.CaptureTranscriptHomes()},
		checks:   map[int64]*runningCheck{},
	}, nil
}

// changeCheck is how often WatchChanges looks at the database. A change made
// by the other program shows in the window within about this long.
const changeCheck = 500 * time.Millisecond

// WatchChanges calls changed soon after anything is written to the database,
// by this program or by the other one, and soon after a check of a recipe
// starts or ends in either, and returns when ctx ends. The window reads again
// what it shows when it is told, so a task added on the command line appears
// there without a restart, and so does a check started there. changed is
// called once at a time.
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
		c.watchChecks(ctx, changeCheck, tell)
	}()
	err := c.db.Watch(ctx, changeCheck, tell)
	cancel()
	<-checks
	return err
}

// watchChecks calls changed soon after a check of a recipe starts or ends,
// in this program or the other one, until ctx ends. A check writes nothing
// before it ends, and a stopped one nothing at all, so the lock it holds
// while it runs is what tells of it.
func (c *Core) watchChecks(ctx context.Context, every time.Duration, changed func()) {
	last := c.checksRunningNow()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if now := c.checksRunningNow(); !maps.Equal(now, last) {
			last = now
			changed()
		}
	}
}

// Close stops the checks this program runs, waits until their working trees
// are gone, and closes the database.
func (c *Core) Close() error {
	c.stopChecks()
	return c.db.Close()
}

// cloneOf is the app's clone of a project. Its folder is named after the id,
// which is never given to another project.
func (c *Core) cloneOf(projectID int64) clone.Clone {
	return clone.At(c.home.CloneDir(strconv.FormatInt(projectID, 10)))
}
