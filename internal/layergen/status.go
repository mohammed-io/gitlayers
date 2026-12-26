package layergen

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/mohammed-io/letsreview/internal/changestack"
)

// PassName identifies one review pipeline pass.
type PassName string

// Pipeline passes. Layering runs first and alone; describe, security,
// review, and diagrams run concurrently afterward. Describe writes hunk
// and file summaries plus the overview; diagrams independently maps flows.
// A layer failure prevents downstream analysis from starting.
const (
	PassLayers   PassName = "layers"
	PassDescribe PassName = "describe"
	PassSecurity PassName = "security"
	PassReview   PassName = "review"
	PassDiagrams PassName = "diagrams"
	// PassDeps is the deterministic dependency check over changed lockfiles.
	PassDeps PassName = "deps"
	// Second-opinion corroboration runners (not part of the visible
	// pass state machine; they never veto or inflate primary findings).
	PassSecuritySecond PassName = "security-second"
	PassReviewSecond   PassName = "review-second"
)

// PassStatus is the lifecycle of a single pass.
type PassStatus string

const (
	// PassPending means the pass has not started yet (waiting on an
	// upstream pass, or never attempted).
	PassPending PassStatus = "pending"
	// PassRunning means the agent harness is executing the pass now.
	PassRunning PassStatus = "running"
	// PassDone means the pass wrote a validated artifact.
	PassDone PassStatus = "done"
	// PassFailed means the pass errored or produced invalid JSON. It can
	// be retried without re-running upstream passes that already succeeded.
	PassFailed PassStatus = "failed"
	// PassIdle is the overall state when no pass has ever been attempted.
	PassIdle PassStatus = "idle"
	// PassDisabled marks a pass the configuration switched off. It is kept
	// in the pipeline's pass list so pass positions stay fixed, but it never
	// runs, is left out of snapshots and does not count toward overall
	// completion.
	PassDisabled PassStatus = "disabled"
)

// Title returns the pass's human-readable display name. The pass registry
// (the five pass objects, see pass.go) is the single source of truth —
// display names are data on the pass, never duplicated at call sites.
// Unknown names (second-opinion runners) fall back to their raw name.
func (n PassName) Title() string {
	if pass, ok := passByName[n]; ok {
		return pass.Title()
	}
	return string(n)
}

// PassState is the observable state of one pipeline pass: its lifecycle,
// which harness/model ran it, how long it took, and the failure (if any).
type PassState struct {
	Name       PassName   `json:"name"`
	Title      string     `json:"title"`
	Status     PassStatus `json:"status"`
	Harness    string     `json:"harness"`
	Model      string     `json:"model"`
	Attempt    int        `json:"attempt"`
	StartedAt  time.Time  `json:"startedAt,omitempty"`
	FinishedAt time.Time  `json:"finishedAt,omitempty"`
	DurationMs int64      `json:"durationMs"`
	Error      string     `json:"error,omitempty"`
	// Lifecycle (pipeline_pass_states, see store.PassState*): State is the
	// explicit state machine (not_started, starting, completed, failed).
	// Status above is unchanged. The timestamps are the entry time of each
	// state; LastProgressHeartbeatAt is refreshed while the pass is
	// starting. Empty/nil when the pass has no persisted lifecycle.
	State                   string     `json:"state,omitempty"`
	NotStartedAt            *time.Time `json:"notStartedAt,omitempty"`
	StartingAt              *time.Time `json:"startingAt,omitempty"`
	CompletedAt             *time.Time `json:"completedAt,omitempty"`
	FailedAt                *time.Time `json:"failedAt,omitempty"`
	LastProgressHeartbeatAt *time.Time `json:"lastProgressHeartbeatAt,omitempty"`
	// Stalled is true while the pass is starting and its progress heartbeat
	// is older than the stall threshold: no live owner is advancing it.
	// Derived from the persisted lifecycle when the snapshot is built.
	Stalled bool `json:"stalled"`
	// BatchesDone and BatchesTotal count the pass's model batches: settled
	// (reused or finished) against planned. Zero for steps that run no batch.
	BatchesDone  int `json:"batchesDone"`
	BatchesTotal int `json:"batchesTotal"`
}

// Duration reports how long the pass ran (or has been running).
func (p PassState) Duration() time.Duration {
	if p.DurationMs > 0 {
		return time.Duration(p.DurationMs) * time.Millisecond
	}
	if !p.StartedAt.IsZero() {
		return time.Since(p.StartedAt)
	}
	return 0
}

// PipelineStatus is the JSON snapshot served to the UI: per-pass states plus
// the derived overall state. DiffHash identifies the diff the run was
// generated from (provenance); RunID identifies the immutable snapshot a
// retry reuses. Stale is filled in by the server when the live diff no
// longer matches that hash.
type PipelineStatus struct {
	Overall   PassStatus  `json:"overall"`
	Passes    []PassState `json:"passes"`
	UpdatedAt time.Time   `json:"updatedAt"`
	DiffHash  string      `json:"diffHash,omitempty"`
	RunID     string      `json:"runId,omitempty"`
	Stale     *bool       `json:"stale,omitempty"`
}

