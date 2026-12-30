package store

import (
	"errors"
	"testing"
	"time"
)

func TestCreateRunDefaultCreatedAtAndHeadCommit(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/run-extra", "main")
	id, err := db.CreatePipelineRun(PipelineRun{
		RunID:      "extra-run",
		ProjectID:  pid,
		BranchID:   bid,
		HeadCommit: "deadbeef",
		StartedAt:  nil,
	})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	got, err := db.GetPipelineRun(id)
	if err != nil {
		t.Fatalf("GetPipelineRun: %v", err)
	}
	if got.HeadCommit != "deadbeef" {
		t.Fatalf("head_commit = %q, want deadbeef", got.HeadCommit)
	}
	if got.StartedAt != nil {
		t.Fatalf("started_at = %v, want nil", got.StartedAt)
	}
	now := time.Now().UTC()
	if got.CreatedAt.IsZero() || got.CreatedAt.Location() != time.UTC ||
		got.CreatedAt.Unix() < now.Add(-time.Minute).Unix() || got.CreatedAt.Unix() > now.Add(time.Minute).Unix() {
		t.Fatalf("default created_at = %v, want now UTC", got.CreatedAt)
	}
	if got.CreatedAt.Nanosecond() != 0 {
		t.Fatalf("created_at has subsecond precision: %v", got.CreatedAt)
	}
	if _, err := db.GetPipelineRun(id + 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetPipelineRun missing = %v, want ErrNotFound", err)
	}
}

func TestRunStateReadyPreservesMessageAndTimestamps(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/run-ready", "main")
	id := seedRun(t, db, pid, bid, "ready-run", base)
	if _, err := db.Exec(`UPDATE pipeline_runs SET error_message = 'kept', pid = 55 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdatePipelineRunState(id, RunReady); err != nil {
		t.Fatalf("running -> ready: %v", err)
	}
	got, err := db.GetPipelineRun(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != RunReady || got.PID != 0 {
		t.Fatalf("ready run = state %q pid %d, want ready/0", got.State, got.PID)
	}
	if got.ErrorMessage != "kept" {
		t.Fatalf("error_message = %q, want preserved 'kept'", got.ErrorMessage)
	}
	if got.SuccessAt != nil || got.ErroredAt != nil {
		t.Fatalf("ready run stamped terminal times: %v/%v", got.SuccessAt, got.ErroredAt)
	}
	// Transitioning to errored with an empty message also keeps a prior message.
	if _, err := db.Exec(`UPDATE pipeline_runs SET error_message = 'prior' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	// ready is terminal, so seed another running row for the empty-message check.
	id2 := seedRun(t, db, pid, bid, "errored-empty", base)
	if _, err := db.Exec(`UPDATE pipeline_runs SET error_message = 'prior' WHERE id = ?`, id2); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdatePipelineRunState(id2, RunErrored); err != nil {
		t.Fatalf("running -> errored: %v", err)
	}
	got2, err := db.GetPipelineRun(id2)
	if err != nil {
		t.Fatal(err)
	}
	if got2.ErrorMessage != "prior" {
		t.Fatalf("empty errored message overwrote prior: %q", got2.ErrorMessage)
	}
}

func TestRunOutputAndPassesMissingRows(t *testing.T) {
	db := openAt(t, ":memory:")
	if err := db.AppendPipelineOutput(404, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("AppendPipelineOutput missing = %v, want ErrNotFound", err)
	}
	if err := db.SetRawOutput(404, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetRawOutput missing = %v, want ErrNotFound", err)
	}
	if err := db.SetPipelinePasses(404, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetPipelinePasses missing = %v, want ErrNotFound", err)
	}

	pid, bid := seedProjectBranch(t, db, "/repos/run-raw", "main")
	id := seedRun(t, db, pid, bid, "raw-run-extra", base)
	if err := db.SetRawOutput(id, "final form"); err != nil {
		t.Fatalf("SetRawOutput: %v", err)
	}
	raw, err := db.GetRawOutput(id)
	if err != nil || raw != "final form" {
		t.Fatalf("GetRawOutput = %q, %v; want final form", raw, err)
	}
	if err := db.SetRawOutput(id, "second form"); err != nil {
		t.Fatalf("SetRawOutput replace: %v", err)
	}
	raw, _ = db.GetRawOutput(id)
	if raw != "second form" {
		t.Fatalf("GetRawOutput after replace = %q", raw)
	}
}

func TestListRunsNonPositiveLimitUnlimited(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/run-limit", "main")
	for i, runID := range []string{"l-a", "l-b", "l-c"} {
		seedRun(t, db, pid, bid, runID, base.Add(time.Duration(i)*time.Second))
	}
	for _, limit := range []int{0, -1, -50} {
		rows, err := db.ListRuns(pid, limit)
		if err != nil || len(rows) != 3 {
			t.Fatalf("ListRuns(limit=%d) = %d rows, %v; want 3", limit, len(rows), err)
		}
	}
	empty, err := db.ListRuns("no-project", 0)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("ListRuns(empty) = %#v, %v; want empty non-nil slice", empty, err)
	}
}
