package store

import (
	"context"
	"errors"
	"fmt"
)

// Artifact kinds for pipeline_artifacts (QALAMIO-54): the validated pass
// content the change-stack serves.
const (
	ArtifactLayers   = "layers"
	ArtifactFindings = "findings"
)

// SetRunArtifact stores one validated artifact document for a run row,
// replacing any previous content of the same kind (retry rewrites).
func (d *DB) SetRunArtifact(runRowID int64, kind string, content []byte) error {
	if kind != ArtifactLayers && kind != ArtifactFindings {
		return fmt.Errorf("store: unknown artifact kind %q", kind)
	}
	_, err := execRows(d.bind(context.Background()), `
		INSERT INTO pipeline_artifacts (run_row_id, kind, json) VALUES (?, ?, ?)
		ON CONFLICT(run_row_id, kind) DO UPDATE SET json = excluded.json, updated_at = unixepoch()
	`, runRowID, kind, string(content))
	if err != nil {
		return fmt.Errorf("store: set %s artifact of run %d: %w", kind, runRowID, err)
	}
	return nil
}

// GetRunArtifact returns the stored artifact document for one run row, or
// ErrNotFound.
func (d *DB) GetRunArtifact(runRowID int64, kind string) ([]byte, error) {
	content, err := selectRow[string](d.bind(context.Background()),
		`SELECT json FROM pipeline_artifacts WHERE run_row_id = ? AND kind = ?`,
		runRowID, kind,
	)
	if err != nil {
		return nil, fmt.Errorf("store: get %s artifact of run %d: %w", kind, runRowID, err)
	}
	return []byte(content), nil
}

// LatestRunArtifact returns the project's newest run row that carries the
// given artifact kind, with the artifact content, or ErrNotFound when no
// run has content. Runs are ordered newest-first; errored runs with partial
// content (layers done, a later pass failed) still serve.
func (d *DB) LatestRunArtifact(projectID, kind string) (PipelineRun, []byte, error) {
	row, err := selectRow[latestArtifactRow](d.bind(context.Background()), `
		SELECT `+runColumns+`, a.json
		FROM pipeline_runs r
		JOIN pipeline_artifacts a ON a.run_row_id = r.id AND a.kind = ?
		WHERE r.project_id = ?
		ORDER BY r.created_at DESC, r.id DESC
		LIMIT 1
	`, kind, projectID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return PipelineRun{}, nil, ErrNotFound
		}
		return PipelineRun{}, nil, fmt.Errorf("store: latest %s artifact of %s: %w", kind, projectID, err)
	}
	return row.run(), []byte(row.JSON), nil
}

// latestArtifactRow is a run row joined with its artifact document.
type latestArtifactRow struct {
	runRow
	JSON string `db:"json"`
}
