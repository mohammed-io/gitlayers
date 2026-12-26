package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Pass lifecycle states (pipeline_pass_states.state). The machine is:
//
//	not_started → starting → completed
//	                       ↘ failed
//	failed | completed → starting   (a retry re-enters the attempt)
//
// starting → starting is not an edge: liveness is recorded by
// TouchPassHeartbeat instead, which only applies while starting.
const (
	PassStateNotStarted = "not_started"
	PassStateStarting   = "starting"
	PassStateCompleted  = "completed"
	PassStateFailed     = "failed"
)

// Failure reasons for a failed pass (pipeline_pass_states.failure_reason).
// Only FailureStalled passes are eligible for the automatic retry; a
// user-cancelled pass is never retried automatically.
const (
	FailureNone      = ""
	FailureError     = "error"
	FailureCancelled = "cancelled"
	FailureStalled   = "stalled"
)

// ValidPassStateTransition reports whether a pass may move from one state
// to another. An empty from means the pass has no row yet, which is only
// legal as the not_started insert.
func ValidPassStateTransition(from, to string) bool {
	switch from {
	case PassStateNotStarted:
		return to == PassStateStarting
	case PassStateStarting:
		return to == PassStateCompleted || to == PassStateFailed
	case PassStateFailed, PassStateCompleted:
		return to == PassStateStarting
	default:
		return false
	}
}

// PassStateRecord is one (run, pass) lifecycle row. Timestamps are the
// entry time of each state (nil until the pass first enters it).
type PassStateRecord struct {
	RunRowID                int64
	Pass                    string
	State                   string
	FailureReason           string
	ErrorMessage            string
	NotStartedAt            *time.Time
	StartingAt              *time.Time
	CompletedAt             *time.Time
	FailedAt                *time.Time
	LastProgressHeartbeatAt *time.Time
}

// PassStateOption customizes TransitionPassState.
type PassStateOption func(*passStateUpdate)

type passStateUpdate struct {
	reason  string
	message string
}

// WithPassFailure records why a pass failed (FailureError, FailureCancelled,
// FailureStalled) and the message shown to the user. An empty reason on a
// failure means FailureError.
func WithPassFailure(reason, message string) PassStateOption {
	return func(u *passStateUpdate) {
		u.reason = reason
		u.message = message
	}
}

// passStateColumns lists pipeline_pass_states columns in scan order.
const passStateColumns = `run_row_id, pass, state, failure_reason, error_message,` +
	` not_started_at, starting_at, completed_at, failed_at, last_progress_heartbeat_at`

// passStateSQL is the per-target UPDATE. Each edge stamps its own entry
// time; a failure carries its reason, and entering starting clears the
// previous attempt's failure.
var passStateSQL = map[string]string{
	PassStateStarting: `UPDATE pipeline_pass_states SET state = ?, starting_at = ?,
		last_progress_heartbeat_at = ?, failure_reason = '', error_message = ''
		WHERE run_row_id = ? AND pass = ?`,
	PassStateCompleted: `UPDATE pipeline_pass_states SET state = ?, completed_at = ?,
		failure_reason = '', error_message = ''
		WHERE run_row_id = ? AND pass = ?`,
	PassStateFailed: `UPDATE pipeline_pass_states SET state = ?, failed_at = ?,
		failure_reason = ?, error_message = ?
		WHERE run_row_id = ? AND pass = ?`,
}

