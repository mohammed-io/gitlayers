package store

import (
	"errors"
	"testing"
	"time"
)

func TestHunkDecisionLifecycleAndCascade(t *testing.T) {
	db := openAt(t, ":memory:", nil)
	pid, bid := seedProjectBranch(t, db, "/repos/decisions", "main")
	sid := createSession(t, db, pid, bid, "sess-decisions")
	linked, err := db.AddComment(Comment{
		ID: "comment-1", SessionID: sid, BranchID: bid, ProjectID: pid,
		FilePath: "main.go", StartLine: 1, EndLine: 1, Body: "x",
	})
	if err != nil {
		t.Fatalf("seed linked comment: %v", err)
	}
	_ = linked

	created, err := db.UpsertHunkDecision(sid, "hunk-a", "approve", "", base)
	if err != nil {
		t.Fatalf("upsert decision: %v", err)
	}
	if created.Decision != "approve" || created.HunkID != "hunk-a" || created.CommentID != "" {
		t.Fatalf("unexpected created decision %+v", created)
	}
	if !created.CreatedAt.Equal(base) || !created.UpdatedAt.Equal(base) {
		t.Fatalf("timestamps = %v/%v, want base", created.CreatedAt, created.UpdatedAt)
	}

	updated, err := db.UpsertHunkDecision(sid, "hunk-a", "reject", "comment-1", base.Add(5*time.Second))
	if err != nil {
		t.Fatalf("update decision: %v", err)
	}
	if updated.Decision != "reject" || updated.CommentID != "comment-1" {
		t.Fatalf("updated decision = %+v", updated)
	}
	if !updated.CreatedAt.Equal(base) {
		t.Fatalf("created_at changed on upsert: %v != %v", updated.CreatedAt, base)
	}
	if !updated.UpdatedAt.Equal(base.Add(5 * time.Second)) {
		t.Fatalf("updated_at = %v", updated.UpdatedAt)
	}

	if _, err := db.UpsertHunkDecision(sid, "hunk-b", "approve", "", base); err != nil {
		t.Fatalf("second decision: %v", err)
	}
	list, err := db.ListHunkDecisions(sid)
	if err != nil || len(list) != 2 || list[0].HunkID != "hunk-a" || list[1].HunkID != "hunk-b" {
		t.Fatalf("list decisions = %+v (%v)", list, err)
	}
	if _, err := db.UpsertHunkDecision(sid, "hunk-c", "maybe", "", base); err == nil {
		t.Fatal("invalid decision must error")
	}
	if _, err := db.GetHunkDecision(sid, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing decision = %v, want ErrNotFound", err)
	}

	if err := db.DeleteHunkDecision(sid, "hunk-a"); err != nil {
		t.Fatalf("delete decision: %v", err)
	}
	if err := db.DeleteHunkDecision(sid, "hunk-a"); err != nil {
		t.Fatalf("deleting an absent decision must be a no-op: %v", err)
	}
	list, _ = db.ListHunkDecisions(sid)
	if len(list) != 1 || list[0].HunkID != "hunk-b" {
		t.Fatalf("decisions after delete = %+v", list)
	}

	// Session deletion cascades decisions.
	if err := db.DeleteSession(sid); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if n := mustCount(t, db, `SELECT COUNT(*) FROM hunk_decisions WHERE session_id = ?`, sid); n != 0 {
		t.Fatalf("hunk decisions survived session delete: %d", n)
	}
}

