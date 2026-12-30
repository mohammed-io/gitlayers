package store

import (
	"sync"
	"testing"
	"time"
)

func TestEnsurePassStatesIsIdempotentAndPreservesExistingRows(t *testing.T) {
	db, run := seedPassRun(t, "layers", "review")
	started := time.Date(2026, 2, 3, 4, 5, 6, 789_000_000, time.UTC)
	if err := db.TransitionPassState(run, "layers", PassStateStarting, started); err != nil {
		t.Fatal(err)
	}
	if err := db.TransitionPassState(run, "layers", PassStateCompleted, started.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	before := stateOf(t, db, run, "layers")
	beforeReview := stateOf(t, db, run, "review")

	later := started.Add(time.Hour)
	if err := db.EnsurePassStates(run, []string{"layers", "review", "security"}, later); err != nil {
		t.Fatalf("ensure again: %v", err)
	}
	after := stateOf(t, db, run, "layers")
	if after.State != PassStateCompleted || after.FailureReason != before.FailureReason ||
		!after.StartingAt.Equal(*before.StartingAt) || !after.CompletedAt.Equal(*before.CompletedAt) ||
		!after.NotStartedAt.Equal(*before.NotStartedAt) {
		t.Fatalf("existing pass reset by EnsurePassStates: %+v -> %+v", before, after)
	}
	review := stateOf(t, db, run, "review")
	if review.State != PassStateNotStarted || review.NotStartedAt == nil || !review.NotStartedAt.Equal(*beforeReview.NotStartedAt) {
		t.Fatalf("existing not_started row changed: %+v -> %+v", beforeReview, review)
	}
	security := stateOf(t, db, run, "security")
	if security.State != PassStateNotStarted || security.NotStartedAt == nil || !security.NotStartedAt.Equal(later) {
		t.Fatalf("new pass row = %+v, want not_started at %v", security, later)
	}
}

func TestListPassStatesUsesInsertionOrder(t *testing.T) {
	db, run := seedPassRun(t, "zeta", "alpha", "mu")
	rows, err := db.ListPassStates(run)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	want := []string{"zeta", "alpha", "mu"}
	if len(rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(rows), len(want))
	}
	for i, pass := range want {
		if rows[i].Pass != pass {
			t.Fatalf("rows[%d].Pass = %q, want %q (insertion order)", i, rows[i].Pass, pass)
		}
	}
}

func TestStalledPassStatesHeartbeatFallbackAndStrictCutoff(t *testing.T) {
	db, run := seedPassRun(t, "layers")
	if _, err := db.Exec(`
		UPDATE pipeline_pass_states
		SET state = 'starting', starting_at = 1000, last_progress_heartbeat_at = NULL
		WHERE run_row_id = ? AND pass = 'layers'`, run); err != nil {
		t.Fatal(err)
	}
	// COALESCE falls back to starting_at (1000); cutoff is strict (<).
	if got, err := db.StalledPassStates(time.UnixMilli(1000)); err != nil || len(got) != 0 {
		t.Fatalf("stalled at exact start = %+v, %v; want none", got, err)
	}
	got, err := db.StalledPassStates(time.UnixMilli(1001))
	if err != nil || len(got) != 1 || got[0].Pass != "layers" {
		t.Fatalf("stalled after start = %+v, %v; want layers", got, err)
	}
	// A missing heartbeat and starting_at (both NULL) falls back to 0.
	if _, err := db.Exec(`
		UPDATE pipeline_pass_states
		SET starting_at = NULL
		WHERE run_row_id = ? AND pass = 'layers'`, run); err != nil {
		t.Fatal(err)
	}
	if got, err := db.StalledPassStates(time.UnixMilli(0)); err != nil || len(got) != 0 {
		t.Fatalf("stalled at 0 = %+v, %v; want none", got, err)
	}
	if got, err := db.StalledPassStates(time.UnixMilli(1)); err != nil || len(got) != 1 {
		t.Fatalf("stalled after 0 = %+v, %v; want layers", got, err)
	}
}

func TestClaimAutoRetryIsAtomicAcrossGoroutines(t *testing.T) {
	db, run := seedPassRun(t, "layers")
	const workers = 8
	var wg sync.WaitGroup
	results := make(chan bool, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := db.ClaimAutoRetry(run, "layers")
			if err != nil {
				t.Errorf("claim: %v", err)
			}
			results <- ok
		}()
	}
	wg.Wait()
	close(results)
	trues := 0
	for ok := range results {
		if ok {
			trues++
		}
	}
	if trues != 1 {
		t.Fatalf("claim winners = %d, want exactly 1", trues)
	}
}
