package layergen

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/mohammed-io/letsreview/internal/changestack"
	"github.com/mohammed-io/letsreview/internal/gitdiff"
)

//go:embed prompts/describe.txt
var describePrompt string

// DescribePass runs the prose pass over the validated grouping: per-hunk
// change summaries with attention severities, per-file one-liners, and
// the run's two-sentence overview summary, merged into layers-output.json
// with the grouping untouched.
type DescribePass struct{}

// Name, Title, and Label are data on the pass (QALAMIO-67); the registry
// in pass.go reads them so no call site duplicates display names.
func (DescribePass) Name() PassName { return PassDescribe }
func (DescribePass) Title() string  { return "Summaries" }
func (DescribePass) Label() string  { return "describe" }

// Run describes the validated grouping: it stages a compact per-file
// context (manifest id, layer, hunk sketch), merges everything into
// layers-output.json (grouping untouched), and restages it. Unknown file
// ids fail the pass; unusable summaries drop with a note.
func (DescribePass) Run(ctx context.Context, env passEnv) error {
	p := env.p
	st := env.st
	runner := p.execFor(PassDescribe, env.runners[PassDescribe])
	p.startPass(PassDescribe)
	p.opts.progress(fmt.Sprintf("describing %d files (AI agent)", len(p.manifest.Files)))
	bounded, err := os.ReadFile(st.DiffPath)
	if err != nil {
		return p.failPass(PassDescribe, fmt.Errorf("read staged diff: %w", err))
	}
	stagedLayers, err := stagedLayersPath(st)
	if err != nil {
		return p.failPass(PassDescribe, err)
	}
	layersRaw, err := os.ReadFile(stagedLayers)
	if err != nil {
		return p.failPass(PassDescribe, fmt.Errorf("read staged layers: %w", err))
	}
	hydrated, err := changestack.LoadLayersJSONReader(string(layersRaw))
	if err != nil {
		return p.failPass(PassDescribe, fmt.Errorf("staged layers invalid: %w", err))
	}
	descInline, descRead, describeWith, describeElided, err := p.describeContextPayload(runner, st, string(bounded), p.manifest, hydrated, singleCallBudget(runner))
	if err != nil {
		return p.failPass(PassDescribe, fmt.Errorf("stage describe context: %w", err))
	}
	// Describe is one batch by design: its summaries merge against the whole
	// grouping and the run overview, so the change cannot be split without
	// losing that. It still runs through the batch runner, so a finished
	// answer is saved and a Continue reuses it.
	results := p.runBatches(ctx, runner, PassDescribe, []batchTask{{
		Label: "whole change",
		Prompt: func() (string, error) {
			return withFileRefNotice(runner, p.addressed(PassDescribe, renderRunPrompt(runner, st, describePrompt, map[string]string{
				"__DESCRIBE_CONTEXT__": descInline,
			}, promptReadFiles(runner, descRead)...)), descRead), nil
		},
		Decode: func(out string) (string, error) {
			body, err := extractJSON(out)
			if err != nil {
				return "", err
			}
			if _, err := DecodeDescribe(body); err != nil {
				return "", fmt.Errorf("describe pass produced invalid output: %w", err)
			}
			return string(body), nil
		},
	}}, func(string) {})
	p.emitCoverage(PassDescribe, describeWith, describeElided)
	if err := results[0].Err; err != nil {
		return p.failPass(PassDescribe, fmt.Errorf("%s pass: %w", PassDescribe, err))
	}
	raw := []byte(results[0].Result)
	described, err := DecodeDescribe(raw)
	if err != nil {
		return p.failPass(PassDescribe, fmt.Errorf("describe pass produced invalid output: %w", err))
	}
	// Supplementary summaries are sanitized, not strictly validated:
	// unusable entries drop with a note while unknown ids fail the pass.
	files := make([]GroupingFile, 0, len(described.Files))
	for _, f := range described.Files {
		files = append(files, GroupingFile{ID: f.ID, Summary: f.Summary, Summaries: f.Summaries})
	}
	if err := sanitizeFileSummaries(p.manifest, files, string(PassDescribe), p.opts.progress); err != nil {
		return p.failPass(PassDescribe, err)
	}
	merged, err := ApplyDescribeOutput(layersRaw, p.manifest, DescribeOutput{Files: describeFiles(files), Summary: described.Summary}, p.opts.progress)
	if err != nil {
		return p.failPass(PassDescribe, err)
	}
	layersPath := filepath.Join(p.runArtifactDir(), "layers-output.json")
	if err := writeJSONFile(layersPath, merged); err != nil {
		return p.failPass(PassDescribe, err)
	}
	if _, err := stageLayersFile(st, merged); err != nil {
		return p.failPass(PassDescribe, err)
	}
	p.setResult(Result{LayersPath: layersPath})
	p.finishPass(PassDescribe)
	p.opts.progress("summaries written")
	return nil
}

