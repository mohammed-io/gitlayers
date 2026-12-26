package runner

import (
	"context"
	"errors"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// Pass lifecycle timing. A starting pass writes its heartbeat every
// HeartbeatInterval; one whose last heartbeat is older than StallThreshold
// has no live owner and is failed as stalled by the reaper.
const (
	HeartbeatInterval = 2 * time.Second
	StallThreshold    = 15 * time.Second
)

// passBeat is one admitted attempt of one pass: the goroutine that keeps
// its heartbeat fresh, and the layergen attempt number it belongs to.
// attempt stays 0 between admission (a retry reserving its target) and the
// pass's start hook, which binds the attempt.
type passBeat struct {
	stop    chan struct{}
	attempt int
}

type beatKey struct {
	rowID int64
	pass  string
}

// passNames lists the pass names a fresh pipeline for opts will run, in
// pipeline order. The run row's pass states are created from it.
func passNames(opts layergen.Options) []string {
	passes := layergen.NewPipeline(opts).Snapshot().Passes
	names := make([]string, 0, len(passes))
	for _, p := range passes {
		names = append(names, string(p.Name))
	}
	return names
}

// admitPass moves a pass to starting and starts its heartbeat. Admission is
// idempotent while the pass already has a live beat: the reserved retry
// target and the pass's own start hook both land here, and the second call
// adopts the first's beat. An illegal edge (the pass is already starting in
// the store, or has no row) is returned without touching the beat map.
func (m *Manager) admitPass(rowID int64, pass layergen.PassName) (*passBeat, error) {
	key := beatKey{rowID, string(pass)}
	m.mu.Lock()
	if b, ok := m.beats[key]; ok {
		m.mu.Unlock()
		return b, nil
	}
	b := &passBeat{stop: make(chan struct{})}
	m.beats[key] = b
	delete(m.stopped, key)
	m.mu.Unlock()

	if err := m.deps.Store.TransitionPassState(rowID, string(pass), store.PassStateStarting, time.Now().UTC()); err != nil {
		m.dropBeat(key, b)
		return nil, err
	}
	go m.heartbeat(rowID, string(pass), b)
	return b, nil
}

// heartbeat refreshes a starting pass's liveness until its beat is settled
// or the manager shuts down. A write error is logged; the next tick retries.
func (m *Manager) heartbeat(rowID int64, pass string, b *passBeat) {
	ticker := time.NewTicker(HeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-b.stop:
			return
		case <-m.done:
			return
		case now := <-ticker.C:
			if err := m.deps.Store.TouchPassHeartbeat(rowID, pass, now.UTC()); err != nil && !errors.Is(err, store.ErrInvalidTransition) {
				m.log.Error("pass heartbeat", "run", rowID, "pass", pass, "err", err)
			}
		}
	}
}

// dropBeat forgets a beat that never reached the store.
func (m *Manager) dropBeat(key beatKey, b *passBeat) {
	m.mu.Lock()
	if cur, ok := m.beats[key]; ok && cur == b {
		delete(m.beats, key)
	}
	m.mu.Unlock()
	close(b.stop)
}

// beatFor returns the registered beat of one pass, or nil.
func (m *Manager) beatFor(rowID int64, pass layergen.PassName) *passBeat {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.beats[beatKey{rowID, string(pass)}]
}

// settleBeat ends one admitted attempt: it stops the heartbeat and records
// the terminal state. A beat that is no longer registered (already settled,
// or superseded by a newer attempt) is ignored, so a late callback from an
// old attempt can never end a newer one.
func (m *Manager) settleBeat(rowID int64, pass layergen.PassName, b *passBeat, to string, opts ...store.PassStateOption) {
	key := beatKey{rowID, string(pass)}
	m.mu.Lock()
	cur, ok := m.beats[key]
	if !ok || cur != b {
		m.mu.Unlock()
		return
	}
	delete(m.beats, key)
	draining := m.draining
	m.mu.Unlock()
	close(b.stop)
	if draining && to == store.PassStateFailed {
		// Shutdown interrupted this pass: it is not an ordinary failure.
		// The row stays starting with no heartbeat, so the stall path
		// recovers it (one automatic retry) once a process serves again.
		return
	}
	if err := m.deps.Store.TransitionPassState(rowID, string(pass), to, time.Now().UTC(), opts...); err != nil &&
		!errors.Is(err, store.ErrInvalidTransition) {
		m.log.Error("record pass state", "run", rowID, "pass", pass, "state", to, "err", err)
	}
}

