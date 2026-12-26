package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/mohammed-io/letsreview/internal/layergen"
)

// startAuto runs an automatic start with fake passes, as a review open or
// join does.
func (h *harness) startAuto(t *testing.T) (StartResult, error) {
	t.Helper()
	return h.m.Start(context.Background(), StartSpec{
		ProjectID: h.pid,
		Auto:      true,
		Harness: layergen.Options{
			OutDir: t.TempDir(),
			Exec:   instantExec(),
		},
	})
}

func runCount(t *testing.T, h *harness) int {
	t.Helper()
	runs, err := h.db.ListRuns(h.pid, 0)
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	return len(runs)
}

// A branch with no run at all gets one automatic generation. Once that run
// exists, reopening never spends again, and a diff that changed afterwards
// leaves the stale run in place: only an explicit start generates again.
func TestAutoStartOnlyForBranchWithNoRuns(t *testing.T) {
	h := newHarness(t)

	res, err := h.startAuto(t)
	if err != nil || res.Skipped {
		t.Fatalf("first auto start = %+v, %v; want a started run", res, err)
	}
	waitRunFinished(t, h)
	if n := runCount(t, h); n != 1 {
		t.Fatalf("runs after first auto start = %d, want 1", n)
	}

	// Reopening the same diff: the branch has a run, so nothing starts.
	res, err = h.startAuto(t)
	if err != nil || !res.Skipped {
		t.Fatalf("reopen = %+v, %v; want skipped", res, err)
	}

	// The diff changes: the stale run stands, no automatic regeneration.
	if err := os.WriteFile(filepath.Join(h.repo, "main.go"),
		[]byte("package main\n\nfunc value() int { return 3 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = h.startAuto(t)
	if err != nil || !res.Skipped {
		t.Fatalf("auto start after the diff changed = %+v, %v; want skipped", res, err)
	}
	if n := runCount(t, h); n != 1 {
		t.Fatalf("runs after the diff changed = %d, want still 1 (stale run kept)", n)
	}

	// The user regenerates explicitly: that is the path that runs again.
	if _, err := h.start(t, nil); err != nil {
		t.Fatalf("explicit start: %v", err)
	}
	waitRunFinished(t, h)
	if n := runCount(t, h); n != 2 {
		t.Fatalf("runs after explicit regenerate = %d, want 2", n)
	}
}

// An empty review scope starts nothing and, for an automatic start, records
// no ready row either.
func TestAutoStartEmptyScopeRecordsNothing(t *testing.T) {
	h := newHarness(t)
	runGit(t, h.repo, "checkout", "--", "main.go")

	res, err := h.startAuto(t)
	if err == nil || !res.Skipped {
		t.Fatalf("auto start on an empty scope = %+v, %v; want skipped with ErrEmptyDiff", res, err)
	}
	if n := runCount(t, h); n != 0 {
		t.Fatalf("runs after an empty automatic start = %d, want 0", n)
	}
}
