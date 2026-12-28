package store

// Databases written by the previous migration runner (letsreview up to
// v0.0.7) are upgraded automatically: a new database gets the current schema,
// every row is copied into it, and only then does it take the old one's place.
// The original is never rewritten, so a failed upgrade loses nothing.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
)

// isLegacy reports whether path holds a letsreview database from the previous
// runner: its migrations table is keyed by "version". It only reads.
func isLegacy(path string) bool {
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		return false
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return false
	}
	defer conn.Close()
	var found bool
	err = conn.QueryRow(`SELECT EXISTS (SELECT 1 FROM pragma_table_info('migrations') WHERE name = 'version')
		AND EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'projects')`).Scan(&found)
	return err == nil && found
}

// upgradeLegacy writes the rows of the legacy database at src into a current
// database at dst. When they are the same file, the original is kept under the
// returned backup name; otherwise src itself is the backup.
func upgradeLegacy(src, dst string) (backup string, err error) {
	next := dst + ".upgrading"
	discard := func() {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			os.Remove(next + suffix)
		}
	}
	discard() // a leftover from an interrupted upgrade
	defer discard()

	// Fold the write-ahead log into the file: a log left behind would be
	// replayed onto the new database once it takes this name.
	if err := foldWAL(src); err != nil {
		return "", err
	}
	if err := createEmpty(next); err != nil {
		return "", err
	}
	if err := copyRows(src, next); err != nil {
		return "", err
	}
	backup = src
	if src == dst {
		backup = fmt.Sprintf("%s.pre-upgrade-%d", src, time.Now().Unix())
		if err := os.Link(src, backup); err != nil {
			return "", fmt.Errorf("keep a backup: %w", err)
		}
	}
	return backup, os.Rename(next, dst)
}

func foldWAL(path string) error {
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer conn.Close()
	var mode string
	if err := conn.QueryRow("PRAGMA journal_mode = DELETE").Scan(&mode); err != nil {
		return err
	}
	if !strings.EqualFold(mode, "delete") {
		return errors.New("the database is in use by another program")
	}
	return nil
}

func createEmpty(path string) error {
	if err := prepareFile(path); err != nil {
		return err
	}
	conn, err := db.Open(db.Config{URL: sqliteURL(path), Name: "letsreview-upgrade"}, sqlite.Driver)
	if err != nil {
		return err
	}
	return errors.Join((&DB{conn: conn, path: path}).migrate(), conn.Close())
}

// copyRows copies every table both schemas have, column by column, so a
// database from any earlier version works: what it lacks keeps its default.
func copyRows(src, dst string) error {
	ctx := context.Background()
	pool, err := sql.Open("sqlite", dst)
	if err != nil {
		return err
	}
	defer pool.Close()
	// ATTACH and the pragma belong to one connection.
	conn, err := pool.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Rows arrive table by table; the source already satisfied its keys.
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS old", src); err != nil {
		return err
	}
	tables, err := names(ctx, conn, `SELECT name FROM main.sqlite_master
		WHERE type = 'table' AND name NOT IN ('migrations', 'sqlite_sequence')`)
	if err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range tables {
		columns, err := names(ctx, tx, `SELECT '"' || name || '"' FROM pragma_table_info(?1, 'main')
			WHERE name IN (SELECT name FROM pragma_table_info(?1, 'old'))`, table)
		if err != nil {
			return err
		}
		if len(columns) == 0 {
			continue // a table the old version did not have
		}
		list := strings.Join(columns, ", ")
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO main."%[1]s" (%[2]s) SELECT %[2]s FROM old."%[1]s"`, table, list)); err != nil {
			return fmt.Errorf("copy %s: %w", table, err)
		}
	}
	return tx.Commit()
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func names(ctx context.Context, q queryer, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}
