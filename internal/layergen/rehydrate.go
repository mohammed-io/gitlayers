package layergen

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mohammed-io/letsreview/internal/changestack"
)

// ErrNotRehydratable reports a stored run that cannot be rebuilt into a
// pipeline: no persisted state, a state belonging to another run, or a
// snapshot that no longer verifies. Callers must refuse the retry rather
// than start the run over.
var ErrNotRehydratable = errors.New("stored run cannot be rehydrated")

// Rehydrate rebuilds the pipeline of the repo's persisted run so a lone-pass
// retry can re-run one pass against that run's own immutable snapshot after
// a restart. wantDiffHash, when non-empty, must match the persisted diff
// hash: a state file written by another run is never adopted.
//
// Passes persisted as running belonged to a process that no longer exists;
// they come back failed so they are retryable. Every other pass keeps its
// persisted status, and the artifacts the run produced stay the run's
// result, so a retry of one pass leaves the rest untouched.
func Rehydrate(opts Options, wantDiffHash string) (*Pipeline, error) {
	p := NewPipeline(opts)
	if p.statePath == "" {
		return nil, fmt.Errorf("%w: no repository state path", ErrNotRehydratable)
	}
	state, err := LoadPersistedState(p.statePath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotRehydratable, err)
	}
	if state.RunID == "" || (wantDiffHash != "" && state.DiffHash != wantDiffHash) {
		return nil, fmt.Errorf("%w: persisted state belongs to another run", ErrNotRehydratable)
	}
	snap, rawDiff, err := loadRunSnapshot(opts.OutDir, state.RunID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotRehydratable, err)
	}
	st, reviewCtx, manifest, err := p.stageInputsFromRaw(string(rawDiff), snap)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotRehydratable, err)
	}
	defer st.remove()

	layerByFile, layerDiagrams, err := restoredGrouping(state.Artifacts)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotRehydratable, err)
	}

	p.mu.Lock()
	p.passes = restorePasses(p.passes, state.Passes)
	p.result = restoreResult(state.Artifacts)
	p.snapshot = snap
	p.diffHash = snap.DiffHash
	p.reviewCtx = reviewCtx
	p.manifest = manifest
	p.reg = buildEvidenceRegistry(reviewCtx)
	p.layerByFile = layerByFile
	p.layerDiagrams = layerDiagrams
	p.mu.Unlock()
	return p, nil
}

// loadRunSnapshot reads one run's snapshot and its exact diff bytes, and
// verifies the bytes against the snapshot's identity.
func loadRunSnapshot(outDir, runID string) (RunSnapshot, []byte, error) {
	dir := RunArtifactDir(outDir, runID)
	raw, err := os.ReadFile(filepath.Join(dir, "snapshot.json"))
	if err != nil {
		return RunSnapshot{}, nil, err
	}
	var snap RunSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return RunSnapshot{}, nil, err
	}
	if snap.RunID != runID {
		return RunSnapshot{}, nil, fmt.Errorf("snapshot names run %q, not %q", snap.RunID, runID)
	}
	diff, err := os.ReadFile(filepath.Join(dir, "review.diff"))
	if err != nil {
		return RunSnapshot{}, nil, err
	}
	if err := verifySnapshotBytes(snap, diff); err != nil {
		return RunSnapshot{}, nil, err
	}
	return snap, diff, nil
}

// restorePasses adopts the persisted pass states in pipeline order. A pass
// persisted as running is failed: nothing is running it any more.
func restorePasses(template []PassState, persisted []PassState) []PassState {
	byName := make(map[PassName]PassState, len(persisted))
	for _, ps := range persisted {
		byName[ps.Name] = ps
	}
	out := make([]PassState, 0, len(template))
	for _, t := range template {
		ps, ok := byName[t.Name]
		// The current configuration decides whether a pass exists: a
		// disabled pass stays disabled, and a pass persisted as disabled
		// that is enabled now starts from its template (pending).
		if !ok || t.Status == PassDisabled || ps.Status == PassDisabled {
			out = append(out, t)
			continue
		}
		if ps.Status == PassRunning {
			ps.Status = PassFailed
			ps.Error = "interrupted: server restarted while the pass was running"
		}
		out = append(out, ps)
	}
	return out
}

// restoreResult keeps only the artifacts that still exist on disk.
func restoreResult(artifacts map[string]ArtifactInfo) Result {
	pick := func(key string) string {
		if info, ok := artifacts[key]; ok && fileExists(info.Path) {
			return info.Path
		}
		return ""
	}
	return Result{
		LayersPath:   pick("layers"),
		SecurityPath: pick("security"),
		ReviewPath:   pick("review"),
		FindingsPath: pick("findings"),
		DepsPath:     pick("deps"),
	}
}

// restoredGrouping re-derives the layer-by-file map from the persisted
// layers artifact and the sequence diagrams from the persisted findings,
// the two in-memory facts a lone-pass retry needs to map its findings.
func restoredGrouping(artifacts map[string]ArtifactInfo) (map[string]int, []changestack.LayerDiagramsIn, error) {
	layerByFile := map[string]int{}
	if info, ok := artifacts["layers"]; ok && fileExists(info.Path) {
		raw, err := os.ReadFile(info.Path)
		if err != nil {
			return nil, nil, err
		}
		layers, err := changestack.LoadLayersJSONReader(string(raw))
		if err != nil {
			return nil, nil, fmt.Errorf("persisted layers invalid: %w", err)
		}
		for _, l := range layers.Layers {
			for _, f := range l.Files {
				layerByFile[f.Path] = l.ID
			}
		}
	}
	var diagrams []changestack.LayerDiagramsIn
	if info, ok := artifacts["findings"]; ok && fileExists(info.Path) {
		raw, err := os.ReadFile(info.Path)
		if err != nil {
			return nil, nil, err
		}
		var merged struct {
			Diagrams []changestack.LayerDiagramsIn `json:"diagrams"`
		}
		if err := json.Unmarshal(raw, &merged); err != nil {
			return nil, nil, fmt.Errorf("persisted findings invalid: %w", err)
		}
		diagrams = merged.Diagrams
	}
	return layerByFile, diagrams, nil
}