// Pipeline runs the five review passes, recording a PassState per
// pass. It is the state machine behind `letsreview layers` and the server's
// background generation: the UI polls Snapshot while passes run, and Retry
// re-runs from a failed (or chosen) pass without redoing upstream work.
type Pipeline struct {
	mu sync.Mutex
	// mergeMu orders snapshot reads and publication so an older partial
	// merge cannot overwrite a newer complete artifact during a retry.
	mergeMu sync.Mutex
	opts    Options
	// impls are the five pass objects in pipeline order (pass.go). All
	// mutable state stays on the Pipeline — the passes are stateless
	// strategies orchestrated through the Pass interface.
	impls  []Pass
	passes []PassState
	// result accumulates artifact paths as passes complete so a retry keeps
	// upstream outputs.
	result Result
	done   bool
	runErr error
	// diffHash fingerprints the diff this run is generating from, and
	// statePath is where the state machine persists (<repo>/.git/letsreview/
	// state.json). statePath is empty when there is no repo path (tests).
	diffHash  string
	statePath string
	// reviewCtx is the Go-built trusted manifest for the current staged
	// diff; manifest is its grouping-enforcement projection; reg indexes
	// the evidence IDs candidates may cite. layerByFile is the validated
	// grouping; securityCands/reviewCands hold validated (reconciled)
	// candidates so findings can be re-published with final layer IDs.
	// Anything that does not exist in these is rejected, never repaired.
	reviewCtx     *ReviewContext
	manifest      DiffManifest
	reg           *evidenceRegistry
	layerByFile   map[string]int
	securityCands []Candidate
	reviewCands   []Candidate
	// layerDiagrams holds the sequence diagrams from the diagrams pass,
	// merged into findings-output.json at doMerge time.
	layerDiagrams []changestack.LayerDiagramsIn
	// snapshot is the immutable identity of the run that owns the current
	// artifacts; retries reuse its persisted bytes instead of re-rendering
	// a possibly-changed working tree.
	snapshot RunSnapshot
	// inputsMu guards the per-invocation input registry (QALAMIO-65):
	// stagedInputs holds the payload files promptPayload staged per pass
	// since that pass's last invocation, and invocationSeq counts a pass's
	// invocations (1-based). The parallel tier runs four passes on one
	// Pipeline, so every touch is mutex-guarded and scoped by pass.
	inputsMu      sync.Mutex
	stagedInputs  map[PassName][]PassInputFile
	invocationSeq map[PassName]int
	// passCancels holds the cancel function of every pass currently in
	// flight (see runPass), so one pass can be stopped without the run.
	passCancels map[PassName]context.CancelFunc
	// partial holds the candidates a review or security collection has
	// published batch by batch so far (see publishBatchFindings).
	partial map[PassName][]Candidate
}

// NewPipeline builds the state machine for one run. All passes start pending.
func NewPipeline(opts Options) *Pipeline {
	runners := opts.runners("", "")
	p := &Pipeline{opts: opts, impls: pipelinePasses(),
		stagedInputs:  map[PassName][]PassInputFile{},
		invocationSeq: map[PassName]int{},
	}
	p.passes = make([]PassState, 0, len(p.impls))
	for _, pass := range p.impls {
		name := pass.Name()
		r := runners[name]
		status := PassPending
		if opts.passDisabled(name) {
			status = PassDisabled
		}
		p.passes = append(p.passes, PassState{
			Name:    name,
			Title:   pass.Title(),
			Status:  status,
			Harness: harnessDisplayName(r.Bin),
			Model:   r.Model,
		})
	}
	if opts.RepoPath != "" {
		p.statePath = DefaultStatePath(opts.RepoPath)
	}
	return p
}

// visiblePasses drops disabled passes: they are neither shown in snapshots
// nor counted toward the overall state.
func visiblePasses(passes []PassState) []PassState {
	out := make([]PassState, 0, len(passes))
	for _, s := range passes {
		if s.Status != PassDisabled {
			out = append(out, s)
		}
	}
	return out
}

// PassEnabled reports whether the pipeline runs pass name. Disabled passes
// (and passes this pipeline does not have) never run.
func (p *Pipeline) PassEnabled(name PassName) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.passes {
		if s.Name == name {
			return s.Status != PassDisabled
		}
	}
	return false
}

// Snapshot returns a deep copy of the current per-pass states plus the
// derived overall state. Safe for concurrent use by HTTP handlers.
func (p *Pipeline) Snapshot() PipelineStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := visiblePasses(p.passes)
	return PipelineStatus{
		Overall:   overallOf(out),
		Passes:    out,
		UpdatedAt: time.Now().UTC(),
		DiffHash:  p.diffHash,
		RunID:     p.snapshot.RunID,
	}
}

// Running reports whether a pass is currently executing.
func (p *Pipeline) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.passes {
		if s.Status == PassRunning {
			return true
		}
	}
	return false
}

// overallOf derives the pipeline state: running while any pass runs (a
// failed sibling must not mask in-flight work), done only when every pass
// is done, failed when something failed and nothing still runs, running
// while work remains after a completed prefix, idle when nothing was ever
// attempted, else pending.
func overallOf(all []PassState) PassStatus {
	passes := visiblePasses(all)
	failed, running, done, attempted := false, false, 0, false
	for _, s := range passes {
		if s.Attempt > 0 {
			attempted = true
		}
		switch s.Status {
		case PassFailed:
			failed = true
		case PassRunning:
			running = true
		case PassDone:
			done++
		}
	}
	switch {
	case running:
		return PassRunning
	case done == len(passes):
		return PassDone
	case failed:
		return PassFailed
	case done > 0:
		return PassRunning
	case attempted:
		return PassPending
	default:
		return PassIdle
	}
}

// FormatDuration renders a duration the way the CLI and UI show per-pass
// timings: "850ms", "12s", "3m41s".
func FormatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	s := int(d.Round(time.Second).Seconds())
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	return fmt.Sprintf("%dm%ds", s/60, s%60)
}
