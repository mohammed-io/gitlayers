package mcp

import (
	"context"
	"net/http"
	"testing"

	"github.com/mohammed-io/letsreview/internal/server"
)

func TestGetReviewProgressReadsHunksAndFiltersFiles(t *testing.T) {
	repo := makeMCPRepo(t)
	srv := newTestMCPServer(t, "127.0.0.1:0")
	sessionID, _ := startSession(t, srv, repo)
	base := srv.httpAddr()
	scope := projectScope(t, base, repo)

	var catalog server.HunkCatalog
	getAPI(t, base, scope+"/sessions/"+sessionID+"/hunks", &catalog)
	if len(catalog.Hunks) == 0 {
		t.Fatal("fixture needs at least one review hunk")
	}
	firstPath := catalog.Hunks[0].FilePath
	decisionPath := scope + "/sessions/" + sessionID + "/hunks/" + catalog.Hunks[0].ID + "/decision"
	doAPI(t, http.MethodPut, "http://"+base+decisionPath,
		map[string]any{"decision": "approve"}, nil)

	all, err := srv.doGetReviewProgress(context.Background(), sessionID, "")
	if err != nil {
		t.Fatalf("get review progress: %v", err)
	}
	allCatalog := all.(server.HunkCatalog)
	if allCatalog.Progress.Decided != 1 || allCatalog.Hunks[0].Decision == nil ||
		allCatalog.Hunks[0].Decision.Decision != "approve" {
		t.Fatalf("progress should reflect backend decision: %+v", allCatalog)
	}

	filtered, err := srv.doGetReviewProgress(context.Background(), sessionID, firstPath)
	if err != nil {
		t.Fatalf("get filtered review progress: %v", err)
	}
	filteredCatalog := filtered.(server.HunkCatalog)
	if len(filteredCatalog.Hunks) == 0 {
		t.Fatal("expected hunks for requested file")
	}
	for _, hunk := range filteredCatalog.Hunks {
		if hunk.FilePath != firstPath {
			t.Fatalf("file filter returned hunk for %q", hunk.FilePath)
		}
	}
	if filteredCatalog.Progress.TotalHunks != allCatalog.Progress.TotalHunks {
		t.Fatalf("file filter should preserve session-wide progress: %+v", filteredCatalog.Progress)
	}
}

func TestMCPReviewCanvasQuestionsAndFeedbackEvidence(t *testing.T) {
	repo := makeMCPRepo(t)
	srv := newTestMCPServer(t, "127.0.0.1:0")
	sessionID, lastSeq := startSession(t, srv, repo)
	base := srv.httpAddr()
	scope := projectScope(t, base, repo)

	var catalog server.HunkCatalog
	getAPI(t, base, scope+"/sessions/"+sessionID+"/hunks", &catalog)
	if len(catalog.Hunks) == 0 {
		t.Fatalf("expected review hunks, got %+v", catalog)
	}
	hunk := catalog.Hunks[0]

	// Reviewer asks a hunk question through the UI API.
	var asked struct {
		Question server.HunkQuestion `json:"question"`
	}
	postAPI(t, base, scope+"/sessions/"+sessionID+"/hunks/"+hunk.ID+"/questions",
		map[string]any{"question": "Why is the guard checked twice?"}, &asked)
	if asked.Question.ID == "" || asked.Question.Status != "open" {
		t.Fatalf("asked question = %+v", asked.Question)
	}

	// Agent sees it on the existing event poll and answers via the existing
	// submit_explanation tool (with requestId).
	events := getPendingEvents(t, srv, sessionID, lastSeq)
	found := false
	for _, event := range events.Events {
		if event.Type == "explanation_requested" && event.ExplanationRequest != nil &&
			event.ExplanationRequest.ID == asked.Question.ID {
			found = event.ExplanationRequest.HunkID == hunk.ID &&
				event.ExplanationRequest.Question == "Why is the guard checked twice?"
		}
	}
	if !found {
		t.Fatalf("hunk question missing from pending events: %+v", events.Events)
	}
	if _, err := srv.doSubmitExplanation(context.Background(), sessionID, hunk.FilePath,
		hunk.StartLine, hunk.EndLine, "The outer guard covers cached calls.", asked.Question.ID); err != nil {
		t.Fatalf("submit hunk answer: %v", err)
	}
	getAPI(t, base, scope+"/sessions/"+sessionID+"/hunks", &catalog)
	if len(catalog.Hunks[0].Questions) != 1 || catalog.Hunks[0].Questions[0].Status != "answered" ||
		catalog.Hunks[0].Questions[0].Answer == nil ||
		catalog.Hunks[0].Questions[0].Answer.Body != "The outer guard covers cached calls." {
		t.Fatalf("answered hunk question = %+v", catalog.Hunks[0].Questions)
	}

	// Feedback loop: human sends comment, agent applies with test evidence.
	commentID := addFeedback(t, base, scope, sessionID)
	sendComments(t, base, scope, sessionID, commentID)
	applied, err := srv.doMarkFeedbackApplied(context.Background(), sessionID, commentID,
		"Added the guard.", "go test ./... — PASS (2 tests)")
	if err != nil {
		t.Fatalf("mark feedback applied: %v", err)
	}
	if m := applied.(map[string]string); m["status"] != "applied" || m["verification"] != "pending" {
		t.Fatalf("applied result = %+v", m)
	}
	var notes []server.AppliedFeedback
	getAPI(t, base, scope+"/sessions/"+sessionID+"/feedback/applied", &notes)
	if len(notes) != 1 || notes[0].TestEvidence != "go test ./... — PASS (2 tests)" ||
		notes[0].Verification != "pending" {
		t.Fatalf("applied feedback = %+v", notes)
	}

	// Human verifies, then reopens. Reopened feedback returns to
	// get_feedback with the reviewer's note and previous test evidence.
	var verifyResp map[string]any
	postAPI(t, base, scope+"/sessions/"+sessionID+"/feedback/"+commentID+"/verify",
		map[string]any{"status": "verified", "note": "Looks right."}, &verifyResp)
	if verifyResp["verification"] != "verified" {
		t.Fatalf("verify response = %+v", verifyResp)
	}
	pending := getFeedback(t, srv, sessionID)
	if len(pending.Comments) != 0 {
		t.Fatalf("verified feedback must leave the agent queue, got %+v", pending.Comments)
	}

	var reopened map[string]any
	postAPI(t, base, scope+"/sessions/"+sessionID+"/feedback/"+commentID+"/verify",
		map[string]any{"status": "reopened", "note": "Edge case still fails."}, &reopened)
	if reopened["verification"] != "reopened" || reopened["resolved"] != false {
		t.Fatalf("reopen response = %+v", reopened)
	}
	pending = getFeedback(t, srv, sessionID)
	if len(pending.Comments) != 1 || pending.Comments[0].ID != commentID ||
		pending.Comments[0].AppliedNote != "Added the guard." ||
		pending.Comments[0].TestEvidence != "go test ./... — PASS (2 tests)" ||
		pending.Comments[0].VerificationNote != "Edge case still fails." {
		t.Fatalf("reopened feedback in agent queue = %+v", pending.Comments)
	}

	// The agent can close the reopened comment again with fresh evidence.
	if _, err := srv.doMarkFeedbackApplied(context.Background(), sessionID, commentID,
		"Handled the edge case.", "go test ./... — PASS (4 tests)"); err != nil {
		t.Fatalf("reapply reopened feedback: %v", err)
	}
	pending = getFeedback(t, srv, sessionID)
	if len(pending.Comments) != 0 {
		t.Fatalf("reapplied feedback should leave the queue, got %+v", pending.Comments)
	}
}
