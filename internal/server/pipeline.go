package server

import (
	"context"
	"errors"
	"fmt"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"io"
	"net/http"
	"os"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/runner"
	"github.com/mohammed-io/letsreview/internal/store"
)

// debugPipeline enables per-request branch tracing on the boot prune
// (stderr). Opt-in via LETSREVIEW_PIPELINE_DEBUG=1. The snapshot
// reconstruction tracing lives in internal/server/pipeline behind the
// same opt-in.
var debugPipeline = os.Getenv("LETSREVIEW_PIPELINE_DEBUG") == "1"

// The review-pipeline run lifecycle — at most one live *layergen.Pipeline
// per project, its admission, run rows, retries and shutdown — lives in
// internal/runner (Server.Runner), and the snapshot reconstruction the UI
// polls lives in internal/server/pipeline (Server.Pipeline). This file
// keeps the HTTP surface (start/retry/stop/log/inputs/status) as thin
// delegation. Pipelines start at boot with --generate-layers or on demand
// through the retry endpoint; the UI polls the snapshot and shows
// generating/failed states with per-pass timings and a retry action.

// WithPipelineOptions templates on-demand pipeline runs with fixed options.
func WithPipelineOptions(opts layergen.Options) Option {
	return WithPipelineOptionsFunc(func() (layergen.Options, error) { return opts, nil })
}

// WithPipelineOptionsFunc resolves the on-demand pipeline template at every
// run, so saved config (harness/model/effort per pass, timeout) applies to
// the next run without a restart. RepoPath/BaseRef/OutDir are filled per
// project.
func WithPipelineOptionsFunc(resolve func() (layergen.Options, error)) Option {
	return func(s *Server) { s.pipelineOpts = resolve }
}

// pipelineOptions returns the current on-demand pipeline template.
func (s *Server) pipelineOptions() (layergen.Options, error) {
	if s.pipelineOpts == nil {
		return layergen.Options{}, nil
	}
	return s.pipelineOpts()
}

// StartPipeline creates the project's pipeline and runs it in the
// background — a thin delegation to the run manager (Server.Runner), which
// owns admission, the run row, the callbacks and the run goroutine. A
// second call while a run is in flight is a no-op returning the live pipe.
// An empty review scope (no differences, whitespace-trimmed) starts
// nothing and returns ErrEmptyDiff: callers skip the pipeline instead of
// failing it. Draining returns runner.ErrDraining.
func (s *Server) StartPipeline(ctx context.Context, projectID string, opts layergen.Options) (*layergen.Pipeline, error) {
	if project, ok := s.project(projectID); ok {
		withDiff, err := withSnapshotDiffFile(project.RepoPath, opts)
		if err != nil {
			return nil, err
		}
		opts = withDiff
	}
	opts.OnPassSession = s.recordPassSessions(projectID, pipelineDiffHash(ctx, opts), opts.OnPassSession)
	res, err := s.Runner.Start(ctx, runner.StartSpec{ProjectID: projectID, Harness: opts})
	if err != nil {
		return nil, err
	}
	return res.Pipe, nil
}

// layersReadyFor reports whether the layers artifact reflects the current
// diff — thin delegation to the pipeline service.
func (s *Server) layersReadyFor(projectID, layersPath, diffHash string) bool {
	return s.Pipeline.LayersReady(projectID, layersPath, diffHash)
}

