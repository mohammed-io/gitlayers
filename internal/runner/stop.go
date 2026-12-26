package runner

import (
	"errors"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// ErrPassNotRunning rejects a per-pass stop of a pass that is not in flight.
var ErrPassNotRunning = errors.New("pass is not running")

// CancelPass stops one in-flight pass of the project's live pipeline (its
// harness process group is killed). The pass records as failed with the
// cancelled reason and is never retried automatically; the run's other
// passes keep running and keep their results. The stop is recorded before
// the cancel, so the pass's failure can never read as an ordinary failure.
func (m *Manager) CancelPass(projectID string, pass layergen.PassName) error {
	pipe := m.Live(projectID)
	if pipe == nil {
		return ErrPassNotRunning
	}
	key := beatKey{rowID: m.liveRowID(projectID), pass: string(pass)}
	m.mu.Lock()
	m.stopped[key] = true
	m.mu.Unlock()
	if !pipe.CancelPass(pass) {
		m.mu.Lock()
		delete(m.stopped, key)
		m.mu.Unlock()
		return ErrPassNotRunning
	}
	return nil
}

// passStopped reports whether the user stopped this pass of a run since its
// last attempt started.
func (m *Manager) passStopped(rowID int64, pass layergen.PassName) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stopped[beatKey{rowID: rowID, pass: string(pass)}]
}

// clearStopped forgets a user stop once the pass starts a new attempt.
func (m *Manager) clearStopped(rowID int64, pass layergen.PassName) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.stopped, beatKey{rowID: rowID, pass: string(pass)})
}

// passFailureReason is the reason a failed pass records: cancelled when the
// user stopped the pass or the whole run, error otherwise.
func (m *Manager) passFailureReason(projectID string, rowID int64, pass layergen.PassName) string {
	if m.passStopped(rowID, pass) {
		return store.FailureCancelled
	}
	return m.failureReason(projectID)
}
