package store

import (
	"errors"
	"testing"
	"time"
)

// seedPassRun opens a memory store with one project, one branch and one run
// row carrying the given passes in not_started state.
func seedPassRun(t *testing.T, passes ...string) (*DB, int64) {
	t.Helper()
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	pid, _, err := db.UpsertProject("/repo/seed", "main", ProjectActive)
	if err != nil {
		t.Fatalf("upsert project: %v", err)
	}
	branch, err := db.UpsertBranch(pid, "main")
	if err != nil {
		t.Fatalf("upsert branch: %v", err)
	}
	runRow, err := db.CreatePipelineRun(PipelineRun{RunID: "run-pass", ProjectID: pid, BranchID: branch.ID})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	if err := db.EnsurePassStates(runRow, passes, time.Now()); err != nil {
		t.Fatalf("ensure pass states: %v", err)
	}
	return db, runRow
}

func stateOf(t *testing.T, db *DB, runRow int64, pass string) PassStateRecord {
	t.Helper()
	rows, err := db.ListPassStates(runRow)
	if err != nil {
		t.Fatalf("list pass states: %v", err)
	}
	for _, r := range rows {
		if r.Pass == pass {
			return r
		}
	}
	t.Fatalf("no pass state for %s", pass)
	return PassStateRecord{}
}

func TestValidPassStateTransition(t *testing.T) {
	cases := []struct {
		name     string
		from, to string
		want     bool
	}{
		{"not started to starting", PassStateNotStarted, PassStateStarting, true},
		{"starting to completed", PassStateStarting, PassStateCompleted, true},
		{"starting to failed", PassStateStarting, PassStateFailed, true},
		{"failed retries", PassStateFailed, PassStateStarting, true},
		{"completed retries", PassStateCompleted, PassStateStarting, true},
		{"not started cannot complete", PassStateNotStarted, PassStateCompleted, false},
		{"not started cannot fail", PassStateNotStarted, PassStateFailed, false},
		{"starting is not re-entered", PassStateStarting, PassStateStarting, false},
		{"completed cannot fail", PassStateCompleted, PassStateFailed, false},
		{"failed cannot complete", PassStateFailed, PassStateCompleted, false},
		{"nothing leaves not started back", PassStateCompleted, PassStateNotStarted, false},
		{"unknown source", "bogus", PassStateStarting, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidPassStateTransition(tc.from, tc.to); got != tc.want {
				t.Fatalf("ValidPassStateTransition(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.want)
			}
		})
	}
}

func TestPassStateLifecycleStampsEachEntry(t *testing.T) {
	db, run := seedPassRun(t, "layers")
	start := time.Date(2026, 1, 2, 3, 4, 5, 600_000_000, time.UTC)

	if err := db.TransitionPassState(run, "layers", PassStateStarting, start); err != nil {
		t.Fatalf("starting: %v", err)
	}
	got := stateOf(t, db, run, "layers")
	if got.State != PassStateStarting || got.StartingAt == nil || !got.StartingAt.Equal(start) {
		t.Fatalf("starting row = %+v, want starting_at %v", got, start)
	}
	if got.NotStartedAt == nil {
		t.Fatal("not_started_at lost on the way to starting")
	}
	if got.LastProgressHeartbeatAt == nil || !got.LastProgressHeartbeatAt.Equal(start) {
		t.Fatalf("entering starting must seed the heartbeat, got %v", got.LastProgressHeartbeatAt)
	}

	done := start.Add(time.Second)
	if err := db.TransitionPassState(run, "layers", PassStateCompleted, done); err != nil {
		t.Fatalf("completed: %v", err)
	}
	got = stateOf(t, db, run, "layers")
	if got.CompletedAt == nil || !got.CompletedAt.Equal(done) || got.State != PassStateCompleted {
		t.Fatalf("completed row = %+v", got)
	}
}

func TestPassStateFailureCarriesReasonAndRetryClearsIt(t *testing.T) {
	db, run := seedPassRun(t, "security")
	at := time.Now()
	mustTransition(t, db, run, "security", PassStateStarting, at)
	if err := db.TransitionPassState(run, "security", PassStateFailed, at,
		WithPassFailure(FailureCancelled, "stopped by user")); err != nil {
		t.Fatalf("fail: %v", err)
	}
	got := stateOf(t, db, run, "security")
	if got.State != PassStateFailed || got.FailureReason != FailureCancelled ||
		got.ErrorMessage != "stopped by user" || got.FailedAt == nil {
		t.Fatalf("failed row = %+v", got)
	}

	mustTransition(t, db, run, "security", PassStateStarting, at.Add(time.Second))
	got = stateOf(t, db, run, "security")
	if got.FailureReason != FailureNone || got.ErrorMessage != "" {
		t.Fatalf("retry must clear the previous failure, got reason=%q message=%q",
			got.FailureReason, got.ErrorMessage)
	}
}

