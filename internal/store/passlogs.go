package store

import (
	"context"
	"fmt"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
)

// AppendPassLog appends one harness invocation's output to the pass's log
// row, creating it on first write. The stored log keeps at most the
// trailing MaxRawOutputBytes (byte-trimmed at a UTF-8 boundary): the JSON
// the passes emit sits at the tail, so the head is what gets dropped. The
// truncated flag records whether a trim ever happened.
func (d *DB) AppendPassLog(runRowID int64, pass, chunk string) error {
	const op = "store: append pass log"
	if chunk == "" {
		return nil
	}
	ctx := d.bind(context.Background())
	current, err := db.Table("pipeline_pass_logs").
		Where("run_row_id", "=", runRowID).
		Where("pass", "=", pass).
		Value[string](ctx, "log")
	switch {
	case db.IsNotFound(err):
		current = ""
	case err != nil:
		return fmt.Errorf("%s: %w", op, err)
	}

	// Chunks are arbitrary slices of a stream: adding anything between them
	// would split words. Callers end each invocation with its own newline.
	combined := current + chunk
	combined, trimmed := tailBytes(combined, MaxRawOutputBytes)
	truncated := 0
	if trimmed {
		truncated = 1
	}
	now := time.Now().Unix()
	_, err = db.Table("pipeline_pass_logs").UpsertSet(ctx,
		[]db.Values{{
			"run_row_id": runRowID, "pass": pass, "log": combined,
			"truncated": truncated, "updated_at": now,
		}},
		[]string{"run_row_id", "pass"},
		db.Values{
			"log":        db.Excluded("log"),
			"truncated":  db.Raw("MAX(?, pipeline_pass_logs.truncated)", db.Excluded("truncated")),
			"updated_at": db.Excluded("updated_at"),
		},
	)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// PassLog is one pass's captured agent output for a run. Truncated mirrors
// the storage column (0/1) until Scan fills it.
type PassLog struct {
	Pass      string `json:"pass"`
	Log       string `json:"log"`
	Truncated bool   `json:"truncated"`
	UpdatedAt int64  `json:"updatedAt"`
}

// GetPassLog returns the stored log for one pass of one run, or
// ErrNotFound when the run/pass has no log (pass not started).
func (d *DB) GetPassLog(runRowID int64, pass string) (PassLog, error) {
	const op = "store: get pass log"
	row, err := db.Table("pipeline_pass_logs").
		Select("pass", "log", "truncated", "updated_at").
		Where("run_row_id", "=", runRowID).
		Where("pass", "=", pass).
		First[passLogRow](d.bind(context.Background()))
	if err != nil {
		if db.IsNotFound(err) {
			return PassLog{}, ErrNotFound
		}
		return PassLog{}, fmt.Errorf("%s: %w", op, err)
	}
	return PassLog{Pass: row.Pass, Log: row.Log, Truncated: row.Truncated != 0, UpdatedAt: row.UpdatedAt}, nil
}

// passLogRow scans a pipeline_pass_logs row.
type passLogRow struct {
	Pass      string `db:"pass"`
	Log       string `db:"log"`
	Truncated int    `db:"truncated"`
	UpdatedAt int64  `db:"updated_at"`
}

// tailBytes keeps at most max bytes of s, trimming at a UTF-8 boundary and
// marking the result with a cut marker.
func tailBytes(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	cut := s[len(s)-max:]
	// Advance past a broken multi-byte rune at the new head.
	for len(cut) > 0 && !utf8.RuneStart(cut[0]) {
		cut = cut[1:]
	}
	return "[log truncated]\n" + cut, true
}
