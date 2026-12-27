package runner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// A disabled pass never invokes its harness, is left out of the snapshot,
// and does not hold the overall state back from done. Retrying it is refused
// without spending anything, while the enabled passes keep retrying.
func TestDisabledPassesNeverRunAndStayOutOfSnapshot(t *testing.T) {
	e := newRestartEnv(t)
	e.disabled = map[layergen.PassName]bool{layergen.PassDescribe: true, layergen.PassDiagrams: true}

	db := e.open(t)
	m := e.manager(db, e.template(nil))
	tmpl, _ := e.template(nil)()
	if _, err := m.Start(context.Background(), StartSpec{ProjectID: e.pid, Harness: tmpl}); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := waitRunDone(t, db, e.pid)
	if run.State != store.RunSuccessful {
		t.Fatalf("run state = %q, want successful", run.State)
	}
	e.assertCalls(t, 1, 0, 1, 1, 0)

	snap := m.Live(e.pid).Snapshot()
	if snap.Overall != layergen.PassDone {
		t.Errorf("overall = %q, want done with the enabled passes complete", snap.Overall)
	}
	for _, p := range snap.Passes {
		if p.Name == layergen.PassDescribe || p.Name == layergen.PassDiagrams {
			t.Errorf("snapshot lists disabled pass %s", p.Name)
		}
	}
	if len(snap.Passes) != 4 {
		t.Errorf("snapshot passes = %d, want the 4 enabled ones (layers, security, review, deps)", len(snap.Passes))
	}

	err := m.RetryPass(context.Background(), e.pid, layergen.PassDescribe)
	if !errors.Is(err, layergen.ErrPassDisabled) {
		t.Fatalf("retry disabled describe err = %v, want ErrPassDisabled", err)
	}
	e.assertCalls(t, 1, 0, 1, 1, 0)

	if err := m.RetryPass(context.Background(), e.pid, layergen.PassSecurity); err != nil {
		t.Fatalf("retry security: %v", err)
	}
	waitPassIn(t, db, run.ID, layergen.PassSecurity, store.PassStateCompleted)
	e.assertCalls(t, 1, 0, 2, 1, 0)
}

// A pass disabled in the configuration after a run was stored is refused
// after a restart too, and the stored run's other passes do not re-run.
func TestDisabledAfterRestartIsRefusedWithoutInvoking(t *testing.T) {
	e := newRestartEnv(t)
	seedFinishedRun(t, e)

	e.disabled = map[layergen.PassName]bool{layergen.PassDescribe: true}
	db := e.open(t)
	m := e.manager(db, e.template(nil))
	if err := m.RetryPass(context.Background(), e.pid, layergen.PassDescribe); !errors.Is(err, layergen.ErrPassDisabled) {
		t.Fatalf("retry err = %v, want ErrPassDisabled", err)
	}
	e.assertCalls(t, 1, 1, 1, 1, 1)
}

// Stopping one pass kills only that pass's harness: a concurrently running
// pass finishes, the passes that already completed keep their results, and
// the stopped pass is recorded as cancelled and never retried automatically.
func TestStopOnePassLeavesConcurrentPassesRunning(t *testing.T) {
	e := newRestartEnv(t)
	gates := map[layergen.PassName]chan struct{}{
		layergen.PassDescribe: make(chan struct{}),
		layergen.PassSecurity: make(chan struct{}),
	}

	db := e.open(t)
	m := e.manager(db, e.template(gates))
	tmpl, _ := e.template(gates)()
	if _, err := m.Start(context.Background(), StartSpec{ProjectID: e.pid, Harness: tmpl}); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := latestRunOf(t, db, e.pid)
	waitPassIn(t, db, run.ID, layergen.PassDescribe, store.PassStateStarting)
	waitPassIn(t, db, run.ID, layergen.PassSecurity, store.PassStateStarting)
	waitFor(t, 5*time.Second, "describe and security invoked", func() bool {
		return e.calls.of(layergen.PassDescribe) == 1 && e.calls.of(layergen.PassSecurity) == 1
	})

	if err := m.CancelPass(e.pid, layergen.PassSecurity); err != nil {
		t.Fatalf("stop security: %v", err)
	}
	waitPassIn(t, db, run.ID, layergen.PassSecurity, store.PassStateFailed)
	stopped := passOf(t, db, run.ID, layergen.PassSecurity)
	if stopped.FailureReason != store.FailureCancelled {
		t.Fatalf("stopped security reason = %q, want %q", stopped.FailureReason, store.FailureCancelled)
	}
	if got := passOf(t, db, run.ID, layergen.PassDescribe); got.State != store.PassStateStarting {
		t.Fatalf("describe after stopping security = %+v, want still starting", got)
	}

	if err := m.CancelPass(e.pid, layergen.PassSecurity); !errors.Is(err, ErrPassNotRunning) {
		t.Fatalf("second stop err = %v, want ErrPassNotRunning", err)
	}

	close(gates[layergen.PassDescribe])
	waitPassIn(t, db, run.ID, layergen.PassDescribe, store.PassStateCompleted)
	// The other passes finish on their own schedule: wait for each before
	// asserting, rather than sampling a pass that is still starting.
	for _, pass := range []layergen.PassName{layergen.PassLayers, layergen.PassReview, layergen.PassDiagrams} {
		waitPassIn(t, db, run.ID, pass, store.PassStateCompleted)
		if got := passOf(t, db, run.ID, pass); got.State != store.PassStateCompleted {
			t.Fatalf("%s = %+v, want completed (untouched by the stop)", pass, got)
		}
	}
	waitRunDone(t, db, e.pid)

	// The stopped pass is not retried by the stall watchdog, and it never
	// spent a harness call of its own.
	m.ReapStalledPasses(time.Now().Add(StallThreshold + time.Second))
	time.Sleep(100 * time.Millisecond)
	if got := passOf(t, db, run.ID, layergen.PassSecurity); got.State != store.PassStateFailed || got.FailureReason != store.FailureCancelled {
		t.Fatalf("stopped security after reap = %+v, want still failed/cancelled", got)
	}
	e.assertCalls(t, 1, 1, 1, 1, 1)
}
