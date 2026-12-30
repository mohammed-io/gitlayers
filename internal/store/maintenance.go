package store

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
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
	return model.Query[runModel]().
		Where("state", "=", RunRunning).
		Update(d.bind(context.Background()), db.Values{
			"state":         RunErrored,
			"error_message": message,
			"pid":           0,
			"errored_at":    at.UTC().Unix(),
		})
}

// ProjectPaths lists every project's id and path, ordered by path.
func (d *DB) ProjectPaths() ([]ProjectPath, error) {
	rows, err := model.Query[projectModel]().OrderBy("path").Get(d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("store: list project paths: %w", err)
	}
	out := make([]ProjectPath, 0, len(rows))
	for _, r := range rows {
		out = append(out, ProjectPath{ID: r.ID, Path: r.Path})
	}
	return out, nil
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
	rows, err := db.Table("branches as b").
		Join("projects as p", "p.id", "=", "b.project_id").
		Select("b.id", "b.name", "p.path").
		OrderBy("p.path").
		OrderBy("b.name").
		Get[BranchRef](d.bind(context.Background()))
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

// CountBranchDependents returns what deleting branchID would cascade. It is
// one query with scalar count subqueries, so all three counts see the same
// snapshot.
func (d *DB) CountBranchDependents(branchID int64) (BranchDependents, error) {
	ctx := d.bind(context.Background())
	sessions := db.Table("sessions").
		SelectRaw("count(*)").
		Where("branch_id", "=", branchID)
	comments := db.Table("comments").
		SelectRaw("count(*)").
		WhereGroup(func(q *db.Query) *db.Query {
			return q.
				Where("branch_id", "=", branchID).
				OrWhereGroup(func(q *db.Query) *db.Query {
					return q.WhereIn("session_id", db.Table("sessions").Select("id").Where("branch_id", "=", branchID))
				}).
				OrWhereGroup(func(q *db.Query) *db.Query {
					return q.WhereIn("pipeline_run_id", db.Table("pipeline_runs").Select("id").Where("branch_id", "=", branchID))
				})
		})
	row, err := db.Table("pipeline_runs").
		SelectRaw("count(*) as runs").
		Where("branch_id", "=", branchID).
		SelectSub(sessions, "sessions").
		SelectSub(comments, "comments_kept").
		First[BranchDependents](ctx)
	if err != nil {
		return BranchDependents{}, fmt.Errorf("count rows: %w", err)
	}
	return row, nil
}

// DeleteBranch removes the branch row; the schema cascades its runs and
// sessions and detaches its comments. It runs in its own transaction.
func (d *DB) DeleteBranch(branchID int64) error {
	return d.inTx(func(ctx context.Context) error {
		_, err := model.Query[branchModel]().Where("id", "=", branchID).Delete(ctx)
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
		runs, err := model.Query[runModel]().Where("project_id", "=", projectID).Count(ctx)
		if err != nil {
			return fmt.Errorf("count runs: %w", err)
		}
		keepNewest := db.Table("pipeline_runs").
			Select("id").
			Where("project_id", "=", projectID).
			OrderByDesc("created_at").
			OrderByDesc("id")
		if keep >= 0 {
			keepNewest = keepNewest.Limit(keep)
		}
		candidates := func() *model.Builder[runModel] {
			return model.Query[runModel]().
				Where("project_id", "=", projectID).
				Where("created_at", "<", cutoff).
				WhereNotIn("id", keepNewest)
		}
		pruned, err := candidates().Count(ctx)
		if err != nil {
			return fmt.Errorf("count prune candidates: %w", err)
		}
		counts = PruneRunCounts{Runs: int64(runs), Pruned: int64(pruned)}
		if !live {
			return nil
		}
		if _, err := candidates().Delete(ctx); err != nil {
			return fmt.Errorf("delete pruned runs: %w", err)
		}
		return nil
	})
	return counts, err
}

// DeleteProject removes the project row; the schema cascades its branches,
// sessions, runs and reviews. It reports whether the project existed.
func (d *DB) DeleteProject(projectID string) (bool, error) {
	n, err := model.Query[projectModel]().Where("id", "=", projectID).Delete(d.bind(context.Background()))
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// SessionProjectID returns the project a session belongs to, or ErrNotFound.
func (d *DB) SessionProjectID(sessionID string) (string, error) {
	id, err := model.Query[sessionModel]().Where("id", "=", sessionID).
		Value[string](d.bind(context.Background()), "project_id")
	if err != nil {
		return "", notFound(err)
	}
	return id, nil
}

// MaxEventSeq returns the highest event sequence number, or 0 for an empty log.
func (d *DB) MaxEventSeq() (int64, error) {
	seq, err := model.Query[eventModel]().Max[*int64](d.bind(context.Background()), "seq")
	if err != nil {
		return 0, fmt.Errorf("store: max event seq: %w", err)
	}
	if seq == nil {
		return 0, nil
	}
	return *seq, nil
}

// Counts reports the number of pipeline runs and projects in the store.
func (d *DB) Counts() (runs, projects int64, err error) {
	ctx := d.bind(context.Background())
	runsN, err := model.Query[runModel]().Count(ctx)
	if err != nil {
		return 0, 0, err
	}
	projectsN, err := model.Query[projectModel]().Count(ctx)
	if err != nil {
		return 0, 0, err
	}
	return int64(runsN), int64(projectsN), nil
}

// Checkpoint folds the write-ahead log back into the database file, so a
// size measurement reflects real content instead of pending WAL pages.
func (d *DB) Checkpoint() error {
	// PRAGMA statements are SQLite-specific connection settings with no
	// query-builder equivalent.
	_, err := db.Exec(d.bind(context.Background()), `PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// Vacuum rebuilds the database file, reclaiming free pages.
func (d *DB) Vacuum() error {
	// VACUUM is a SQLite maintenance statement with no query-builder form.
	_, err := db.Exec(d.bind(context.Background()), `VACUUM`)
	return err
}

// metaModel is the Laravel model of a meta row.
type metaModel struct {
	model.Model
	ID    string `db:"key"`
	Value string `db:"value"`
}

func (metaModel) TableName() string { return "meta" }

// Meta returns the value stored under key in the meta table, or "" when the
// key is unset.
func (d *DB) Meta(key string) string {
	row, err := model.Query[metaModel]().Where("key", "=", key).First(d.bind(context.Background()))
	if err != nil {
		return ""
	}
	return row.Value
}

// SetMeta stores value under key in the meta table, replacing any earlier value.
func (d *DB) SetMeta(key, value string) error {
	_, err := db.Table("meta").UpsertSet(d.bind(context.Background()),
		[]db.Values{{"key": key, "value": value}},
		[]string{"key"},
		db.Values{"value": db.Excluded("value")},
	)
	return err
}

// AllBranches lists every branch row, ordered by project id and name.
func (d *DB) AllBranches() ([]Branch, error) {
	rows, err := model.Query[branchModel]().
		OrderBy("project_id").
		OrderBy("name").
		Get(d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("store: list all branches: %w", err)
	}
	out := make([]Branch, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.branch())
	}
	return out, nil
}
