package store

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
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
	current, err := selectRow[string](ctx,
		`SELECT log FROM pipeline_pass_logs WHERE run_row_id = ? AND pass = ?`,
		runRowID, pass,
	)
	switch {
	case errors.Is(err, ErrNotFound):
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
	_, err = execRows(ctx, `
		INSERT INTO pipeline_pass_logs (run_row_id, pass, log, truncated, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (run_row_id, pass) DO UPDATE SET
			log = excluded.log,
			truncated = MAX(excluded.truncated, pipeline_pass_logs.truncated),
			updated_at = excluded.updated_at
	`, runRowID, pass, combined, truncated, time.Now().Unix())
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
	row, err := selectRow[passLogRow](d.bind(context.Background()), `
		SELECT pass, log, truncated, updated_at
		FROM pipeline_pass_logs
		WHERE run_row_id = ? AND pass = ?
	`, runRowID, pass)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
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
