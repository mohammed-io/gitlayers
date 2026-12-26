package layergen

import (
	"encoding/json"
	"fmt"
	"path/filepath"
)

// publishBatchFindings publishes the validated candidates of the batches that
// have finished so far, before the pass ends: the stored findings then show
// them on their lines while the step still runs. The accumulator lives for
// one collection, so a Continue run also publishes the batches it reused.
// The pass's final publish replaces the artifact with the reviewed set. IDs
// come from each candidate's identity, so a finding keeps its ID across
// publishes and nothing duplicates.
func (p *Pipeline) publishBatchFindings(pass PassName, batch []Candidate) error {
	if p.opts.OutDir == "" {
		// No output directory (a pipeline that only collects candidates):
		// there is nowhere to publish to.
		return nil
	}
	p.mu.Lock()
	if p.partial == nil {
		p.partial = map[PassName][]Candidate{}
	}
	p.partial[pass] = append(p.partial[pass], batch...)
	acc := p.partial[pass]
	layerByFile := p.layerByFile
	p.mu.Unlock()
	reg := p.reg
	diag := func(string) {}
	switch pass {
	case PassReview:
		raw, err := json.Marshal(reviewArtifact(mapReviewCandidates(acc, reg, layerByFile, diag)))
		if err != nil {
			return err
		}
		path := filepath.Join(p.runArtifactDir(), "review-output.json")
		if err := writeJSONFile(path, raw); err != nil {
			return err
		}
		p.setResult(Result{ReviewPath: path})
	case PassSecurity:
		raw, err := json.Marshal(securityArtifact(mapSecurityCandidates(acc, reg, layerByFile, diag)))
		if err != nil {
			return err
		}
		path := filepath.Join(p.runArtifactDir(), "security-output.json")
		if err := writeJSONFile(path, raw); err != nil {
			return err
		}
		p.setResult(Result{SecurityPath: path})
	default:
		return nil
	}
	if err := p.doMerge(); err != nil {
		return fmt.Errorf("publish %s findings: %w", pass, err)
	}
	return nil
}

// resetBatchFindings forgets the candidates published so far for a pass that
// starts collecting again.
func (p *Pipeline) resetBatchFindings(pass PassName) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.partial != nil {
		delete(p.partial, pass)
	}
}