// sketchEntry mirrors one hunkSketchJSON element for splicing.
type sketchEntry struct {
	ID        string            `json:"id"`
	Hunks     []json.RawMessage `json:"hunks"`
	MoreHunks int               `json:"moreHunks,omitempty"`
}

// describeContextJSON renders what the describe pass summarizes from: per
// file its manifest id, layer, and hunk sketch (new-file ranges plus
// changed lines, truncated). Derived from the bounded model-facing diff,
// so prompt size stays within the diff budget. Sketch hunks splice
// verbatim — one serialization, no re-modeling. It also returns the input
// coverage the rendered context implies: manifest files whose sketches
// carry hunks versus manifest files the context elided (no entry or an
// empty hunks list — logs, generated dumps, budget drops), so the pass can
// report what the model actually saw (QALAMIO-62).
func describeContextJSON(bounded string, m DiffManifest, hydrated *changestack.LayersJSON) (jsonBytes []byte, withContent, elided int) {
	return describeContextJSONWithin(bounded, m, hydrated, math.MaxInt)
}

// describeContextJSONWithin is describeContextJSON bounded to budget bytes.
// Files that would overflow it keep their id, layer, and title but drop their
// hunk sketch, so the elided count reports them exactly as the coverage line
// does. Entries sit one per line so a reader's line cap sees whole files.
func describeContextJSONWithin(bounded string, m DiffManifest, hydrated *changestack.LayersJSON, budget int) (jsonBytes []byte, withContent, elided int) {
	return describeContextBounded(bounded, m, hydrated, budget, false)
}

// describeContextBounded renders the describe context within budget. compact
// drops each file's layer title and description (the abridged form lists
// those once, see describeLayersJSON), so the bare id lines of a very large
// change still fit.
func describeContextBounded(bounded string, m DiffManifest, hydrated *changestack.LayersJSON, budget int, compact bool) (jsonBytes []byte, withContent, elided int) {
	const closing = len("\n]")
	titleOf := make(map[int]string, len(hydrated.Layers))
	descOf := make(map[int]string, len(hydrated.Layers))
	layerOf := make(map[string]int)
	for _, l := range hydrated.Layers {
		titleOf[l.ID] = l.Title
		descOf[l.ID] = l.Description
		for _, f := range l.Files {
			layerOf[f.Path] = l.ID
		}
	}
	byPath := make(map[string]ManifestFile, len(m.Files))
	for _, mf := range m.Files {
		byPath[mf.Path] = mf
	}
	var sketches []sketchEntry
	if err := json.Unmarshal(hunkSketchJSON(bounded, m), &sketches); err != nil {
		sketches = nil
	}
	sketchByID := make(map[string]*sketchEntry, len(sketches))
	for i := range sketches {
		sketchByID[sketches[i].ID] = &sketches[i]
	}
	type describeItem struct {
		head   string
		sketch []json.RawMessage
	}
	var items []describeItem
	for _, f := range gitdiff.ParseUnified(bounded) {
		if f.Path == "" {
			continue
		}
		mf, ok := byPath[f.Path]
		if !ok {
			continue
		}
		lid := layerOf[f.Path]
		head := fmt.Sprintf(`{"id":%s,"layer":%d,"layerTitle":%s,"layerDescription":%s,"hunks":`,
			quoteJSON(mf.ID), lid, quoteJSON(titleOf[lid]), quoteJSON(descOf[lid]))
		if compact {
			head = fmt.Sprintf(`{"id":%s,"layer":%d,"hunks":`, quoteJSON(mf.ID), lid)
		}
		item := describeItem{head: head}
		if sk, ok := sketchByID[mf.ID]; ok && sk.Hunks != nil {
			item.sketch = sk.Hunks
		}
		items = append(items, item)
	}
	// Every file keeps its id line: reserve room for the bare lines of the
	// files after each one before a file spends budget on its hunk sketch.
	tail := make([]int, len(items)+1)
	for i := len(items) - 1; i >= 0; i-- {
		tail[i] = tail[i+1] + len(items[i].head) + len("[]}") + len(",\n")
	}
	var b strings.Builder
	b.WriteString("[")
	for i, item := range items {
		entry := item.head + hunksJSON(item.sketch) + "}"
		if b.Len()+len(entry)+tail[i+1]+closing > budget {
			entry = item.head + "[]}"
		} else if len(item.sketch) > 0 {
			withContent++
		}
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("\n")
		b.WriteString(entry)
	}
	b.WriteString("\n]")
	reviewable := 0
	for _, mf := range m.Files {
		if !isLockFile(mf.Path) {
			reviewable++
		}
	}
	return []byte(b.String()), withContent, reviewable - withContent
}

