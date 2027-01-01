package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sync"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// projectTables are the tables that point at a project by ID.
var projectTables = []string{
	"branches", "pipeline_runs", "sessions", "summaries", "comments",
	"events", "pass_acp_sessions", "github_comment_deliveries",
}

// hashedID matches the IDs projects had before readable ones.
var hashedID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// registerMu keeps two registrations from picking the same free ID.
var registerMu sync.Mutex

// UpsertProjectAs is UpsertProject with a readable ID. A project already
// registered for this path and branch keeps its ID, so links stay valid even
// if the remote changes. One that still has a hashed ID is renamed, with
// everything that belongs to it. A new project gets slug, or slug~2, ~3, …
// when another checkout holds it.
func (d *DB) UpsertProjectAs(slug, path, branch, state string) (string, bool, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false, fmt.Errorf("store: resolve project path %q: %w", path, err)
	}
	registerMu.Lock()
	defer registerMu.Unlock()
	ctx := d.bind(context.Background())

	row, err := model.Query[projectModel]().Where("path", "=", abs).Where("branch", "=", branch).First(ctx)
	found := err == nil
	if err != nil && !errors.Is(notFound(err), ErrNotFound) {
		return "", false, fmt.Errorf("store: lookup project %s: %w", abs, err)
	}

	id := row.ID
	if !found || (slug != "" && hashedID.MatchString(id)) {
		next := projectIdentity(abs, branch)
		if slug != "" {
			if next, err = d.freeProjectID(slug); err != nil {
				return "", false, err
			}
		}
		if found {
			if err := d.renameProject(id, next); err != nil {
				return "", false, fmt.Errorf("store: rename project %s to %s: %w", id, next, err)
			}
		}
		id = next
	}

	if _, err := db.Table("projects").UpsertSet(ctx,
		[]db.Values{{"id": id, "path": abs, "branch": branch, "state": state}},
		[]string{"id"},
		db.Values{"state": db.Excluded("state"), "last_ping": db.Raw("unixepoch()")},
	); err != nil {
		return "", false, fmt.Errorf("store: upsert project %s: %w", abs, err)
	}
	return id, found, nil
}

func (d *DB) freeProjectID(slug string) (string, error) {
	for n, id := 2, slug; ; n, id = n+1, fmt.Sprintf("%s~%d", slug, n) {
		taken, err := model.Query[projectModel]().Where("id", "=", id).Exists(d.bind(context.Background()))
		if err != nil {
			return "", fmt.Errorf("store: lookup project %s: %w", id, err)
		}
		if !taken {
			return id, nil
		}
	}
}

// renameProject moves a project and its rows to a new ID in one transaction.
// Foreign keys are checked at commit, when both sides agree again.
func (d *DB) renameProject(from, to string) error {
	return d.inTx(func(ctx context.Context) error {
		if _, err := db.Exec(ctx, "PRAGMA defer_foreign_keys = ON"); err != nil {
			return err
		}
		if _, err := db.Table("projects").Where("id", "=", from).Update(ctx, db.Values{"id": to}); err != nil {
			return err
		}
		for _, table := range projectTables {
			if _, err := db.Table(table).Where("project_id", "=", from).Update(ctx, db.Values{"project_id": to}); err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
		}
		return nil
	})
}