// onPassStart is the layergen OnPassStart adapter: the pass enters its
// attempt, so it is admitted (or adopts the retry's reservation) and binds
// the attempt number. The stream stays terminal-only: a starting pass is
// visible through the snapshot's state, not as an extra pass event.
func (m *Manager) onPassStart(rowID int64, ps layergen.PassState) {
	if rowID == 0 {
		return
	}
	b, err := m.admitPass(rowID, ps.Name)
	if err != nil {
		m.log.Error("pass start", "run", rowID, "pass", ps.Name, "err", err)
		return
	}
	m.mu.Lock()
	b.attempt = ps.Attempt
	m.mu.Unlock()
}

// finishPassAttempt records a pass's terminal callback (done or failed) for
// the attempt ps belongs to. A pass that failed during setup, before its
// start hook, has no beat; it is admitted first so the store still walks
// not_started → starting → failed rather than skipping the edge.
func (m *Manager) finishPassAttempt(rowID int64, ps layergen.PassState, to string, opts ...store.PassStateOption) {
	b := m.beatFor(rowID, ps.Name)
	if b == nil {
		admitted, err := m.admitPass(rowID, ps.Name)
		if err != nil {
			// Already settled elsewhere (or no row): nothing to record.
			return
		}
		b = admitted
	} else if b.attempt != 0 && ps.Attempt != 0 && b.attempt != ps.Attempt {
		// A callback from an older attempt than the registered beat.
		return
	}
	m.settleBeat(rowID, ps.Name, b, to, opts...)
}

// recordPassTerminal maps a finished pass onto the state machine: done is
// completed; failed is failed, with reason cancelled when the user stopped
// the run (a cancelled pass is never retried automatically).
func (m *Manager) recordPassTerminal(projectID string, rowID int64, ps layergen.PassState) {
	switch ps.Status {
	case layergen.PassDone:
		m.finishPassAttempt(rowID, ps, store.PassStateCompleted)
	case layergen.PassFailed:
		m.finishPassAttempt(rowID, ps, store.PassStateFailed,
			store.WithPassFailure(m.passFailureReason(projectID, rowID, ps.Name), ps.Error))
	}
}

// userCancelled reports whether the project's live run was stopped by the
// user since it was admitted.
func (m *Manager) userCancelled(projectID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cancelled[projectID]
}

// publishPass enriches a pass with its persisted lifecycle and fans it out
// to the host when it belongs to the current pipeline.
func (m *Manager) publishPass(projectID string, rowID int64, pipe *layergen.Pipeline, ps layergen.PassState) {
	if rowID != 0 {
		applyLifecycle(&ps, m.passRecord(rowID, ps.Name))
	}
	if m.current(projectID, pipe) && m.deps.OnPass != nil {
		m.deps.OnPass(projectID, ps)
	}
}

// passRecord reads one pass's persisted lifecycle, or nil when the store
// has none (or is unreachable: lifecycle is best-effort for the stream).
func (m *Manager) passRecord(rowID int64, pass layergen.PassName) *store.PassStateRecord {
	rows, err := m.deps.Store.ListPassStates(rowID)
	if err != nil {
		return nil
	}
	for i := range rows {
		if rows[i].Pass == string(pass) {
			return &rows[i]
		}
	}
	return nil
}

// applyLifecycle copies a persisted lifecycle onto the wire pass. A nil
// record leaves the pass without a lifecycle.
func applyLifecycle(ps *layergen.PassState, rec *store.PassStateRecord) {
	if rec == nil {
		return
	}
	ps.State = rec.State
	ps.NotStartedAt = rec.NotStartedAt
	ps.StartingAt = rec.StartingAt
	ps.CompletedAt = rec.CompletedAt
	ps.FailedAt = rec.FailedAt
	ps.LastProgressHeartbeatAt = rec.LastProgressHeartbeatAt
	ps.Stalled = PassStalled(*rec, time.Now())
}

// PassStalled reports whether a persisted pass is starting with no live
// progress: its last heartbeat (or, lacking one, its start time) is older
// than StallThreshold. Only starting passes can stall.
func PassStalled(rec store.PassStateRecord, now time.Time) bool {
	if rec.State != store.PassStateStarting {
		return false
	}
	last := rec.LastProgressHeartbeatAt
	if last == nil {
		last = rec.StartingAt
	}
	return last == nil || last.Before(now.Add(-StallThreshold))
}

// admitRetryTarget reserves the pass a lone retry is about to re-run: it
// moves to starting before the retry request returns, so the caller sees
// the target already starting. A nil beat with no error means the run has
// no row (nothing to record).
func (m *Manager) admitRetryTarget(projectID string, pass layergen.PassName) (*passBeat, int64, error) {
	rowID := m.liveRowID(projectID)
	if rowID == 0 {
		return nil, 0, nil
	}
	b, err := m.admitPass(rowID, pass)
	if err != nil {
		return nil, rowID, err
	}
	return b, rowID, nil
}

