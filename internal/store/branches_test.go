package store

import (
	"errors"
	"testing"
	"time"
)

func TestUpsertBranchPreservesCreatedAtAndRefreshesLastSeen(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, _, err := db.UpsertProject("/repos/branch-extra", "main", ProjectActive)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	first, err := db.UpsertBranch(pid, "feature")
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if first.CreatedAt.IsZero() || first.LastSeenAt.IsZero() {
		t.Fatalf("fresh branch timestamps = %v/%v, want non-zero", first.CreatedAt, first.LastSeenAt)
	}
	if !first.CreatedAt.Equal(first.LastSeenAt) {
		t.Fatalf("fresh branch created_at %v != last_seen_at %v", first.CreatedAt, first.LastSeenAt)
	}
	// Pin created_at and age last_seen_at, then upsert again.
	if _, err := db.Exec(`UPDATE branches SET created_at = 100, last_seen_at = 200 WHERE id = ?`, first.ID); err != nil {
		t.Fatalf("age branch: %v", err)
	}
	second, err := db.UpsertBranch(pid, "feature")
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("id changed: %d != %d", second.ID, first.ID)
	}
	if second.CreatedAt.Unix() != 100 {
		t.Fatalf("created_at = %d, want preserved 100", second.CreatedAt.Unix())
	}
	if second.LastSeenAt.Unix() <= 200 {
		t.Fatalf("last_seen_at = %d, want refreshed past 200", second.LastSeenAt.Unix())
	}
}

func TestBranchesAreScopedPerProject(t *testing.T) {
	db := openAt(t, ":memory:")
	p1, _, err := db.UpsertProject("/repos/branch-scope-a", "main", ProjectActive)
	if err != nil {
		t.Fatal(err)
	}
	p2, _, err := db.UpsertProject("/repos/branch-scope-b", "main", ProjectActive)
	if err != nil {
		t.Fatal(err)
	}
	b1, err := db.UpsertBranch(p1, "main")
	if err != nil {
		t.Fatal(err)
	}
	b2, err := db.UpsertBranch(p2, "main")
	if err != nil {
		t.Fatal(err)
	}
	if b1.ID == b2.ID {
		t.Fatalf("same branch name on two projects shared id %d", b1.ID)
	}
	got1, err := db.GetBranch(p1, "main")
	if err != nil || got1.ID != b1.ID {
		t.Fatalf("GetBranch(p1) = %+v, %v", got1, err)
	}
	got2, err := db.GetBranch(p2, "main")
	if err != nil || got2.ID != b2.ID {
		t.Fatalf("GetBranch(p2) = %+v, %v", got2, err)
	}
	if _, err := db.GetBranch(p1, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing branch = %v, want ErrNotFound", err)
	}
	if _, err := db.UpsertBranch("ghost", "main"); err == nil {
		t.Fatal("branch of unknown project must fail the foreign key")
	}
}

func TestUpsertBranchTruncatesSubsecondTimes(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, _, err := db.UpsertProject("/repos/branch-utc", "main", ProjectActive)
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.UpsertBranch(pid, "main")
	if err != nil {
		t.Fatal(err)
	}
	if b.CreatedAt.Location() != time.UTC || b.LastSeenAt.Location() != time.UTC {
		t.Fatalf("branch times not UTC: %v %v", b.CreatedAt, b.LastSeenAt)
	}
	if b.CreatedAt.Nanosecond() != 0 || b.LastSeenAt.Nanosecond() != 0 {
		t.Fatalf("branch times carry subsecond precision: %v %v", b.CreatedAt, b.LastSeenAt)
	}
}
