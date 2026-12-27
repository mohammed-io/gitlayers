package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/db"
)

// PipelineRun lifecycle states (schema §1, pipeline_runs.state). The state
// machine is bound in UpdatePipelineRunState: running is the only source
// state, and ready/errored/successful are terminal.
const (
	RunRunning    = "running"    // executing harness passes
	RunReady      = "ready"      // finished without an AI run (empty-diff skip, artifact serve)
	RunErrored    = "errored"    // a pass failed after retries; error_message set
	RunSuccessful = "successful" // passes done, artifacts merged
)

// MaxRawOutputBytes bounds pipeline_runs.raw_output. AppendPipelineOutput
// keeps the trailing bytes once the cap is reached: harness failures surface
// at the end of stdout, so the tail is the part worth keeping.
const MaxRawOutputBytes = 1 << 20 // 1 MiB

// PassState mirrors internal/layergen's per-pass record (same JSON tags)
// without importing it: this package stays dependency-free and the server
// adapter converts at the boundary. pipeline_runs.passes stores a JSON
// array of this shape.
type PassState struct {
	Name       string    `json:"name"`
	Title      string    `json:"title,omitempty"`
	Status     string    `json:"status"`
	Harness    string    `json:"harness"`
	Model      string    `json:"model"`
	Attempt    int       `json:"attempt"`
	StartedAt  time.Time `json:"startedAt,omitempty"`
	FinishedAt time.Time `json:"finishedAt,omitempty"`
	DurationMs int64     `json:"durationMs"`
	Error      string    `json:"error,omitempty"`
	// BatchesDone/BatchesTotal are the pass's model batches settled against
	// planned (see layergen.PassState).
	BatchesDone  int `json:"batchesDone"`
	BatchesTotal int `json:"batchesTotal"`
}

// PipelineRun mirrors schema §1 pipeline_runs. StartedAt is set when the run
// begins executing; ErroredAt/SuccessAt only on the corresponding terminal
// state (ready has no timestamp column); PID is 0 on terminal states.
type PipelineRun struct {
	ID           int64
	RunID        string
	ProjectID    string
	BranchID     int64
	State        string
	ErrorMessage string
	RawOutput    string
	PID          int
	DiffHash     string
	BaseRef      string
	HeadCommit   string
	Passes       json.RawMessage
	CreatedAt    time.Time
	StartedAt    *time.Time
	ErroredAt    *time.Time
	SuccessAt    *time.Time
}

// RunStateUpdate carries the optional side fields of a state transition.
type RunStateUpdate struct {
	// ErrorMessage is stored in error_message alongside the transition
	// (used for running → errored).
	ErrorMessage string
}

// RunStateOption customizes UpdatePipelineRunState.
type RunStateOption func(*RunStateUpdate)

// WithErrorMessage records msg in pipeline_runs.error_message as part of the
// transition.
func WithErrorMessage(msg string) RunStateOption {
	return func(u *RunStateUpdate) { u.ErrorMessage = msg }
}

// runColumns lists pipeline_runs columns in scan order.
const runColumns = `id, run_id, project_id, branch_id, state, error_message,` +
	` raw_output, pid, diff_hash, base_ref, head_commit, passes, created_at,` +
	` started_at, errored_at, success_at`

