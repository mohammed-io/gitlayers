package store

import (
	"context"
	"fmt"

	"go.laravel.com/db"
)

// Batch statuses (pipeline_batches.status).
const (
	BatchDone   = "done"
	BatchFailed = "failed"
)

// BatchRow is one saved batch of a run's pass.
type BatchRow struct {
	Key    string
	Label  string
	Status string
	Result string
	Error  string
}

// SaveBatch records one batch's outcome, replacing an earlier record of the
// same key. Keys include the content, prompt version and model, so a record
// is only ever reused for the exact work it describes.
func (d *DB) SaveBatch(runRowID int64, pass string, row BatchRow) error {
	if row.Status != BatchDone && row.Status != BatchFailed {
		return fmt.Errorf("store: batch status %q", row.Status)
	}
	ctx := d.bind(context.Background())
	if _, err := db.Table("pipeline_batches").UpsertSet(ctx,
		[]db.Values{{
			"run_row_id": runRowID, "pass": pass, "batch_key": row.Key,
			"label": row.Label, "status": row.Status, "result": row.Result, "error": row.Error,
		}},
		[]string{"run_row_id", "pass", "batch_key"},
		db.Values{
			"label":      db.Excluded("label"),
			"status":     db.Excluded("status"),
			"result":     db.Excluded("result"),
			"error":      db.Excluded("error"),
			"updated_at": db.Raw("unixepoch()"),
		},
	); err != nil {
		return fmt.Errorf("store: save batch %s of run %d: %w", pass, runRowID, err)
	}
	return nil
}

// batchRow scans a pipeline_batches row; BatchRow itself has no db tags.
type batchRow struct {
	Key    string `db:"key"`
	Label  string `db:"label"`
	Status string `db:"status"`
	Result string `db:"result"`
	Error  string `db:"error"`
}

// ListBatches returns one run's saved batches of a pass, in the order they
// were first saved.
func (d *DB) ListBatches(runRowID int64, pass string) ([]BatchRow, error) {
	rows, err := db.Table("pipeline_batches").
		Select("batch_key as key", "label", "status", "result", "error").
		Where("run_row_id", "=", runRowID).
		Where("pass", "=", pass).
		OrderByRaw("rowid").
		Get[batchRow](d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("store: list batches %s of run %d: %w", pass, runRowID, err)
	}
	out := make([]BatchRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, BatchRow(r))
	}
	return out, nil
}

// ClearBatches discards one run's saved batches of a pass: the Retry action,
// which re-runs every batch of the step.
func (d *DB) ClearBatches(runRowID int64, pass string) error {
	if _, err := db.Table("pipeline_batches").
		Where("run_row_id", "=", runRowID).
		Where("pass", "=", pass).
		Delete(d.bind(context.Background())); err != nil {
		return fmt.Errorf("store: clear batches %s of run %d: %w", pass, runRowID, err)
	}
	return nil
}
