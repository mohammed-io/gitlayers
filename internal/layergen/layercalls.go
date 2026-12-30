package layergen

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// layerCallConcurrency is kept for the tests that pin the bound; the batch
// runner's launch slots are the source of truth (batchLaunchSlots).
const layerCallConcurrency = batchLaunchSlots

func (p *Pipeline) layerBatches(st stagedRun) ([]layerJSONLBatch, error) {
	return p.layerBatchesWithBudget(st, maxLayerBatchBytes)
}

// layerBatchesWithBudget builds the layer records in parts no larger than
// budget bytes each.
func (p *Pipeline) layerBatchesWithBudget(st stagedRun, budget int) ([]layerJSONLBatch, error) {
	doc, err := loadStagedLayerContext(st)
	if err != nil {
		return nil, err
	}
	return buildLayerJSONLBatches(st.RawDiffText, doc, p.reviewCtx, budget)
}

// layerPassPrompt stages every bounded JSONL part, then gives the harness a
// single prompt containing all references. Keeping parts separate preserves
// readable inputs and avoids a giant CLI argument for file-reference runners.
func (p *Pipeline) layerPassPrompt(runner AgentRunner, st stagedRun, pass PassName, tmpl string, batches []layerJSONLBatch) (string, error) {
	values := make([]string, 0, len(batches))
	for _, batch := range batches {
		name := layerInputName(pass, batch)
		ref, err := stagePromptPayload(st, name, batch.JSONL)
		if err != nil {
			return "", err
		}
		p.notePromptPayload(pass, name, batch.JSONL)
		value := string(batch.JSONL)
		if canReadStagedFiles(runner) {
			value = ref
		}
		values = append(values, value)
	}
	prompt := renderRunPrompt(runner, st, tmpl, map[string]string{"__LAYER_JSONL__": strings.Join(values, "\n")}, promptReadFiles(runner, values...)...)
	return withFileRefNotice(runner, p.addressed(pass, prompt), values...), nil
}

// layerInputName keeps the pass, stable layer ID, and readable layer title in
// the staged filename. The title is model-generated, so only ASCII letters
// and digits enter a plain filename; stageFile still enforces path safety.
func layerInputName(pass PassName, batch layerJSONLBatch) string {
	var slug strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(batch.Title) {
		if r > unicode.MaxASCII {
			continue
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			slug.WriteRune(r)
			lastDash = false
		} else if slug.Len() > 0 && !lastDash {
			slug.WriteByte('-')
			lastDash = true
		}
	}
	name := strings.Trim(slug.String(), "-")
	if len(name) > 64 {
		name = name[:64]
		if boundary := strings.LastIndexByte(name, '-'); boundary >= 24 {
			name = name[:boundary]
		}
	}
	if name == "" {
		name = "untitled"
	}
	return fmt.Sprintf("%s-%02d-%s-part-%02d.jsonl", pass, batch.LayerID, name, batch.Part)
}

// layerBatchPrompt stages one bounded JSONL part and renders the pass
// template with exactly that batch's records inline — the invocation unit
// for harnesses without file-reference reads, where joining every batch
// into one prompt exceeds provider request limits.
func (p *Pipeline) layerBatchPrompt(runner AgentRunner, st stagedRun, pass PassName, tmpl string, batch layerJSONLBatch) (string, error) {
	name := layerInputName(pass, batch)
	ref, err := stagePromptPayload(st, name, batch.JSONL)
	if err != nil {
		return "", err
	}
	p.notePromptPayload(pass, name, batch.JSONL)
	// A tool that reads staged files gets the reference only. The others
	// get the records inline; the staged copy is then the audit record.
	value := string(batch.JSONL)
	if canReadStagedFiles(runner) {
		value = ref
	}
	prompt := renderRunPrompt(runner, st, tmpl, map[string]string{"__LAYER_JSONL__": value}, promptReadFiles(runner, value)...)
	return withFileRefNotice(runner, p.addressed(pass, prompt), value), nil
}

