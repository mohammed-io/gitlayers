package store

import (
	"errors"
	"testing"
	"time"
)

func TestSessionsOrderingTiebreakAndDeleteDetachesComments(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/session-extra", "main")
	createSession(t, db, pid, bid, "s-a")
	createSession(t, db, pid, bid, "s-b")
	createSession(t, db, pid, bid, "s-c")
	if _, err := db.CreateSession(Session{ID: "s-a", ProjectID: pid, BranchID: bid, CreatedAt: base}); err == nil {
		t.Fatal("duplicate session id must fail")
	}
	list, err := db.ListSessions(pid)
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{"s-c", "s-b", "s-a"}
	if len(list) != len(wantOrder) {
		t.Fatalf("sessions = %d, want %d", len(list), len(wantOrder))
	}
	for i, id := range wantOrder {
		if list[i].ID != id {
			t.Fatalf("ListSessions[%d] = %s, want %s (rowid DESC tiebreak)", i, list[i].ID, id)
		}
	}

	// A comment survives session deletion, detached (session_id NULL) but
	// still anchored to its project and branch.
	if _, err := db.AddComment(Comment{
		ID: "detach-c", SessionID: "s-a", BranchID: bid, BranchName: "main",
		ProjectID: pid, FilePath: "a.go", StartLine: 1, EndLine: 2, Body: "keep",
		CreatedAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteSession("s-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetSession("s-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSession deleted = %v, want ErrNotFound", err)
	}
	if err := db.DeleteSession("s-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second DeleteSession = %v, want ErrNotFound", err)
	}
	got, err := db.GetComment("detach-c")
	if err != nil {
		t.Fatalf("get detached comment: %v", err)
	}
	if got.SessionID != "" || got.BranchID != bid || got.BranchName != "main" || got.ProjectID != pid || got.Body != "keep" {
		t.Fatalf("detached comment = %+v", got)
	}
	byProject, err := db.ListCommentsByProject(pid)
	if err != nil || len(byProject) != 1 || byProject[0].ID != "detach-c" {
		t.Fatalf("project history after session delete = %+v, %v", byProject, err)
	}
}

func TestCreateSessionWithHunksPicksLatestAndSkipsEmpty(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/carry-extra", "main")
	oldID := "carry-old"
	older := createSession(t, db, pid, bid, oldID)
	if _, err := db.UpsertHunkDecision(older, "h-old", "approve", "", base); err != nil {
		t.Fatal(err)
	}
	// Same comparison parameters, later created_at: its decisions win.
	latestID := "carry-latest"
	if _, err := db.CreateSession(Session{
		ID: latestID, ProjectID: pid, BranchID: bid, Mode: SessionModeWorking,
		BaseRef: "", HeadRef: "", CreatedAt: base.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	linked, err := db.AddComment(Comment{
		ID: "carry-comment", SessionID: latestID, ProjectID: pid,
		FilePath: "a.go", StartLine: 1, EndLine: 1, Body: "x", CreatedAt: base,
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := db.UpsertHunkDecision(latestID, "h-latest", "reject", linked.ID, base.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	// No hunk ids means no decisions are carried.
	emptyID := "carry-empty"
	if _, err := db.CreateSessionWithHunks(Session{
		ID: emptyID, ProjectID: pid, BranchID: bid, BaseRef: "other", CreatedAt: base.Add(3 * time.Minute),
	}, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := db.ListHunkDecisions(emptyID); err != nil || len(got) != 0 {
		t.Fatalf("empty carry decisions = %+v, %v", got, err)
	}

	nextID := "carry-next"
	if _, err := db.CreateSessionWithHunks(Session{
		ID: nextID, ProjectID: pid, BranchID: bid, CreatedAt: base.Add(4 * time.Minute),
	}, []string{"h-latest", "h-old"}); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListHunkDecisions(nextID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].HunkID != "h-latest" {
		t.Fatalf("carried decisions = %+v, want latest session's h-latest only", got)
	}
	if got[0].Decision != "reject" || got[0].CommentID != "" {
		t.Fatalf("carried decision fields = %+v, want decision only with no comment link", got[0])
	}
	_ = linked
	if !got[0].CreatedAt.Equal(created.CreatedAt) || !got[0].UpdatedAt.Equal(created.UpdatedAt) {
		t.Fatalf("carried decision timestamps = %v/%v, want %v/%v",
			got[0].CreatedAt, got[0].UpdatedAt, created.CreatedAt, created.UpdatedAt)
	}
}

func TestCommentDefaultsNullAnchorsAndFullRoundTrip(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/comment-extra", "main")

	minimal, err := db.AddComment(Comment{
		ID: "c-minimal", ProjectID: pid, FilePath: "a.go", StartLine: 3, EndLine: 5, Body: "min",
	})
	if err != nil {
		t.Fatalf("add minimal: %v", err)
	}
	if minimal.Source != CommentSourceHuman || minimal.CreatedAt.IsZero() || minimal.CreatedAt.Location() != time.UTC {
		t.Fatalf("minimal defaults = %+v", minimal)
	}
	got, err := db.GetComment("c-minimal")
	if err != nil {
		t.Fatal(err)
	}
	if got.SessionID != "" || got.BranchID != 0 || got.PipelineRunID != 0 || got.Resolved {
		t.Fatalf("minimal stored = %+v, want null links and unresolved", got)
	}
	if got.ResolvedAt != nil || got.AppliedAt != nil || got.VerifiedAt != nil {
		t.Fatalf("minimal stored timestamps = %+v, want nil", got)
	}
	if _, err := db.AddComment(Comment{
		ID: "c-minimal", ProjectID: pid, FilePath: "a.go", StartLine: 1, EndLine: 1, Body: "dup",
	}); err == nil {
		t.Fatal("duplicate comment id must fail")
	}

	allID := createSession(t, db, pid, bid, "s-all")
	resolvedAt := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	appliedAt := resolvedAt.Add(time.Minute)
	verifiedAt := resolvedAt.Add(2 * time.Minute)
	full, err := db.AddComment(Comment{
		ID: "c-full", SessionID: allID, BranchID: bid, BranchName: "main",
		PipelineRunID: 0, ProjectID: pid, FilePath: "b.go", StartLine: 7, EndLine: 9,
		Body: "full", Source: CommentSourceAgent, CreatedAt: base, Resolved: true,
		ResolvedAt: &resolvedAt, AppliedAt: &appliedAt, AppliedNote: "done",
		TestEvidence: "tests pass", Verification: "verified", VerificationNote: "ok",
		VerifiedAt: &verifiedAt,
	})
	if err != nil {
		t.Fatalf("add full: %v", err)
	}
	got, err = db.GetComment(full.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.SessionID != allID || got.BranchID != bid || got.BranchName != "main" ||
		got.Source != CommentSourceAgent || !got.Resolved ||
		got.ResolvedAt == nil || !got.ResolvedAt.Equal(resolvedAt) ||
		got.AppliedAt == nil || !got.AppliedAt.Equal(appliedAt) || got.AppliedNote != "done" ||
		got.TestEvidence != "tests pass" || got.Verification != "verified" ||
		got.VerificationNote != "ok" || got.VerifiedAt == nil || !got.VerifiedAt.Equal(verifiedAt) {
		t.Fatalf("full comment round-trip = %+v", got)
	}
}

func TestCommentOrderingTiesAndUnresolved(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/comment-order", "main")
	sid := createSession(t, db, pid, bid, "s-order")
	for _, id := range []string{"o-a", "o-b", "o-c"} {
		addComment(t, db, id, sid, pid, id, base)
	}
	if err := db.ResolveComment("o-b", base); err != nil {
		t.Fatal(err)
	}
	all, err := db.ListComments(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[0].ID != "o-a" || all[1].ID != "o-b" || all[2].ID != "o-c" {
		t.Fatalf("ListComments tie order = %+v", all)
	}
	unresolved, err := db.ListUnresolvedComments(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(unresolved) != 2 || unresolved[0].ID != "o-a" || unresolved[1].ID != "o-c" {
		t.Fatalf("ListUnresolvedComments = %+v", unresolved)
	}
	byProject, err := db.ListCommentsByProject(pid)
	if err != nil {
		t.Fatal(err)
	}
	if len(byProject) != 3 || byProject[0].ID != "o-c" || byProject[1].ID != "o-b" || byProject[2].ID != "o-a" {
		t.Fatalf("ListCommentsByProject tie order = %+v", byProject)
	}
}

func TestSummaryAndExplanationOrderingTiesAndDefaults(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/summary-extra", "main")
	runRow := seedRun(t, db, pid, bid, "sum-extra", base)
	now := time.Now().UTC()

	first, err := db.AddSummary(Summary{
		PipelineRunID: runRow, ProjectID: pid, FileName: "a.go",
		FromLine: 1, ToLine: 2, Text: "first",
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.CreatedAt.IsZero() || first.CreatedAt.Location() != time.UTC ||
		first.CreatedAt.Unix() < now.Add(-time.Minute).Unix() {
		t.Fatalf("default summary created_at = %v", first.CreatedAt)
	}
	second, err := db.AddSummary(Summary{
		PipelineRunID: runRow, ProjectID: pid, FileName: "b.go",
		FromLine: 3, ToLine: 4, Text: "second", Severity: SeverityCritical, Kind: SummaryKindOverview,
		CreatedAt: base,
	})
	if err != nil {
		t.Fatal(err)
	}
	third, err := db.AddSummary(Summary{
		PipelineRunID: runRow, ProjectID: pid, FileName: "c.go",
		FromLine: 5, ToLine: 6, Text: "third", CreatedAt: base,
	})
	if err != nil {
		t.Fatal(err)
	}
	byRun, err := db.ListSummariesByRun(runRow)
	if err != nil || len(byRun) != 3 || byRun[0].ID != first.ID || byRun[1].ID != second.ID || byRun[2].ID != third.ID {
		t.Fatalf("ListSummariesByRun = %+v, %v", byRun, err)
	}
	if byRun[1].Severity != SeverityCritical || byRun[1].Kind != SummaryKindOverview {
		t.Fatalf("explicit summary values lost: %+v", byRun[1])
	}
	byProject, err := db.ListSummariesByProject(pid)
	if err != nil {
		t.Fatal(err)
	}
	// first has "now"; second/third share base and tie break by id DESC.
	if len(byProject) != 3 || byProject[0].ID != first.ID || byProject[1].ID != third.ID || byProject[2].ID != second.ID {
		t.Fatalf("ListSummariesByProject = %+v", byProject)
	}
	if _, err := db.AddSummary(Summary{
		PipelineRunID: 999, ProjectID: pid, FileName: "x", FromLine: 1, ToLine: 1, Text: "x",
	}); err == nil {
		t.Fatal("summary for unknown run must violate the foreign key")
	}

	sid := createSession(t, db, pid, bid, "s-expl-extra")
	if _, err := db.AddExplanation(Explanation{SessionID: sid, FilePath: "a.go", StartLine: 1, EndLine: 2, Body: "x"}); err == nil {
		t.Fatal("explanation without id must fail")
	}
	if _, err := db.AddExplanation(Explanation{
		ID: "e-bad", SessionID: "missing-session", FilePath: "a.go", StartLine: 1, EndLine: 2, Body: "x",
	}); err == nil {
		t.Fatal("explanation for unknown session must violate the foreign key")
	}
	e1, err := db.AddExplanation(Explanation{
		ID: "e-1", SessionID: sid, FilePath: "a.go", StartLine: 1, EndLine: 2, Body: "one", CreatedAt: base,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddExplanation(Explanation{
		ID: "e-2", SessionID: sid, FilePath: "b.go", StartLine: 3, EndLine: 4, Body: "two", CreatedAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	eDefault, err := db.AddExplanation(Explanation{
		ID: "e-default", SessionID: sid, FilePath: "c.go", StartLine: 5, EndLine: 6, Body: "three",
	})
	if err != nil {
		t.Fatal(err)
	}
	if eDefault.CreatedAt.IsZero() || e1.CreatedAt.IsZero() {
		t.Fatalf("explanation created_at zero: %v %v", e1.CreatedAt, eDefault.CreatedAt)
	}
	expls, err := db.ListExplanations(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(expls) != 3 || expls[0].ID != "e-1" || expls[1].ID != "e-2" || expls[2].ID != "e-default" {
		t.Fatalf("ListExplanations tie order = %+v", expls)
	}

	if _, err := db.AddExplanationRequest(ExplanationRequest{SessionID: sid, FilePath: "a.go", StartLine: 1, EndLine: 2}); err == nil {
		t.Fatal("explanation request without id must fail")
	}
	if _, err := db.AddExplanationRequest(ExplanationRequest{
		ID: "r-bad", SessionID: "missing-session", FilePath: "a.go", StartLine: 1, EndLine: 2,
	}); err == nil {
		t.Fatal("explanation request for unknown session must violate the foreign key")
	}
	if _, err := db.AddExplanationRequest(ExplanationRequest{
		ID: "r-1", SessionID: sid, FilePath: "a.go", StartLine: 1, EndLine: 2, CreatedAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddExplanationRequest(ExplanationRequest{
		ID: "r-2", SessionID: sid, FilePath: "b.go", StartLine: 3, EndLine: 4, CreatedAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	rDefault, err := db.AddExplanationRequest(ExplanationRequest{
		ID: "r-default", SessionID: sid, FilePath: "c.go", StartLine: 5, EndLine: 6,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rDefault.CreatedAt.IsZero() || rDefault.Resolved {
		t.Fatalf("request defaults = %+v", rDefault)
	}
	reqs, err := db.ListExplanationRequests(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 3 || reqs[0].ID != "r-1" || reqs[1].ID != "r-2" || reqs[2].ID != "r-default" {
		t.Fatalf("ListExplanationRequests tie order = %+v", reqs)
	}
}

func TestSubmitReviewEdgesAndEventDefaults(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/submit-extra", "main")
	sid := createSession(t, db, pid, bid, "s-submit-extra")
	now := time.Now().UTC()

	// Submit with no comments still records its event.
	seq, err := db.SubmitReview(ReviewSubmission{
		SessionID: sid, ProjectID: pid, EventType: EventExplanation,
		Payload: nil,
	})
	if err != nil {
		t.Fatal(err)
	}
	events, err := db.ListEvents(pid, 0)
	if err != nil || len(events) != 1 || events[0].Seq != seq {
		t.Fatalf("events after empty submit = %+v, %v", events, err)
	}
	if string(events[0].Payload) != "{}" {
		t.Fatalf("empty submit payload = %s, want {}", events[0].Payload)
	}
	if events[0].CreatedAt.IsZero() || events[0].CreatedAt.Location() != time.UTC ||
		events[0].CreatedAt.Unix() < now.Add(-time.Minute).Unix() {
		t.Fatalf("event created_at = %v", events[0].CreatedAt)
	}

	// A second submit preserves explicit comment times, stamps zero ones,
	// and forces submission anchors and source.
	seq2, err := db.SubmitReview(ReviewSubmission{
		SessionID: sid, ProjectID: pid, EventType: EventReview,
		Payload: []byte(`{"ok":true}`),
		Comments: []Comment{
			{ID: "sub-explicit", SessionID: "other", ProjectID: "other", Source: CommentSourceHuman,
				FilePath: "a.go", StartLine: 1, EndLine: 2, Body: "explicit", CreatedAt: base},
			{ID: "sub-default", FilePath: "b.go", StartLine: 3, EndLine: 4, Body: "default"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := db.GetComment("sub-explicit")
	if err != nil {
		t.Fatal(err)
	}
	if explicit.SessionID != sid || explicit.ProjectID != pid || explicit.Source != CommentSourceAgent ||
		!explicit.CreatedAt.Equal(base) {
		t.Fatalf("explicit submitted comment = %+v", explicit)
	}
	def, err := db.GetComment("sub-default")
	if err != nil {
		t.Fatal(err)
	}
	if def.CreatedAt.IsZero() || def.CreatedAt.Unix() < now.Add(-time.Minute).Unix() {
		t.Fatalf("default submitted comment created_at = %v", def.CreatedAt)
	}
	if def.SessionID != sid || def.ProjectID != pid || def.Source != CommentSourceAgent {
		t.Fatalf("default submitted comment anchors = %+v", def)
	}
	events, err = db.ListEvents(pid, seq)
	if err != nil || len(events) != 1 || events[0].Seq != seq2 || string(events[0].Payload) != `{"ok":true}` {
		t.Fatalf("events after second submit = %+v, %v", events, err)
	}

	if _, err := db.PublishEvent(EventReview, "missing-project", sid, nil); err == nil {
		t.Fatal("event for unknown project must violate the foreign key")
	}
	if _, err := db.PublishEvent(EventReview, pid, "missing-session", nil); err == nil {
		t.Fatal("event for unknown session must violate the foreign key")
	}
	lastSeq, err := db.MaxEventSeq()
	if err != nil || lastSeq != seq2 {
		t.Fatalf("MaxEventSeq after failed publishes = %d, %v; want %d", lastSeq, err, seq2)
	}
}
