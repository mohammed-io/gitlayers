package store

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/db"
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
var passStateColumns = []string{
	"run_row_id", "pass", "state", "failure_reason", "error_message",
	"not_started_at", "starting_at", "completed_at", "failed_at", "last_progress_heartbeat_at",
}

// passStateUpdateValues is the per-target UPDATE. Each edge stamps its own
// entry time; a failure carries its reason, and entering starting clears the
// previous attempt's failure.
func passStateUpdateValues(to string, ms int64, upd passStateUpdate) db.Values {
	switch to {
	case PassStateStarting:
		return db.Values{
			"state": to, "starting_at": ms, "last_progress_heartbeat_at": ms,
			"failure_reason": "", "error_message": "",
		}
	case PassStateCompleted:
		return db.Values{
			"state": to, "completed_at": ms,
			"failure_reason": "", "error_message": "",
		}
	default: // PassStateFailed
		return db.Values{
			"state": to, "failed_at": ms,
			"failure_reason": upd.reason, "error_message": upd.message,
		}
	}
}

// EnsurePassStates creates a not_started row for each pass of a run that
// does not have one yet. Existing rows are untouched, so calling it again
// never resets a pass.
func (d *DB) EnsurePassStates(runRowID int64, passes []string, at time.Time) error {
	return d.inTx(func(ctx context.Context) error {
		for _, pass := range passes {
			if _, err := db.Table("pipeline_pass_states").InsertOrIgnore(ctx, db.Values{
				"run_row_id": runRowID, "pass": pass,
				"state": PassStateNotStarted, "not_started_at": at.UnixMilli(),
			}); err != nil {
				return fmt.Errorf("store: ensure pass %s of run %d: %w", pass, runRowID, err)
			}
		}
		return nil
	})
}

// TransitionPassState moves one pass of a run to state to, stamping the
// entry time at. Illegal edges (see ValidPassStateTransition) are rejected
// with ErrInvalidTransition and leave the row untouched; an unknown
// (run, pass) is ErrNotFound. The read and the write share one
// transaction, so two writers cannot both take the same edge.
func (d *DB) TransitionPassState(runRowID int64, pass, to string, at time.Time, opts ...PassStateOption) error {
	switch to {
	case PassStateStarting, PassStateCompleted, PassStateFailed:
	default:
		return fmt.Errorf("%w: unknown target state %q", ErrInvalidTransition, to)
	}
	var upd passStateUpdate
	for _, opt := range opts {
		opt(&upd)
	}
	if to == PassStateFailed && upd.reason == "" {
		upd.reason = FailureError
	}

	return d.inTx(func(ctx context.Context) error {
		from, err := db.Table("pipeline_pass_states").
			Where("run_row_id", "=", runRowID).
			Where("pass", "=", pass).
			Value[string](ctx, "state")
		switch {
		case db.IsNotFound(err):
			return fmt.Errorf("store: pass %s of run %d: %w", pass, runRowID, ErrNotFound)
		case err != nil:
			return fmt.Errorf("store: read pass %s of run %d: %w", pass, runRowID, err)
		}
		if !ValidPassStateTransition(from, to) {
			return fmt.Errorf("%w: pass %s of run %d goes %q → %q",
				ErrInvalidTransition, pass, runRowID, from, to)
		}

		ms := at.UnixMilli()
		if _, err := db.Table("pipeline_pass_states").
			Where("run_row_id", "=", runRowID).
			Where("pass", "=", pass).
			Update(ctx, passStateUpdateValues(to, ms, upd)); err != nil {
			return fmt.Errorf("store: transition pass %s of run %d to %q: %w", pass, runRowID, to, err)
		}
		return nil
	})
}