func TestPassStateFailureDefaultsToErrorReason(t *testing.T) {
	db, run := seedPassRun(t, "review")
	mustTransition(t, db, run, "review", PassStateStarting, time.Now())
	if err := db.TransitionPassState(run, "review", PassStateFailed, time.Now()); err != nil {
		t.Fatalf("fail: %v", err)
	}
	if got := stateOf(t, db, run, "review"); got.FailureReason != FailureError {
		t.Fatalf("failure reason = %q, want %q", got.FailureReason, FailureError)
	}
}

func TestPassStateRejectsInvalidTransitionsAndLeavesRowAlone(t *testing.T) {
	db, run := seedPassRun(t, "describe")
	now := time.Now()

	err := db.TransitionPassState(run, "describe", PassStateCompleted, now)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("not_started → completed: err = %v, want ErrInvalidTransition", err)
	}
	if got := stateOf(t, db, run, "describe"); got.State != PassStateNotStarted {
		t.Fatalf("rejected transition changed state to %q", got.State)
	}

	mustTransition(t, db, run, "describe", PassStateStarting, now)
	mustTransition(t, db, run, "describe", PassStateCompleted, now)
	err = db.TransitionPassState(run, "describe", PassStateFailed, now)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("completed → failed: err = %v, want ErrInvalidTransition", err)
	}
	if got := stateOf(t, db, run, "describe"); got.State != PassStateCompleted {
		t.Fatalf("rejected transition changed state to %q", got.State)
	}

	if err := db.TransitionPassState(run, "describe", "bogus", now); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("unknown target: err = %v, want ErrInvalidTransition", err)
	}
	if err := db.TransitionPassState(run, "nope", PassStateStarting, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown pass: err = %v, want ErrNotFound", err)
	}
}

func TestPassStateDBRejectsUnknownStateValue(t *testing.T) {
	db, run := seedPassRun(t, "layers")
	if _, err := db.Exec(`UPDATE pipeline_pass_states SET state = 'running' WHERE run_row_id = ?`, run); err == nil {
		t.Fatal("the schema must reject states outside the state machine")
	}
}

func TestHeartbeatOnlyWhileStarting(t *testing.T) {
	db, run := seedPassRun(t, "layers")
	// Stored at millisecond precision; truncate so the round-trip compares equal.
	at := time.Now().Add(-time.Minute).Truncate(time.Millisecond)

	if err := db.TouchPassHeartbeat(run, "layers", at); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("heartbeat while not_started: err = %v, want ErrInvalidTransition", err)
	}
	mustTransition(t, db, run, "layers", PassStateStarting, time.Now())
	if err := db.TouchPassHeartbeat(run, "layers", at); err != nil {
		t.Fatalf("heartbeat while starting: %v", err)
	}
	if got := stateOf(t, db, run, "layers"); got.LastProgressHeartbeatAt == nil || !got.LastProgressHeartbeatAt.Equal(at) {
		t.Fatalf("heartbeat = %v, want %v", got.LastProgressHeartbeatAt, at)
	}
	mustTransition(t, db, run, "layers", PassStateCompleted, time.Now())
	if err := db.TouchPassHeartbeat(run, "layers", time.Now()); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("heartbeat after completion: err = %v, want ErrInvalidTransition", err)
	}
}

func TestStalledPassStatesUsesHeartbeatCutoff(t *testing.T) {
	db, run := seedPassRun(t, "layers", "describe")
	now := time.Now()
	mustTransition(t, db, run, "layers", PassStateStarting, now.Add(-time.Minute))
	mustTransition(t, db, run, "describe", PassStateStarting, now)

	stalled, err := db.StalledPassStates(now.Add(-15 * time.Second))
	if err != nil {
		t.Fatalf("stalled: %v", err)
	}
	if len(stalled) != 1 || stalled[0].Pass != "layers" {
		t.Fatalf("stalled = %+v, want only layers", stalled)
	}
}

func TestClaimAutoRetryOncePerPass(t *testing.T) {
	db, run := seedPassRun(t, "layers", "security")
	claims := []struct {
		pass string
		want bool
	}{
		{"layers", true},   // the layers pass's automatic retry
		{"layers", false},  // the same pass again: its budget is spent
		{"security", true}, // a different pass of the same run has its own
		{"security", false},
	}
	for i, c := range claims {
		got, err := db.ClaimAutoRetry(run, c.pass)
		if err != nil {
			t.Fatalf("claim %d: %v", i, err)
		}
		if got != c.want {
			t.Fatalf("claim %d (%s) = %v, want %v", i, c.pass, got, c.want)
		}
	}
	if got, err := db.ClaimAutoRetry(run+99, "layers"); err != nil || got {
		t.Fatalf("claim on a missing run = %v, %v; want false, nil", got, err)
	}
}

func mustTransition(t *testing.T, db *DB, run int64, pass, to string, at time.Time) {
	t.Helper()
	if err := db.TransitionPassState(run, pass, to, at); err != nil {
		t.Fatalf("transition %s → %s: %v", pass, to, err)
	}
}
