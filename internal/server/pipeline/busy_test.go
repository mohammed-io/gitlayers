package pipeline

import (
	"testing"

	"github.com/mohammed-io/letsreview/internal/layergen"
)

func TestRunBeingSetUpIsPendingNotIdle(t *testing.T) {
	busy := true
	svc := &Service{
		Live:     func(string) *layergen.Pipeline { return layergen.NewPipeline(layergen.Options{}) },
		Template: func() layergen.Options { return layergen.Options{} },
		Busy:     func(string) bool { return busy },
		ListRuns: nil,
	}
	if got := svc.Snapshot("p").Overall; got != layergen.PassPending {
		t.Fatalf("while a run is set up: overall = %q, want pending", got)
	}
	busy = false
	if got := svc.Snapshot("p").Overall; got != layergen.PassIdle {
		t.Fatalf("with nothing running: overall = %q, want idle", got)
	}
}
