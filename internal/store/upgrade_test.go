package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// writeLegacy creates a database as the previous runner left it, holding one
// project. Its projects table predates the state column, as old versions did.
func writeLegacy(t *testing.T, path string) {
	t.Helper()
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, stmt := range []string{
		"PRAGMA journal_mode = WAL",
		"CREATE TABLE migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, applied_at INTEGER)",
		"INSERT INTO migrations (version, name) VALUES (1, '0001_init.sql')",
		"CREATE TABLE projects (id TEXT PRIMARY KEY, path TEXT NOT NULL, created_at INTEGER, last_ping INTEGER)",
		"INSERT INTO projects VALUES ('p1', '/repo', 100, 200)",
		"CREATE TABLE retired (x TEXT)",
	} {
		if _, err := conn.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
}

func mustKeepProject(t *testing.T, db *DB) {
	t.Helper()
	if got := mustCount(t, db, "SELECT COUNT(*) FROM projects WHERE id = 'p1' AND path = '/repo' AND state = 'active' AND created_at = 100"); got != 1 {
		t.Fatalf("the old project must survive the upgrade, got %d rows", got)
	}
}

func TestOpenUpgradesAnOlderDatabaseAndKeepsTheOriginal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.db")
	writeLegacy(t, path)

	mustKeepProject(t, openAt(t, path))

	backups, err := filepath.Glob(path + ".pre-upgrade-*")
	if err != nil || len(backups) != 1 || !isLegacy(backups[0]) {
		t.Fatalf("expected the original kept as a backup, got %v (%v)", backups, err)
	}
}

func TestOpenBringsOverThePreviousDefaultDatabaseOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(EnvDB, "")
	dir := filepath.Join(home, ".letsreview")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	previous := filepath.Join(dir, previousDefaultName)
	writeLegacy(t, previous)

	db, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	mustKeepProject(t, db)
	db.Close()
	if !isLegacy(previous) {
		t.Fatal("the previous default database must be left in place")
	}
	// The second start uses the upgraded file as it is.
	again, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	mustKeepProject(t, again)
}

func TestFailedUpgradeLeavesTheDatabaseAsItWas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.db")
	writeLegacy(t, path)
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// A project without a path cannot exist in the current schema.
	if _, err := conn.Exec("DROP TABLE projects; CREATE TABLE projects (id TEXT PRIMARY KEY); INSERT INTO projects VALUES ('p1')"); err != nil {
		t.Fatal(err)
	}
	conn.Close()

	if db, err := Open(path); err == nil {
		db.Close()
		t.Fatal("an upgrade that cannot keep every row must fail")
	}
	if !isLegacy(path) {
		t.Fatal("the database must be untouched after a failed upgrade")
	}
	if left, _ := filepath.Glob(path + ".*"); len(left) != 1 || left[0] != path+".lock" {
		t.Fatalf("no partial files may remain, got %v", left)
	}
}
