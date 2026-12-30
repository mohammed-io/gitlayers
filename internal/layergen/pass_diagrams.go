package layergen

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/mohammed-io/letsreview/internal/changestack"
)

//go:embed prompts/diagrams.txt
var diagramsPrompt string

// DiagramsPass draws grounded flows from the staged layer parts. File-reference
// runners (agy) draw every part in one batch; inline runners draw one batch
// per layer part through the shared batch runner.
type DiagramsPass struct{}

func (DiagramsPass) Name() PassName { return PassDiagrams }
func (DiagramsPass) Title() string  { return "Diagrams" }
func (DiagramsPass) Label() string  { return "diagrams" }

func (DiagramsPass) Run(ctx context.Context, env passEnv) error {
	p, st := env.p, env.st
	runner := p.execFor(PassDiagrams, env.runners[PassDiagrams])
	p.startPass(PassDiagrams)
	covered := 0
	defer func() { p.emitCoverage(PassDiagrams, covered, reviewableFileCount(p.reviewCtx.Files)-covered) }()
	batches, err := p.layerBatches(st)
	if err != nil {
		p.failPassSoft(PassDiagrams, err)
		return nil
	}
	layers := map[int]bool{}
	files := map[string]bool{}
	for _, batch := range batches {
		layers[batch.LayerID] = true
		for id := range batch.Files {
			files[id] = true
		}
	}
	var drawn []changestack.LayerDiagramsIn
	if isAgyRunner(runner) {
		// One batch: a single prompt references every staged part.
		tasks := []batchTask{{
			Label:  "all layers",
			Prompt: func() (string, error) { return p.layerPassPrompt(runner, st, PassDiagrams, diagramsPrompt, batches) },
			Decode: func(raw string) (string, error) {
				body, err := extractJSON(raw)
				if err != nil {
					return "", err
				}
				result, err := DecodeDiagrams(body, layers)
				if err != nil {
					return "", err
				}
				return decodeJSONResult(result)
			},
		}}
		results := p.runBatches(ctx, runner, PassDiagrams, tasks, func(string) {})
		if results[0].Err != nil {
			p.failPassSoft(PassDiagrams, results[0].Err)
			return nil
		}
		if err := json.Unmarshal([]byte(results[0].Result), &drawn); err != nil {
			p.failPassSoft(PassDiagrams, err)
			return nil
		}
		covered = len(files)
	} else {
		// Inline runners: one batch per layer part, diagrams merged per layer.
		// A failing batch is a diagnostic; the pass fails only when nothing was
		// drawn at all.
		tasks := make([]batchTask, 0, len(batches))
		for i, batch := range batches {
			batch := batch
			tasks = append(tasks, batchTask{
				Label:  fmt.Sprintf("%d/%d %s", i+1, len(batches), batch.Title),
				Prompt: func() (string, error) { return p.layerBatchPrompt(runner, st, PassDiagrams, diagramsPrompt, batch) },
				Decode: func(raw string) (string, error) {
					body, err := extractJSON(raw)
					if err != nil {
						return "", err
					}
					result, err := DecodeDiagrams(body, map[int]bool{batch.LayerID: true})
					if err != nil {
						return "", err
					}
					return decodeJSONResult(result)
				},
			})
		}
		results := p.runBatches(ctx, runner, PassDiagrams, tasks, func(string) {})
		byLayer := map[int]*changestack.LayerDiagramsIn{}
		failures := 0
		for i, res := range results {
			if res.Err != nil {
				failures++
				p.opts.progress(fmt.Sprintf("diagrams batch %s: %v", tasks[i].Label, res.Err))
				continue
			}
			var part []changestack.LayerDiagramsIn
			if err := json.Unmarshal([]byte(res.Result), &part); err != nil {
				failures++
				continue
			}
			for _, ld := range part {
				if existing, ok := byLayer[ld.LayerID]; ok {
					existing.Diagrams = append(existing.Diagrams, ld.Diagrams...)
					if existing.Screens == nil {
						existing.Screens = ld.Screens
					}
					continue
				}
				byLayer[ld.LayerID] = &ld
			}
			for id := range batches[i].Files {
				files[id] = true
			}
		}
		for _, ld := range byLayer {
			drawn = append(drawn, *ld)
		}
		covered = len(files)
		if len(drawn) == 0 && failures == len(batches) {
			p.failPassSoft(PassDiagrams, fmt.Errorf("diagrams: all %d batches failed", len(batches)))
			return nil
		}
	}
	p.mu.Lock()
	p.layerDiagrams = drawn
	p.mu.Unlock()
	if err := p.doMerge(); err != nil {
		p.failPassSoft(PassDiagrams, fmt.Errorf("publish diagrams: %w", err))
		return nil
	}
	p.finishPass(PassDiagrams)
	p.opts.progress(fmt.Sprintf("diagrams drawn for %d layers", len(drawn)))
	return nil
}
