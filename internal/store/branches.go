package store

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Branch mirrors schema §1 branches. Branches are first-class rows keyed by
// (project_id, name): pipeline runs — and comments in a later ticket —
// reference them, and deleting a branch cascades its runs.
type Branch struct {
	ID         int64
	ProjectID  string
	Name       string
	CreatedAt  time.Time
	LastSeenAt time.Time
}

// branchModel is the Laravel model of a branches row; timestamps are Unix
// seconds.
type branchModel struct {
	model.Model
	ID         int64  `db:"id"`
	ProjectID  string `db:"project_id"`
	Name       string `db:"name"`
	CreatedAt  int64  `db:"created_at"`
	LastSeenAt int64  `db:"last_seen_at"`
}

func (branchModel) TableName() string { return "branches" }

func (r branchModel) branch() Branch {
	return Branch{
		ID:         r.ID,
		ProjectID:  r.ProjectID,
		Name:       r.Name,
		CreatedAt:  time.Unix(r.CreatedAt, 0).UTC(),
		LastSeenAt: time.Unix(r.LastSeenAt, 0).UTC(),
	}
}

// UpsertBranch registers name under projectID: the first call creates the
// row, later calls refresh last_seen_at. Idempotent per (project_id, name);
// an unknown project violates the foreign key and errors.
func (d *DB) UpsertBranch(projectID, name string) (Branch, error) {
	ctx := d.bind(context.Background())
	if _, err := db.Table("branches").UpsertSet(ctx,
		[]db.Values{{"project_id": projectID, "name": name}},
		[]string{"project_id", "name"},
		db.Values{"last_seen_at": db.Raw("unixepoch()")},
	); err != nil {
		return Branch{}, fmt.Errorf("store: upsert branch %q of %s: %w", name, projectID, err)
	}
	return d.GetBranch(projectID, name)
}

// GetBranch returns the branch row for (projectID, name), or ErrNotFound.
func (d *DB) GetBranch(projectID, name string) (Branch, error) {
	row, err := model.Query[branchModel]().
		Where("project_id", "=", projectID).
		Where("name", "=", name).
		First(d.bind(context.Background()))
	if err != nil {
		return Branch{}, fmt.Errorf("store: branch %q of %s: %w", name, projectID, notFound(err))
	}
	return row.branch(), nil
}
