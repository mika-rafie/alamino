// Package core is what the two programs do. The alamino command and the
// window of the app call the same functions here and print or draw what they
// return, so the two never give different answers and neither holds a rule of
// its own.
package core

import (
	"context"
	"fmt"
	"strconv"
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
	}, nil
}

// changeCheck is how often WatchChanges looks at the database. A change made
// by the other program shows in the window within about this long.
const changeCheck = 500 * time.Millisecond

// WatchChanges calls changed soon after anything is written to the database,
// by this program or by the other one, and returns when ctx ends. The window
// reads again what it shows when it is told, so a task added on the command
// line appears there without a restart.
func (c *Core) WatchChanges(ctx context.Context, changed func()) error {
	return c.db.Watch(ctx, changeCheck, changed)
}

// Close closes the database.
func (c *Core) Close() error {
	return c.db.Close()
}

// cloneOf is the app's clone of a project. Its folder is named after the id,
// which is never given to another project.
func (c *Core) cloneOf(projectID int64) clone.Clone {
	return clone.At(c.home.CloneDir(strconv.FormatInt(projectID, 10)))
}
