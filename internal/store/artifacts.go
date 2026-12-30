package store

import (
	"context"
	"fmt"

	"go.laravel.com/db"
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
	ctx := d.bind(context.Background())
	if _, err := db.Table("pipeline_artifacts").UpsertSet(ctx,
		[]db.Values{{"run_row_id": runRowID, "kind": kind, "json": string(content)}},
		[]string{"run_row_id", "kind"},
		db.Values{"json": db.Excluded("json"), "updated_at": db.Raw("unixepoch()")},
	); err != nil {
		return fmt.Errorf("store: set %s artifact of run %d: %w", kind, runRowID, err)
	}
	return nil
}

// GetRunArtifact returns the stored artifact document for one run row, or
// ErrNotFound.
func (d *DB) GetRunArtifact(runRowID int64, kind string) ([]byte, error) {
	content, err := db.Table("pipeline_artifacts").
		Where("run_row_id", "=", runRowID).
		Where("kind", "=", kind).
		Value[string](d.bind(context.Background()), "json")
	if err != nil {
		return nil, fmt.Errorf("store: get %s artifact of run %d: %w", kind, runRowID, notFound(err))
	}
	return []byte(content), nil
}

// LatestRunArtifact returns the project's newest run row that carries the
// given artifact kind, with the artifact content, or ErrNotFound when no
// run has content. Runs are ordered newest-first; errored runs with partial
// content (layers done, a later pass failed) still serve.
func (d *DB) LatestRunArtifact(projectID, kind string) (PipelineRun, []byte, error) {
	row, err := db.Table("pipeline_runs as r").
		Join("pipeline_artifacts as a", "a.run_row_id", "=", "r.id").
		Select("r.*", "a.json").
		Where("a.kind", "=", kind).
		Where("r.project_id", "=", projectID).
		OrderByDesc("r.created_at").
		OrderByDesc("r.id").
		First[latestArtifactRow](d.bind(context.Background()))
	if err != nil {
		if db.IsNotFound(err) {
			return PipelineRun{}, nil, ErrNotFound
		}
		return PipelineRun{}, nil, fmt.Errorf("store: latest %s artifact of %s: %w", kind, projectID, err)
	}
	return row.run(), []byte(row.JSON), nil
}

// latestArtifactRow is a run row joined with its artifact document.
type latestArtifactRow struct {
	runModel
	JSON string `db:"json"`
}
