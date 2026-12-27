package store

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/db"
)

// Maintenance and repair operations. The state machines own the normal
// lifecycle; these are the boot repairs, sweeps, retention and reads the
// server needs that no state machine covers. They live here so every SQL
// statement the server runs goes through the store.

// ProjectPath is a registered project's id and repo path.
type ProjectPath struct {
	ID   string `db:"id"`
	Path string `db:"path"`
}

// RecoverOrphanRuns moves every run still marked running to errored with
// message, stamping errored_at and clearing pid, as the errored edge does.
// Used at boot: no live process owns a running row once the server restarts.
// It returns how many rows it repaired.
func (d *DB) RecoverOrphanRuns(message string, at time.Time) (int64, error) {
	return execRows(d.bind(context.Background()), `
		UPDATE pipeline_runs SET
			state = 'errored',
			error_message = ?,
			pid = 0,
			errored_at = ?
		WHERE state = 'running'
	`, message, at.UTC().Unix())
}

// ProjectPaths lists every project's id and path, ordered by path.
func (d *DB) ProjectPaths() ([]ProjectPath, error) {
	rows, err := selectRows[ProjectPath](d.bind(context.Background()),
		`SELECT id, path FROM projects ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("store: list project paths: %w", err)
	}
	return rows, nil
}

// BranchRef is one branch row with the path of its project.
type BranchRef struct {
	ID   int64  `db:"id"`
	Name string `db:"name"`
	Path string `db:"path"`
}

// BranchRefs lists every branch with its project path, ordered by path and
// branch name.
func (d *DB) BranchRefs() ([]BranchRef, error) {
	rows, err := selectRows[BranchRef](d.bind(context.Background()), `
		SELECT b.id, b.name, p.path
		FROM branches b
		JOIN projects p ON p.id = b.project_id
		ORDER BY p.path, b.name
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list branches: %w", err)
	}
	return rows, nil
}

// BranchDependents counts what deleting a branch cascades away: its pipeline
// runs, its sessions, and every comment that will be detached (anchored to
// the branch, to one of its sessions, or to one of its runs).
type BranchDependents struct {
	Runs         int64 `db:"runs"`
	Sessions     int64 `db:"sessions"`
	CommentsKept int64 `db:"comments_kept"`
}

// CountBranchDependents returns what deleting branchID would cascade.
func (d *DB) CountBranchDependents(branchID int64) (BranchDependents, error) {
	row, err := selectRow[BranchDependents](d.bind(context.Background()), `
		SELECT
			(SELECT COUNT(*) FROM pipeline_runs WHERE branch_id = ?) AS runs,
			(SELECT COUNT(*) FROM sessions WHERE branch_id = ?) AS sessions,
			(SELECT COUNT(*) FROM comments
			 WHERE branch_id = ?
			    OR session_id IN (SELECT id FROM sessions WHERE branch_id = ?)
			    OR pipeline_run_id IN (SELECT id FROM pipeline_runs WHERE branch_id = ?)) AS comments_kept
	`, branchID, branchID, branchID, branchID, branchID)
	if err != nil {
		return BranchDependents{}, fmt.Errorf("count rows: %w", err)
	}
	return row, nil
}

// DeleteBranch removes the branch row; the schema cascades its runs and
// sessions and detaches its comments. It runs in its own transaction.
func (d *DB) DeleteBranch(branchID int64) error {
	return d.inTx(func(ctx context.Context) error {
		_, err := execRows(ctx, `DELETE FROM branches WHERE id = ?`, branchID)
		if err != nil {
			return fmt.Errorf("delete branch row: %w", err)
		}
		return nil
	})
}

// PruneRunCounts reports the runs of one project a retention pass counted.
type PruneRunCounts struct {
	Runs   int64
	Pruned int64
}

