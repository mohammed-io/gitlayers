package store

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

// Project lifecycle states (schema §1, projects.state).
const (
	ProjectActive = "active" // fresh heartbeat from a CLI process
	ProjectStale  = "stale"  // expired by the stale reaper
	ProjectPinned = "pinned" // MCP-owned; never expires (absorbs the old Pinned bool)
)

// Sentinel errors surfaced by the store. Match with errors.Is.
var (
	// ErrNotFound is returned when a lookup misses: unknown project id or
	// path, unknown (project, branch) pair, unknown run row.
	ErrNotFound = errors.New("store: not found")
	// ErrInvalidTransition is returned by UpdatePipelineRunState when the
	// run's current state does not allow the requested one.
	ErrInvalidTransition = errors.New("store: invalid pipeline run state transition")
)

// Project mirrors schema §1 projects. State is one of the Project*
// constants; timestamps follow the package Unix-seconds convention.
type Project struct {
	ID        string
	Path      string
	Branch    string
	State     string
	CreatedAt time.Time
	LastPing  time.Time
}

// ProjectID derives a project's stable primary key: the md5 hex of the
// absolute repo path + NUL + branch (QALAMIO-50 — a project is a path plus
// a git branch, so the same repo on two branches is two projects). NUL
// cannot appear in a filesystem path, so the derivation is unambiguous.
func ProjectID(path, branch string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("store: resolve project path %q: %w", path, err)
	}
	return projectIdentity(abs, branch), nil
}

// LegacyProjectID is the pre-QALAMIO-50 identity (md5 of the abs path).
// It keys the legacy shared artifact directory layout only — new content
// lives in the DB (QALAMIO-54), so nothing else may derive ids from it.
func LegacyProjectID(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("store: resolve project path %q: %w", path, err)
	}
	sum := md5.Sum([]byte(abs))
	return hex.EncodeToString(sum[:]), nil
}

// UpsertProject registers the repo at path checked out on branch with the
// given state and returns its id plus whether the row already existed.
// Path and branch are absolutized/derived by the store, so every spelling
// of the same repo maps to the same id and the call is idempotent. An
// existing row has its state and last_ping refreshed to the call's
// arguments: state changes are explicit here. Heartbeats that must leave
// the state alone (e.g. not clobber ProjectPinned set by the MCP
// registration) use TouchProject.
func (d *DB) UpsertProject(path, branch, state string) (string, bool, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false, fmt.Errorf("store: resolve project path %q: %w", path, err)
	}
	id := projectIdentity(abs, branch)
	ctx := d.bind(context.Background())

	found, err := selectRows[int](ctx, `SELECT 1 FROM projects WHERE id = ?`, id)
	if err != nil {
		return "", false, fmt.Errorf("store: lookup project %s: %w", id, err)
	}

	if _, err := execRows(ctx, `
		INSERT INTO projects (id, path, branch, state)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			state = excluded.state,
			last_ping = unixepoch()
	`, id, abs, branch, state); err != nil {
		return "", false, fmt.Errorf("store: upsert project %s: %w", abs, err)
	}
	return id, len(found) > 0, nil
}

// projectRow is a projects row as stored: timestamps are Unix seconds.
type projectRow struct {
	ID        string `db:"id"`
	Path      string `db:"path"`
	Branch    string `db:"branch"`
	State     string `db:"state"`
	CreatedAt int64  `db:"created_at"`
	LastPing  int64  `db:"last_ping"`
}

func (r projectRow) project() Project {
	return Project{
		ID:        r.ID,
		Path:      r.Path,
		Branch:    r.Branch,
		State:     r.State,
		CreatedAt: time.Unix(r.CreatedAt, 0).UTC(),
		LastPing:  time.Unix(r.LastPing, 0).UTC(),
	}
}

const projectColumns = `id, path, branch, state, created_at, last_ping`

// GetProject returns the project with id, or ErrNotFound.
func (d *DB) GetProject(id string) (Project, error) {
	row, err := selectRow[projectRow](d.bind(context.Background()), `
		SELECT `+projectColumns+`
		FROM projects WHERE id = ?
	`, id)
	if err != nil {
		return Project{}, fmt.Errorf("store: %w", err)
	}
	return row.project(), nil
}

// ListProjects returns all projects in registration order (oldest first,
// row id as tiebreak). Display ordering (pinned first, etc.) is a concern
// of the server adapter.
func (d *DB) ListProjects() ([]Project, error) {
	rows, err := selectRows[projectRow](d.bind(context.Background()), `
		SELECT `+projectColumns+`
		FROM projects
		ORDER BY created_at, rowid
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list projects: %w", err)
	}
	out := make([]Project, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.project())
	}
	return out, nil
}

// TouchProject sets last_ping to ts (explicit for deterministic callers and
// tests). Unknown projects are ErrNotFound.
func (d *DB) TouchProject(id string, ts time.Time) error {
	return updateOne(d, "touch project", `UPDATE projects SET last_ping = ? WHERE id = ?`,
		ts.UTC().Unix(), id)
}

// SetProjectState moves the project to one of the Project* states. Values
// outside the schema's CHECK list are rejected by SQLite.
func (d *DB) SetProjectState(id, state string) error {
	return updateOne(d, "set project state", `UPDATE projects SET state = ? WHERE id = ?`,
		state, id)
}

// updateOne runs a single-row UPDATE and maps an affected-rows count of zero
// to ErrNotFound.
func updateOne(d *DB, what, query string, args ...any) error {
	n, err := execRows(d.bind(context.Background()), query, args...)
	if err != nil {
		return fmt.Errorf("store: %s: %w", what, err)
	}
	if n == 0 {
		return fmt.Errorf("store: %s: %w", what, ErrNotFound)
	}
	return nil
}

// projectIdentity hashes the identity tuple. NUL cannot appear in a
// filesystem path, so the derivation is unambiguous.
func projectIdentity(path, branch string) string {
	sum := md5.Sum([]byte(path + "\x00" + branch))
	return hex.EncodeToString(sum[:])
}
