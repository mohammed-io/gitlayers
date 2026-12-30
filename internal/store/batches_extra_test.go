package store

import "testing"

func TestBatchesScopedPerRunAndEmptyListNonNil(t *testing.T) {
	db, run1 := seedPassRun(t, "security")
	pid, err := ProjectID("/repo/seed", "main")
	if err != nil {
		t.Fatal(err)
	}
	branch, err := db.GetBranch(pid, "main")
	if err != nil {
		t.Fatal(err)
	}
	run2, err := db.CreatePipelineRun(PipelineRun{
		RunID: "batch-run-2", ProjectID: pid, BranchID: branch.ID,
	})
	if err != nil {
		t.Fatalf("second run: %v", err)
	}

	empty, err := db.ListBatches(run1, "security")
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty batches = %#v, %v; want empty non-nil", empty, err)
	}
	if err := db.SaveBatch(run1, "security", BatchRow{Key: "k", Status: BatchDone, Result: "one"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveBatch(run2, "security", BatchRow{Key: "k", Status: BatchFailed, Error: "two"}); err != nil {
		t.Fatal(err)
	}
	first, _ := db.ListBatches(run1, "security")
	second, _ := db.ListBatches(run2, "security")
	if len(first) != 1 || first[0].Status != BatchDone || first[0].Result != "one" {
		t.Fatalf("run1 batches = %+v", first)
	}
	if len(second) != 1 || second[0].Status != BatchFailed || second[0].Error != "two" {
		t.Fatalf("run2 batches = %+v", second)
	}
	if err := db.ClearBatches(run1, "security"); err != nil {
		t.Fatal(err)
	}
	if left, _ := db.ListBatches(run2, "security"); len(left) != 1 {
		t.Fatalf("clearing run1 batches touched run2: %+v", left)
	}
	if err := db.ClearBatches(999, "security"); err != nil {
		t.Fatalf("clearing unknown run batches must be a no-op: %v", err)
	}
	if err := db.SaveBatch(999, "security", BatchRow{Key: "k", Status: BatchDone}); err == nil {
		t.Fatal("batch of unknown run must violate the foreign key")
	}
}
