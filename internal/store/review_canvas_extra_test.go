package store

import (
	"errors"
	"testing"
	"time"
)

func TestHunkDecisionValidationNullLinkAndOrder(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/decision-extra", "main")
	sid := createSession(t, db, pid, bid, "sess-decision-extra")
	if _, err := db.AddComment(Comment{
		ID: "decision-comment", SessionID: sid, ProjectID: pid,
		FilePath: "a.go", StartLine: 1, EndLine: 1, Body: "x", CreatedAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertHunkDecision("", "h", "approve", "", base); err == nil {
		t.Fatal("empty session id must be rejected")
	}
	if _, err := db.UpsertHunkDecision(sid, "", "approve", "", base); err == nil {
		t.Fatal("empty hunk id must be rejected")
	}
	if _, err := db.UpsertHunkDecision(sid, "h", "maybe", "", base); err == nil {
		t.Fatal("invalid decision must be rejected")
	}
	if _, err := db.UpsertHunkDecision("missing-session", "h", "approve", "", base); err == nil {
		t.Fatal("decision for unknown session must violate the foreign key")
	}
	if _, err := db.UpsertHunkDecision(sid, "h", "approve", "missing-comment", base); err == nil {
		t.Fatal("decision linked to unknown comment must violate the foreign key")
	}

	linked, err := db.UpsertHunkDecision(sid, "hunk-2", "approve", "decision-comment", base)
	if err != nil {
		t.Fatal(err)
	}
	if linked.CommentID != "decision-comment" {
		t.Fatalf("linked decision = %+v", linked)
	}
	cleared, err := db.UpsertHunkDecision(sid, "hunk-2", "reject", "", base.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if cleared.CommentID != "" || cleared.Decision != "reject" || !cleared.CreatedAt.Equal(base) || !cleared.UpdatedAt.Equal(base.Add(time.Second)) {
		t.Fatalf("cleared decision = %+v", cleared)
	}
	if _, err := db.UpsertHunkDecision(sid, "hunk-10", "approve", "", base); err != nil {
		t.Fatal(err)
	}
	list, err := db.ListHunkDecisions(sid)
	if err != nil || len(list) != 2 {
		t.Fatalf("list decisions = %+v, %v", list, err)
	}
	// Ordered by hunk_id text: "hunk-10" sorts before "hunk-2".
	if list[0].HunkID != "hunk-10" || list[1].HunkID != "hunk-2" {
		t.Fatalf("decision order = %s, %s; want hunk-10, hunk-2", list[0].HunkID, list[1].HunkID)
	}
}

func TestCommentAppliedAndVerifiedResolvedAtSemantics(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/verify-extra", "main")
	sid := createSession(t, db, pid, bid, "sess-verify-extra")
	if _, err := db.AddComment(Comment{
		ID: "verify-extra", SessionID: sid, ProjectID: pid,
		FilePath: "a.go", StartLine: 1, EndLine: 2, Body: "x", CreatedAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	firstResolved := base.Add(time.Minute)
	if err := db.ResolveComment("verify-extra", firstResolved); err != nil {
		t.Fatal(err)
	}
	appliedAt := base.Add(2 * time.Minute)
	if err := db.SetCommentApplied("verify-extra", "note", "evidence", appliedAt); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetComment("verify-extra")
	if err != nil {
		t.Fatal(err)
	}
	if got.ResolvedAt == nil || !got.ResolvedAt.Equal(firstResolved) {
		t.Fatalf("SetCommentApplied overwrote resolved_at: %v, want %v", got.ResolvedAt, firstResolved)
	}
	if got.AppliedAt == nil || !got.AppliedAt.Equal(appliedAt) || got.Verification != "pending" || got.VerifiedAt != nil {
		t.Fatalf("applied comment state = %+v", got)
	}
	verifiedAt := base.Add(3 * time.Minute)
	if err := db.VerifyComment("verify-extra", "verified", "verified note", verifiedAt); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetComment("verify-extra")
	if got.ResolvedAt == nil || !got.ResolvedAt.Equal(firstResolved) {
		t.Fatalf("verify verified overwrote resolved_at: %v, want %v", got.ResolvedAt, firstResolved)
	}
	if got.VerifiedAt == nil || !got.VerifiedAt.Equal(verifiedAt) || got.Verification != "verified" || got.VerificationNote != "verified note" {
		t.Fatalf("verified comment = %+v", got)
	}
	if err := db.VerifyComment("verify-extra", "reopened", "reopened note", base.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetComment("verify-extra")
	if got.Resolved || got.ResolvedAt != nil || got.VerifiedAt != nil || got.Verification != "reopened" || got.VerificationNote != "reopened note" {
		t.Fatalf("reopened comment = %+v", got)
	}
	// Verifying an unresolved comment sets resolved_at to the verification time.
	verifyTime := base.Add(5 * time.Minute)
	if err := db.VerifyComment("verify-extra", "verified", "again", verifyTime); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetComment("verify-extra")
	if !got.Resolved || got.ResolvedAt == nil || !got.ResolvedAt.Equal(verifyTime) {
		t.Fatalf("verify from unresolved = %+v, want resolved_at %v", got, verifyTime)
	}

	for _, status := range []string{"verified", "reopened"} {
		if err := db.VerifyComment("missing-comment", status, "", base); !errors.Is(err, ErrNotFound) {
			t.Fatalf("VerifyComment(%s) missing = %v, want ErrNotFound", status, err)
		}
	}
	if err := db.UpdateCommentBody("missing-comment", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateCommentBody missing = %v, want ErrNotFound", err)
	}
}
