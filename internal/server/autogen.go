package server

import (
	"context"
	"errors"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/runner"
)

// WithAutoGenerate enables automatic layer generation for reviews that are
// opened or joined (see AutoGenerate). Off unless set: the CLI turns it on
// by default and off with --generate-layers=false.
func WithAutoGenerate(enabled bool) Option {
	return func(s *Server) { s.autoGenerate = enabled }
}

// AutoGenerate starts background generation for the project when automatic
// generation is enabled. It reports whether a run was started (or is
// already live). Nothing starts when the diff is empty, or when the branch
// already has any run: completed, in flight, failed, cancelled, or stale
// after the diff changed. Only an explicit regenerate runs again.
func (s *Server) AutoGenerate(ctx context.Context, projectID string) (bool, error) {
	if !s.autoGenerate {
		return false, nil
	}
	project, ok := s.project(projectID)
	if !ok {
		return false, errors.New("project not found")
	}
	opts, err := s.pipelineOptions()
	if err != nil {
		return false, err
	}
	withDiff, err := withSnapshotDiffFile(project.RepoPath, opts)
	if err != nil {
		return false, err
	}
	res, err := s.Runner.Start(ctx, runner.StartSpec{ProjectID: projectID, Harness: withDiff, Auto: true})
	if err != nil {
		return false, err
	}
	return !res.Skipped, nil
}

// autoGenerateInBackground runs AutoGenerate off the request path, so an
// open or join answers without waiting for the diff scope or the first
// pass. Expected no-op outcomes (empty diff, a run already live, shutdown)
// are not logged as failures.
func (s *Server) autoGenerateInBackground(projectID string, enabled bool) {
	if !s.autoGenerate || !enabled {
		return
	}
	go func() {
		_, err := s.AutoGenerate(context.Background(), projectID)
		switch {
		case err == nil,
			errors.Is(err, layergen.ErrEmptyDiff),
			errors.Is(err, runner.ErrAlreadyStarting),
			errors.Is(err, runner.ErrDraining):
		default:
			Log.Warn("auto generate", "project", projectID, "err", err)
		}
	}()
}