func (p *Pipeline) collectLayerCandidates(ctx context.Context, runner AgentRunner, st stagedRun, pass PassName, tmpl string) ([]Candidate, int, error) {
	kind := strings.Split(string(pass), "-")[0]
	// File-reference runners (agy) read every staged batch from one small
	// prompt. Everyone else (attach/stdin delivery) would need every
	// layer's records inlined into a single request — on this diff that
	// rendered to 7MB and the provider rejected it outright — so they
	// review one call per packed group of records instead, sized from the
	// harness's context window.
	if !isAgyRunner(runner) {
		budget, window, known := reviewBatchBudget(runner)
		p.opts.progress(batchBudgetLine(pass, budget, window, known))
		batches, err := p.layerBatchesWithBudget(st, budget)
		if err != nil {
			return nil, 0, err
		}
		calls := packLayerBatches(batches, budget)
		return p.collectLayerCandidatesPerCall(ctx, runner, st, pass, tmpl, kind, calls)
	}
	batches, err := p.layerBatches(st)
	if err != nil {
		return nil, 0, err
	}
	prompt, err := p.layerPassPrompt(runner, st, pass, tmpl, batches)
	if err != nil {
		return nil, 0, err
	}
	out, err := runner.Run(ctx, prompt)
	if err != nil {
		return nil, 0, err
	}
	raw, err := extractJSON(out)
	if err != nil {
		return nil, 0, err
	}
	cands, err := DecodeCandidates(raw)
	if err != nil {
		return nil, 0, err
	}
	cands, err = ValidateCandidatesForPass(kind, cands, p.reg)
	if err != nil {
		return nil, 0, err
	}
	evidence, files := map[string]bool{}, map[string]bool{}
	for _, batch := range batches {
		for id := range batch.Files {
			files[id] = true
		}
		for id := range batch.Evidence {
			evidence[id] = true
		}
	}
	for _, candidate := range cands {
		if !evidence[candidate.PrimaryEvidence] {
			return nil, 0, fmt.Errorf("cited evidence not in supplied inputs: %s", candidate.PrimaryEvidence)
		}
		for _, id := range candidate.SupportingEvidence {
			if !evidence[id] {
				return nil, 0, fmt.Errorf("supporting evidence not in supplied inputs: %s", id)
			}
		}
	}
	return cands, len(files), nil
}

// packLayerBatches merges consecutive batches into review calls, filling each
// call up to budget bytes of records. Records carry their own layer IDs, so a
// call may hold several layers. buildLayerJSONLBatches already split a layer
// only when its records cannot fit the budget alone; packing joins whole
// batches and never divides one.
func packLayerBatches(batches []layerJSONLBatch, budget int) []layerJSONLBatch {
	var groups [][]layerJSONLBatch
	size := 0
	for _, b := range batches {
		if len(groups) > 0 && size+len(b.JSONL) <= budget {
			groups[len(groups)-1] = append(groups[len(groups)-1], b)
			size += len(b.JSONL)
			continue
		}
		groups = append(groups, []layerJSONLBatch{b})
		size = len(b.JSONL)
	}
	out := make([]layerJSONLBatch, 0, len(groups))
	for i, g := range groups {
		out = append(out, mergeLayerBatches(i+1, g))
	}
	return out
}

// mergeLayerBatches joins the members of one review call into a single batch
// whose records, evidence and files are the members' union, in order.
func mergeLayerBatches(part int, members []layerJSONLBatch) layerJSONLBatch {
	first := members[0]
	merged := layerJSONLBatch{LayerID: first.LayerID, Title: first.Title, Part: part, Evidence: map[string]bool{}, Files: map[string]bool{}}
	layers := map[int]bool{}
	for _, m := range members {
		layers[m.LayerID] = true
		merged.JSONL = append(merged.JSONL, m.JSONL...)
		for id := range m.Evidence {
			merged.Evidence[id] = true
		}
		for id := range m.Files {
			merged.Files[id] = true
		}
	}
	if len(layers) > 1 {
		merged.Title = fmt.Sprintf("%s +%d layers", first.Title, len(layers)-1)
	}
	return merged
}

// forkRunner gives one concurrent review call its own copy of the runner. A
// runner holds per-invocation state (its output sink), so calls must not
// share one. Pass-log capture of a forked call switches to whole-block mode
// (see loggedRunner), so concurrent calls never interleave their output.
func forkRunner(r AgentRunner) AgentRunner {
	switch v := r.(type) {
	case loggedRunner:
		v.inner = forkRunner(v.inner)
		v.block = true
		return v
	case *RunnerConfig:
		c := *v
		return &c
	default:
		return r
	}
}

