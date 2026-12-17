// Package db is the app's one SQLite database. The desktop app and the
// alamino command open the same file, so every setting here assumes two
// programs reading and writing at the same time.
package db

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite" // the pure-Go driver, so the command builds without cgo
)

// DB is an open database whose schema is up to date.
type DB struct {
	sql *sql.DB
	// source is the connection string, for a connection of its own, such
	// as the one Watch reads with.
	source string
}

// Open opens the database at path, creating it when it does not exist, and
// brings its schema up to date.
//
// It refuses a database whose schema is newer than this program knows, so an
// older program never writes rows a newer one would misread.
func Open(path string) (*DB, error) {
	return open(path, migrations)
}

func open(path string, steps []migration) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	if err := createOwnerOnly(path); err != nil {
		return nil, err
	}
	source, err := dsn(path)
	if err != nil {
		return nil, err
	}
	sqlDB, err := sql.Open("sqlite", source)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// One connection per program keeps a transaction and the statements
	// around it on the same connection. The other program is a second
	// connection, which the write-ahead log and the busy timeout handle.
	sqlDB.SetMaxOpenConns(1)
	if err := migrateWhenFree(sqlDB, steps); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return &DB{sql: sqlDB, source: source}, nil
}

// createOwnerOnly makes the database file before SQLite does, readable and
// writable by its owner only. SQLite would create it readable by everyone the
// folder lets in, and it gives its write-ahead log and its shared-memory file
// the permissions of the database, so this one call decides all three. The
// folder is owner-only too, but a home that already existed keeps the
// permissions it had.
//
// An existing database is left as it is.
func createOwnerOnly(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("create database: %w", err)
	}
	return file.Close()
}

// openTimeout bounds how long Open waits for another program that is
// creating the same database.
const openTimeout = 10 * time.Second

// migrateWhenFree runs the migrations, and tries again while another program
// holds the database.
//
// The busy timeout covers every ordinary wait. It does not cover the moment a
// new database is switched to the write-ahead log: when two programs create
// the file together, SQLite refuses one of them at once, because waiting there
// could deadlock. That program only has to try again, and it finds the switch
// already made.
func migrateWhenFree(sqlDB *sql.DB, steps []migration) error {
	deadline := time.Now().Add(openTimeout)
	for {
		err := migrate(sqlDB, steps)
		if err == nil || !isBusy(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// sqliteBusy is SQLITE_BUSY, the primary result code of every "the database
// is held by someone else" error. Extended codes keep it in their low byte.
const sqliteBusy = 5

func isBusy(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqliteBusy
}

// dsn builds the connection string as a file: URI, the one form SQLite reads
// the same way on every system. The path is made absolute and escaped, so a
// home directory with a space, a question mark or a hash in its name still
// opens, and so does a Windows path with a drive letter (file:///C:/...).
//
//   - journal_mode(wal): a reader in one program does not block a writer in
//     the other.
//   - busy_timeout: a writer waits for the other program's write to end
//     instead of failing at once.
//   - foreign_keys: SQLite leaves them off unless asked.
//   - _txlock=immediate: a transaction takes the write lock when it starts,
//     so it can never fail halfway because the other program wrote first.
func dsn(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve database path: %w", err)
	}
	slashed := filepath.ToSlash(abs)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed // C:/Users/... becomes /C:/Users/...
	}
	u := url.URL{Scheme: "file", Path: slashed}
	q := url.Values{}
	q.Add("_pragma", "journal_mode(wal)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(on)")
	q.Set("_txlock", "immediate")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Close closes the database.
func (d *DB) Close() error {
	return d.sql.Close()
}

// SchemaVersion is the number of migration steps applied to the database.
func (d *DB) SchemaVersion() (int, error) {
	return schemaVersion(d.sql)
}

type queryer interface {
	QueryRow(query string, args ...any) *sql.Row
}

func schemaVersion(q queryer) (int, error) {
	var version int
	if err := q.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}
