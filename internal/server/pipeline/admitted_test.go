package pipeline

import (
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

func TestAdmittedPassReadsAsRunning(t *testing.T) {
	startedAt := time.Now()
	for _, tc := range []struct {
		name    string
		busy    bool
		status  layergen.PassStatus
		overall layergen.PassStatus
	}{
		{"admitted by a live run", true, layergen.PassRunning, layergen.PassRunning},
		{"left over with nothing running", false, layergen.PassPending, layergen.PassIdle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &Service{
				Live:     func(string) *layergen.Pipeline { return layergen.NewPipeline(layergen.Options{}) },
				Template: func() layergen.Options { return layergen.Options{} },
				Busy:     func(string) bool { return tc.busy },
				ListRuns: func(string, int) ([]store.PipelineRun, error) { return []store.PipelineRun{{ID: 1}}, nil },
				PassStates: func(int64) ([]store.PassStateRecord, error) {
					return []store.PassStateRecord{{Pass: string(layergen.PassLayers), State: store.PassStateStarting, StartingAt: &startedAt}}, nil
				},
			}
			snap := svc.Snapshot("p")
			if snap.Overall != tc.overall || snap.Passes[0].Status != tc.status {
				t.Fatalf("overall = %q, layers = %q", snap.Overall, snap.Passes[0].Status)
			}
		})
	}
}
