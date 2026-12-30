package server

import (
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/store"
	"github.com/mohammed-io/letsreview/internal/store/storetest"
)

// The reaper runs its scheduled sweep only after the first sweep interval,
// keeps the interval configurable for tests, and Close stops and waits for it.
func TestReaperRunsScheduledSweepAfterIntervalAndStopsOnClose(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	app.sweepInterval = 150 * time.Millisecond

	now := time.Now().UTC()
	staleID, _, err := app.store.db.UpsertProject("/tmp/letsreview-reaper-test", "main", store.ProjectActive)
	if err != nil {
		t.Fatalf("seed stale project: %v", err)
	}
	if err := storetest.ExecErr(app.store.db, `UPDATE projects SET last_ping = ? WHERE id = ?`, now.Add(-time.Hour).Unix(), staleID); err != nil {
		t.Fatalf("backdate last_ping: %v", err)
	}

	app.startReaper()
	time.Sleep(50 * time.Millisecond)
	row, err := app.store.db.GetProject(staleID)
	if err != nil {
		t.Fatalf("get project before interval: %v", err)
	}
	if row.State != store.ProjectActive {
		t.Fatalf("sweep ran before the first interval: state = %q", row.State)
	}

	waitFor(t, 5*time.Second, "scheduled reaper sweep", func() bool {
		row, err := app.store.db.GetProject(staleID)
		return err == nil && row.State == store.ProjectStale
	})

	done := make(chan error, 1)
	go func() { done <- app.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not stop the reaper")
	}
}
