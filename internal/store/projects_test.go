package store

import (
	"errors"
	"testing"
	"time"
)

func TestUpsertProjectDefaultsRefreshAndBranchIdentity(t *testing.T) {
	db := openAt(t, ":memory:")
	repo := "/repos/project-extra"
	mainID, existed, err := db.UpsertProject(repo, "main", ProjectActive)
	if err != nil || existed {
		t.Fatalf("first upsert = %s, %v, %v", mainID, existed, err)
	}
	p, err := db.GetProject(mainID)
	if err != nil {
		t.Fatalf("get project: %v", err)
	}
	now := time.Now().UTC()
	if p.CreatedAt.IsZero() || p.CreatedAt.Unix() < now.Add(-time.Minute).Unix() || p.CreatedAt.Unix() > now.Add(time.Minute).Unix() {
		t.Fatalf("created_at = %v, want close to now (%v)", p.CreatedAt, now)
	}
	if p.LastPing.Before(p.CreatedAt) {
		t.Fatalf("last_ping %v predates created_at %v", p.LastPing, p.CreatedAt)
	}
	// Age last_ping, then re-upsert: created_at stays, last_ping refreshes,
	// and the state changes to the call's argument.
	if _, err := db.Exec(`UPDATE projects SET last_ping = 100 WHERE id = ?`, mainID); err != nil {
		t.Fatalf("age project: %v", err)
	}
	again, existed, err := db.UpsertProject(repo, "main", ProjectPinned)
	if err != nil || !existed || again != mainID {
		t.Fatalf("second upsert = %s, %v, %v; want %s, true", again, existed, err, mainID)
	}
	p2, err := db.GetProject(mainID)
	if err != nil {
		t.Fatalf("get project: %v", err)
	}
	if p2.State != ProjectPinned {
		t.Fatalf("state = %q, want %q", p2.State, ProjectPinned)
	}
	if !p2.CreatedAt.Equal(p.CreatedAt) {
		t.Fatalf("created_at changed on upsert: %v != %v", p2.CreatedAt, p.CreatedAt)
	}
	if p2.LastPing.Unix() <= 100 {
		t.Fatalf("last_ping = %d, want refreshed past 100", p2.LastPing.Unix())
	}

	featureID, existed, err := db.UpsertProject(repo, "feature", ProjectActive)
	if err != nil || existed {
		t.Fatalf("feature upsert = %s, %v, %v", featureID, existed, err)
	}
	if featureID == mainID {
		t.Fatal("same path on another branch must be a different project")
	}
	if got := mustCount(t, db, `SELECT COUNT(*) FROM projects`); got != 2 {
		t.Fatalf("projects rows = %d, want 2", got)
	}
}

func TestListProjectsOldestFirstWithRowidTiebreak(t *testing.T) {
	db := openAt(t, ":memory:")
	var ids []string
	for _, p := range []struct{ path, branch string }{
		{"/repos/order-b", "main"},
		{"/repos/order-a", "main"},
		{"/repos/order-c", "main"},
	} {
		id, _, err := db.UpsertProject(p.path, p.branch, ProjectActive)
		if err != nil {
			t.Fatalf("seed %s: %v", p.path, err)
		}
		ids = append(ids, id)
	}
	// Force every row onto the same created_at: insertion (rowid) order breaks ties.
	if _, err := db.Exec(`UPDATE projects SET created_at = ?`, base.Unix()); err != nil {
		t.Fatalf("force created_at: %v", err)
	}
	got, err := db.ListProjects()
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("ListProjects len = %d, want 3", len(got))
	}
	for i, wantID := range ids {
		if got[i].ID != wantID {
			t.Fatalf("ListProjects[%d] = %s, want %s (rowid tiebreak)", i, got[i].ID, wantID)
		}
	}
	// A later created_at sorts after an earlier one regardless of rowid.
	if _, err := db.Exec(`UPDATE projects SET created_at = ? WHERE id = ?`, base.Unix()-10, ids[2]); err != nil {
		t.Fatalf("reorder project: %v", err)
	}
	got, err = db.ListProjects()
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if got[0].ID != ids[2] {
		t.Fatalf("oldest project = %s, want %s", got[0].ID, ids[2])
	}
}

func TestTouchAndSetStateNotFoundAndTimestampUTC(t *testing.T) {
	db := openAt(t, ":memory:")
	id, _, err := db.UpsertProject("/repos/touch-extra", "main", ProjectActive)
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	// A non-UTC timestamp is stored as Unix seconds and read back in UTC.
	loc := time.FixedZone("x", 2*3600)
	ts := time.Date(2026, 5, 1, 12, 0, 0, 999_000_000, loc)
	if err := db.TouchProject(id, ts); err != nil {
		t.Fatalf("TouchProject: %v", err)
	}
	got, err := db.GetProject(id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	want := time.Unix(ts.Unix(), 0).UTC()
	if !got.LastPing.Equal(want) || got.LastPing.Location() != time.UTC {
		t.Fatalf("last_ping = %v (%v), want %v UTC", got.LastPing, got.LastPing.Location(), want)
	}
	if err := db.SetProjectState("ghost", "bogus"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetProjectState unknown project invalid state = %v, want ErrNotFound", err)
	}
	if err := db.TouchProject("ghost", base); !errors.Is(err, ErrNotFound) {
		t.Fatalf("TouchProject unknown = %v, want ErrNotFound", err)
	}
}
