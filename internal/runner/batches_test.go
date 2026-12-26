package runner

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// flakyHarness counts its invocations and fails while the harness is down.
type flakyHarness struct {
	calls   *callCounts
	pass    layergen.PassName
	healthy *atomic.Bool
}

func (f flakyHarness) Run(context.Context, string) (string, error) {
	f.calls.add(f.pass)
	if !f.healthy.Load() {
		return "", errors.New("harness down")
	}
	return emptyPassBody, nil
}

// A failed batch is saved as failed on its run row and reopened runs keep
// it: a continue retry invokes the harness again for that batch only, and
// once it has succeeded a later continue retry invokes nothing. A retry in
// the Retry mode discards the saved batch and calls the harness again.
func TestBatchOutcomesSurviveReopenAndDriveContinue(t *testing.T) {
	e := newRestartEnv(t)
	healthy := &atomic.Bool{}
	e.override = map[layergen.PassName]layergen.AgentRunner{
		layergen.PassSecurity: flakyHarness{calls: e.calls, pass: layergen.PassSecurity, healthy: healthy},
	}

	// Run 1: the security batch fails.
	db1 := e.open(t)
	m1 := e.manager(db1, e.template(nil))
	tmpl, _ := e.template(nil)()
	if _, err := m1.Start(context.Background(), StartSpec{ProjectID: e.pid, Harness: tmpl}); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := waitRunDone(t, db1, e.pid)
	waitPassIn(t, db1, run.ID, layergen.PassSecurity, store.PassStateFailed)
	saved := mustBatches(t, db1, run.ID)
	if len(saved) != 1 || saved[0].Status != store.BatchFailed {
		t.Fatalf("saved security batches after run 1 = %+v, want one failed", saved)
	}
	if got := e.calls.of(layergen.PassSecurity); got != 1 {
		t.Fatalf("security invocations after run 1 = %d, want 1", got)
	}
	m1.CancelAllAndWait(10 * time.Second)
	db1.Close()

	// Run 2, reopened: the harness is back. Continue runs the failed batch.
	healthy.Store(true)
	db2 := e.open(t)
	m2 := e.manager(db2, e.template(nil))
	if err := m2.RetryPassMode(context.Background(), e.pid, layergen.PassSecurity, RetryContinue); err != nil {
		t.Fatalf("continue after reopen: %v", err)
	}
	waitPassIn(t, db2, run.ID, layergen.PassSecurity, store.PassStateCompleted)
	if got := e.calls.of(layergen.PassSecurity); got != 2 {
		t.Fatalf("security invocations after run 2 = %d, want 2 (the failed batch only)", got)
	}
	saved = mustBatches(t, db2, run.ID)
	if len(saved) != 1 || saved[0].Status != store.BatchDone {
		t.Fatalf("saved security batches after run 2 = %+v, want one done", saved)
	}
	m2.CancelAllAndWait(10 * time.Second)
	db2.Close()

	// Run 3, reopened: continue finds the batch done and calls nothing.
	db3 := e.open(t)
	m3 := e.manager(db3, e.template(nil))
	if err := m3.RetryPassMode(context.Background(), e.pid, layergen.PassSecurity, RetryContinue); err != nil {
		t.Fatalf("continue after second reopen: %v", err)
	}
	waitPassIn(t, db3, run.ID, layergen.PassSecurity, store.PassStateCompleted)
	if got := e.calls.of(layergen.PassSecurity); got != 2 {
		t.Fatalf("security invocations after run 3 = %d, want still 2 (saved batch reused)", got)
	}
	m3.CancelAllAndWait(10 * time.Second)
	db3.Close()

	// Run 4, reopened: Retry discards the saved batch and calls the harness.
	db4 := e.open(t)
	m4 := e.manager(db4, e.template(nil))
	if err := m4.RetryPassMode(context.Background(), e.pid, layergen.PassSecurity, RetryFresh); err != nil {
		t.Fatalf("retry: %v", err)
	}
	waitFor(t, 10*time.Second, "security invoked by retry", func() bool {
		return e.calls.of(layergen.PassSecurity) == 3
	})
	waitPassIn(t, db4, run.ID, layergen.PassSecurity, store.PassStateCompleted)
	m4.CancelAllAndWait(10 * time.Second)
}

func mustBatches(t *testing.T, db *store.DB, runRow int64) []store.BatchRow {
	t.Helper()
	rows, err := db.ListBatches(runRow, string(layergen.PassSecurity))
	if err != nil {
		t.Fatalf("list batches: %v", err)
	}
	return rows
}

// A single-batch step (describe) saves its one answer: a Continue after a
// reopen calls nothing, and a Retry calls the harness again.
func TestSingleBatchStepContinuesWithoutCallingAgain(t *testing.T) {
	e := newRestartEnv(t)
	seedFinishedRun(t, e)
	if got := e.calls.of(layergen.PassDescribe); got != 1 {
		t.Fatalf("describe after seed = %d, want 1", got)
	}

	db := e.open(t)
	m := e.manager(db, e.template(nil))
	if err := m.RetryPassMode(context.Background(), e.pid, layergen.PassDescribe, RetryContinue); err != nil {
		t.Fatalf("continue: %v", err)
	}
	time.Sleep(200 * time.Millisecond)
	if got := e.calls.of(layergen.PassDescribe); got != 1 {
		t.Fatalf("describe after continue = %d, want still 1 (saved answer reused)", got)
	}

	if err := m.RetryPassMode(context.Background(), e.pid, layergen.PassDescribe, RetryFresh); err != nil {
		t.Fatalf("retry: %v", err)
	}
	waitFor(t, 10*time.Second, "describe invoked by retry", func() bool {
		return e.calls.of(layergen.PassDescribe) == 2
	})
	m.CancelAllAndWait(10 * time.Second)
}

func TestRetryModeParsesContinueRetryAndDefault(t *testing.T) {
	cases := map[string]RetryMode{"": RetryFresh, "retry": RetryFresh, "continue": RetryContinue}
	for in, want := range cases {
		got, err := ParseRetryMode(in)
		if err != nil || got != want {
			t.Fatalf("ParseRetryMode(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := ParseRetryMode("resume"); !errors.Is(err, ErrBadRetryMode) {
		t.Fatalf("unknown mode err = %v, want ErrBadRetryMode", err)
	}
}
