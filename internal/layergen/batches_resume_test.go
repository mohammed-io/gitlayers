package layergen

import (
	"context"
	"strings"
	"sync"
	"testing"
)

// savedStore is the persisted side of a run: it outlives the pipelines that
// write to it, so a new pipeline over the same store is a reopened run.
type savedStore struct {
	mu   sync.Mutex
	rows map[PassName][]BatchRecord
}

// reopenedSink is one pipeline's view of the saved store.
type reopenedSink struct{ store *savedStore }

func (s reopenedSink) SaveBatch(pass PassName, rec BatchRecord) error {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	rows := s.store.rows[pass]
	for i := range rows {
		if rows[i].Key == rec.Key {
			rows[i] = rec
			s.store.rows[pass] = rows
			return nil
		}
	}
	s.store.rows[pass] = append(rows, rec)
	return nil
}

func (s reopenedSink) ListBatches(pass PassName) ([]BatchRecord, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	return append([]BatchRecord(nil), s.store.rows[pass]...), nil
}

// countingCallRunner answers each call by the name in its records, counts
// the invocations per name, and fails the names listed in failing.
type countingCallRunner struct {
	mu      sync.Mutex
	calls   map[string]int
	failing map[string]bool
}

func (r *countingCallRunner) Run(_ context.Context, prompt string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, name := range []string{"alpha", "beta", "gamma"} {
		if strings.Contains(prompt, `"call":"`+name+`"`) {
			r.calls[name]++
			if r.failing[name] {
				return "", errBatchHarness
			}
			return `{"schemaVersion":2,"candidates":[],"empty":true}`, nil
		}
	}
	return "", errBatchHarness
}

var errBatchHarness = batchTestError("harness unavailable")

type batchTestError string

func (e batchTestError) Error() string { return string(e) }

// A run that fails one batch keeps the others. A reopened run continues:
// only the batch that did not succeed is invoked again. A further continue
// invokes nothing, and a retry runs every batch again.
func TestReviewBatchesResumeAcrossReopenedRuns(t *testing.T) {
	saved := &savedStore{rows: map[PassName][]BatchRecord{}}
	runner := &countingCallRunner{calls: map[string]int{}, failing: map[string]bool{"beta": true}}
	calls := callsFor("alpha", "beta", "gamma")

	// Run 1: beta fails, alpha and gamma are saved as done.
	p1, st1 := reviewPipeline(t, nil)
	p1.opts.Batches = reopenedSink{store: saved}
	cands, _, err := p1.collectLayerCandidatesPerCall(context.Background(), runner, st1, PassReview, reviewPrompt, "review", calls)
	// A partial pass is reported, so it never reads as plain done.
	if err == nil || !strings.Contains(err.Error(), "1 of 3 batches failed") {
		t.Fatalf("run 1 with one failed batch: %v", err)
	}
	_ = cands
	if got := runner.calls; got["alpha"] != 1 || got["beta"] != 1 || got["gamma"] != 1 {
		t.Fatalf("run 1 invocations = %v, want one each", got)
	}
	statuses := map[string]string{}
	for _, r := range saved.rows[PassReview] {
		statuses[r.Label] = r.Status
	}
	if len(statuses) != 3 {
		t.Fatalf("saved batches = %v, want three", statuses)
	}

	// Run 2 after a reopen, continue: only beta runs again.
	runner.failing["beta"] = false
	p2, st2 := reviewPipeline(t, nil)
	p2.opts.Batches = reopenedSink{store: saved}
	if _, _, err := p2.collectLayerCandidatesPerCall(context.Background(), runner, st2, PassReview, reviewPrompt, "review", calls); err != nil {
		t.Fatalf("run 2: %v", err)
	}
	if got := runner.calls; got["alpha"] != 1 || got["beta"] != 2 || got["gamma"] != 1 {
		t.Fatalf("run 2 invocations = %v, want only beta invoked again", got)
	}
	snap := p2.Snapshot()
	for _, s := range snap.Passes {
		if s.Name == PassReview && (s.BatchesDone != 3 || s.BatchesTotal != 3) {
			t.Fatalf("review counts after run 2 = %d/%d, want 3/3", s.BatchesDone, s.BatchesTotal)
		}
	}

	// Run 3 after another reopen, continue: nothing is invoked.
	p3, st3 := reviewPipeline(t, nil)
	p3.opts.Batches = reopenedSink{store: saved}
	if _, _, err := p3.collectLayerCandidatesPerCall(context.Background(), runner, st3, PassReview, reviewPrompt, "review", calls); err != nil {
		t.Fatalf("run 3: %v", err)
	}
	if got := runner.calls; got["alpha"] != 1 || got["beta"] != 2 || got["gamma"] != 1 {
		t.Fatalf("run 3 invocations = %v, want no call at all", got)
	}

	// A retry discards the saved batches (the runner clears the store) and
	// runs every batch again.
	saved.rows = map[PassName][]BatchRecord{}
	p4, st4 := reviewPipeline(t, nil)
	p4.opts.Batches = reopenedSink{store: saved}
	if _, _, err := p4.collectLayerCandidatesPerCall(context.Background(), runner, st4, PassReview, reviewPrompt, "review", calls); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if got := runner.calls; got["alpha"] != 2 || got["beta"] != 3 || got["gamma"] != 2 {
		t.Fatalf("retry invocations = %v, want every batch once more", got)
	}
}

// A batch whose prompt changed is a different batch: its saved result is not
// reused.
func TestBatchKeyChangesWithPromptHarnessOrModel(t *testing.T) {
	base := batchKey("prompt", "codex", "m1")
	for name, key := range map[string]string{
		"prompt":  batchKey("prompt v2", "codex", "m1"),
		"harness": batchKey("prompt", "claude", "m1"),
		"model":   batchKey("prompt", "codex", "m2"),
	} {
		if key == base {
			t.Fatalf("a changed %s must change the batch key", name)
		}
	}
	if batchKey("prompt", "codex", "m1") != base {
		t.Fatal("the key must be stable for the same work")
	}
}
