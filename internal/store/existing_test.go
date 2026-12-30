package store

import (
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeOldDatabase creates a database as the pre-Laravel migration runner
// left it: app tables plus its own migrations table (version/name/applied_at)
// and no Laravel migrations table.
func writeOldDatabase(t *testing.T, path string) {
	t.Helper()
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, stmt := range []string{
		`CREATE TABLE migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, applied_at INTEGER)`,
		`INSERT INTO migrations (version, name) VALUES (1, '0001_init.sql')`,
		`CREATE TABLE projects (id TEXT PRIMARY KEY, path TEXT NOT NULL, branch TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT 'active', created_at INTEGER, last_ping INTEGER)`,
		`INSERT INTO projects (id, path, branch) VALUES ('p1', '/repo', 'main')`,
		`CREATE TABLE branches (id INTEGER PRIMARY KEY AUTOINCREMENT, project_id TEXT NOT NULL, name TEXT NOT NULL)`,
		`INSERT INTO branches (project_id, name) VALUES ('p1', 'main')`,
	} {
		if _, err := conn.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
}

func fileBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	defer func() { os.Stderr = old }()
	fn()
	w.Close()
	out, err := io.ReadAll(r)
	r.Close()
	if err != nil {
		t.Fatalf("read stderr: %v", err)
	}
	return string(out)
}

// A pre-Laravel letsreview database is moved aside untouched (never changed
// or deleted), one line is logged, and a fresh migrated database is created
// at the original path.
func TestOpenMovesOldDatabaseAsideAndCreatesFresh(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "review.db")
	writeOldDatabase(t, path)
	before := fileBytes(t, path)

	var db *DB
	var err error
	output := captureStderr(t, func() {
		db, err = Open(path)
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if db == nil {
		t.Fatal("Open returned no store")
	}
	t.Cleanup(func() { db.Close() })

	backups, _ := filepath.Glob(path + ".pre-laravel-*")
	if len(backups) != 1 {
		t.Fatalf("expected one pre-laravel backup, got %v", backups)
	}
	if got := fileBytes(t, backups[0]); string(got) != string(before) {
		t.Fatal("the old database backup was modified")
	}
	if strings.Count(output, "pre-Laravel") != 1 || !strings.Contains(output, backups[0]) {
		t.Fatalf("expected one clear log line naming %s, got %q", backups[0], output)
	}

	// The backup still holds the old data.
	oldConn, err := sql.Open("sqlite", backups[0])
	if err != nil {
		t.Fatal(err)
	}
	var oldProjects int
	if err := oldConn.QueryRow(`SELECT COUNT(*) FROM projects WHERE id = 'p1'`).Scan(&oldProjects); err != nil || oldProjects != 1 {
		oldConn.Close()
		t.Fatalf("old project rows = %d (err %v), want 1", oldProjects, err)
	}
	oldConn.Close()

	// The original path is a fresh migrated letsreview database with no old
	// rows, and its migrations table is Laravel's.
	if got := mustCount(t, db, `SELECT COUNT(*) FROM projects`); got != 0 {
		t.Fatalf("fresh database has %d old project rows, want 0", got)
	}
	if got := mustCount(t, db, `SELECT COUNT(*) FROM migrations WHERE migration = '0001_init'`); got != 1 {
		t.Fatalf("fresh database migrations = %d, want 1", got)
	}
	if !tableExists(t, db, "branches") {
		t.Fatal("fresh database is missing the schema")
	}
}

func TestOpenRespectsExistingLockAndLeavesOldDatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "review.db")
	writeOldDatabase(t, path)
	before := fileBytes(t, path)

	lock, err := acquireDatabaseLock(path)
	if err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	defer releaseDatabaseLock(lock)

	if db, err := Open(path); err == nil {
		db.Close()
		t.Fatal("Open succeeded while another process held the lock")
	} else if !errors.Is(err, ErrDatabaseLocked) {
		t.Fatalf("Open error = %v, want ErrDatabaseLocked", err)
	}
	if got := fileBytes(t, path); string(got) != string(before) {
		t.Fatal("locked old database was modified")
	}
	if backups, _ := filepath.Glob(path + ".pre-laravel-*"); len(backups) != 0 {
		t.Fatalf("locked old database was moved aside: %v", backups)
	}
}