// PruneRuns applies the retention window to one project: runs created before
// cutoff (Unix seconds) that are not among its newest keep runs are candidates.
// It counts them, and when live it deletes them, both inside one transaction
// so the counts describe exactly what was deleted.
func (d *DB) PruneRuns(projectID string, cutoff int64, keep int, live bool) (PruneRunCounts, error) {
	var counts PruneRunCounts
	err := d.inTx(func(ctx context.Context) error {
		runs, err := selectRow[int64](ctx, `SELECT COUNT(*) FROM pipeline_runs WHERE project_id = ?`, projectID)
		if err != nil {
			return fmt.Errorf("count runs: %w", err)
		}
		pruned, err := selectRow[int64](ctx, `SELECT COUNT(*) FROM pipeline_runs `+pruneCandidateWhere,
			projectID, cutoff, projectID, keep)
		if err != nil {
			return fmt.Errorf("count prune candidates: %w", err)
		}
		counts = PruneRunCounts{Runs: runs, Pruned: pruned}
		if !live {
			return nil
		}
		if _, err := execRows(ctx, `DELETE FROM pipeline_runs `+pruneCandidateWhere,
			projectID, cutoff, projectID, keep); err != nil {
			return fmt.Errorf("delete pruned runs: %w", err)
		}
		return nil
	})
	return counts, err
}

// pruneCandidateWhere selects the runs a retention pass may delete: outside
// the project's newest Keep (created_at DESC, id DESC — the same ordering
// ListRuns reports) and created before the age window.
const pruneCandidateWhere = `
WHERE project_id = ?
  AND created_at < ?
  AND id NOT IN (
	SELECT id FROM pipeline_runs
	WHERE project_id = ?
	ORDER BY created_at DESC, id DESC
	LIMIT ?
  )`

// DeleteProject removes the project row; the schema cascades its branches,
// sessions, runs and reviews. It reports whether the project existed.
func (d *DB) DeleteProject(projectID string) (bool, error) {
	n, err := execRows(d.bind(context.Background()), `DELETE FROM projects WHERE id = ?`, projectID)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// SessionProjectID returns the project a session belongs to, or ErrNotFound.
func (d *DB) SessionProjectID(sessionID string) (string, error) {
	id, err := selectRow[string](d.bind(context.Background()),
		`SELECT project_id FROM sessions WHERE id = ?`, sessionID)
	if err != nil {
		return "", err
	}
	return id, nil
}

// MaxEventSeq returns the highest event sequence number, or 0 for an empty log.
func (d *DB) MaxEventSeq() (int64, error) {
	seq, err := selectRow[int64](d.bind(context.Background()), `SELECT COALESCE(MAX(seq), 0) FROM events`)
	if err != nil {
		return 0, fmt.Errorf("store: max event seq: %w", err)
	}
	return seq, nil
}

// Counts reports the number of pipeline runs and projects in the store.
func (d *DB) Counts() (runs, projects int64, err error) {
	ctx := d.bind(context.Background())
	if runs, err = selectRow[int64](ctx, `SELECT COUNT(*) FROM pipeline_runs`); err != nil {
		return 0, 0, err
	}
	if projects, err = selectRow[int64](ctx, `SELECT COUNT(*) FROM projects`); err != nil {
		return 0, 0, err
	}
	return runs, projects, nil
}

// Checkpoint folds the write-ahead log back into the database file, so a
// size measurement reflects real content instead of pending WAL pages.
func (d *DB) Checkpoint() error {
	_, err := db.Exec(d.bind(context.Background()), `PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// Vacuum rebuilds the database file, reclaiming free pages.
func (d *DB) Vacuum() error {
	_, err := db.Exec(d.bind(context.Background()), `VACUUM`)
	return err
}

// Meta returns the value stored under key in the meta table, or "" when the
// key is unset.
func (d *DB) Meta(key string) string {
	value, err := selectRow[string](d.bind(context.Background()), `SELECT value FROM meta WHERE key = ?`, key)
	if err != nil {
		return ""
	}
	return value
}

// SetMeta stores value under key in the meta table, replacing any earlier value.
func (d *DB) SetMeta(key, value string) error {
	_, err := execRows(d.bind(context.Background()), `
		INSERT INTO meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, key, value)
	return err
}

// AllBranches lists every branch row, ordered by project id and name.
func (d *DB) AllBranches() ([]Branch, error) {
	rows, err := selectRows[branchRow](d.bind(context.Background()), `
		SELECT id, project_id, name, created_at, last_seen_at
		FROM branches
		ORDER BY project_id, name
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list all branches: %w", err)
	}
	out := make([]Branch, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.branch())
	}
	return out, nil
}