// stackArtifactDir resolves the LEGACY shared artifact directory for a
// project — thin delegation to the pipeline service.
func (s *Server) stackArtifactDir(projectID string) (string, bool) {
	return s.Pipeline.StackArtifactDir(projectID)
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func (s *Server) pipelineFor(r *web.Request, projectID string) *web.Response {
	if _, ok := s.project(projectID); !ok {
		return errorResponse(http.StatusNotFound, errors.New("project not found"))
	}
	snapshot := s.Pipeline.Snapshot(projectID)
	s.Pipeline.MarkStale(r.Context(), projectID, &snapshot)
	return jsonResponse(http.StatusOK, snapshot)
}

// reviewIsStale reports whether the generated review is behind the code.
func (s *Server) reviewIsStale(ctx context.Context, projectID string) bool {
	snapshot := s.Pipeline.Snapshot(projectID)
	s.Pipeline.MarkStale(ctx, projectID, &snapshot)
	return snapshot.Stale != nil && *snapshot.Stale
}

// hasStoredRun reports whether the project has any pipeline run row. A
// read failure counts as "has one": the retry then refuses to start over.
func (s *Server) hasStoredRun(projectID string) bool {
	runs, err := s.store.db.ListRuns(projectID, 1)
	return err != nil || len(runs) > 0
}

func (s *Server) pipelineRetryFor(r *web.Request, projectID string) *web.Response {
	if _, ok := s.project(projectID); !ok {
		return errorResponse(http.StatusNotFound, errors.New("project not found"))
	}
	var req struct {
		Pass string `json:"pass"`
		// Mode is "continue" (run only the batches without a successful
		// result) or "retry" (discard the pass's batches and run them all).
		// Absent means retry, the pass button's long-standing meaning.
		Mode string `json:"mode"`
	}
	_ = bindJSON(r, 0, &req)
	if err := validateBoundForm(r.Context(), &req, rule.Field(&req.Mode, allowedStringsRule{
		message:    "retry mode must be continue or retry",
		allowed:    []string{"continue", "retry"},
		allowEmpty: true,
	})); err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	if err := validateBoundForm(r.Context(), &req, rule.Field(&req.Pass, allowedStringsRule{
		message:    "pass must be layers, describe, security, review, diagrams, or empty",
		allowed:    []string{"layers", "describe", "security", "review", "diagrams", "deps"},
		allowEmpty: true,
	})); err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	mode, err := runner.ParseRetryMode(req.Mode)
	if err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	from := layergen.PassName(req.Pass)

	if opts, err := s.pipelineOptions(); err == nil && from != "" && opts.DisabledPasses[from] {
		return errorResponse(http.StatusConflict, fmt.Errorf("pass %s is disabled in the configuration", from))
	}
	// A named pass retry never starts a new run once the project has one:
	// with no live pipeline it rebuilds the stored run (Runner.RetryPass).
	// Only a project with no run at all, or the Generate-shaped retry
	// (no pass, or layers), may start one.
	//
	// Regenerating a stale review also starts over: the idle pipeline still
	// held in memory has the old diff and the old step settings.
	live := s.Runner.Live(projectID)
	regenerate := from == layergen.PassLayers && live != nil && !live.Running() && s.reviewIsStale(r.Context(), projectID)
	if regenerate || live == nil && (from == "" || from == layergen.PassLayers || !s.hasStoredRun(projectID)) {
		// First run: act as the Generate button — unless there is nothing
		// to review, which is a no-op rather than a failure. The runner
		// fills RepoPath/BaseRef/OutDir from the project and defaults.
		opts, err := s.pipelineOptions()
		if err != nil {
			return errorResponse(http.StatusUnprocessableEntity, err)
		}
		pipe, err := s.StartPipeline(r.Context(), projectID, opts)
		if errors.Is(err, layergen.ErrEmptyDiff) {
			return jsonResponse(http.StatusOK, map[string]string{"status": "empty", "message": "no differences to review"})
		}
		if errors.Is(err, runner.ErrAlreadyStarting) {
			return errorResponse(http.StatusConflict, errors.New("a pipeline run is already starting"))
		}
		if err != nil || pipe == nil {
			return errorResponse(http.StatusInternalServerError, errors.New("could not start pipeline"))
		}
		return jsonResponse(http.StatusAccepted, map[string]string{"status": "started"})
	}
	if from == "" {
		// Resume-from-first-unfinished re-runs a tail of passes, so it
		// still needs the whole pipeline idle; the runner rejects with
		// the running pass's title while one is live.
		if err := s.Runner.RetryFrom(r.Context(), projectID); err != nil {
			var busy *runner.PassBusyError
			if errors.As(err, &busy) {
				return errorResponse(http.StatusConflict, busy)
			}
			return errorResponse(http.StatusServiceUnavailable, errors.New("server is shutting down"))
		}
		return jsonResponse(http.StatusAccepted, map[string]string{"status": "retrying"})
	}
	// Lone-pass retry: exactly one pass re-runs against the run's
	// immutable snapshot, even while a different pass is still running.
	// Only the target pass itself being live rejects the request.
	if err := s.Runner.RetryPassMode(r.Context(), projectID, from, mode); err != nil {
		var busy *runner.TargetPassBusyError
		switch {
		case errors.As(err, &busy):
			return errorResponse(http.StatusConflict, busy)
		case errors.Is(err, runner.ErrDraining):
			return errorResponse(http.StatusServiceUnavailable, errors.New("server is shutting down"))
		case errors.Is(err, layergen.ErrNotRehydratable), errors.Is(err, runner.ErrNoLiveRun), errors.Is(err, layergen.ErrPassDisabled):
			return errorResponse(http.StatusConflict, fmt.Errorf("pass %s cannot be retried: %w", from, err))
		default:
			return errorResponse(http.StatusInternalServerError, err)
		}
	}
	return jsonResponse(http.StatusAccepted, map[string]string{"status": "retrying", "pass": string(from), "mode": string(mode)})
}

func (s *Server) projectPipeline(r *web.Request) *web.Response {
	return s.pipelineFor(r, r.PathValue("projectID"))
}

type pipelinePassQuery struct {
	Pass string `json:"pass"`
}

func pipelinePassFromQuery(r *web.Request) (string, error) {
	var q pipelinePassQuery
	err := r.QueryInto(&q, rule.Field(&q.Pass, allowedStringsRule{
		message: "pass must be layers, describe, security, review, or diagrams",
		allowed: []string{"layers", "describe", "security", "review", "diagrams"},
	}))
	return q.Pass, err
}

// projectPipelineLog serves GET /api/projects/{projectID}/change-stack/
// pipeline/log?pass=<name> — the captured agent stdout of one pass of the
// project's newest run (CI-style logs, QALAMIO-52). The log carries every
// invocation within the pass: primary run, retry attempts, and corroborat-
// ing second opinions, each under its own header line. Pass is required;
// a pass that has not logged anything yet answers 404 so the UI can say
// "waiting for output".
func (s *Server) projectPipelineLog(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	if _, ok := s.project(projectID); !ok {
		return errorResponse(http.StatusNotFound, errors.New("project not found"))
	}
	pass, err := pipelinePassFromQuery(r)
	if err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	runs, err := s.store.db.ListRuns(projectID, 1)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, err)
	}
	if len(runs) == 0 {
		return errorResponse(http.StatusNotFound, errors.New("no pipeline run for project"))
	}
	run := runs[0]
	logRec, err := s.store.db.GetPassLog(run.ID, pass)
	if errors.Is(err, store.ErrNotFound) {
		return jsonResponse(http.StatusOK, map[string]any{
			"pass": pass, "runId": run.RunID, "state": run.State, "log": "", "truncated": false,
		})
	}
	if err != nil {
		return errorResponse(http.StatusInternalServerError, err)
	}
	return jsonResponse(http.StatusOK, map[string]any{
		"pass": pass, "runId": run.RunID, "state": run.State,
		"log": logRec.Log, "truncated": logRec.Truncated, "updatedAt": logRec.UpdatedAt,
	})
}

