package runner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// failRunner fails its pass every time it runs, like a crashed agent.
type failRunner struct{}

func (failRunner) Run(context.Context, string) (string, error) {
	return "", errors.New("agent exploded")
}

// lifecycleOf reads one pass's persisted lifecycle for the run row.
func lifecycleOf(t *testing.T, h *harness, runRow int64, pass layergen.PassName) store.PassStateRecord {
	t.Helper()
	rows, err := h.db.ListPassStates(runRow)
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

func waitForState(t *testing.T, h *harness, runRow int64, pass layergen.PassName, state string) store.PassStateRecord {
	t.Helper()
	var got store.PassStateRecord
	waitFor(t, 20*time.Second, string(pass)+" → "+state, func() bool {
		got = lifecycleOf(t, h, runRow, pass)
		return got.State == state
	})
	return got
}

func waitRunFinished(t *testing.T, h *harness) store.PipelineRun {
	t.Helper()
	waitFor(t, 20*time.Second, "run finished", func() bool {
		return h.latestRun(t).State != store.RunRunning
	})
	return h.latestRun(t)
}

func TestPassLifecycleCompletesEveryPassOfARun(t *testing.T) {
	h := newHarness(t)
	if _, err := h.start(t, nil); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := waitRunFinished(t, h)
	if run.State != store.RunSuccessful {
		t.Fatalf("run state = %q, want successful", run.State)
	}

	rows, err := h.db.ListPassStates(run.ID)
	if err != nil {
		t.Fatalf("list pass states: %v", err)
	}
	if len(rows) != 6 {
		t.Fatalf("pass rows = %d, want one per pass (6)", len(rows))
	}
	for _, r := range rows {
		if r.State != store.PassStateCompleted || r.CompletedAt == nil || r.NotStartedAt == nil {
			t.Errorf("pass %s = %+v, want completed with its timestamps", r.Pass, r)
		}
	}
}

func TestStartingPassHeartbeatsThenCompletes(t *testing.T) {
	h := newHarness(t)
	gate := newGated(layersBody)
	exec := instantExec()
	exec[layergen.PassLayers] = gate
	if _, err := h.start(t, exec); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := h.latestRun(t)
	first := waitForState(t, h, run.ID, layergen.PassLayers, store.PassStateStarting)
	if first.LastProgressHeartbeatAt == nil {
		t.Fatal("a starting pass must carry a heartbeat")
	}

	waitFor(t, 10*time.Second, "heartbeat advances while starting", func() bool {
		hb := lifecycleOf(t, h, run.ID, layergen.PassLayers).LastProgressHeartbeatAt
		return hb != nil && hb.After(*first.LastProgressHeartbeatAt)
	})

	close(gate.gate)
	done := waitForState(t, h, run.ID, layergen.PassLayers, store.PassStateCompleted)
	if done.CompletedAt == nil {
		t.Fatal("completed pass must record completed_at")
	}
	waitForEvent(t, h, "rundone")
}

func waitForEvent(t *testing.T, h *harness, ev string) {
	t.Helper()
	waitFor(t, 20*time.Second, "event "+ev, func() bool {
		for _, got := range h.events() {
			if got == ev {
				return true
			}
		}
		return false
	})
}

// A lone retry reserves its target before the request returns, so the
// caller already sees the pass starting.
func TestRetryPassReservesTargetBeforeReturning(t *testing.T) {
	h := newHarness(t)
	exec := instantExec()
	if _, err := h.start(t, exec); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := waitRunFinished(t, h)
	if got := lifecycleOf(t, h, run.ID, layergen.PassSecurity); got.State != store.PassStateCompleted {
		t.Fatalf("security before retry = %q, want completed", got.State)
	}

	gate := newGated(emptyPassBody)
	exec[layergen.PassSecurity] = gate
	if err := h.m.RetryPass(context.Background(), h.pid, layergen.PassSecurity); err != nil {
		t.Fatalf("retry: %v", err)
	}
	got := lifecycleOf(t, h, run.ID, layergen.PassSecurity)
	if got.State != store.PassStateStarting || got.StartingAt == nil {
		t.Fatalf("security right after the retry returned = %+v, want starting", got)
	}

	close(gate.gate)
	waitForState(t, h, run.ID, layergen.PassSecurity, store.PassStateCompleted)
	waitForEvent(t, h, "retrydone")
}

// A fresh Generate reserves its first pass before the start returns, so the
// caller already sees layers starting; the run then proceeds as usual.
func TestFirstGenerateReservesLayersBeforeReturning(t *testing.T) {
	h := newHarness(t)
	gate := newGated(layersBody)
	exec := instantExec()
	exec[layergen.PassLayers] = gate
	res, err := h.start(t, exec)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	run := h.latestRun(t)
	if got := lifecycleOf(t, h, run.ID, layergen.PassLayers); got.State != store.PassStateStarting {
		t.Fatalf("layers right after start returned = %q, want starting (pipe %v)", got.State, res.Pipe != nil)
	}

	close(gate.gate)
	waitForState(t, h, run.ID, layergen.PassLayers, store.PassStateCompleted)
	waitRunFinished(t, h)
	waitForEvent(t, h, "rundone")
}

func TestFailedPassRecordsErrorAndRetryReentersStarting(t *testing.T) {
	h := newHarness(t)
	exec := instantExec()
	exec[layergen.PassSecurity] = failRunner{}
	if _, err := h.start(t, exec); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := waitRunFinished(t, h)

	failed := waitForState(t, h, run.ID, layergen.PassSecurity, store.PassStateFailed)
	if failed.FailureReason != store.FailureError || failed.ErrorMessage == "" {
		t.Fatalf("failed security = %+v, want error reason with a message", failed)
	}

	exec[layergen.PassSecurity] = fakeRunner{emptyPassBody}
	if err := h.m.RetryPass(context.Background(), h.pid, layergen.PassSecurity); err != nil {
		t.Fatalf("retry: %v", err)
	}
	retrying := lifecycleOf(t, h, run.ID, layergen.PassSecurity)
	if retrying.State != store.PassStateStarting || retrying.FailureReason != store.FailureNone {
		t.Fatalf("security after retry = %+v, want starting with the failure cleared", retrying)
	}
	waitForState(t, h, run.ID, layergen.PassSecurity, store.PassStateCompleted)
	waitForEvent(t, h, "retrydone")
}

func TestUserCancelledPassIsRecordedAsCancelled(t *testing.T) {
	h := newHarness(t)
	exec := instantExec()
	exec[layergen.PassLayers] = newGated(layersBody)
	if _, err := h.start(t, exec); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := h.latestRun(t)
	waitForState(t, h, run.ID, layergen.PassLayers, store.PassStateStarting)

	if n := h.m.CancelProject(h.pid); n == 0 {
		t.Fatal("expected a live run to cancel")
	}
	failed := waitForState(t, h, run.ID, layergen.PassLayers, store.PassStateFailed)
	if failed.FailureReason != store.FailureCancelled {
		t.Fatalf("cancelled layers reason = %q, want %q", failed.FailureReason, store.FailureCancelled)
	}
}

// A pass the user stopped is never retried automatically: the stall is
// recorded but the run keeps its one automatic retry unspent.
func TestStalledPassAfterUserCancelIsNotAutoRetried(t *testing.T) {
	h := newHarness(t)
	exec := instantExec()
	exec[layergen.PassLayers] = newGated(layersBody)
	if _, err := h.start(t, exec); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := h.latestRun(t)
	waitForState(t, h, run.ID, layergen.PassLayers, store.PassStateStarting)
	h.m.CancelProject(h.pid)
	waitForState(t, h, run.ID, layergen.PassLayers, store.PassStateFailed)

	if _, err := h.m.admitPass(run.ID, layergen.PassLayers); err != nil {
		t.Fatalf("admit: %v", err)
	}
	h.m.ReapStalledPasses(time.Now().Add(StallThreshold + time.Second))

	got := lifecycleOf(t, h, run.ID, layergen.PassLayers)
	if got.State != store.PassStateFailed || got.FailureReason != store.FailureStalled {
		t.Fatalf("stalled layers = %+v, want failed/stalled", got)
	}
	if claimed, _ := h.db.ClaimAutoRetry(run.ID, string(layergen.PassSecurity)); !claimed {
		t.Fatal("a cancelled run must not spend its automatic retry")
	}
}

// With no live pipeline (the owning process is gone) a stalled pass is failed
// and nothing is retried.
func TestReaperFailsOrphanedPassWithoutRetry(t *testing.T) {
	h := newHarness(t)
	branch, err := h.db.UpsertBranch(h.pid, "main")
	if err != nil {
		t.Fatalf("branch: %v", err)
	}
	runRow, err := h.db.CreatePipelineRun(store.PipelineRun{RunID: "orphan", ProjectID: h.pid, BranchID: branch.ID})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	if err := h.db.EnsurePassStates(runRow, []string{string(layergen.PassLayers)}, time.Now()); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if err := h.db.TransitionPassState(runRow, string(layergen.PassLayers), store.PassStateStarting,
		time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("starting: %v", err)
	}

	h.m.ReapStalledPasses(time.Now())

	got := lifecycleOf(t, h, runRow, layergen.PassLayers)
	if got.State != store.PassStateFailed || got.FailureReason != store.FailureStalled || got.ErrorMessage == "" {
		t.Fatalf("orphaned layers = %+v, want failed/stalled with a message", got)
	}
	if claimed, _ := h.db.ClaimAutoRetry(runRow, string(layergen.PassLayers)); !claimed {
		t.Fatal("an orphaned run has no live pipeline and must not spend its retry")
	}
}

// A live pass whose heartbeat goes silent is failed and retried once. A
// second stall on the same run is failed and left alone.
func TestStalledLivePassIsAutoRetriedOnce(t *testing.T) {
	h := newHarness(t)
	if _, err := h.start(t, nil); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := waitRunFinished(t, h)

	stall := func() {
		t.Helper()
		if _, err := h.m.admitPass(run.ID, layergen.PassSecurity); err != nil {
			t.Fatalf("admit security: %v", err)
		}
		h.m.ReapStalledPasses(time.Now().Add(StallThreshold + time.Second))
	}

	stall()
	waitForState(t, h, run.ID, layergen.PassSecurity, store.PassStateCompleted)
	waitForEvent(t, h, "retrydone")
	if claimed, _ := h.db.ClaimAutoRetry(run.ID, string(layergen.PassSecurity)); claimed {
		t.Fatal("the first stall must have spent the run's automatic retry")
	}

	// Second stall: the retry budget is spent, so the pass stays failed.
	if _, err := h.m.admitPass(run.ID, layergen.PassSecurity); err != nil {
		t.Fatalf("admit security again: %v", err)
	}
	h.m.ReapStalledPasses(time.Now().Add(StallThreshold + time.Second))
	time.Sleep(100 * time.Millisecond)

	got := lifecycleOf(t, h, run.ID, layergen.PassSecurity)
	if got.State != store.PassStateFailed || got.FailureReason != store.FailureStalled {
		t.Fatalf("second stall = %+v, want failed/stalled with no further retry", got)
	}
}
