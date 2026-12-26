package store

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// ErrDatabaseLocked is returned by Open when another letsreview process
// still holds the database's single-owner lock (the server that opened it
// is running). The database is single-owner: stop the server, or join it
// with `letsreview -a <addr>` instead of opening the file a second time.
// Callers (doctor, the CLI) match it with errors.Is.
var ErrDatabaseLocked = errors.New("database in use")

// maxSchemaBackups is how many pre-migration backups Open keeps per
// database file; older ones are deleted after a successful snapshot.
const maxSchemaBackups = 3

// vacuumInto runs the VACUUM INTO snapshot statement. Package variable for
// tests only (same injection pattern as migrationsFS): a failing snapshot
// must abort the open, and tests need to simulate that without tampering
// with filesystem permissions that would also break the driver's pragmas.
var vacuumInto = func(d *DB, target string) error {
	_, err := d.DB.Exec(`VACUUM INTO ?`, target)
	return err
}

// lockPath is the single-owner lock sidecar of a database file.
func lockPath(dbPath string) string { return dbPath + ".lock" }

// acquireDatabaseLock opens (creating, 0600) the lock sidecar and takes an
// exclusive non-blocking flock on it. On success the returned file must be
// held for the Store's lifetime; releaseDatabaseLock frees it. On failure
// the error wraps ErrDatabaseLocked and names the owning pid when the lock
// file still carries one.
func acquireDatabaseLock(dbPath string) (*os.File, error) {
	f, err := os.OpenFile(lockPath(dbPath), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("store: open lock %s: %w", lockPath(dbPath), err)
	}
	owner, hasOwner := readOwnerPID(f)
	if err := flockExclusive(f); err != nil {
		f.Close()
		if hasOwner {
			return nil, fmt.Errorf("store: %w: database in use by another letsreview process (pid %d) — stop the server or join it with `letsreview -a <addr>` (%s)",
				ErrDatabaseLocked, owner, dbPath)
		}
		return nil, fmt.Errorf("store: %w: database in use by another letsreview process — stop the server or join it with `letsreview -a <addr>` (%s)",
			ErrDatabaseLocked, dbPath)
	}
	// Stamp our pid so a refused opener (and doctor) can name the owner.
	if err := f.Truncate(0); err == nil {
		if _, err := f.Seek(0, 0); err == nil {
			fmt.Fprintf(f, "%d\n", os.Getpid())
		}
	}
	return f, nil
}

// releaseDatabaseLock drops the flock and closes the lock file. Safe on a
// nil file (in-memory stores never acquire one).
func releaseDatabaseLock(f *os.File) {
	if f == nil {
		return
	}
	// Best-effort unlock: closing the fd releases the flock anyway; the
	// explicit LOCK_UN just makes the ordering obvious.
	_ = flockRelease(f)
	_ = f.Close()
}

// readOwnerPID parses the pid a previous owner stamped into the lock file.
func readOwnerPID(f *os.File) (int, bool) {
	buf := make([]byte, 32)
	n, _ := f.ReadAt(buf, 0)
	if n == 0 {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(buf[:n])))
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}
