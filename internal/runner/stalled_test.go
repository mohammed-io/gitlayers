package runner

import (
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/store"
)

// A pass is stalled only while starting with no heartbeat inside the stall
// threshold, judged from its persisted lifecycle alone.
func TestPassStalledJudgesOnlyStartingPassesByHeartbeat(t *testing.T) {
	now := time.Now().UTC()
	at := func(d time.Duration) *time.Time { v := now.Add(d); return &v }
	cases := []struct {
		name string
		rec  store.PassStateRecord
		want bool
	}{
		{"fresh heartbeat", store.PassStateRecord{State: store.PassStateStarting, StartingAt: at(-time.Minute), LastProgressHeartbeatAt: at(-time.Second)}, false},
		{"old heartbeat", store.PassStateRecord{State: store.PassStateStarting, StartingAt: at(-time.Minute), LastProgressHeartbeatAt: at(-time.Minute)}, true},
		{"never beat, started long ago", store.PassStateRecord{State: store.PassStateStarting, StartingAt: at(-time.Minute)}, true},
		{"completed is never stalled", store.PassStateRecord{State: store.PassStateCompleted, LastProgressHeartbeatAt: at(-time.Hour)}, false},
		{"failed is never stalled", store.PassStateRecord{State: store.PassStateFailed}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := PassStalled(c.rec, now); got != c.want {
				t.Fatalf("PassStalled = %v, want %v", got, c.want)
			}
		})
	}
}