// projectPipelineInputs serves GET /api/projects/{projectID}/change-stack/
// pipeline/inputs?pass=<name> — the per-invocation input inspector
// (QALAMIO-65): every harness invocation's full inputs for one pass of the
// project's newest run — the rendered prompt, the resolved command line
// (bin + argv + working dir), and the staged payload files with their
// content. Captured at invocation start, immutable once written, so a
// running pass already answers with its live invocation. Pass is required;
// a pass with no captured invocation yet answers 200 with an empty list
// so the UI can render the collapsed section from the first paint.
func (s *Server) projectPipelineInputs(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	if _, ok := s.project(projectID); !ok {
		return errorResponse(http.StatusNotFound, errors.New("project not found"))
	}
	pass, err := pipelinePassFromQuery(r)
	if err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	runs, err := s.store.db.ListRuns(projectID, 1)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, err)
	}
	if len(runs) == 0 {
		return errorResponse(http.StatusNotFound, errors.New("no pipeline run for project"))
	}
	run := runs[0]
	invocations, err := s.store.db.GetPassInputs(run.ID, pass)
	if errors.Is(err, store.ErrNotFound) {
		return jsonResponse(http.StatusOK, map[string]any{
			"pass": pass, "runId": run.RunID, "state": run.State, "invocations": []any{},
		})
	}
	if err != nil {
		return errorResponse(http.StatusInternalServerError, err)
	}
	return jsonResponse(http.StatusOK, map[string]any{
		"pass": pass, "runId": run.RunID, "state": run.State, "invocations": invocations,
	})
}

// projectPipelineStop serves POST /api/projects/{projectID}/change-stack/
// pipeline/stop — gracefully stops the project's live pipeline run or
// lone-pass retry. Every tracked run context cancels; layergen SIGTERMs
// each harness process group (SIGKILL after a 3s grace), the affected
// passes fail with the cancellation reason, and the run lands in the
// store as errored — retryable like any other failure. Answers 409 when
// nothing is running.
func (s *Server) projectPipelineStop(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	if _, ok := s.project(projectID); !ok {
		return errorResponse(http.StatusNotFound, errors.New("project not found"))
	}
	// {"pass": "<name>"} stops that one pass; an empty body stops the run.
	var req struct {
		Pass string `json:"pass"`
	}
	err := validateJSON(r, 0, &req, rule.Field(&req.Pass, allowedStringsRule{
		message:    "pass must be layers, describe, security, review, or diagrams",
		allowed:    []string{"layers", "describe", "security", "review", "diagrams", "deps"},
		allowEmpty: true,
	}))
	if errors.Is(err, io.EOF) {
		// An empty body stops the whole run.
	} else if err != nil {
		var invalid *web.InputError
		if errors.As(err, &invalid) {
			return errorResponse(http.StatusBadRequest, err)
		}
		return errorResponse(http.StatusBadRequest, fmt.Errorf("decode stop request: %w", err))
	}
	if req.Pass != "" {
		pass := layergen.PassName(req.Pass)
		if err := s.Runner.CancelPass(projectID, pass); err != nil {
			return errorResponse(http.StatusConflict, fmt.Errorf("pass %s is not running", pass))
		}
		return jsonResponse(http.StatusAccepted, map[string]string{"status": "stopping", "pass": req.Pass})
	}
	if s.Runner.CancelProject(projectID) == 0 {
		return errorResponse(http.StatusConflict, errors.New("no pipeline run in progress"))
	}
	return jsonResponse(http.StatusAccepted, map[string]string{"status": "stopping"})
}

func (s *Server) projectPipelineRetry(r *web.Request) *web.Response {
	return s.pipelineRetryFor(r, r.PathValue("projectID"))
}
