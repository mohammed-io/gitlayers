package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	_ "modernc.org/sqlite"
)

// openAt opens a store at an explicit path (":memory:" passes through
// unchanged).
func openAt(t *testing.T, path string) *DB {
	t.Helper()
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// openFile opens a file-backed store at a fresh path inside t.TempDir().
func openFile(t *testing.T, parts ...string) *DB {
	t.Helper()
	if len(parts) == 0 {
		parts = []string{"x.db"}
	}
	return openAt(t, filepath.Join(append([]string{t.TempDir()}, parts...)...))
}

func assertFileMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions not enforced on windows")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s perms = %v, want %v", path, got, want)
	}
}

func mustCount(t *testing.T, db *DB, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func tableExists(t *testing.T, db *DB, name string) bool {
	t.Helper()
	var n int64
	err := db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name,
	).Scan(&n)
	if err != nil {
		t.Fatalf("sqlite_master lookup %s: %v", name, err)
	}
	return n == 1
}

func TestOpenFreshFile(t *testing.T) {
	db := openFile(t, "nested", "letsreview-v2.db")
	path := db.Path()

	assertFileMode(t, path, 0o600)
	assertFileMode(t, filepath.Dir(path), 0o700)

	if !tableExists(t, db, "migrations") {
		t.Fatal("Laravel's migrations table missing after Open")
	}
	if got := mustCount(t, db, `SELECT COUNT(*) FROM migrations WHERE migration = '0001_init'`); got != 1 {
		t.Fatalf("0001_init recorded %d times, want 1", got)
	}
	for _, table := range []string{"projects", "branches", "pipeline_runs"} {
		if !tableExists(t, db, table) {
			t.Fatalf("table %s missing after Open", table)
		}
	}

	// WAL sidecars exist after the first write and must be as restrictive as
	// the database file.
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar := path + suffix
		if _, err := os.Stat(sidecar); err == nil {
			assertFileMode(t, sidecar, 0o600)
		}
	}
}

func TestPragmasAppliedOnOpen(t *testing.T) {
	db := openFile(t)

	tests := []struct {
		pragma string
		want   string
	}{
		{"journal_mode", "wal"},
		{"busy_timeout", "5000"},
		{"foreign_keys", "1"},
		{"synchronous", "1"}, // NORMAL
	}
	for _, tt := range tests {
		t.Run(tt.pragma, func(t *testing.T) {
			var got string
			if err := db.QueryRow(`PRAGMA ` + tt.pragma).Scan(&got); err != nil {
				t.Fatalf("PRAGMA %s: %v", tt.pragma, err)
			}
			if got != tt.want {
				t.Fatalf("PRAGMA %s = %q, want %q", tt.pragma, got, tt.want)
			}
		})
	}
}

func TestReopenIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	first := openAt(t, path)
	if _, err := first.Exec(`INSERT INTO projects (id, path, branch, state) VALUES ('p1', '/repo', 'main', 'active')`); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	second := openAt(t, path)
	if got := mustCount(t, second, `SELECT COUNT(*) FROM migrations`); got != 1 {
		t.Fatalf("migrations rows after reopen = %d, want 1", got)
	}
	if got := mustCount(t, second, `SELECT COUNT(*) FROM projects`); got != 1 {
		t.Fatalf("projects after reopen = %d, want the 1 seeded row", got)
	}
}

// TestOpenRefusesPreLaravelDatabaseUntouched covers a database written by the
// previous migration runner: its migrations table has another layout, so
// Open must fail before writing anything and leave the file byte-identical.
func TestOpenRefusesPreLaravelDatabaseUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open legacy fixture: %v", err)
	}
	if _, err := legacy.Exec(`CREATE TABLE migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT NOT NULL UNIQUE,
		applied_at INTEGER NOT NULL DEFAULT (unixepoch()))`); err != nil {
		t.Fatalf("create legacy migrations table: %v", err)
	}
	if _, err := legacy.Exec(`INSERT INTO migrations (version, name) VALUES (1, '0001_init.sql')`); err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy fixture: %v", err)
	}
	before := legacySnapshot(t, path)

	db, err := Open(path)
	if err == nil {
		db.Close()
		t.Fatal("Open succeeded on a database with the previous migrations layout")
	}
	if after := legacySnapshot(t, path); after != before {
		t.Fatalf("refused open changed the legacy schema or rows:\nbefore: %s\nafter:  %s", before, after)
	}
}

