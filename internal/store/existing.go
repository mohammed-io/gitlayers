package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// existingKind classifies a non-empty file found at the database path.
type existingKind int

const (
	// kindCurrent is a letsreview database with Laravel's migrations table
	// and only known migrations: Open applies any pending migrations.
	kindCurrent existingKind = iota
	// kindOld is a letsreview database from a pre-Laravel migration runner
	// (it has app tables but no Laravel migrations table). It is moved aside
	// untouched and a fresh database is created at the original path.
	kindOld
	// kindNewer is a database recording migrations this binary does not know.
	kindNewer
	// kindNotLetsreview is a file that is not a letsreview database at all.
	kindNotLetsreview
)

// appTables are the table names that mark a pre-Laravel database as belonging
// to letsreview. The legacy migrations table is included because older
// databases always had one alongside the app tables.
var appTables = map[string]bool{
	"branches":                  true,
	"comments":                  true,
	"diagram_messages":          true,
	"diagram_participants":      true,
	"diagrams":                  true,
	"events":                    true,
	"explanation_requests":      true,
	"explanations":              true,
	"github_comment_deliveries": true,
	"hunk_decisions":            true,
	"hunk_question_answers":     true,
	"meta":                      true,
	"migrations":                true,
	"pass_acp_sessions":         true,
	"pipeline_artifacts":        true,
	"pipeline_batches":          true,
	"pipeline_input_blobs":      true,
	"pipeline_pass_input_files": true,
	"pipeline_pass_inputs":      true,
	"pipeline_pass_logs":        true,
	"pipeline_pass_states":      true,
	"pipeline_runs":             true,
	"sessions":                  true,
	"summaries":                 true,
}

// prepareDatabaseFile inspects or creates the database file at path. An
// existing letsreview database from the old runner is moved aside (with its
// -wal and -shm sidecars) and a fresh 0600 file is created; a file that is not
// a letsreview database and a newer-than-known database both error and are
// left untouched.
func prepareDatabaseFile(path string) error {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return createDatabaseFile(path)
	case err != nil:
		return fmt.Errorf("store: stat %s: %w", path, err)
	case info.IsDir():
		return fmt.Errorf("store: %s is not a letsreview database: it is a directory", path)
	case info.Size() == 0:
		if err := os.Chmod(path, 0o600); err != nil {
			return fmt.Errorf("store: chmod %s: %w", path, err)
		}
		return nil
	}

	kind, err := inspectExisting(path)
	if err != nil {
		return err
	}
	switch kind {
	case kindCurrent:
		if err := os.Chmod(path, 0o600); err != nil {
			return fmt.Errorf("store: chmod %s: %w", path, err)
		}
		return nil
	case kindOld:
		backup, err := moveAside(path, time.Now())
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "letsreview: moved pre-Laravel review database %s to %s; creating a fresh database\n", path, backup)
		return createDatabaseFile(path)
	default:
		// inspectExisting only returns the error kinds with an error.
		return fmt.Errorf("store: %s is not a letsreview database", path)
	}
}

// inspectExisting reads an existing file with SQLite in read-only mode so a
// refused or old database is never modified.
func inspectExisting(path string) (existingKind, error) {
	conn, err := sql.Open("sqlite", readOnlyDSN(path))
	if err != nil {
		return kindNotLetsreview, fmt.Errorf("store: %s is not a letsreview database: %w", path, err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)

	tables, err := tableNames(conn)
	if err != nil {
		return kindNotLetsreview, fmt.Errorf("store: %s is not a letsreview database: %w", path, err)
	}
	if len(tables) == 0 {
		return kindCurrent, nil
	}
	if tables["migrations"] && hasLaravelMigrationsTable(conn) {
		return checkKnownMigrations(path, conn)
	}
	if looksLikeLetsreview(tables) {
		return kindOld, nil
	}
	return kindNotLetsreview, fmt.Errorf("store: %s is not a letsreview database", path)
}

func readOnlyDSN(path string) string {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	q := u.Query()
	q.Set("mode", "ro")
	u.RawQuery = q.Encode()
	return u.String()
}

func tableNames(conn *sql.DB) (map[string]bool, error) {
	rows, err := conn.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables[name] = true
	}
	return tables, rows.Err()
}