// liveRowID returns the run row of the project's live pipeline, or 0.
func (m *Manager) liveRowID(projectID string) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rowIDs[projectID]
}

// ReapStalledPasses fails every pass still starting whose heartbeat is
// older than StallThreshold. A stalled pass with an in-process beat is
// settled (its heartbeat goroutine is wedged or gone); one with no beat
// belongs to a process that no longer exists and is failed directly. Each
// run gets at most one automatic retry, and only when its pipeline is still
// live, the user has not stopped it, and the pass is not running.
func (m *Manager) ReapStalledPasses(now time.Time) {
	stalled, err := m.deps.Store.StalledPassStates(now.Add(-StallThreshold))
	if err != nil {
		m.log.Error("list stalled passes", "err", err)
		return
	}
	for _, rec := range stalled {
		m.reapOne(now, rec)
	}
}

// reapOne fails one stalled pass. The automatic retry is decided first and
// its claim spent before the failure is written, so a restart in between
// can never grant the pass a second retry. A pass that is not retried says
// so in its error.
func (m *Manager) reapOne(now time.Time, rec store.PassStateRecord) {
	pass := layergen.PassName(rec.Pass)
	projectID, retry := m.claimStallRetry(rec.RunRowID, pass)
	msg := "pass stalled: no progress heartbeat for " + StallThreshold.String() + " (process exited or server restarted)"
	if retry {
		msg += "; retrying this pass once automatically"
	} else {
		msg += "; not retried automatically, retry the pass manually"
	}
	stalledOpt := store.WithPassFailure(store.FailureStalled, msg)
	if b := m.beatFor(rec.RunRowID, pass); b != nil {
		m.settleBeat(rec.RunRowID, pass, b, store.PassStateFailed, stalledOpt)
	} else if err := m.deps.Store.TransitionPassState(rec.RunRowID, rec.Pass, store.PassStateFailed, now.UTC(), stalledOpt); err != nil &&
		!errors.Is(err, store.ErrInvalidTransition) {
		m.log.Error("fail stalled pass", "run", rec.RunRowID, "pass", rec.Pass, "err", err)
	}
	if retry {
		m.retryStalled(projectID, pass)
	}
}

// claimStallRetry decides whether a stalled pass gets its one automatic
// retry and, when it does, spends that claim. Eligible only when the run is
// the project's latest, the user did not stop it, the pass is not running in
// the live pipeline, and the run can be rebuilt. The claim is per (run,
// pass): a pass that already used it stays failed.
func (m *Manager) claimStallRetry(rowID int64, pass layergen.PassName) (string, bool) {
	run, err := m.deps.Store.GetPipelineRun(rowID)
	if err != nil {
		m.log.Error("stalled pass run", "run", rowID, "err", err)
		return "", false
	}
	latest, err := m.deps.Store.ListRuns(run.ProjectID, 1)
	if err != nil || len(latest) == 0 || latest[0].ID != rowID {
		return "", false
	}
	if m.userCancelled(run.ProjectID) || m.passStopped(rowID, pass) {
		return "", false
	}
	if pipe := m.Live(run.ProjectID); pipe != nil && passRunningIn(pipe, pass) {
		return "", false
	}
	pipe, err := m.retryPipe(run.ProjectID)
	if err != nil {
		m.log.Error("stalled pass not retried", "run", rowID, "pass", pass, "err", err)
		return "", false
	}
	if !pipe.PassEnabled(pass) {
		return "", false
	}
	claimed, err := m.deps.Store.ClaimAutoRetry(rowID, string(pass))
	if err != nil {
		m.log.Error("claim auto retry", "run", rowID, "err", err)
		return "", false
	}
	return run.ProjectID, claimed
}

// retryStalled re-runs exactly the stalled pass, after its claim was spent.
// It continues: batches the pass already saved are kept, so only the work the
// stall interrupted runs again.
func (m *Manager) retryStalled(projectID string, pass layergen.PassName) {
	if err := m.retryPass(context.Background(), projectID, pass, RetryContinue); err != nil {
		m.log.Error("auto retry stalled pass", "project", projectID, "pass", pass, "err", err)
	}
}

func passRunningIn(pipe *layergen.Pipeline, pass layergen.PassName) bool {
	for _, p := range pipe.Snapshot().Passes {
		if p.Name == pass && p.Status == layergen.PassRunning {
			return true
		}
	}
	return false
}

// StartWatchdog runs ReapStalledPasses on the heartbeat cadence until the
// manager shuts down. Call once per manager, from the host's boot path.
func (m *Manager) StartWatchdog() {
	go func() {
		ticker := time.NewTicker(HeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-m.done:
				return
			case now := <-ticker.C:
				m.ReapStalledPasses(now.UTC())
			}
		}
	}()
}
