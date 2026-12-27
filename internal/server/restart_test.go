package server

import (
	"context"
	"encoding/json"
	"github.com/mohammed-io/letsreview/internal/store/storetest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/gitdiff"
	"github.com/mohammed-io/letsreview/internal/store"
)

const restartLayersJSON = `{
	"layers": [{"id": 1, "title": "Harden the value function", "description": "d",
		"files": [{"path": "main.go", "status": "modified", "added": 1, "deleted": 1, "summary": "s"}]}],
	"overview": {"totals": {"files": 1, "added": 1, "removed": 1},
		"summary": {"whatChanged": "w", "whyItMatters": "m", "risk": "Low risk"}}
}`

// A crash mid-run must not cost the generated layers: after a restart the
// overview serves them from the store, and the run that was running is
// recorded as errored (interrupted), not left spinning.
func TestRestartRestoresLayersInOverviewAfterCrashedRun(t *testing.T) {
	repo := makeRepo(t)
	dbPath := filepath.Join(t.TempDir(), "review.db")

	app := newTestServer(t, repo, WithDBPath(dbPath))
	pid := mustProjectID(t, repo)
	branch, err := app.store.db.UpsertBranch(pid, gitdiff.Branch(context.Background(), repo))
	if err != nil {
		t.Fatalf("upsert branch: %v", err)
	}
	runRow, err := app.store.db.CreatePipelineRun(store.PipelineRun{
		RunID: "crashed", ProjectID: pid, BranchID: branch.ID, State: store.RunRunning,
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	if err := app.store.db.SetRunArtifact(runRow, store.ArtifactLayers, []byte(restartLayersJSON)); err != nil {
		t.Fatalf("persist layers: %v", err)
	}
	if err := app.Close(); err != nil {
		t.Fatalf("close (simulated crash): %v", err)
	}

	reopened := newTestServer(t, repo, WithDBPath(dbPath))
	runs, err := reopened.store.db.ListRuns(pid, 0)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs after restart = %d, %v; want 1", len(runs), err)
	}
	if runs[0].State != store.RunErrored || runs[0].ErrorMessage != orphanRunMessage {
		t.Fatalf("interrupted run = state %q message %q, want errored with the restart message",
			runs[0].State, runs[0].ErrorMessage)
	}

	overview := getJSON[map[string]any](t, reopened.Handler(), scope(t, reopened)+"/change-stack/overview")
	raw, err := json.Marshal(overview)
	if err != nil {
		t.Fatalf("encode overview: %v", err)
	}
	if !strings.Contains(string(raw), "Harden the value function") {
		t.Fatalf("overview after restart lost the generated layers: %s", raw)
	}
}

// A pull request snapshot keeps its runs and its branch row across the
// boot repairs (orphan recovery, branch sweep, retention) while its
// workspace (manifest) is present.
func TestRestartKeepsPullSnapshotRunsAndBranch(t *testing.T) {
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(pullManifestPath(workspace)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pullManifestPath(workspace), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(t.TempDir(), "review.db")

	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	pid, _, err := db.UpsertProject(workspace, "pr-42", store.ProjectPinned)
	if err != nil {
		t.Fatalf("upsert project: %v", err)
	}
	branch, err := db.UpsertBranch(pid, "pr-42")
	if err != nil {
		t.Fatalf("upsert branch: %v", err)
	}
	runRow, err := db.CreatePipelineRun(store.PipelineRun{
		RunID: "pr-run", ProjectID: pid, BranchID: branch.ID, State: store.RunRunning,
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	if err := db.SetRunArtifact(runRow, store.ArtifactLayers, []byte(restartLayersJSON)); err != nil {
		t.Fatalf("persist layers: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	recoverOrphanRuns(reopened)
	sweepGoneBranchesAtBoot(reopened)
	pruneRunsAtBoot(reopened)

	runs, err := reopened.ListRuns(pid, 0)
	if err != nil || len(runs) != 1 {
		t.Fatalf("PR snapshot runs after restart = %d, %v; want 1", len(runs), err)
	}
	if runs[0].State != store.RunErrored {
		t.Fatalf("interrupted PR run state = %q, want errored", runs[0].State)
	}
	if branches := storetest.Count(t, reopened, `SELECT COUNT(*) FROM branches WHERE project_id = ?`, pid); branches != 1 {
		t.Fatalf("PR snapshot branch rows = %d; want 1", branches)
	}
	if _, bs, err := reopened.LatestRunArtifact(pid, store.ArtifactLayers); err != nil || string(bs) != restartLayersJSON {
		t.Fatalf("PR snapshot layers after restart: %v (%d bytes)", err, len(bs))
	}
}

// A pass left starting by a process that died is failed as stalled at boot
// once its heartbeat is older than the stall threshold; a fresh one is left
// for the watchdog to judge.
func TestBootRecoversStalledPassesOnlyWhenHeartbeatIsOld(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "review.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	pid, _, err := db.UpsertProject("/repo/boot", "main", store.ProjectActive)
	if err != nil {
		t.Fatalf("upsert project: %v", err)
	}
	branch, err := db.UpsertBranch(pid, "main")
	if err != nil {
		t.Fatalf("upsert branch: %v", err)
	}
	runRow, err := db.CreatePipelineRun(store.PipelineRun{RunID: "boot", ProjectID: pid, BranchID: branch.ID, State: store.RunRunning})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	now := time.Now().UTC()
	if err := db.EnsurePassStates(runRow, []string{"layers", "describe"}, now); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if err := db.TransitionPassState(runRow, "layers", store.PassStateStarting, now.Add(-time.Minute)); err != nil {
		t.Fatalf("layers starting: %v", err)
	}
	if err := db.TransitionPassState(runRow, "describe", store.PassStateStarting, now); err != nil {
		t.Fatalf("describe starting: %v", err)
	}

	// Boot no longer settles stalled passes: the runner's watchdog owns
	// them, so a stale pass gets its one automatic retry instead of being
	// failed here. Boot must leave both rows exactly as they were.
	recoverOrphanRuns(db)

	rows, err := db.ListPassStates(runRow)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	byPass := map[string]store.PassStateRecord{}
	for _, r := range rows {
		byPass[r.Pass] = r
	}
	if got := byPass["layers"]; got.State != store.PassStateStarting {
		t.Fatalf("stale layers = %+v, want left starting for the watchdog", got)
	}
	if got := byPass["describe"]; got.State != store.PassStateStarting {
		t.Fatalf("fresh describe = %q, want still starting", got.State)
	}
}