// EnsurePassStates creates a not_started row for each pass of a run that
// does not have one yet. Existing rows are untouched, so calling it again
// never resets a pass.
func (d *DB) EnsurePassStates(runRowID int64, passes []string, at time.Time) error {
	tx, err := d.Begin()
	if err != nil {
		return fmt.Errorf("store: begin pass states: %w", err)
	}
	defer tx.Rollback() // no-op after Commit

	for _, pass := range passes {
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO pipeline_pass_states (run_row_id, pass, state, not_started_at)
			VALUES (?, ?, ?, ?)
		`, runRowID, pass, PassStateNotStarted, at.UnixMilli()); err != nil {
			return fmt.Errorf("store: ensure pass %s of run %d: %w", pass, runRowID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit pass states of run %d: %w", runRowID, err)
	}
	return nil
}

// TransitionPassState moves one pass of a run to state to, stamping the
// entry time at. Illegal edges (see ValidPassStateTransition) are rejected
// with ErrInvalidTransition and leave the row untouched; an unknown
// (run, pass) is ErrNotFound. The read and the write share one
// transaction, so two writers cannot both take the same edge.
func (d *DB) TransitionPassState(runRowID int64, pass, to string, at time.Time, opts ...PassStateOption) error {
	stmt, ok := passStateSQL[to]
	if !ok {
		return fmt.Errorf("%w: unknown target state %q", ErrInvalidTransition, to)
	}
	var upd passStateUpdate
	for _, opt := range opts {
		opt(&upd)
	}
	if to == PassStateFailed && upd.reason == "" {
		upd.reason = FailureError
	}

	tx, err := d.Begin()
	if err != nil {
		return fmt.Errorf("store: begin pass transition: %w", err)
	}
	defer tx.Rollback() // no-op after Commit

	var from string
	err = tx.QueryRow(`SELECT state FROM pipeline_pass_states WHERE run_row_id = ? AND pass = ?`,
		runRowID, pass).Scan(&from)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("store: pass %s of run %d: %w", pass, runRowID, ErrNotFound)
	case err != nil:
		return fmt.Errorf("store: read pass %s of run %d: %w", pass, runRowID, err)
	}
	if !ValidPassStateTransition(from, to) {
		return fmt.Errorf("%w: pass %s of run %d goes %q → %q",
			ErrInvalidTransition, pass, runRowID, from, to)
	}

	ms := at.UnixMilli()
	var args []any
	switch to {
	case PassStateStarting:
		args = []any{to, ms, ms, runRowID, pass}
	case PassStateCompleted:
		args = []any{to, ms, runRowID, pass}
	case PassStateFailed:
		args = []any{to, ms, upd.reason, upd.message, runRowID, pass}
	}
	if _, err := tx.Exec(stmt, args...); err != nil {
		return fmt.Errorf("store: transition pass %s of run %d to %q: %w", pass, runRowID, to, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit pass %s of run %d transition: %w", pass, runRowID, err)
	}
	return nil
}

// TouchPassHeartbeat records liveness for a pass that is starting. A pass
// in any other state (or with no row) is rejected: a heartbeat from a pass
// that is not running would hide a stall.
func (d *DB) TouchPassHeartbeat(runRowID int64, pass string, at time.Time) error {
	res, err := d.Exec(`
		UPDATE pipeline_pass_states SET last_progress_heartbeat_at = ?
		WHERE run_row_id = ? AND pass = ? AND state = ?
	`, at.UnixMilli(), runRowID, pass, PassStateStarting)
	if err != nil {
		return fmt.Errorf("store: heartbeat pass %s of run %d: %w", pass, runRowID, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("%w: pass %s of run %d is not starting", ErrInvalidTransition, pass, runRowID)
	}
	return nil
}

// ListPassStates returns the lifecycle rows of one run in insertion order
// (the pass order the run was created with).
func (d *DB) ListPassStates(runRowID int64) ([]PassStateRecord, error) {
	rows, err := d.Query(`
		SELECT `+passStateColumns+`
		FROM pipeline_pass_states
		WHERE run_row_id = ?
		ORDER BY rowid
	`, runRowID)
	if err != nil {
		return nil, fmt.Errorf("store: list pass states of run %d: %w", runRowID, err)
	}
	defer rows.Close()

	var out []PassStateRecord
	for rows.Next() {
		r, err := scanPassState(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// StalledPassStates returns the passes still marked starting whose last
// heartbeat (or, lacking one, their start time) is before cutoff.
func (d *DB) StalledPassStates(cutoff time.Time) ([]PassStateRecord, error) {
	rows, err := d.Query(`
		SELECT `+passStateColumns+`
		FROM pipeline_pass_states
		WHERE state = ? AND COALESCE(last_progress_heartbeat_at, starting_at, 0) < ?
		ORDER BY run_row_id, rowid
	`, PassStateStarting, cutoff.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("store: list stalled passes: %w", err)
	}
	defer rows.Close()

	var out []PassStateRecord
	for rows.Next() {
		r, err := scanPassState(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ClaimAutoRetry spends the automatic retry of one pass of a run. It
// reports true exactly once per (run, pass) — the claim is recorded on that
// pass's row, so it survives restarts and a second stall of the same pass
// never retries again. A missing pass reports false. The check and the
// write are one statement, so concurrent watchdog ticks cannot both win it.
func (d *DB) ClaimAutoRetry(runRowID int64, pass string) (bool, error) {
	res, err := d.Exec(`
		UPDATE pipeline_pass_states SET auto_retried = 1
		WHERE run_row_id = ? AND pass = ? AND auto_retried = 0
	`, runRowID, pass)
	if err != nil {
		return false, fmt.Errorf("store: claim auto retry of run %d: %w", runRowID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: claim auto retry of run %d: %w", runRowID, err)
	}
	return n == 1, nil
}

func scanPassState(scan func(...any) error) (PassStateRecord, error) {
	var r PassStateRecord
	var notStarted, starting, completed, failed, heartbeat sql.NullInt64
	err := scan(&r.RunRowID, &r.Pass, &r.State, &r.FailureReason, &r.ErrorMessage,
		&notStarted, &starting, &completed, &failed, &heartbeat)
	if err != nil {
		return PassStateRecord{}, fmt.Errorf("store: scan pass state: %w", err)
	}
	r.NotStartedAt = nullUnixMilli(notStarted)
	r.StartingAt = nullUnixMilli(starting)
	r.CompletedAt = nullUnixMilli(completed)
	r.FailedAt = nullUnixMilli(failed)
	r.LastProgressHeartbeatAt = nullUnixMilli(heartbeat)
	return r, nil
}

// nullUnixMilli converts a nullable Unix-milliseconds column to a UTC time
// pointer, nil while NULL.
func nullUnixMilli(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.UnixMilli(v.Int64).UTC()
	return &t
}