// TouchPassHeartbeat records liveness for a pass that is starting. A pass
// in any other state (or with no row) is rejected: a heartbeat from a pass
// that is not running would hide a stall.
func (d *DB) TouchPassHeartbeat(runRowID int64, pass string, at time.Time) error {
	n, err := db.Table("pipeline_pass_states").
		Where("run_row_id", "=", runRowID).
		Where("pass", "=", pass).
		Where("state", "=", PassStateStarting).
		Update(d.bind(context.Background()), db.Values{"last_progress_heartbeat_at": at.UnixMilli()})
	if err != nil {
		return fmt.Errorf("store: heartbeat pass %s of run %d: %w", pass, runRowID, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: pass %s of run %d is not starting", ErrInvalidTransition, pass, runRowID)
	}
	return nil
}

// ListPassStates returns the lifecycle rows of one run in insertion order
// (the pass order the run was created with).
func (d *DB) ListPassStates(runRowID int64) ([]PassStateRecord, error) {
	rows, err := db.Table("pipeline_pass_states").
		Select(passStateColumns...).
		Where("run_row_id", "=", runRowID).
		OrderByRaw("rowid").
		Get[passStateRow](d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("store: list pass states of run %d: %w", runRowID, err)
	}
	return passStateRecords(rows), nil
}

// StalledPassStates returns the passes still marked starting whose last
// heartbeat (or, lacking one, their start time) is before cutoff.
func (d *DB) StalledPassStates(cutoff time.Time) ([]PassStateRecord, error) {
	rows, err := db.Table("pipeline_pass_states").
		Select(passStateColumns...).
		Where("state", "=", PassStateStarting).
		WhereRaw("COALESCE(last_progress_heartbeat_at, starting_at, 0) < ?", cutoff.UnixMilli()).
		OrderBy("run_row_id").
		OrderByRaw("rowid").
		Get[passStateRow](d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("store: list stalled passes: %w", err)
	}
	return passStateRecords(rows), nil
}

// ClaimAutoRetry spends the automatic retry of one pass of a run. It
// reports true exactly once per (run, pass) — the claim is recorded on that
// pass's row, so it survives restarts and a second stall of the same pass
// never retries again. A missing pass reports false. The check and the
// write are one statement, so concurrent watchdog ticks cannot both win it.
func (d *DB) ClaimAutoRetry(runRowID int64, pass string) (bool, error) {
	n, err := db.Table("pipeline_pass_states").
		Where("run_row_id", "=", runRowID).
		Where("pass", "=", pass).
		Where("auto_retried", "=", 0).
		Update(d.bind(context.Background()), db.Values{"auto_retried": 1})
	if err != nil {
		return false, fmt.Errorf("store: claim auto retry of run %d: %w", runRowID, err)
	}
	return n == 1, nil
}

// passStateRow scans a pipeline_pass_states row; timestamps are Unix
// milliseconds and NULL until the pass enters that state.
type passStateRow struct {
	RunRowID      int64  `db:"run_row_id"`
	Pass          string `db:"pass"`
	State         string `db:"state"`
	FailureReason string `db:"failure_reason"`
	ErrorMessage  string `db:"error_message"`
	NotStartedAt  *int64 `db:"not_started_at"`
	StartingAt    *int64 `db:"starting_at"`
	CompletedAt   *int64 `db:"completed_at"`
	FailedAt      *int64 `db:"failed_at"`
	Heartbeat     *int64 `db:"last_progress_heartbeat_at"`
}

func passStateRecords(rows []passStateRow) []PassStateRecord {
	out := make([]PassStateRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, PassStateRecord{
			RunRowID:                r.RunRowID,
			Pass:                    r.Pass,
			State:                   r.State,
			FailureReason:           r.FailureReason,
			ErrorMessage:            r.ErrorMessage,
			NotStartedAt:            nullUnixMilli(r.NotStartedAt),
			StartingAt:              nullUnixMilli(r.StartingAt),
			CompletedAt:             nullUnixMilli(r.CompletedAt),
			FailedAt:                nullUnixMilli(r.FailedAt),
			LastProgressHeartbeatAt: nullUnixMilli(r.Heartbeat),
		})
	}
	return out
}

// nullUnixMilli converts a nullable Unix-milliseconds column to a UTC time
// pointer, nil while NULL.
func nullUnixMilli(v *int64) *time.Time {
	if v == nil {
		return nil
	}
	t := time.UnixMilli(*v).UTC()
	return &t
}
