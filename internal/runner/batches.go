package runner

import (
	"context"
	"errors"
	"fmt"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// RetryMode says what a pass retry does with the batches the pass already
// saved. Continue runs only the batches without a successful result. Retry
// discards them and runs every batch.
type RetryMode string

const (
	RetryContinue RetryMode = "continue"
	RetryFresh    RetryMode = "retry"
)

// ErrBadRetryMode rejects a retry mode other than continue or retry.
var ErrBadRetryMode = errors.New("retry mode must be continue or retry")

// ParseRetryMode maps the wire value to a mode. An absent value is Retry,
// the action the pass button has always meant.
func ParseRetryMode(v string) (RetryMode, error) {
	switch RetryMode(v) {
	case "":
		return RetryFresh, nil
	case RetryContinue, RetryFresh:
		return RetryMode(v), nil
	}
	return "", ErrBadRetryMode
}

// batchSink saves one run row's batches through the store. It is the
// layergen.BatchSink the pipelines of that run carry.
type batchSink struct {
	db     Store
	runRow int64
}

func (s batchSink) SaveBatch(pass layergen.PassName, rec layergen.BatchRecord) error {
	return s.db.SaveBatch(s.runRow, string(pass), store.BatchRow{
		Key: rec.Key, Label: rec.Label, Status: rec.Status, Result: rec.Result, Error: rec.Error,
	})
}

func (s batchSink) ListBatches(pass layergen.PassName) ([]layergen.BatchRecord, error) {
	rows, err := s.db.ListBatches(s.runRow, string(pass))
	if err != nil {
		return nil, err
	}
	out := make([]layergen.BatchRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, layergen.BatchRecord{Key: r.Key, Label: r.Label, Status: r.Status, Result: r.Result, Error: r.Error})
	}
	return out, nil
}

// batchSinkFor returns the sink a run row's pipelines save batches through.
// Row 0 (a run that could not be recorded) saves nothing.
func (m *Manager) batchSinkFor(runRow int64) layergen.BatchSink {
	if runRow == 0 {
		return nil
	}
	return batchSink{db: m.deps.Store, runRow: runRow}
}

// discardBatches forgets a pass's saved batches on its run row: the Retry
// mode's first step.
func (m *Manager) discardBatches(runRow int64, pass layergen.PassName) error {
	if runRow == 0 {
		return nil
	}
	return m.deps.Store.ClearBatches(runRow, string(pass))
}

// RetryPassMode re-runs one pass with the given mode: continue keeps the
// batches that already succeeded, retry discards them first. It is RetryPass
// with the batch choice spelled out.
func (m *Manager) RetryPassMode(ctx context.Context, projectID string, pass layergen.PassName, mode RetryMode) error {
	if mode != RetryContinue && mode != RetryFresh {
		return ErrBadRetryMode
	}
	return m.retryPass(ctx, projectID, pass, mode)
}

// fmtBatchErr keeps the failure text of a discarded batch readable in logs.
func fmtBatchErr(err error) error {
	return fmt.Errorf("discard batches: %w", err)
}
