// Package store provides SQLite-backed persistence for gitlayers.
//
// Connections come from Laravel's db package with its SQLite driver (built on
// the pure-Go modernc.org/sqlite, no CGO). The schema stays vanilla SQLite, so
// database files remain byte-compatible with libSQL.
//
// # Location
//
// Open resolves its argument in this order: an explicit path wins; otherwise
// the GITLAYERS_DB environment variable; otherwise the default
// ~/.gitlayers/gitlayers-v2.db. The directory is created 0700 when missing and
// the database file is kept 0600. The special path ":memory:" (or
// GITLAYERS_DB=:memory:) opens a shared-cache in-memory database capped to a
// single pooled connection, which is useful for ephemeral stores and tests.
//
// # Timestamps
//
// Timestamp convention for every table in this milestone: timestamps are
// INTEGER Unix-epoch seconds in UTC. Nullable timestamp columns stay NULL
// until the event they represent happens. Go converts with time.Unix(sec, 0).
package store

import (
	"context"
	"fmt"
	"github.com/mohammed-io/gitlayers/internal/legacy"
	"os"
	"path/filepath"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
)

// EnvDB names the environment variable that overrides the default database
// location when Open is called with an empty path.
const EnvDB = "GITLAYERS_DB"

// memoryPath opens an in-memory database. Laravel's SQLite driver keeps a
// single connection for it, so every query sees the same data.
const memoryPath = ":memory:"

// DB is a handle to the gitlayers SQLite database. Its pool is Laravel's
// (see Open): transactions take the write lock up front and every connection
// enforces foreign keys with a busy timeout.
//
// A file-backed DB also holds the single-owner flock acquired by Open in
// lock; Close releases it. In-memory DBs keep lock nil.
type DB struct {
	conn   *db.DB
	path   string
	memory bool
	lock   *os.File
}

// Open opens (creating if needed) the database at path and applies pending
// migrations through Laravel's migrator. Re-opening an already-migrated
// database applies nothing.
//
// An empty path falls back to EnvDB and then to
// ~/.gitlayers/gitlayers-v2.db. ":memory:" opens an in-memory database.
//
// File-backed databases take an exclusive non-blocking flock on
// "<db path>.lock" and hold it until Close. A second opener fails fast with an
// error wrapping ErrDatabaseLocked.
func Open(path string) (*DB, error) {
	resolved, err := resolvePath(path)
	if err != nil {
		return nil, err
	}
	memory := resolved == memoryPath
	if !memory {
		if err := ensureParentDir(resolved); err != nil {
			return nil, err
		}
	}
	d := &DB{path: resolved, memory: memory}
	if !memory {
		// Fail before the driver even touches the file: the second
		// opener must not race the owner's WAL.
		lockFile, err := acquireDatabaseLock(resolved)
		if err != nil {
			return nil, err
		}
		d.lock = lockFile
		if err := prepareDatabaseFile(resolved); err != nil {
			releaseDatabaseLock(d.lock)
			d.lock = nil
			return nil, err
		}
	}
	conn, err := db.Open(db.Config{URL: sqliteURL(resolved), Name: "gitlayers"}, sqlite.Driver)
	if err != nil {
		releaseDatabaseLock(d.lock)
		return nil, fmt.Errorf("store: open %s: %w", resolved, err)
	}
	d.conn = conn
	if err := d.migrate(); err != nil {
		d.Close()
		return nil, err
	}
	if !memory {
		if err := enforceSidecarPerms(resolved); err != nil {
			d.Close()
			return nil, err
		}
	}
	return d, nil
}

// sqliteURL maps a resolved path to a Laravel SQLite URL. Absolute paths
// become sqlite:///abs/path; memoryPath becomes sqlite::memory:. Every
// connection runs with synchronous=NORMAL: in WAL mode it stays durable
// across application crashes and only a power loss can drop the last commits.
func sqliteURL(path string) string {
	const params = "?_pragma=synchronous(NORMAL)"
	if path == memoryPath {
		return "sqlite::memory:" + params
	}
	return "sqlite://" + path + params
}

// Close closes the database and releases the single-owner lock.
func (d *DB) Close() error {
	err := d.conn.Close()
	releaseDatabaseLock(d.lock)
	d.lock = nil
	return err
}

// migrate runs the pending migrations, each in its own transaction.
func (d *DB) migrate() error {
	if _, err := (db.Migrator{DB: d.conn, Migrations: migrations}).Migrate(context.Background()); err != nil {
		return fmt.Errorf("store: migrate %s: %w (point --db or GITLAYERS_DB at a new file)", d.path, err)
	}
	return nil
}

// Path reports the resolved database path (":memory:" in memory mode).
func (d *DB) Path() string { return d.path }

// InMemory reports whether the database is the shared-cache in-memory one.
func (d *DB) InMemory() bool { return d.memory }

// resolvePath maps an empty path to EnvDB and then to the default
// ~/.gitlayers/gitlayers-v2.db. Non-empty paths are returned unchanged.
func resolvePath(path string) (string, error) {
	if path != "" {
		return path, nil
	}
	if env := os.Getenv(EnvDB); env != "" {
		return env, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", fmt.Errorf("store: no database path (set %s or pass a path): %w", EnvDB, err)
	}
	return legacy.Database(home), nil
}

// ensureParentDir creates the database parent directory (0700) when missing.
// Existing directory permissions are left untouched: the directory may be
// shared (e.g. GITLAYERS_DB=/tmp/x.db) and we must never chmod directories we
// did not create.
func ensureParentDir(path string) error {
	dir := filepath.Dir(path)
	if dir == "." {
		return nil
	}
	if _, err := os.Stat(dir); err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("store: stat %s: %w", dir, err)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("store: create %s: %w", dir, err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("store: chmod %s: %w", dir, err)
		}
	}
	return nil
}

// enforceSidecarPerms keeps the WAL and shared-memory sidecar files as
// restrictive as the database file itself. Sidecars may not exist yet; that
// is not an error.
func enforceSidecarPerms(path string) error {
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar := path + suffix
		if _, err := os.Stat(sidecar); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("store: stat %s: %w", sidecar, err)
		}
		if err := os.Chmod(sidecar, 0o600); err != nil {
			return fmt.Errorf("store: chmod %s: %w", sidecar, err)
		}
	}
	return nil
}
