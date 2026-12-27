package layergen

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
)

// Model steps work in batches: one harness call per batch. This file is the
// one batch runner every model step uses. A step supplies only how to build
// each batch's prompt, how to validate a batch's answer, and what to do with
// a finished batch (publish it); the runner owns reuse, concurrency, saving,
// progress counts and the failure accounting.

// BatchSink saves one run's batch outcomes. The run manager implements it
// over the store; layergen never touches the store itself.
type BatchSink interface {
	SaveBatch(pass PassName, row BatchRecord) error
	ListBatches(pass PassName) ([]BatchRecord, error)
}

// BatchRecord is one batch's saved outcome. Key identifies the exact work:
// the prompt (which carries the batch content and the pass template), the
// harness and the model. A record is reused only under the same key.
type BatchRecord struct {
	Key    string
	Label  string
	Status string // batchDone or batchFailed
	Result string // the validated JSON a done batch contributes
	Error  string
}

const (
	batchDone   = "done"
	batchFailed = "failed"
)

// batchLaunchSlots is how many batch calls one pass keeps in flight.
const batchLaunchSlots = 2

// batchTask is one batch of a step's work.
type batchTask struct {
	// Label names the batch for progress and the saved record.
	Label string
	// Prompt builds the batch's prompt (staging its payloads). It runs even
	// for a reused batch, because the key is derived from the prompt.
	Prompt func() (string, error)
	// Decode validates one answer and returns the JSON the step merges.
	Decode func(raw string) (string, error)
}

// batchResult is the outcome of one task, in task order.
type batchResult struct {
	Result string
	Err    error
	Reused bool
}

// batchKey identifies one batch's work: its prompt, the harness and model
// that run it. Changing the template, the content, the harness or the model
// changes the key, so an old result is never reused for different work.
func batchKey(prompt, harness, model string) string {
	return HashDiff(prompt + "\x00" + harness + "\x00" + model)
}

// runBatches runs the tasks of one pass. Batches already saved as done under
// the same key are reused without a call. The rest run with at most
// batchLaunchSlots in flight; each finished batch is saved at once, and onDone
// receives every successful result as it lands (reused ones first). The
// returned outcomes keep task order, so a step's merge is deterministic.
//
// A stopped or failed run keeps every batch that finished: the next run
// reuses them. A batch the sink cannot save still runs; its result simply is
// not reusable later.
func (p *Pipeline) runBatches(ctx context.Context, runner AgentRunner, pass PassName, tasks []batchTask, onDone func(result string)) []batchResult {
	results := make([]batchResult, len(tasks))
	keys := make([]string, len(tasks))
	prompts := make([]string, len(tasks))
	harness, model := runnerIdentity(runner)
	for i, task := range tasks {
		prompt, err := task.Prompt()
		if err != nil {
			results[i] = batchResult{Err: fmt.Errorf("staging failed: %w", err)}
			continue
		}
		if err := checkPromptBudget(runner, prompt); err != nil {
			results[i] = batchResult{Err: fmt.Errorf("%s %s: %w", pass, task.Label, err)}
			continue
		}
		prompts[i] = prompt
		keys[i] = batchKey(prompt, harness, model)
	}

	saved := p.savedBatches(pass)
	var mu sync.Mutex
	say := func(msg string) {
		mu.Lock()
		defer mu.Unlock()
		p.opts.progress(msg)
	}
	// done and the published results are guarded by mu, and onDone runs under
	// publishMu so the step's publish sees one batch at a time.
	done := 0
	var publishMu sync.Mutex
	publish := func(result string) {
		publishMu.Lock()
		defer publishMu.Unlock()
		onDone(result)
	}
	count := func() {
		mu.Lock()
		defer mu.Unlock()
		p.setBatchCounts(pass, done, len(tasks))
	}
	var queued []int
	for i := range tasks {
		if results[i].Err != nil {
			continue
		}
		if rec, ok := saved[keys[i]]; ok && rec.Status == batchDone {
			results[i] = batchResult{Result: rec.Result, Reused: true}
			done++
			publish(rec.Result)
			continue
		}
		queued = append(queued, i)
	}
	count()

	// A lone batch has no sibling to collide with, so it keeps the runner
	// itself and its live output stream. Concurrent batches each get a fork.
	callRunner := runner
	if len(queued) > 1 {
		callRunner = forkRunner(runner)
	}
	slots := make(chan struct{}, batchLaunchSlots)
	var wg sync.WaitGroup
	for _, i := range queued {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				results[i] = batchResult{Err: ctx.Err()}
				return
			}
			defer func() { <-slots }()
			task := tasks[i]
			say(fmt.Sprintf("%s batch %s", pass, task.Label))
			result, err := p.runBatch(ctx, callRunner, task, prompts[i])
			rec := BatchRecord{Key: keys[i], Label: task.Label, Status: batchDone, Result: result}
			if err != nil {
				rec = BatchRecord{Key: keys[i], Label: task.Label, Status: batchFailed, Error: err.Error()}
				say(fmt.Sprintf("%s batch %s failed: %v", pass, task.Label, err))
			}
			p.saveBatch(pass, rec)
			mu.Lock()
			results[i] = batchResult{Result: result, Err: err}
			if err == nil {
				done++
			}
			mu.Unlock()
			if err == nil {
				publish(result)
			}
			count()
		}(i)
	}
	wg.Wait()
	return results
}

// runBatch makes one batch's harness call and validates its answer.
func (p *Pipeline) runBatch(ctx context.Context, runner AgentRunner, task batchTask, prompt string) (string, error) {
	out, err := runner.Run(ctx, prompt)
	if err != nil {
		return "", fmt.Errorf("harness error: %w", err)
	}
	result, err := task.Decode(out)
	if err != nil {
		return "", err
	}
	return result, nil
}

// savedBatches returns the sink's saved records of a pass by key. Without a
// sink nothing is reusable.
func (p *Pipeline) savedBatches(pass PassName) map[string]BatchRecord {
	out := map[string]BatchRecord{}
	if p.opts.Batches == nil {
		return out
	}
	rows, err := p.opts.Batches.ListBatches(pass)
	if err != nil {
		p.opts.progress(fmt.Sprintf("%s: saved batches unreadable, running every batch: %v", pass, err))
		return out
	}
	for _, r := range rows {
		out[r.Key] = r
	}
	return out
}

// saveBatch records one outcome. A failed save is reported and the run goes on.
func (p *Pipeline) saveBatch(pass PassName, rec BatchRecord) {
	if p.opts.Batches == nil {
		return
	}
	if err := p.opts.Batches.SaveBatch(pass, rec); err != nil {
		p.opts.progress(fmt.Sprintf("%s batch %s not saved: %v", pass, rec.Label, err))
	}
}

// setBatchCounts records how many of a pass's batches are settled.
func (p *Pipeline) setBatchCounts(pass PassName, done, total int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.passes {
		if p.passes[i].Name == pass {
			p.passes[i].BatchesDone = done
			p.passes[i].BatchesTotal = total
		}
	}
}

// batchFailures counts the failed results among a step's outcomes.
func batchFailures(results []batchResult) int {
	n := 0
	for _, r := range results {
		if r.Err != nil {
			n++
		}
	}
	return n
}

// decodeJSONResult marshals a validated value as a batch result.
func decodeJSONResult(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
