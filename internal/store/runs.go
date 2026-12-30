package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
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

// runModel is the Laravel model of a pipeline_runs row; timestamps are Unix
// seconds and NULL timestamps are nil pointers.
type runModel struct {
	model.Model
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

func (runModel) TableName() string { return "pipeline_runs" }

func (r runModel) run() PipelineRun {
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

	var started *int64
	if run.StartedAt != nil {
		ms := run.StartedAt.UTC().Truncate(time.Second).Unix()
		started = &ms
	}

	m := runModel{
		RunID:        run.RunID,
		ProjectID:    run.ProjectID,
		BranchID:     run.BranchID,
		State:        state,
		ErrorMessage: run.ErrorMessage,
		RawOutput:    run.RawOutput,
		PID:          run.PID,
		DiffHash:     run.DiffHash,
		BaseRef:      run.BaseRef,
		HeadCommit:   run.HeadCommit,
		Passes:       []byte(passes),
		CreatedAt:    createdAt.Unix(),
		StartedAt:    started,
	}
	if err := model.Create(d.bind(context.Background()), &m); err != nil {
		return 0, fmt.Errorf("store: create run %s: %w", run.RunID, err)
	}
	return m.ID, nil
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
		state, err := model.Query[runModel]().Where("id", "=", runRowID).
			Value[string](ctx, "state")
		switch {
		case db.IsNotFound(err):
			return fmt.Errorf("store: run row %d: %w", runRowID, ErrNotFound)
		case err != nil:
			return fmt.Errorf("store: read run row %d state: %w", runRowID, err)
		}
		if state != RunRunning {
			return fmt.Errorf("%w: run %d is %q, only a running run may finish",
				ErrInvalidTransition, runRowID, state)
		}

		now := time.Now().UTC().Unix()
		_, err = model.Query[runModel]().Where("id", "=", runRowID).Update(ctx, db.Values{
			"state":         newState,
			"pid":           0,
			"success_at":    db.Raw("CASE WHEN ? = 'successful' THEN ? ELSE success_at END", newState, now),
			"errored_at":    db.Raw("CASE WHEN ? = 'errored' THEN ? ELSE errored_at END", newState, now),
			"error_message": db.Raw("CASE WHEN ? <> '' THEN ? ELSE error_message END", upd.ErrorMessage, upd.ErrorMessage),
		})
		if err != nil {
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
		existing, err := model.Query[runModel]().Where("id", "=", runRowID).
			Value[string](ctx, "raw_output")
		switch {
		case db.IsNotFound(err):
			return fmt.Errorf("store: run row %d: %w", runRowID, ErrNotFound)
		case err != nil:
			return fmt.Errorf("store: read run row %d output: %w", runRowID, err)
		}

		combined := existing + chunk
		if over := len(combined) - MaxRawOutputBytes; over > 0 {
			combined = combined[over:]
		}
		if _, err := model.Query[runModel]().Where("id", "=", runRowID).
			Update(ctx, db.Values{"raw_output": combined}); err != nil {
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
	n, err := model.Query[runModel]().Where("id", "=", runRowID).
		Update(d.bind(context.Background()), db.Values{"passes": []byte(passes)})
	return checkedUpdate("set passes", n, err)
}

// ListRuns returns the project's runs newest-first (created_at DESC, row id
// DESC as the same-second tiebreak). A positive limit caps the result;
// zero or negative means unlimited.
func (d *DB) ListRuns(projectID string, limit int) ([]PipelineRun, error) {
	q := model.Query[runModel]().
		Where("project_id", "=", projectID).
		OrderByDesc("created_at").
		OrderByDesc("id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	rows, err := q.Get(d.bind(context.Background()))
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
	found, err := model.Query[runModel]().Where("branch_id", "=", branchID).
		Exists(d.bind(context.Background()))
	if err != nil {
		return false, fmt.Errorf("store: runs of branch %d: %w", branchID, err)
	}
	return found, nil
}

// GetPipelineRun returns the run row with the given integer id, or
// ErrNotFound.
func (d *DB) GetPipelineRun(rowID int64) (PipelineRun, error) {
	r, err := model.Query[runModel]().Where("id", "=", rowID).First(d.bind(context.Background()))
	if err != nil {
		return PipelineRun{}, fmt.Errorf("store: run row %d: %w", rowID, notFound(err))
	}
	return r.run(), nil
}

// GetRunByRunID returns the run with the given layergen RunSnapshot run_id,
// or ErrNotFound.
func (d *DB) GetRunByRunID(runID string) (PipelineRun, error) {
	r, err := model.Query[runModel]().Where("run_id", "=", runID).First(d.bind(context.Background()))
	if err != nil {
		return PipelineRun{}, fmt.Errorf("store: run %s: %w", runID, notFound(err))
	}
	return r.run(), nil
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
	raw, err := model.Query[runModel]().Where("id", "=", runRowID).
		Value[string](d.bind(context.Background()), "raw_output")
	if err != nil {
		if db.IsNotFound(err) {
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
	n, err := model.Query[runModel]().Where("id", "=", runRowID).
		Update(d.bind(context.Background()), db.Values{"raw_output": raw})
	return checkedUpdate("set run output", n, err)
}