// legacySnapshot returns the schema and migration rows of a database, the
// state a refused open must leave alone.
func legacySnapshot(t *testing.T, path string) string {
	t.Helper()
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open snapshot: %v", err)
	}
	defer conn.Close()
	var out string
	for _, query := range []string{
		`SELECT COALESCE(group_concat(sql, ';'), '') FROM sqlite_master`,
		`SELECT COALESCE(group_concat(version || ':' || name, ','), '') FROM migrations`,
	} {
		var part string
		if err := conn.QueryRow(query).Scan(&part); err != nil {
			t.Fatalf("snapshot %q: %v", query, err)
		}
		out += part + "|"
	}
	return out
}

func TestInMemoryMode(t *testing.T) {
	db := openAt(t, ":memory:")

	if !db.InMemory() || db.Path() != ":memory:" {
		t.Fatalf("db = path %q memory %v, want :memory: + true", db.Path(), db.InMemory())
	}
	if _, err := db.Exec(`INSERT INTO meta (key, value) VALUES ('k', 'v')`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if got := mustCount(t, db, `SELECT COUNT(*) FROM meta`); got != 1 {
		t.Fatalf("meta rows = %d, want 1", got)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := os.Stat(":memory:"); err == nil {
		t.Fatal("in-memory mode must not create a file named :memory:")
	}
}

func TestResolvePath(t *testing.T) {
	home := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "override.db")

	tests := []struct {
		name    string
		path    string
		home    string
		env     string
		want    string
		wantErr bool
	}{
		{
			name: "explicit path wins over env",
			path: dbPath, home: home, env: "/elsewhere/db", want: dbPath,
		},
		{
			name: "env beats default",
			path: "", home: home, env: dbPath, want: dbPath,
		},
		{
			name: "default under home",
			path: "", home: home, env: "", want: filepath.Join(home, ".letsreview", "letsreview-v2.db"),
		},
		{
			name: "no path, no env, no home",
			path: "", home: "", env: "", wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", tt.home)
			t.Setenv(EnvDB, tt.env)
			got, err := resolvePath(tt.path)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("resolvePath(%q) = %q, want error", tt.path, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolvePath(%q): %v", tt.path, err)
			}
			if got != tt.want {
				t.Fatalf("resolvePath(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}

// TestEnvVarFileBacked mirrors the acceptance case
// LETSREVIEW_DB=/tmp/x.db: Open("") with the env var set must create the
// database file and the migrations table there.
func TestEnvVarFileBacked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	t.Setenv(EnvDB, path)

	db, err := Open("")
	if err != nil {
		t.Fatalf("Open(\"\") with %s: %v", EnvDB, err)
	}
	defer db.Close()

	assertFileMode(t, path, 0o600)
	if !tableExists(t, db, "migrations") {
		t.Fatal("migrations table missing in env-backed database")
	}
}

// TestQueriesRunThroughEmbeddedHandle pins the contract the persistence code
// relies on: the embedded *sql.DB executes real queries and surfaces driver
// errors as errors.
func TestQueriesRunThroughEmbeddedHandle(t *testing.T) {
	db := openFile(t)
	if _, err := db.Exec(`INSERT INTO meta (key, value) VALUES ('a', 'x'), ('b', 'y')`); err != nil {
		t.Fatalf("Exec: %v", err)
	}
	var got string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = 'b'`).Scan(&got); err != nil {
		t.Fatalf("QueryRow: %v", err)
	}
	if got != "y" {
		t.Fatalf("value = %q, want y", got)
	}
	if _, err := db.Exec(`INSERT INTO meta (key) VALUES ('c')`); err == nil {
		t.Fatal("NOT NULL violation must surface as an error")
	}
	if !errors.Is(sql.ErrNoRows, db.QueryRow(`SELECT value FROM meta WHERE key = 'zz'`).Scan(&got)) {
		t.Fatal("missing row must return sql.ErrNoRows")
	}
}
