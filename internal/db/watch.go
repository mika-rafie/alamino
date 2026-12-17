package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Watch calls changed soon after a change is committed to the database, by
// this program or by the other one, and returns when ctx ends. It looks every
// so often, on a connection of its own, so it never waits behind the
// program's own queries.
//
// SQLite's data_version tells a connection whether another connection has
// committed since it last asked. The program's own connection is another
// connection to this one, so the one question covers the writes of both
// programs.
//
// A burst of writes between two looks is one call.
func (d *DB) Watch(ctx context.Context, every time.Duration, changed func()) error {
	return d.watch(ctx, every, func() {}, changed)
}

// watch is Watch, and it calls ready once it knows where the database
// stands, so a test knows that a write after that is a change.
func (d *DB) watch(ctx context.Context, every time.Duration, ready, changed func()) error {
	pool, err := sql.Open("sqlite", d.source)
	if err != nil {
		return fmt.Errorf("watch the database: %w", err)
	}
	defer pool.Close()
	// data_version means something only on the connection that asked
	// before, so every look is made on this one.
	conn, err := pool.Conn(ctx)
	if err != nil {
		return watchEnded(ctx, err)
	}
	defer conn.Close()

	last, err := dataVersion(ctx, conn)
	if err != nil {
		return watchEnded(ctx, err)
	}
	ready()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		version, err := dataVersion(ctx, conn)
		if err != nil {
			return watchEnded(ctx, err)
		}
		if version != last {
			last = version
			changed()
		}
	}
}

// watchEnded is what Watch returns for err: nothing when ctx ended, which is
// how a watch is meant to stop.
func watchEnded(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return fmt.Errorf("watch the database: %w", err)
}

func dataVersion(ctx context.Context, conn *sql.Conn) (int64, error) {
	var version int64
	if err := conn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&version); err != nil {
		return 0, err
	}
	return version, nil
}