// checkCallEvidence rejects candidates that cite evidence the call did not
// carry: a review can only cite what it was shown.
func checkCallEvidence(cands []Candidate, call layerJSONLBatch) error {
	for _, c := range cands {
		if !call.Evidence[c.PrimaryEvidence] {
			return fmt.Errorf("cited evidence not in supplied inputs: %s", c.PrimaryEvidence)
		}
		for _, id := range c.SupportingEvidence {
			if !call.Evidence[id] {
				return fmt.Errorf("supporting evidence not in supplied inputs: %s", id)
			}
		}
	}
	return nil
}

// decodeLayerCall validates one review call's answer and returns the JSON of
// its candidates: the result the batch runner saves and the step merges.
func (p *Pipeline) decodeLayerCall(raw, kind string, call layerJSONLBatch) (string, error) {
	body, err := extractJSON(raw)
	if err != nil {
		return "", fmt.Errorf("produced no JSON: %w", err)
	}
	cands, err := DecodeCandidates(body)
	if err != nil {
		return "", fmt.Errorf("invalid output: %w", err)
	}
	cands, err = ValidateCandidatesForPass(kind, cands, p.reg)
	if err != nil {
		return "", fmt.Errorf("rejected: %w", err)
	}
	if err := checkCallEvidence(cands, call); err != nil {
		return "", fmt.Errorf("rejected: %w", err)
	}
	return decodeJSONResult(cands)
}

// collectLayerCandidatesPerCall runs one review call per packed group of
// records through the shared batch runner. A call that errors, produces no
// JSON, or fails validation is saved as failed and skipped: partial successes
// stand, and the pass fails only when no call answered. Each finished call's
// candidates are published at once. The merge keeps call order, so the
// candidates and the dedupe (candidates identical to an earlier call's
// collapse to the first) do not depend on finish order.
func (p *Pipeline) collectLayerCandidatesPerCall(ctx context.Context, runner AgentRunner, st stagedRun, pass PassName, tmpl, kind string, calls []layerJSONLBatch) ([]Candidate, int, error) {
	p.resetBatchFindings(pass)
	tasks := make([]batchTask, 0, len(calls))
	for i, call := range calls {
		call := call
		tasks = append(tasks, batchTask{
			Label:  fmt.Sprintf("%d/%d %s", i+1, len(calls), call.Title),
			Prompt: func() (string, error) { return p.layerBatchPrompt(runner, st, pass, tmpl, call) },
			Decode: func(raw string) (string, error) { return p.decodeLayerCall(raw, kind, call) },
		})
	}
	results := p.runBatches(ctx, runner, pass, tasks, func(result string) {
		var cands []Candidate
		if err := json.Unmarshal([]byte(result), &cands); err != nil {
			return
		}
		if err := p.publishBatchFindings(pass, cands); err != nil {
			p.opts.progress(fmt.Sprintf("%s: publishing a batch failed: %v", pass, err))
		}
	})

	out := make([]Candidate, 0, len(calls))
	seen := map[string]bool{}
	files := map[string]bool{}
	failures := 0
	for i, call := range calls {
		if results[i].Err != nil {
			failures++
			p.opts.progress(fmt.Sprintf("%s batch %s: %v", pass, tasks[i].Label, results[i].Err))
			continue
		}
		var cands []Candidate
		if err := json.Unmarshal([]byte(results[i].Result), &cands); err != nil {
			failures++
			continue
		}
		for _, c := range cands {
			id := identity(c)
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, c)
		}
		for id := range call.Files {
			files[id] = true
		}
	}
	if err := ctx.Err(); err != nil {
		return out, len(files), err
	}
	if len(out) == 0 && failures == len(calls) {
		return out, len(files), fmt.Errorf("%s: all %d batches failed", pass, len(calls))
	}
	if failures > 0 {
		// The answered batches stay published and saved, but the pass is not
		// done: its failed batches are what Continue will run.
		return out, len(files), fmt.Errorf("%s: %d of %d batches failed; the answered batches are kept", pass, failures, len(calls))
	}
	return out, len(files), nil
}
