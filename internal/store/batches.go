package store

import (
	"context"
	"fmt"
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
	_, err := execRows(d.bind(context.Background()), `
		INSERT INTO pipeline_batches (run_row_id, pass, batch_key, label, status, result, error, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, unixepoch())
		ON CONFLICT (run_row_id, pass, batch_key) DO UPDATE SET
			label = excluded.label, status = excluded.status,
			result = excluded.result, error = excluded.error, updated_at = excluded.updated_at
	`, runRowID, pass, row.Key, row.Label, row.Status, row.Result, row.Error)
	if err != nil {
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
	rows, err := selectRows[batchRow](d.bind(context.Background()), `
		SELECT batch_key AS key, label, status, result, error
		FROM pipeline_batches
		WHERE run_row_id = ? AND pass = ?
		ORDER BY rowid
	`, runRowID, pass)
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
	if _, err := execRows(d.bind(context.Background()), `DELETE FROM pipeline_batches WHERE run_row_id = ? AND pass = ?`, runRowID, pass); err != nil {
		return fmt.Errorf("store: clear batches %s of run %d: %w", pass, runRowID, err)
	}
	return nil
}
