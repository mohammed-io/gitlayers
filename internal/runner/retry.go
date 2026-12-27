package runner

import (
	"context"
	"errors"
	"fmt"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// PassBusyError rejects a whole-pipeline retry while one of its passes is
// still running: Pass carries the running pass's display title (pre-quoted
// as the conflict body shows it), or "another pass" when the snapshot
// carries no running title.
type PassBusyError struct {
	Pass string
}

func (e *PassBusyError) Error() string {
	return fmt.Sprintf("retry unavailable while %s is still running", e.Pass)
}

// TargetPassBusyError rejects a lone-pass retry whose target pass is
// itself still running.
type TargetPassBusyError struct {
	Pass layergen.PassName
}

func (e *TargetPassBusyError) Error() string {
	return fmt.Sprintf("retry unavailable while %q is still running", string(e.Pass))
}

// RetryFrom re-runs a tail of passes from the first unfinished one — the
// Generate-button path for a live pipeline. It needs the whole pipeline
// idle and refuses with *PassBusyError (carrying the running pass's
// display title) otherwise; *TargetPassBusyError never applies here.
// The first pass to re-run is reserved as starting before this returns.
// ErrDraining reports shutdown.
func (m *Manager) RetryFrom(ctx context.Context, projectID string) error {
	m.mu.Lock()
	pipe, ok := m.pipes[projectID]
	m.mu.Unlock()
	if !ok {
		return ErrNoLiveRun
	}
	// Resume-from-first-unfinished re-runs a tail of passes, so it
	// still needs the whole pipeline idle.
	if pipe.Running() {
		running := "another pass"
		for _, p := range pipe.Snapshot().Passes {
			if p.Status == layergen.PassRunning {
				running = `"` + p.Title + `"`
				break
			}
		}
		return &PassBusyError{Pass: running}
	}
	if !m.launch(projectID) {
		return &PassBusyError{Pass: "the current run"}
	}
	// Mirrors layergen's Retry: it starts at the first pass not done.
	first, hasFirst := firstUnfinished(pipe.Snapshot().Passes)
	var beat *passBeat
	var rowID int64
	if hasFirst {
		var err error
		beat, rowID, err = m.admitRetryTarget(projectID, first)
		switch {
		case errors.Is(err, store.ErrNotFound):
			beat, rowID = nil, m.liveRowID(projectID)
		case err != nil:
			m.land(projectID)
			return &PassBusyError{Pass: first.Title()}
		}
	}
	err := m.runRetry(projectID, pipe, rowID, first, beat, func(ctx context.Context) (layergen.Outcome, error) {
		defer m.land(projectID)
		return pipe.Retry(ctx, "")
	})
	if err != nil {
		m.land(projectID)
	}
	return err
}

// firstUnfinished returns the pass a whole-pipeline retry starts from.
func firstUnfinished(passes []layergen.PassState) (layergen.PassName, bool) {
	for _, p := range passes {
		if p.Status != layergen.PassDone {
			return p.Name, true
		}
	}
	return "", false
}

// RetryPass re-runs exactly one pass against the run's immutable snapshot,
// even while a different pass is still running. Only the target pass
// itself being live rejects the request (*TargetPassBusyError). The target
// is moved to starting before this returns, so the caller can report it
// already running. ErrDraining reports shutdown.
func (m *Manager) RetryPass(ctx context.Context, projectID string, pass layergen.PassName) error {
	return m.retryPass(ctx, projectID, pass, RetryFresh)
}

// retryPass is RetryPass with the batch mode: a fresh retry discards the
// pass's saved batches before it runs, a continue retry keeps them.
func (m *Manager) retryPass(ctx context.Context, projectID string, pass layergen.PassName, mode RetryMode) error {
	pipe, err := m.retryPipe(projectID)
	if err != nil {
		return err
	}
	if !pipe.PassEnabled(pass) {
		return fmt.Errorf("retry %s: %w", pass, layergen.ErrPassDisabled)
	}
	for _, p := range pipe.Snapshot().Passes {
		if p.Name == pass && p.Status == layergen.PassRunning {
			return &TargetPassBusyError{Pass: pass}
		}
	}
	beat, rowID, err := m.admitRetryTarget(projectID, pass)
	switch {
	case errors.Is(err, store.ErrNotFound):
		// A run without a pass-state row for this pass (legacy rows) still
		// retries; it just has no lifecycle to reserve.
		beat, rowID = nil, m.liveRowID(projectID)
	case err != nil:
		return &TargetPassBusyError{Pass: pass}
	}
	if mode == RetryFresh {
		if err := m.discardBatches(m.liveRowID(projectID), pass); err != nil {
			if beat != nil {
				m.settleBeat(rowID, pass, beat, store.PassStateFailed, store.WithPassFailure(store.FailureError, err.Error()))
			}
			return fmtBatchErr(err)
		}
	}
	return m.runRetry(projectID, pipe, rowID, pass, beat, func(ctx context.Context) (layergen.Outcome, error) {
		outcome, err := pipe.RetryPass(ctx, pass)
		if err != nil && !errors.Is(err, layergen.ErrPassRunning) {
			m.log.Error("retry pass", "pass", pass, "err", err)
		}
		return outcome, err
	})
}

// retryPipe returns the pipeline a lone-pass retry runs against: the
// project's live pipeline, or — after a restart, when none is live — the
// project's latest stored run rebuilt from its persisted snapshot. The
// rebuilt pipeline is registered as the live one, so the run's other
// passes keep their stored results and nothing else is re-run.
//
// A stored run that cannot be rebuilt returns ErrNotRehydratable; a project
// with no run at all returns ErrNoLiveRun. Neither starts a new run.
func (m *Manager) retryPipe(projectID string) (*layergen.Pipeline, error) {
	m.mu.Lock()
	if pipe, ok := m.pipes[projectID]; ok {
		m.mu.Unlock()
		return pipe, nil
	}
	if m.draining {
		m.mu.Unlock()
		return nil, ErrDraining
	}
	m.mu.Unlock()

	runs, err := m.deps.Store.ListRuns(projectID, 1)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", layergen.ErrNotRehydratable, err)
	}
	if len(runs) == 0 {
		return nil, ErrNoLiveRun
	}
	run := runs[0]
	if run.State == store.RunReady {
		return nil, fmt.Errorf("%w: the latest run was an empty-scope skip", layergen.ErrNotRehydratable)
	}
	if m.deps.Template == nil {
		return nil, fmt.Errorf("%w: no harness template", layergen.ErrNotRehydratable)
	}
	repoPath, ok := m.deps.Project(projectID)
	if !ok {
		return nil, ErrProjectNotFound
	}
	opts, err := m.deps.Template()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", layergen.ErrNotRehydratable, err)
	}
	if opts.RepoPath == "" {
		opts.RepoPath = repoPath
	}
	if opts.OutDir == "" && m.deps.DefaultOutDir != nil {
		opts.OutDir = m.deps.DefaultOutDir(repoPath)
	}
	opts.Batches = m.batchSinkFor(run.ID)
	pipe, err := layergen.Rehydrate(opts, run.DiffHash)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.pipes[projectID]; ok {
		// A concurrent start or rehydration registered first; use it.
		return cur, nil
	}
	m.pipes[projectID] = pipe
	m.rowIDs[projectID] = run.ID
	return pipe, nil
}

