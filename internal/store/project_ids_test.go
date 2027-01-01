package store

import (
	"path/filepath"
	"testing"
)

func TestHashedProjectIsRenamedWithItsRows(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := t.TempDir()
	old, _, err := db.UpsertProject(repo, "main", ProjectActive)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertBranch(old, "main"); err != nil {
		t.Fatal(err)
	}

	id, found, err := db.UpsertProjectAs("gh/acme/api", repo, "main", ProjectActive)
	if err != nil || !found || id != "gh/acme/api" {
		t.Fatalf("id = %q, found = %v, err = %v", id, found, err)
	}
	projects, err := db.ListProjects()
	if err != nil || len(projects) != 1 || projects[0].ID != id {
		t.Fatalf("projects = %+v, err = %v", projects, err)
	}
	var branches, orphans int
	if err := db.QueryRow("SELECT count(*) FROM branches WHERE project_id = ?", id).Scan(&branches); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&orphans); err != nil {
		t.Fatal(err)
	}
	if branches != 1 || orphans != 0 {
		t.Fatalf("branches = %d, orphans = %d", branches, orphans)
	}
}

func TestEveryProjectTableIsRenamed(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT m.name FROM sqlite_master m, pragma_table_info(m.name) c WHERE m.type = 'table' AND c.name = 'project_id'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	covered := map[string]bool{}
	for _, table := range projectTables {
		covered[table] = true
	}
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		if !covered[table] {
			t.Errorf("%s has project_id but is not in projectTables", table)
		}
	}
}
