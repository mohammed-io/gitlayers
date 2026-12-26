package pipeline

import (
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// A run row that is running, with layers starting and the rest untouched,
// reports each pass's lifecycle: the persisted state and its timestamps for
// the pass that has a row, and a state derived from status for the rest.
func TestSnapshotCarriesPersistedPassLifecycle(t *testing.T) {
	svc := fakeService()
	svc.ListRuns = func(string, int) ([]store.PipelineRun, error) {
		return []store.PipelineRun{{ID: 7, RunID: "run-7", State: store.RunRunning}}, nil
	}
	started := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	heartbeat := started.Add(4 * time.Second)
	svc.PassStates = func(runRowID int64) ([]store.PassStateRecord, error) {
		if runRowID != 7 {
			t.Fatalf("pass states read for run %d, want 7", runRowID)
		}
		return []store.PassStateRecord{{
			RunRowID:                7,
			Pass:                    string(layergen.PassLayers),
			State:                   store.PassStateStarting,
			StartingAt:              &started,
			LastProgressHeartbeatAt: &heartbeat,
		}}, nil
	}

	snap := svc.Snapshot("p")
	layers := passNamed(t, snap, layergen.PassLayers)
	if layers.State != store.PassStateStarting {
		t.Fatalf("layers state = %q, want starting", layers.State)
	}
	if layers.StartingAt == nil || !layers.StartingAt.Equal(started) {
		t.Fatalf("layers startingAt = %v, want %v", layers.StartingAt, started)
	}
	if layers.LastProgressHeartbeatAt == nil || !layers.LastProgressHeartbeatAt.Equal(heartbeat) {
		t.Fatalf("layers lastProgressHeartbeatAt = %v, want %v", layers.LastProgressHeartbeatAt, heartbeat)
	}
	if layers.Status != layergen.PassPending && layers.Status != layergen.PassRunning {
		t.Fatalf("status must stay the layergen status, got %q", layers.Status)
	}

	describe := passNamed(t, snap, layergen.PassDescribe)
	if describe.State != store.PassStateNotStarted {
		t.Fatalf("describe without a row = %q, want state derived from pending (not_started)", describe.State)
	}
	if describe.LastProgressHeartbeatAt != nil {
		t.Fatal("a pass without a row carries no heartbeat")
	}
}

func TestStateForStatusMapsEveryStatus(t *testing.T) {
	cases := map[layergen.PassStatus]string{
		layergen.PassIdle:    store.PassStateNotStarted,
		layergen.PassPending: store.PassStateNotStarted,
		layergen.PassRunning: store.PassStateStarting,
		layergen.PassDone:    store.PassStateCompleted,
		layergen.PassFailed:  store.PassStateFailed,
	}
	for status, want := range cases {
		if got := StateForStatus(status); got != want {
			t.Errorf("StateForStatus(%q) = %q, want %q", status, got, want)
		}
	}
}

func passNamed(t *testing.T, snap layergen.PipelineStatus, name layergen.PassName) layergen.PassState {
	t.Helper()
	for _, p := range snap.Passes {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("snapshot has no %s pass", name)
	return layergen.PassState{}
}