// CreatePipelineRun inserts run and returns its row id. Empty State defaults
// to RunRunning, nil Passes to the empty pass list, and a zero CreatedAt to
// now. run_id is unique; reusing one errors.
func (d *DB) CreatePipelineRun(run PipelineRun) (int64, error) {
	state := run.State
	if state == "" {
		state = RunRunning
	}
	passes := run.Passes
	if len(passes) == 0 {
		passes = json.RawMessage("[]")
	}
	createdAt := run.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	createdAt = createdAt.UTC().Truncate(time.Second)

	var started any
	if run.StartedAt != nil {
		started = run.StartedAt.UTC().Truncate(time.Second).Unix()
	}

	res, err := db.Exec(d.bind(context.Background()), `
		INSERT INTO pipeline_runs
			(run_id, project_id, branch_id, state, error_message, raw_output,
			 pid, diff_hash, base_ref, head_commit, passes, created_at, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, run.RunID, run.ProjectID, run.BranchID, state, run.ErrorMessage, run.RawOutput,
		run.PID, run.DiffHash, run.BaseRef, run.HeadCommit, []byte(passes), createdAt.Unix(), started)
	if err != nil {
		return 0, fmt.Errorf("store: create run %s: %w", run.RunID, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: create run %s: row id: %w", run.RunID, err)
	}
	return id, nil
}

// UpdatePipelineRunState moves run row runRowID into newState. The state
// machine (bound here, schema §1) has exactly three legal edges, all from
// running:
//
//	running → successful: success_at = now, pid = 0
//	running → errored:    errored_at = now, pid = 0, optional error message
//	running → ready:      pid = 0 (finished without an AI run; the schema
//	                      has no timestamp column for this terminal state)
//
// Anything else — a terminal source state, running → running, an unknown
// target, or an unknown run row — is rejected without touching the row:
// ErrInvalidTransition for state-machine violations, ErrNotFound for a
// missing row.
func (d *DB) UpdatePipelineRunState(runRowID int64, newState string, opts ...RunStateOption) error {
	switch newState {
	case RunReady, RunErrored, RunSuccessful:
	default:
		return fmt.Errorf("%w: unknown target state %q", ErrInvalidTransition, newState)
	}

	var upd RunStateUpdate
	for _, opt := range opts {
		opt(&upd)
	}

	return d.inTx(func(ctx context.Context) error {
		state, err := selectRow[string](ctx, `SELECT state FROM pipeline_runs WHERE id = ?`, runRowID)
		switch {
		case errors.Is(err, ErrNotFound):
			return fmt.Errorf("store: run row %d: %w", runRowID, ErrNotFound)
		case err != nil:
			return fmt.Errorf("store: read run row %d state: %w", runRowID, err)
		}
		if state != RunRunning {
			return fmt.Errorf("%w: run %d is %q, only a running run may finish",
				ErrInvalidTransition, runRowID, state)
		}

		now := time.Now().UTC().Unix()
		if _, err := execRows(ctx, `
			UPDATE pipeline_runs SET
				state = ?,
				pid = 0,
				success_at = CASE WHEN ? = 'successful' THEN ? ELSE success_at END,
				errored_at = CASE WHEN ? = 'errored' THEN ? ELSE errored_at END,
				error_message = CASE WHEN ? <> '' THEN ? ELSE error_message END
			WHERE id = ?
		`, newState, newState, now, newState, now, upd.ErrorMessage, upd.ErrorMessage, runRowID,
		); err != nil {
			return fmt.Errorf("store: transition run %d to %q: %w", runRowID, newState, err)
		}
		return nil
	})
}

// AppendPipelineOutput appends chunk to the run's raw_output harness
// capture, keeping at most the trailing MaxRawOutputBytes (byte-trimmed at
// the cut, which may split a multi-byte rune). Unknown run rows are
// ErrNotFound.
func (d *DB) AppendPipelineOutput(runRowID int64, chunk string) error {
	return d.inTx(func(ctx context.Context) error {
		existing, err := selectRow[string](ctx, `SELECT raw_output FROM pipeline_runs WHERE id = ?`, runRowID)
		switch {
		case errors.Is(err, ErrNotFound):
			return fmt.Errorf("store: run row %d: %w", runRowID, ErrNotFound)
		case err != nil:
			return fmt.Errorf("store: read run row %d output: %w", runRowID, err)
		}

		combined := existing + chunk
		if over := len(combined) - MaxRawOutputBytes; over > 0 {
			combined = combined[over:]
		}
		if _, err := execRows(ctx, `UPDATE pipeline_runs SET raw_output = ? WHERE id = ?`,
			combined, runRowID); err != nil {
			return fmt.Errorf("store: append run %d output: %w", runRowID, err)
		}
		return nil
	})
}

// SetPipelinePasses replaces the run's stored []PassState JSON. nil stores
// the empty list; input that is not valid JSON is rejected before it can
// corrupt the column. Unknown run rows are ErrNotFound.
func (d *DB) SetPipelinePasses(runRowID int64, passes json.RawMessage) error {
	if len(passes) == 0 {
		passes = json.RawMessage("[]")
	}
	if !json.Valid(passes) {
		return fmt.Errorf("store: set passes for run %d: not valid JSON", runRowID)
	}
	return updateOne(d, "set passes",
		`UPDATE pipeline_runs SET passes = ? WHERE id = ?`, []byte(passes), runRowID)
}

// ListRuns returns the project's runs newest-first (created_at DESC, row id
// DESC as the same-second tiebreak). A positive limit caps the result;
// zero or negative means unlimited.
func (d *DB) ListRuns(projectID string, limit int) ([]PipelineRun, error) {
	if limit <= 0 {
		limit = -1 // SQLite: negative LIMIT = no upper bound
	}
	rows, err := selectRows[runRow](d.bind(context.Background()), `
		SELECT `+runColumns+`
		FROM pipeline_runs
		WHERE project_id = ?
		ORDER BY created_at DESC, id DESC
		LIMIT ?
	`, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list runs of %s: %w", projectID, err)
	}
	out := make([]PipelineRun, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.run())
	}
	return out, nil
}

// HasRunsForBranch reports whether the branch has any run row, whatever its
// state or diff (running, successful, errored, ready). A branch whose diff
// has changed since its last run still has one: the stale run stands until
// the user asks to regenerate.
func (d *DB) HasRunsForBranch(branchID int64) (bool, error) {
	found, err := selectRow[int](d.bind(context.Background()), `
		SELECT EXISTS (SELECT 1 FROM pipeline_runs WHERE branch_id = ?)
	`, branchID)
	if err != nil {
		return false, fmt.Errorf("store: runs of branch %d: %w", branchID, err)
	}
	return found != 0, nil
}

// GetPipelineRun returns the run row with the given integer id, or
// ErrNotFound.
func (d *DB) GetPipelineRun(rowID int64) (PipelineRun, error) {
	r, err := selectRow[runRow](d.bind(context.Background()), `
		SELECT `+runColumns+`
		FROM pipeline_runs
		WHERE id = ?
	`, rowID)
	if err != nil {
		return PipelineRun{}, fmt.Errorf("store: run row %d: %w", rowID, err)
	}
	return r.run(), nil
}

// GetRunByRunID returns the run with the given layergen RunSnapshot run_id,
// or ErrNotFound.
func (d *DB) GetRunByRunID(runID string) (PipelineRun, error) {
	r, err := selectRow[runRow](d.bind(context.Background()), `
		SELECT `+runColumns+`
		FROM pipeline_runs
		WHERE run_id = ?
	`, runID)
	if err != nil {
		return PipelineRun{}, fmt.Errorf("store: run %s: %w", runID, err)
	}
	return r.run(), nil
}

// runRow scans a pipeline_runs row as stored: timestamps are Unix seconds,
// NULL timestamps are nil.
type runRow struct {
	ID           int64  `db:"id"`
	RunID        string `db:"run_id"`
	ProjectID    string `db:"project_id"`
	BranchID     int64  `db:"branch_id"`
	State        string `db:"state"`
	ErrorMessage string `db:"error_message"`
	RawOutput    string `db:"raw_output"`
	PID          int    `db:"pid"`
	DiffHash     string `db:"diff_hash"`
	BaseRef      string `db:"base_ref"`
	HeadCommit   string `db:"head_commit"`
	Passes       []byte `db:"passes"`
	CreatedAt    int64  `db:"created_at"`
	StartedAt    *int64 `db:"started_at"`
	ErroredAt    *int64 `db:"errored_at"`
	SuccessAt    *int64 `db:"success_at"`
}

func (r runRow) run() PipelineRun {
	return PipelineRun{
		ID:           r.ID,
		RunID:        r.RunID,
		ProjectID:    r.ProjectID,
		BranchID:     r.BranchID,
		State:        r.State,
		ErrorMessage: r.ErrorMessage,
		RawOutput:    r.RawOutput,
		PID:          r.PID,
		DiffHash:     r.DiffHash,
		BaseRef:      r.BaseRef,
		HeadCommit:   r.HeadCommit,
		Passes:       json.RawMessage(r.Passes),
		CreatedAt:    time.Unix(r.CreatedAt, 0).UTC(),
		StartedAt:    nullUnixTime(r.StartedAt),
		ErroredAt:    nullUnixTime(r.ErroredAt),
		SuccessAt:    nullUnixTime(r.SuccessAt),
	}
}

// nullUnixTime converts a nullable Unix-seconds column to a UTC time
// pointer, nil while NULL.
func nullUnixTime(v *int64) *time.Time {
	if v == nil {
		return nil
	}
	t := time.Unix(*v, 0).UTC()
	return &t
}

// GetRawOutput returns the run's raw_output harness capture. Unknown run
// rows are ErrNotFound.
func (d *DB) GetRawOutput(runRowID int64) (string, error) {
	raw, err := selectRow[string](d.bind(context.Background()), `SELECT raw_output FROM pipeline_runs WHERE id = ?`, runRowID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", fmt.Errorf("store: run row %d: %w", runRowID, ErrNotFound)
		}
		return "", fmt.Errorf("store: read run %d output: %w", runRowID, err)
	}
	return raw, nil
}

// SetRawOutput overwrites the run's raw_output — the terminal write that
// replaces the in-flight trailing window with its bounded durable form.
// Unknown run rows are ErrNotFound.
func (d *DB) SetRawOutput(runRowID int64, raw string) error {
	return updateOne(d, "set run output",
		`UPDATE pipeline_runs SET raw_output = ? WHERE id = ?`, raw, runRowID)
}
