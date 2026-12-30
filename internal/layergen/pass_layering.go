package layergen

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
)

//go:embed prompts/layering.txt
var layeringPrompt string

// mostLayersEmpty reports an answer that names layers but not their files.
func mostLayersEmpty(grouping GroupingOutput) bool {
	empty := 0
	for _, l := range grouping.Layers {
		if len(l.Files) == 0 {
			empty++
		}
	}
	return empty*2 > len(grouping.Layers)
}

// LayeringPass runs the lean grouping pass: one small model call groups
// the whole diff into capability layers, Go validates the grouping and
// hydrates every deterministic field, and model omissions are backfilled
// instead of failing the pass. Downstream passes consume the staged
// grouping it leaves behind.
type LayeringPass struct{}

// Name, Title, and Label are data on the pass (QALAMIO-67); the registry
// in pass.go reads them so no call site duplicates display names.
func (LayeringPass) Name() PassName { return PassLayers }
func (LayeringPass) Title() string  { return "Layering" }
func (LayeringPass) Label() string  { return "layering" }

// Run layers the diff in a single model call, validates the grouping
// against the manifest (one membership per file, no invented IDs, nothing
// omitted), and hydrates the public layers artifact with every
// deterministic field — counts, statuses, totals, and layer IDs come from
// Go, never the model. The response is ids-only by design (see
// layering.txt): prose — hunk summaries, one-liners, the overview summary,
// diagrams — is the describe pass's job, so this call stays small and fast
// on branch-wide diffs. Invalid grouping fails the pass; there is no
// repair call. It writes layers-output.json and stages a copy into the
// run's private inputs.
func (LayeringPass) Run(ctx context.Context, env passEnv) error {
	p := env.p
	st := env.st
	runner := p.execFor(PassLayers, env.runners[PassLayers])
	p.startPass(PassLayers)
	p.opts.progress(fmt.Sprintf("layering %d files (single pass)", len(p.manifest.Files)))
	// The index is staged or abridged so the prompt stays inside the context
	// budget (see layerindex.go). Staged indexes are readable only by
	// harnesses with StagedFileReads, and only through the policy's exception.
	indexVal, indexRead, err := p.layeringIndexPayload(runner, st, p.manifest.Files, singleCallBudget(runner))
	if err != nil {
		return p.failPass(PassLayers, fmt.Errorf("stage layering index: %w", err))
	}
	// Layering is one batch by design: the grouping is a partition of the
	// whole change, so it cannot be split. It still runs through the batch
	// runner, so a finished grouping is saved and a Continue reuses it.
	results := p.runBatches(ctx, runner, PassLayers, []batchTask{{
		Label: "whole change",
		Prompt: func() (string, error) {
			prompt := renderRunPrompt(runner, st, layeringPrompt, map[string]string{
				"__FILE_INDEX__": indexVal,
			}, promptReadFiles(runner, indexRead)...)
			return withFileRefNotice(runner, p.addressed(PassLayers, prompt), indexRead), nil
		},
		Decode: func(out string) (string, error) {
			body, err := extractJSON(out)
			if err != nil {
				return "", err
			}
			return string(body), nil
		},
	}}, func(string) {})
	if err := results[0].Err; err != nil {
		return p.failPass(PassLayers, fmt.Errorf("%s pass: %w", PassLayers, err))
	}
	raw := []byte(results[0].Result)
	grouping, err := DecodeGrouping(raw)
	if err != nil {
		return p.failPass(PassLayers, fmt.Errorf("layering pass produced invalid grouping output: %w", err))
	}
	// Titles without files would file everything under Additional changes
	// and call it done: fail instead, so it can be retried.
	if mostLayersEmpty(grouping) {
		return p.failPass(PassLayers, fmt.Errorf("the model named %d layers but put no files in most of them; retry, or use a stronger model for Layers", len(grouping.Layers)))
	}
	// The model drops a file now and then (one omission in 359). Backfill
	// omissions into Additional changes instead of failing the pass —
	// then reattach any test files by affinity before validation.
	if placed := backfillMissingFiles(p.manifest, &grouping); len(placed) > 0 {
		p.opts.progress(fmt.Sprintf("layering: placed %d unassigned files into Additional changes", len(placed)))
	}
	// The model still buckets lookalike paths (e2e specs, unit tests) into
	// test-only layers instead of sitting them beside the behavior they
	// verify. Reattach them deterministically before validation.
	if n := attachTestsToBehavior(p.manifest, &grouping); n > 0 {
		p.opts.progress(fmt.Sprintf("layering: attached %d test files to the behavior they verify", n))
	}
	// Wrong ids must not fail the pass: validation drops unknown ids,
	// duplicate memberships, and emptied layers with warnings. Omissions
	// were already swept into Additional changes above.
	ValidateGrouping(p.manifest, &grouping, func(msg string) {
		p.opts.progress("layering: " + msg)
	})
	hydrated, err := HydrateLayersJSON(p.manifest, grouping)
	if err != nil {
		return p.failPass(PassLayers, err)
	}
	layersBytes, err := json.Marshal(hydrated)
	if err != nil {
		return p.failPass(PassLayers, fmt.Errorf("render layers output: %w", err))
	}
	layersPath := filepath.Join(p.runArtifactDir(), "layers-output.json")
	if err := writeJSONFile(layersPath, layersBytes); err != nil {
		return p.failPass(PassLayers, err)
	}
	if _, err := stageLayersFile(st, layersBytes); err != nil {
		return p.failPass(PassLayers, err)
	}
	if err := p.stageLayerContext(st, layersBytes); err != nil {
		return p.failPass(PassLayers, err)
	}
	p.mu.Lock()
	layerByFile := map[string]int{}
	for _, l := range hydrated.Layers {
		for _, f := range l.Files {
			layerByFile[f.Path] = l.ID
		}
	}
	p.layerByFile = layerByFile
	p.mu.Unlock()
	p.republishFindingsWithLayers()
	p.finishPass(PassLayers)
	p.setResult(Result{LayersPath: layersPath})
	p.opts.progress("layers written")
	return nil
}