func TestCommentAppliedAndVerification(t *testing.T) {
	db := openAt(t, ":memory:", nil)
	pid, bid := seedProjectBranch(t, db, "/repos/verify", "main")
	sid := createSession(t, db, pid, bid, "sess-verify")

	c, err := db.AddComment(Comment{
		ID:        "fb-1",
		SessionID: sid,
		BranchID:  bid,
		ProjectID: pid,
		FilePath:  "main.go",
		StartLine: 1,
		EndLine:   2,
		Body:      "Rename it.",
		CreatedAt: base,
	})
	if err != nil {
		t.Fatalf("add comment: %v", err)
	}
	if c.Resolved || c.AppliedAt != nil || c.Verification != "" {
		t.Fatalf("fresh comment has applied/verification state: %+v", c)
	}

	if err := db.SetCommentApplied(c.ID, "Renamed.", "go test ./... — PASS", base.Add(time.Minute)); err != nil {
		t.Fatalf("set applied: %v", err)
	}
	got, err := db.GetComment(c.ID)
	if err != nil {
		t.Fatalf("get comment: %v", err)
	}
	if !got.Resolved || got.AppliedAt == nil || got.AppliedNote != "Renamed." ||
		got.TestEvidence != "go test ./... — PASS" || got.Verification != "pending" {
		t.Fatalf("applied comment = %+v", got)
	}

	if err := db.VerifyComment(c.ID, "verified", "Matches the comment.", base.Add(2*time.Minute)); err != nil {
		t.Fatalf("verify: %v", err)
	}
	got, _ = db.GetComment(c.ID)
	if !got.Resolved || got.Verification != "verified" || got.VerificationNote != "Matches the comment." || got.VerifiedAt == nil {
		t.Fatalf("verified comment = %+v", got)
	}

	if err := db.VerifyComment(c.ID, "reopened", "Still fails.", base.Add(3*time.Minute)); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, _ = db.GetComment(c.ID)
	if got.Resolved || got.Verification != "reopened" || got.VerifiedAt != nil || got.VerificationNote != "Still fails." {
		t.Fatalf("reopened comment = %+v", got)
	}
	if got.AppliedNote != "Renamed." || got.TestEvidence != "go test ./... — PASS" {
		t.Fatalf("reopen lost previous evidence: %+v", got)
	}

	if err := db.VerifyComment(c.ID, "bogus", "", base); err == nil {
		t.Fatal("invalid verification status must error")
	}
	if err := db.SetCommentApplied("missing", "", "", base); !errors.Is(err, ErrNotFound) {
		t.Fatalf("apply missing = %v, want ErrNotFound", err)
	}
	if err := db.UpdateCommentBody(c.ID, "Rename the helper."); err != nil {
		t.Fatalf("update body: %v", err)
	}
	if got, _ = db.GetComment(c.ID); got.Body != "Rename the helper." {
		t.Fatalf("body = %q", got.Body)
	}
}

func TestExplanationHunkFieldsRoundTrip(t *testing.T) {
	db := openAt(t, ":memory:", nil)
	pid, bid := seedProjectBranch(t, db, "/repos/questions", "main")
	sid := createSession(t, db, pid, bid, "sess-q")

	req, err := db.AddExplanationRequest(ExplanationRequest{
		ID: "q-1", SessionID: sid, FilePath: "main.go", StartLine: 3, EndLine: 4,
		HunkID: "hunk-1", Question: "Why twice?", CreatedAt: base,
	})
	if err != nil {
		t.Fatalf("add request: %v", err)
	}
	if req.HunkID != "hunk-1" || req.Question != "Why twice?" {
		t.Fatalf("request = %+v", req)
	}
	if _, err := db.AddExplanation(Explanation{
		ID: "a-1", SessionID: sid, FilePath: "main.go", StartLine: 3, EndLine: 4,
		Body: "Because ...", HunkID: "hunk-1", RequestID: "q-1", CreatedAt: base,
	}); err != nil {
		t.Fatalf("add explanation: %v", err)
	}
	reqs, _ := db.ListExplanationRequests(sid)
	if len(reqs) != 1 || reqs[0].HunkID != "hunk-1" || reqs[0].Question != "Why twice?" {
		t.Fatalf("requests = %+v", reqs)
	}
	exps, _ := db.ListExplanations(sid)
	if len(exps) != 1 || exps[0].HunkID != "hunk-1" || exps[0].RequestID != "q-1" {
		t.Fatalf("explanations = %+v", exps)
	}
}