func TestOpenRejectsFileThatIsNotALetsreviewDatabase(t *testing.T) {
	t.Run("not sqlite", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "notes.db")
		content := []byte("this is definitely not a sqlite database\n")
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		db, err := Open(path)
		if err == nil {
			db.Close()
			t.Fatal("Open accepted a non-SQLite file")
		}
		if !strings.Contains(err.Error(), "not a letsreview database") {
			t.Fatalf("error %q does not say it is not a letsreview database", err)
		}
		if got := fileBytes(t, path); string(got) != string(content) {
			t.Fatal("non-SQLite file was modified")
		}
		if backups, _ := filepath.Glob(path + ".pre-laravel-*"); len(backups) != 0 {
			t.Fatalf("non-SQLite file was moved aside: %v", backups)
		}
	})

	t.Run("unrelated sqlite database", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "other.db")
		conn, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(`CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT)`); err != nil {
			conn.Close()
			t.Fatal(err)
		}
		if _, err := conn.Exec(`INSERT INTO notes (body) VALUES ('keep me')`); err != nil {
			conn.Close()
			t.Fatal(err)
		}
		conn.Close()
		before := fileBytes(t, path)

		db, err := Open(path)
		if err == nil {
			db.Close()
			t.Fatal("Open accepted an unrelated SQLite database")
		}
		if !strings.Contains(err.Error(), "not a letsreview database") {
			t.Fatalf("error %q does not say it is not a letsreview database", err)
		}
		if got := fileBytes(t, path); string(got) != string(before) {
			t.Fatal("unrelated SQLite database was modified")
		}
		if backups, _ := filepath.Glob(path + ".pre-laravel-*"); len(backups) != 0 {
			t.Fatalf("unrelated SQLite database was moved aside: %v", backups)
		}
		verify, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer verify.Close()
		var body string
		if err := verify.QueryRow(`SELECT body FROM notes`).Scan(&body); err != nil || body != "keep me" {
			t.Fatalf("unrelated database content changed: %q (%v)", body, err)
		}
		if exists := tableExistsRaw(t, verify, "migrations"); exists {
			t.Fatal("unrelated database received a migrations table")
		}
	})
}

func TestOpenRejectsNewerThanKnownDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "future.db")
	db := openAt(t, path)
	db.Close()

	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO migrations (migration, batch) VALUES ('0002_future', 2)`); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	conn.Close()
	before := fileBytes(t, path)

	opened, err := Open(path)
	if err == nil {
		opened.Close()
		t.Fatal("Open accepted a newer-than-known database")
	}
	if !strings.Contains(err.Error(), "newer letsreview") || !strings.Contains(err.Error(), "0002_future") {
		t.Fatalf("error %q does not name the newer database and migration", err)
	}
	if got := fileBytes(t, path); string(got) != string(before) {
		t.Fatal("newer database was modified")
	}
	if backups, _ := filepath.Glob(path + ".pre-laravel-*"); len(backups) != 0 {
		t.Fatalf("newer database was moved aside: %v", backups)
	}
}

// moveAside renames the database and its -wal/-shm sidecars to a unique name
// and never overwrites an existing backup.
func TestMoveAsideRenamesSidecarsAndNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "review.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.WriteFile(path+suffix, []byte("old"+suffix), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(1_700_000_000, 0)
	want := path + ".pre-laravel-1700000000"
	// Pre-create the target name: moveAside must choose another name and
	// leave this file untouched.
	if err := os.WriteFile(want, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}

	backup, err := moveAside(path, now)
	if err != nil {
		t.Fatalf("moveAside: %v", err)
	}
	if backup == want || !strings.HasPrefix(backup, want+"-") {
		t.Fatalf("backup name = %q, want a non-colliding %s-* name", backup, want)
	}
	if got := fileBytes(t, want); string(got) != "existing" {
		t.Fatalf("pre-existing backup was overwritten: %q", got)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("original %s still exists (err %v)", path+suffix, err)
		}
		if got := fileBytes(t, backup+suffix); string(got) != "old"+suffix {
			t.Fatalf("moved %s = %q, want %q", suffix, got, "old"+suffix)
		}
	}
}

func tableExistsRaw(t *testing.T, conn *sql.DB, name string) bool {
	t.Helper()
	var n int64
	if err := conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}
