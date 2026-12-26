package layergen

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mohammed-io/letsreview/internal/changestack"
)

// DepsPass is the deterministic dependency check: it reads the changed
// lockfiles of the snapshot and reports the signals in deps.go. It calls no
// model, so it has no batches and no harness; a change without lockfiles
// completes at once.
type DepsPass struct{}

func (DepsPass) Name() PassName { return PassDeps }
func (DepsPass) Title() string  { return "Dependency check" }
func (DepsPass) Label() string  { return "deps" }

// depsOutput is deps-output.json: the findings the pass published, in the
// review findings shape so the merge handles them like any other finding.
type depsOutput struct {
	Findings []changestack.Finding `json:"findings"`
}

// Run analyses the lockfile sections of the staged diff and writes its
// findings for the merge. Its input is the snapshot, so a retry reports the
// same findings the run did.
func (DepsPass) Run(ctx context.Context, env passEnv) error {
	p := env.p
	st := env.st
	p.startPass(PassDeps)
	if strings.TrimSpace(st.LockSections) == "" {
		p.finishPass(PassDeps)
		p.opts.progress("no lockfile changed; dependency check has nothing to review")
		return nil
	}
	p.mu.Lock()
	layerByFile := p.layerByFile
	p.mu.Unlock()
	signals := analyzeDeps(st.LockSections)
	findings := make([]changestack.Finding, 0, len(signals))
	for _, s := range signals {
		findings = append(findings, changestack.Finding{
			ID:       depFindingID(s),
			Severity: s.Severity,
			File:     s.Path,
			Line:     s.Line,
			Title:    s.Title,
			Detail:   s.Detail,
			Status:   "Needs author action",
			Labels:   []string{"Dependencies"},
			LayerID:  layerByFile[s.Path],
			Question: s.Question,
		})
	}
	raw, err := json.Marshal(depsOutput{Findings: findings})
	if err != nil {
		return p.failPass(PassDeps, err)
	}
	depsPath := filepath.Join(p.runArtifactDir(), "deps-output.json")
	if err := writeJSONFile(depsPath, raw); err != nil {
		return p.failPass(PassDeps, err)
	}
	p.setResult(Result{DepsPath: depsPath})
	if err := p.doMerge(); err != nil {
		return p.failPass(PassDeps, fmt.Errorf("publish dependency findings: %w", err))
	}
	p.finishPass(PassDeps)
	p.opts.progress(fmt.Sprintf("dependency check: %d signal(s)", len(findings)))
	return nil
}

// depFindingID is stable for one signal: the same file, title and line give
// the same ID, so a re-run replaces rather than duplicates it.
func depFindingID(s depFinding) string {
	return "DEP-" + HashDiff(fmt.Sprintf("%s|%s|%d", s.Path, s.Title, s.Line))[:12]
}

// readDepsFindings loads the findings the deps pass published; an empty path
// means the pass found no lockfile change.
func readDepsFindings(path string) ([]changestack.Finding, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read dependency findings: %w", err)
	}
	var out depsOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("dependency findings invalid: %w", err)
	}
	return out.Findings, nil
}