// runRetry executes a retry on a manager-owned cancelable context and
// publishes the result — the same lifecycle as a fresh Start: graceful
// shutdown cancels the context (layergen kills the harness process group)
// and waits for the goroutine before the store closes. A nil error means
// the retry was admitted (ErrDraining while shutting down).
//
// target/beat is the pass reserved for this retry (beat nil when none was
// reserved). Whatever the retry returns settles that reservation, so the
// pass never stays starting without an owner.
func (m *Manager) runRetry(projectID string, pipe *layergen.Pipeline, rowID int64, target layergen.PassName, beat *passBeat, retry func(ctx context.Context) (layergen.Outcome, error)) error {
	retryCtx, cancel := context.WithCancel(context.Background())
	entry := &cancelEntry{fn: cancel}
	// One critical section decides admission AND reachability: draining
	// refuses the retry, and the registered entry is what CancelAll
	// cancels — no window where a goroutine is tracked but its context
	// is unreachable. The entry joins the project's cancel SET instead
	// of replacing it: a lone-pass retry legitimately runs next to its
	// run's remaining passes, and overwriting the slot would leave the
	// run's own context uncancellable at shutdown.
	m.mu.Lock()
	if m.draining {
		m.mu.Unlock()
		cancel()
		if beat != nil {
			m.settleBeat(rowID, target, beat, store.PassStateFailed,
				store.WithPassFailure(store.FailureError, ErrDraining.Error()))
		}
		return ErrDraining
	}
	m.wg.Add(1)
	m.addCancelLocked(projectID, entry)
	delete(m.cancelled, projectID)
	// A retry re-runs against the ORIGINAL run's snapshot without
	// creating a row: its refreshed content persists under that run's
	// row.
	retryRowID := m.rowIDs[projectID]
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		outcome, err := retry(retryCtx)
		m.releaseCancel(projectID, entry)
		if beat != nil {
			m.settleRetryTarget(projectID, rowID, target, beat, err)
		}
		m.pipelineFinished(projectID, retryRowID, pipe, outcome.Result, err)
		if m.current(projectID, pipe) && m.deps.OnRetryDone != nil {
			m.deps.OnRetryDone(projectID)
		}
	}()
	return nil
}

// settleRetryTarget records how a retry ended for the pass it reserved:
// completed on success, failed (with the cancelled reason when the user
// stopped it) otherwise. A pass that already settled through its own
// callbacks is left as it is.
func (m *Manager) settleRetryTarget(projectID string, rowID int64, target layergen.PassName, beat *passBeat, err error) {
	if err == nil {
		m.settleBeat(rowID, target, beat, store.PassStateCompleted)
		return
	}
	m.settleBeat(rowID, target, beat, store.PassStateFailed,
		store.WithPassFailure(m.failureReason(projectID), err.Error()))
}