// describeContextName is the staged full describe context's filename.
const describeContextName = "describe-context.json"

// describeContextPayload fills the describe prompt's context slot within the
// context budget, with the same ladder as layering (layerindex.go):
//
//   - the full context fits: it rides inline, or stages as a file for
//     StagedFileReads harnesses (promptPayload);
//   - it does not fit and the harness can read staged files: the full
//     context (every hunk sketch) stages as a file, and the prompt carries a
//     budget-sized abridged context in which every file keeps its id, layer,
//     and title, with a note naming the staged full context;
//   - it does not fit and the harness cannot read files: the abridged
//     context rides inline alone, and the coverage it reports is what the
//     model actually sees.
//
// It returns the prompt value, the @inputs reference to grant for reads
// ("" when none), and the coverage the prompt carries.
func (p *Pipeline) describeContextPayload(runner AgentRunner, st stagedRun, bounded string, m DiffManifest, hydrated *changestack.LayersJSON, budget int) (inline, readRef string, with, elided int, err error) {
	full, fullWith, fullElided := describeContextJSON(bounded, m, hydrated)
	if len(full) <= budget {
		val, err := p.promptPayload(PassDescribe, runner, st, describeContextName, full)
		if err != nil {
			return "", "", 0, 0, err
		}
		if !strings.HasPrefix(val, "@") {
			return val, "", fullWith, fullElided, nil
		}
		return val, val, fullWith, fullElided, nil
	}
	if !canReadStagedFiles(runner) {
		head := describeAbridgeNote("") + "\n" + describeLayersJSON(hydrated) + "\n"
		trimmed, tWith, tElided := describeContextBounded(bounded, m, hydrated, budget-len(head), true)
		return head + string(trimmed), "", tWith, tElided, nil
	}
	ref, err := stagePromptPayload(st, describeContextName, full)
	if err != nil {
		return "", "", 0, 0, err
	}
	p.notePromptPayload(PassDescribe, describeContextName, full)
	p.opts.progress(fmt.Sprintf("describe: context is %d KiB, over the %d KiB budget; abridging and staging the full context", len(full)>>10, budget>>10))
	head := describeAbridgeNote(ref) + "\n" + describeLayersJSON(hydrated) + "\n"
	trimmed, _, _ := describeContextBounded(bounded, m, hydrated, budget-len(head), true)
	// The model can read the staged full context, so it has seen every sketch.
	return head + string(trimmed), ref, fullWith, fullElided, nil
}

// describeLayersJSON lists each layer once for the abridged describe context:
// the title and description that the compact per-file lines leave out.
func describeLayersJSON(hydrated *changestack.LayersJSON) string {
	type layer struct {
		ID          int    `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	layers := make([]layer, 0, len(hydrated.Layers))
	for _, l := range hydrated.Layers {
		layers = append(layers, layer{ID: l.ID, Title: l.Title, Description: l.Description})
	}
	raw, _ := json.Marshal(map[string]any{"layers": layers})
	return string(raw)
}

// describeAbridgeNote explains an abridged describe context. fullRef is the
// staged full context, or "" when this run cannot read it. The reference
// closes the note so a scanner for @paths never takes trailing punctuation.
func describeAbridgeNote(fullRef string) string {
	if fullRef == "" {
		return "Abridged to fit the context budget: each file keeps its id and layer, and the layers are listed once above; a file with an empty hunks list has no hunk sketch in this run, so summarize it from its layer."
	}
	return "Abridged to fit the context budget: each file keeps its id and layer, and the layers are listed once above; a file with an empty hunks list has its hunk sketch in the full context. Read the full context selectively with the file tools, one file per line, only where a summary needs its hunks. Full context: " + fullRef
}

// hunksJSON renders one file's hunk sketch as a JSON array.
func hunksJSON(hunks []json.RawMessage) string {
	var b strings.Builder
	b.WriteString("[")
	for i, h := range hunks {
		if i > 0 {
			b.WriteString(",")
		}
		b.Write(h)
	}
	b.WriteString("]")
	return b.String()
}

// describeFiles converts sanitized grouping files back to describe shape.
func describeFiles(files []GroupingFile) []DescribeFile {
	out := make([]DescribeFile, 0, len(files))
	for _, f := range files {
		out = append(out, DescribeFile{ID: f.ID, Summary: f.Summary, Summaries: f.Summaries})
	}
	return out
}

// stagedLayersPath locates the staged layers copy for passes that run
// after grouping (describe reads it; restoreLayers re-adopts it).
func stagedLayersPath(st stagedRun) (string, error) {
	path := filepath.Join(st.InputsDir, "layers.json")
	if !fileExists(path) {
		return "", fmt.Errorf("staged layers not found (layering must land first)")
	}
	return path, nil
}
