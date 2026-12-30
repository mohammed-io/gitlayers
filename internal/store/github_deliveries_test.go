package store

import (
	"errors"
	"testing"
	"time"
)

func deliveryRec(key string, at time.Time) GitHubDelivery {
	return GitHubDelivery{
		DedupKey: key, ProjectID: "proj", SessionID: "sess", CommentID: "comment",
		RepoFullName: "acme/widgets", PRNumber: 12, CommitID: "commit-a", Path: "a.go",
		Side: "RIGHT", StartLine: 2, Line: 4, Body: "body-a",
		CreatedAt: at, UpdatedAt: at,
	}
}

func TestClaimGitHubDeliveryStateMachine(t *testing.T) {
	db := openAt(t, ":memory:")
	at := base
	rec := deliveryRec("gh-key-state", at)

	if got, claim, err := db.ClaimGitHubDelivery(rec, at); err != nil || claim != GitHubClaimAcquired || got != (GitHubDelivery{}) {
		t.Fatalf("first claim = %+v, %v, %v", got, claim, err)
	}
	got, err := db.GetGitHubDelivery("gh-key-state")
	if err != nil {
		t.Fatalf("get after claim: %v", err)
	}
	if got.Status != "pending" || got.Attempts != 1 || got.GitHubCommentID != "" || got.HTMLURL != "" || got.Error != "" {
		t.Fatalf("fresh pending row = %+v", got)
	}
	if got.StartLine != 2 || got.Line != 4 || got.Body != "body-a" || !got.CreatedAt.Equal(at) || !got.UpdatedAt.Equal(at) {
		t.Fatalf("fresh pending fields = %+v", got)
	}

	// A fresh pending claim reports in progress without changing attempts.
	if existing, claim, err := db.ClaimGitHubDelivery(rec, at.Add(-time.Second)); err != nil || claim != GitHubClaimInProgress || existing.Attempts != 1 {
		t.Fatalf("fresh pending claim = %+v, %v, %v; want in progress attempts 1", existing, claim, err)
	}

	// updated_at <= staleBefore re-claims the pending row, bumps attempts,
	// overwrites the record fields, and preserves created_at and the
	// GitHub comment fields.
	if _, err := db.Exec(`UPDATE github_comment_deliveries SET github_comment_id = 'old-id', html_url = 'old-url' WHERE dedup_key = ?`, rec.DedupKey); err != nil {
		t.Fatal(err)
	}
	rec2 := rec
	rec2.Body = "body-b"
	rec2.Line = 8
	rec2.UpdatedAt = at.Add(time.Minute)
	if _, claim, err := db.ClaimGitHubDelivery(rec2, at); err != nil || claim != GitHubClaimAcquired {
		t.Fatalf("stale pending re-claim = %v, %v", claim, err)
	}
	got, _ = db.GetGitHubDelivery(rec.DedupKey)
	if got.Attempts != 2 || got.Body != "body-b" || got.Line != 8 || !got.UpdatedAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("re-claimed row = %+v", got)
	}
	if got.GitHubCommentID != "old-id" || got.HTMLURL != "old-url" || !got.CreatedAt.Equal(at) {
		t.Fatalf("re-claim overwrote preserved fields: %+v", got)
	}

	// A failed pending claim is re-claimed regardless of staleness and
	// clears the error.
	failedAt := at.Add(2 * time.Minute)
	if err := db.MarkGitHubDeliveryFailed(rec.DedupKey, "boom", failedAt); err != nil {
		t.Fatalf("mark failed: %v", err)
	}
	got, _ = db.GetGitHubDelivery(rec.DedupKey)
	if got.Status != "failed" || got.Error != "boom" || !got.UpdatedAt.Equal(failedAt) {
		t.Fatalf("failed row = %+v", got)
	}
	// Second failure mark does not apply to an already failed claim.
	if err := db.MarkGitHubDeliveryFailed(rec.DedupKey, "later", failedAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetGitHubDelivery(rec.DedupKey)
	if got.Error != "boom" || !got.UpdatedAt.Equal(failedAt) {
		t.Fatalf("failed row changed by second failed mark: %+v", got)
	}
	rec3 := rec
	rec3.UpdatedAt = at.Add(3 * time.Minute)
	if _, claim, err := db.ClaimGitHubDelivery(rec3, at.Add(time.Hour)); err != nil || claim != GitHubClaimAcquired {
		t.Fatalf("failed re-claim = %v, %v", claim, err)
	}
	got, _ = db.GetGitHubDelivery(rec.DedupKey)
	if got.Status != "pending" || got.Error != "" || got.Attempts != 3 || !got.UpdatedAt.Equal(at.Add(3*time.Minute)) {
		t.Fatalf("row after failed re-claim = %+v", got)
	}

	// A posted key is never reclaimed, even when staleBefore is later.
	postedAt := at.Add(4 * time.Minute)
	if err := db.MarkGitHubDeliveryPosted(rec.DedupKey, "777", "https://example.test/777", postedAt); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetGitHubDelivery(rec.DedupKey)
	if got.Status != "posted" || got.GitHubCommentID != "777" || got.HTMLURL != "https://example.test/777" ||
		got.Error != "" || !got.UpdatedAt.Equal(postedAt) {
		t.Fatalf("posted row = %+v", got)
	}
	rec4 := rec
	rec4.Body = "should-not-land"
	existing, claim, err := db.ClaimGitHubDelivery(rec4, at.Add(24*time.Hour))
	if err != nil || claim != GitHubClaimAlreadyPosted {
		t.Fatalf("posted re-claim = %v, %v; want already posted", claim, err)
	}
	if existing.Attempts != 3 || existing.Body != "body-a" || existing.Status != "posted" {
		t.Fatalf("posted row modified by claim: %+v", existing)
	}
	// Marking a posted row failed never downgrades it.
	if err := db.MarkGitHubDeliveryFailed(rec.DedupKey, "too late", postedAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetGitHubDelivery(rec.DedupKey)
	if got.Status != "posted" || got.Error != "" {
		t.Fatalf("posted row downgraded to %+v", got)
	}
}

func TestGitHubDeliveryMissingRowsAndMarks(t *testing.T) {
	db := openAt(t, ":memory:")
	if _, err := db.GetGitHubDelivery("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetGitHubDelivery missing = %v, want ErrNotFound", err)
	}
	// Mark helpers are no-ops on missing rows.
	if err := db.MarkGitHubDeliveryPosted("missing", "1", "url", base); err != nil {
		t.Fatalf("mark posted missing = %v, want nil", err)
	}
	if err := db.MarkGitHubDeliveryFailed("missing", "x", base); err != nil {
		t.Fatalf("mark failed missing = %v, want nil", err)
	}
}
