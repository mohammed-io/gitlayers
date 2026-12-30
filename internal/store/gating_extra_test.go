package store

import (
	"testing"
	"time"
)

func TestGatingSentAtBySessionAndPendingOrder(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/gating-extra", "main")
	sid := createSession(t, db, pid, bid, "gating-extra-session")
	otherPID, otherBID := seedProjectBranch(t, db, "/repos/gating-other", "main")
	otherSID := createSession(t, db, otherPID, otherBID, "gating-other-session")

	if err := db.MarkCommentSent("missing", base); err != nil {
		t.Fatalf("MarkCommentSent unknown id = %v, want nil", err)
	}

	addComment(t, db, "g-unsent", sid, pid, "unsent", base)
	addComment(t, db, "g-resolved", sid, pid, "resolved", base)
	addComment(t, db, "g-sent-b", sid, pid, "sent-b", base)
	addComment(t, db, "g-sent-a", sid, pid, "sent-a", base)
	addComment(t, db, "g-other", otherSID, otherPID, "other", base)
	if _, err := db.AddComment(Comment{
		ID: "g-notes", SessionID: sid, ProjectID: pid, FilePath: "a.go",
		StartLine: 1, EndLine: 1, Body: "notes", CreatedAt: base,
		AppliedNote: "note", TestEvidence: "evidence",
		Verification: "pending", VerificationNote: "verify me",
	}); err != nil {
		t.Fatal(err)
	}

	firstSentAt := base.Add(time.Minute)
	if err := db.MarkCommentSent("g-sent-b", firstSentAt); err != nil {
		t.Fatal(err)
	}
	secondSentAt := base.Add(2 * time.Minute)
	if err := db.MarkCommentSent("g-sent-b", secondSentAt); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkCommentSent("g-sent-a", firstSentAt); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkCommentSent("g-notes", firstSentAt); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkCommentSent("g-other", firstSentAt); err != nil {
		t.Fatal(err)
	}
	if err := db.ResolveComment("g-resolved", base); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkCommentSent("g-resolved", firstSentAt); err != nil {
		t.Fatal(err)
	}

	sent, err := db.SentAtBySession(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(sent) != 4 || !sent["g-sent-b"].Equal(secondSentAt) || !sent["g-sent-a"].Equal(firstSentAt) || !sent["g-notes"].Equal(firstSentAt) || !sent["g-resolved"].Equal(firstSentAt) {
		t.Fatalf("SentAtBySession = %v", sent)
	}
	if _, ok := sent["g-unsent"]; ok {
		t.Fatal("SentAtBySession included an unsent comment")
	}
	if _, ok := sent["g-other"]; ok {
		t.Fatal("SentAtBySession included another session's comment")
	}

	pending, err := db.PendingComments(sid)
	if err != nil {
		t.Fatal(err)
	}
	// Sent + unresolved, in creation order (same created_at → rowid ASC).
	wantIDs := []string{"g-sent-b", "g-sent-a", "g-notes"}
	if len(pending) != len(wantIDs) {
		t.Fatalf("PendingComments = %+v, want %d rows", pending, len(wantIDs))
	}
	for i, id := range wantIDs {
		if pending[i].ID != id {
			t.Fatalf("PendingComments[%d].ID = %s, want %s", i, pending[i].ID, id)
		}
	}
	if pending[0].SentAt.Location() != time.UTC {
		t.Fatalf("pending SentAt location = %v, want UTC", pending[0].SentAt.Location())
	}
	notes := pending[2]
	if notes.AppliedNote != "note" || notes.TestEvidence != "evidence" ||
		notes.Verification != "pending" || notes.VerificationNote != "verify me" {
		t.Fatalf("pending notes lost: %+v", notes)
	}
}

func TestUnresolvedCountByProjectGroupsAndExcludesResolved(t *testing.T) {
	db := openAt(t, ":memory:")
	p1, b1 := seedProjectBranch(t, db, "/repos/count-p1", "main")
	p2, b2 := seedProjectBranch(t, db, "/repos/count-p2", "main")
	emptyPID, _ := seedProjectBranch(t, db, "/repos/count-empty", "main")
	s1 := createSession(t, db, p1, b1, "s-count-1")
	s2 := createSession(t, db, p2, b2, "s-count-2")

	addComment(t, db, "count-a", s1, p1, "a", base)
	addComment(t, db, "count-b", s1, p1, "b", base)
	addComment(t, db, "count-c", s2, p2, "c", base)
	if err := db.ResolveComment("count-b", base); err != nil {
		t.Fatal(err)
	}
	counts, err := db.UnresolvedCountByProject()
	if err != nil {
		t.Fatal(err)
	}
	if len(counts) != 2 || counts[p1] != 1 || counts[p2] != 1 {
		t.Fatalf("UnresolvedCountByProject = %v, want p1=1 p2=1", counts)
	}
	if _, ok := counts[emptyPID]; ok {
		t.Fatal("project with no unresolved comments must not appear in counts")
	}
}
