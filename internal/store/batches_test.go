package store

import (
	"testing"
)

// Saved batches are keyed by run, pass and content key: a re-save replaces
// the record of its key, the others stay, and Clear removes one pass only.
func TestSavedBatchesUpsertListAndClear(t *testing.T) {
	db, run := seedPassRun(t, "security", "review")
	mustSave := func(pass string, row BatchRow) {
		t.Helper()
		if err := db.SaveBatch(run, pass, row); err != nil {
			t.Fatalf("save %s %s: %v", pass, row.Key, err)
		}
	}
	mustSave("security", BatchRow{Key: "k1", Label: "1/2 a", Status: BatchFailed, Error: "down"})
	mustSave("security", BatchRow{Key: "k2", Label: "2/2 b", Status: BatchDone, Result: "[]"})
	mustSave("security", BatchRow{Key: "k1", Label: "1/2 a", Status: BatchDone, Result: "[1]"})
	mustSave("review", BatchRow{Key: "k9", Label: "1/1 r", Status: BatchDone, Result: "[]"})

	rows, err := db.ListBatches(run, "security")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("security batches = %+v, want two (k1 replaced, k2 kept)", rows)
	}
	if rows[0].Key != "k1" || rows[0].Status != BatchDone || rows[0].Result != "[1]" || rows[0].Error != "" {
		t.Fatalf("re-saved k1 = %+v, want done with its new result", rows[0])
	}

	if err := db.ClearBatches(run, "security"); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if rows, _ := db.ListBatches(run, "security"); len(rows) != 0 {
		t.Fatalf("security after clear = %+v, want none", rows)
	}
	if rows, _ := db.ListBatches(run, "review"); len(rows) != 1 {
		t.Fatalf("review after clearing security = %+v, want its one batch", rows)
	}
}

func TestSaveBatchRejectsUnknownStatus(t *testing.T) {
	db, run := seedPassRun(t, "security")
	if err := db.SaveBatch(run, "security", BatchRow{Key: "k", Status: "running"}); err == nil {
		t.Fatal("a batch can only be saved done or failed")
	}
}