func hasLaravelMigrationsTable(conn *sql.DB) bool {
	rows, err := conn.Query(`SELECT name FROM pragma_table_info('migrations')`)
	if err != nil {
		return false
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false
		}
		columns[name] = true
	}
	return rows.Err() == nil && columns["id"] && columns["migration"] && columns["batch"]
}

func checkKnownMigrations(path string, conn *sql.DB) (existingKind, error) {
	known := make(map[string]bool, len(migrations))
	for _, m := range migrations {
		known[m.Name] = true
	}
	rows, err := conn.Query(`SELECT migration FROM migrations ORDER BY id`)
	if err != nil {
		return kindNotLetsreview, fmt.Errorf("store: read migrations of %s: %w", path, err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return kindNotLetsreview, fmt.Errorf("store: read migrations of %s: %w", path, err)
		}
		if !known[name] {
			return kindNewer, fmt.Errorf("store: database %s was written by a newer letsreview (unknown migration %q); this binary only knows %s",
				path, name, strings.Join(knownMigrationNames(), ", "))
		}
	}
	if err := rows.Err(); err != nil {
		return kindNotLetsreview, fmt.Errorf("store: read migrations of %s: %w", path, err)
	}
	return kindCurrent, nil
}

func knownMigrationNames() []string {
	names := make([]string, len(migrations))
	for i, m := range migrations {
		names[i] = m.Name
	}
	return names
}

// looksLikeLetsreview recognizes a pre-Laravel letsreview database: it has
// the projects table and at least one other table from the app schema (or the
// legacy migrations table).
func looksLikeLetsreview(tables map[string]bool) bool {
	if !tables["projects"] {
		return false
	}
	for name := range appTables {
		if name != "migrations" && tables[name] {
			return true
		}
	}
	return tables["migrations"]
}

// moveAside renames path and its -wal/-shm sidecars to a unique
// `<path>.pre-laravel-<unix time>` name that never overwrites an existing
// file. A second collision gets a `-2`, `-3`, … suffix.
func moveAside(path string, now time.Time) (string, error) {
	base := fmt.Sprintf("%s.pre-laravel-%d", path, now.Unix())
	candidate := base
	for n := 2; backupExists(candidate); n++ {
		candidate = fmt.Sprintf("%s-%d", base, n)
	}

	if err := os.Rename(path, candidate); err != nil {
		return "", fmt.Errorf("store: move %s aside: %w", path, err)
	}
	moved := make([]string, 0, 2)
	for _, suffix := range []string{"-wal", "-shm"} {
		src := path + suffix
		if _, err := os.Lstat(src); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			rollbackAside(path, candidate, moved)
			return "", fmt.Errorf("store: stat %s: %w", src, err)
		}
		if err := os.Rename(src, candidate+suffix); err != nil {
			rollbackAside(path, candidate, moved)
			return "", fmt.Errorf("store: move %s aside: %w", src, err)
		}
		moved = append(moved, suffix)
	}
	return candidate, nil
}

func rollbackAside(path, candidate string, moved []string) {
	for _, suffix := range moved {
		_ = os.Rename(candidate+suffix, path+suffix)
	}
	_ = os.Rename(candidate, path)
}

func backupExists(base string) bool {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if _, err := os.Lstat(base + suffix); err == nil {
			return true
		}
	}
	return false
}

// createDatabaseFile creates a fresh 0600 database file at path without
// overwriting anything.
func createDatabaseFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("store: create %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("store: create %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("store: chmod %s: %w", path, err)
	}
	return nil
}
