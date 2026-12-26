package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// callCounts counts harness invocations per pass across managers, so a
// test can assert exactly which passes spent money.
type callCounts struct {
	mu sync.Mutex
	n  map[layergen.PassName]int
}

func (c *callCounts) add(p layergen.PassName) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n[p]++
}

func (c *callCounts) of(p layergen.PassName) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n[p]
}

// countingRunner records one invocation, then answers with its canned body
// (or blocks on gate, when set, until the run is cancelled).
type countingRunner struct {
	pass  layergen.PassName
	body  string
	gate  chan struct{}
	calls *callCounts
}

func (r countingRunner) Run(ctx context.Context, _ string) (string, error) {
	r.calls.add(r.pass)
	if r.gate != nil {
		select {
		case <-r.gate:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return r.body, nil
}

// restartEnv is one project on a file-backed store that outlives managers:
// closing the DB and reopening it is the server restart.
type restartEnv struct {
	path     string
	repo     string
	pid      string
	outDir   string
	calls    *callCounts
	disabled map[layergen.PassName]bool
	// override replaces a pass's fake harness (for example a flaky one).
	override map[layergen.PassName]layergen.AgentRunner
}

func newRestartEnv(t *testing.T) restartEnv {
	t.Helper()
	dir := t.TempDir()
	repo := makeMiniRepo(t)
	path := filepath.Join(dir, "letsreview.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	pid, _, err := db.UpsertProject(repo, "main", store.ProjectActive)
	if err != nil {
		t.Fatalf("upsert project: %v", err)
	}
	db.Close()
	return restartEnv{
		path:   path,
		repo:   repo,
		pid:    pid,
		outDir: filepath.Join(dir, "out"),
		calls:  &callCounts{n: map[layergen.PassName]int{}},
	}
}

// exec builds the fake harness: every pass counts its invocations, and the
// passes named in gated block until their run is cancelled.
func (e restartEnv) exec(gated map[layergen.PassName]chan struct{}) map[layergen.PassName]layergen.AgentRunner {
	bodies := map[layergen.PassName]string{
		layergen.PassLayers:   layersBody,
		layergen.PassDescribe: describeBody,
		layergen.PassSecurity: emptyPassBody,
		layergen.PassReview:   emptyPassBody,
		layergen.PassDiagrams: emptyDiagrams,
	}
	out := make(map[layergen.PassName]layergen.AgentRunner, len(bodies))
	for pass, body := range bodies {
		out[pass] = countingRunner{pass: pass, body: body, gate: gated[pass], calls: e.calls}
	}
	for pass, r := range e.override {
		out[pass] = r
	}
	return out
}

func (e restartEnv) template(gated map[layergen.PassName]chan struct{}) func() (layergen.Options, error) {
	return func() (layergen.Options, error) {
		return layergen.Options{OutDir: e.outDir, Exec: e.exec(gated), DisabledPasses: e.disabled}, nil
	}
}

// open reopens the store file: the restart.
func (e restartEnv) open(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(e.path)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// manager is a fresh run manager (a fresh process) on the given store.
func (e restartEnv) manager(db *store.DB, tmpl func() (layergen.Options, error)) *Manager {
	return NewManager(Deps{
		Store:         db,
		Project:       func(string) (string, bool) { return e.repo, true },
		DefaultOutDir: func(string) string { return e.outDir },
		Template:      tmpl,
	})
}

func (e restartEnv) assertCalls(t *testing.T, layers, describe, security, review, diagrams int) {
	t.Helper()
	want := map[layergen.PassName]int{
		layergen.PassLayers:   layers,
		layergen.PassDescribe: describe,
		layergen.PassSecurity: security,
		layergen.PassReview:   review,
		layergen.PassDiagrams: diagrams,
	}
	for pass, n := range want {
		if got := e.calls.of(pass); got != n {
			t.Fatalf("%s invoked %d times, want %d", pass, got, n)
		}
	}
}

func latestRunOf(t *testing.T, db *store.DB, pid string) store.PipelineRun {
	t.Helper()
	runs, err := db.ListRuns(pid, 1)
	if err != nil || len(runs) == 0 {
		t.Fatalf("list runs: %v (%d rows)", err, len(runs))
	}
	return runs[0]
}

func passOf(t *testing.T, db *store.DB, runRow int64, pass layergen.PassName) store.PassStateRecord {
	t.Helper()
	rows, err := db.ListPassStates(runRow)
	if err != nil {
		t.Fatalf("list pass states: %v", err)
	}
	for _, r := range rows {
		if r.Pass == string(pass) {
			return r
		}
	}
	t.Fatalf("no lifecycle row for %s", pass)
	return store.PassStateRecord{}
}

func waitPassIn(t *testing.T, db *store.DB, runRow int64, pass layergen.PassName, state string) {
	t.Helper()
	waitFor(t, 20*time.Second, string(pass)+" → "+state, func() bool {
		return passOf(t, db, runRow, pass).State == state
	})
}

func waitRunDone(t *testing.T, db *store.DB, pid string) store.PipelineRun {
	t.Helper()
	waitFor(t, 20*time.Second, "run finished", func() bool {
		return latestRunOf(t, db, pid).State != store.RunRunning
	})
	return latestRunOf(t, db, pid)
}

// seedFinishedRun runs one full pipeline and returns its run row; every
// pass has been invoked exactly once.
func seedFinishedRun(t *testing.T, e restartEnv) store.PipelineRun {
	t.Helper()
	db, err := store.Open(e.path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	m := e.manager(db, e.template(nil))
	tmpl, _ := e.template(nil)()
	if _, err := m.Start(context.Background(), StartSpec{ProjectID: e.pid, Harness: tmpl}); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := waitRunDone(t, db, e.pid)
	// Close before returning: the store file is process-locked, so the
	// "restarted" process can only open it once this one has let go.
	db.Close()
	if run.State != store.RunSuccessful {
		t.Fatalf("seed run state = %q, want successful", run.State)
	}
	e.assertCalls(t, 1, 1, 1, 1, 1)
	return run
}

// A named retry after a restart rebuilds the stored run and re-runs only
// that pass; the other passes keep their stored results and no new run row
// is created. The same holds for a second restart and a second retry.
func TestRestartRetryRerunsOnlyTheNamedPass(t *testing.T) {
	e := newRestartEnv(t)
	run := seedFinishedRun(t, e)

	db := e.open(t)
	m := e.manager(db, e.template(nil))
	if err := m.RetryPass(context.Background(), e.pid, layergen.PassDescribe); err != nil {
		t.Fatalf("retry describe after restart: %v", err)
	}
	waitPassIn(t, db, run.ID, layergen.PassDescribe, store.PassStateCompleted)
	e.assertCalls(t, 1, 2, 1, 1, 1)

	if err := m.RetryPass(context.Background(), e.pid, layergen.PassSecurity); err != nil {
		t.Fatalf("retry security: %v", err)
	}
	waitPassIn(t, db, run.ID, layergen.PassSecurity, store.PassStateCompleted)
	e.assertCalls(t, 1, 2, 2, 1, 1)

	if runs, _ := db.ListRuns(e.pid, 0); len(runs) != 1 {
		t.Fatalf("retry created run rows: %d rows, want 1", len(runs))
	}
}

// A stored run whose snapshot state is gone cannot be rebuilt, so the retry
// is refused with ErrNotRehydratable and no pass runs at all.
func TestRetryRefusesWhenStoredRunCannotBeRebuilt(t *testing.T) {
	e := newRestartEnv(t)
	seedFinishedRun(t, e)
	if err := os.Remove(layergen.DefaultStatePath(e.repo)); err != nil {
		t.Fatalf("remove persisted state: %v", err)
	}

	db := e.open(t)
	m := e.manager(db, e.template(nil))
	err := m.RetryPass(context.Background(), e.pid, layergen.PassDescribe)
	if !errors.Is(err, layergen.ErrNotRehydratable) {
		t.Fatalf("retry err = %v, want ErrNotRehydratable", err)
	}
	e.assertCalls(t, 1, 1, 1, 1, 1)
}

// A pass stalled while the server was shutting down is not recorded as an
// ordinary failure: it stays starting, and the next process retries it once
// after its heartbeat goes stale. A second stall of the same pass, after
// another restart, is failed and never retried again.
func TestRestartMidRunRetriesStalledPassOnceThenStops(t *testing.T) {
	e := newRestartEnv(t)
	gate := make(chan struct{})
	defer close(gate)

	gated := map[layergen.PassName]chan struct{}{layergen.PassDescribe: gate}
	db1 := e.open(t)
	m1 := e.manager(db1, e.template(gated))
	tmpl, _ := e.template(gated)()
	if _, err := m1.Start(context.Background(), StartSpec{ProjectID: e.pid, Harness: tmpl}); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := latestRunOf(t, db1, e.pid)
	waitPassIn(t, db1, run.ID, layergen.PassDescribe, store.PassStateStarting)
	waitFor(t, 5*time.Second, "describe invoked", func() bool { return e.calls.of(layergen.PassDescribe) == 1 })
	// The sibling passes finish on their own; wait for them so the shutdown
	// lands only on describe, and every pass has its one invocation.
	for _, pass := range []layergen.PassName{layergen.PassLayers, layergen.PassSecurity, layergen.PassReview, layergen.PassDiagrams} {
		waitPassIn(t, db1, run.ID, pass, store.PassStateCompleted)
	}

	// Shutdown while describe is in flight.
	m1.CancelAllAndWait(10 * time.Second)
	if got := passOf(t, db1, run.ID, layergen.PassDescribe); got.State != store.PassStateStarting {
		t.Fatalf("describe after shutdown = %+v, want still starting (not a failure)", got)
	}
	db1.Close()

	// Restart: the watchdog finds describe stalled and retries it once.
	db2 := e.open(t)
	m2 := e.manager(db2, e.template(nil))
	m2.ReapStalledPasses(time.Now().Add(StallThreshold + time.Second))
	waitPassIn(t, db2, run.ID, layergen.PassDescribe, store.PassStateCompleted)
	e.assertCalls(t, 1, 2, 1, 1, 1)
	m2.CancelAllAndWait(10 * time.Second)
	db2.Close()

	// Second restart, describe stalls again: its one retry is spent.
	db3 := e.open(t)
	m3 := e.manager(db3, e.template(nil))
	stale := time.Now().Add(-time.Minute)
	if err := db3.TransitionPassState(run.ID, string(layergen.PassDescribe), store.PassStateStarting, stale); err != nil {
		t.Fatalf("restage describe: %v", err)
	}
	m3.ReapStalledPasses(time.Now().Add(StallThreshold + time.Second))
	got := passOf(t, db3, run.ID, layergen.PassDescribe)
	if got.State != store.PassStateFailed || got.FailureReason != store.FailureStalled {
		t.Fatalf("second stall = %+v, want failed/stalled", got)
	}
	time.Sleep(100 * time.Millisecond)
	e.assertCalls(t, 1, 2, 1, 1, 1)
}
