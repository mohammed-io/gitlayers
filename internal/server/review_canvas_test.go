package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func canvasDo(t *testing.T, app *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload *bytes.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		payload = bytes.NewReader(encoded)
	} else {
		payload = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, payload)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)
	return rec
}

func decodeCanvas[T any](t *testing.T, rec *httptest.ResponseRecorder, wantStatus int) T {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("expected %d, got %d: %s", wantStatus, rec.Code, rec.Body.String())
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v (%s)", err, rec.Body.String())
	}
	return out
}

func TestReviewCanvasHunkDecisionsProgressAndPersistence(t *testing.T) {
	repo := makeRepo(t)
	dbPath := filepath.Join(t.TempDir(), "canvas.db")
	app, err := New(repo, WithDBPath(dbPath))
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	path := scope(t, app)
	session := postJSON[Session](t, app.Handler(), path+"/sessions", map[string]string{"mode": "working"})

	catalog := getJSON[HunkCatalog](t, app.Handler(), path+"/sessions/"+session.ID+"/hunks")
	if catalog.SessionID != session.ID || catalog.DiffHash == "" {
		t.Fatalf("catalog identity = %+v", catalog)
	}
	if len(catalog.Hunks) != 1 {
		t.Fatalf("expected 1 hunk for the fixture diff, got %d: %+v", len(catalog.Hunks), catalog.Hunks)
	}
	hunk := catalog.Hunks[0]
	if hunk.ID == "" || hunk.FilePath != "main.go" || hunk.StartLine <= 0 || hunk.EndLine < hunk.StartLine {
		t.Fatalf("unexpected hunk metadata: %+v", hunk)
	}
	if hunk.Decision != nil || hunk.Risk != "none" || hunk.RequiresAttention {
		t.Fatalf("fresh hunk should be undecided/no-risk: %+v", hunk)
	}
	if catalog.Progress.TotalHunks != 1 || catalog.Progress.Decided != 0 || catalog.Progress.Percent != 0 {
		t.Fatalf("fresh progress = %+v", catalog.Progress)
	}

	// Approve.
	rec := canvasDo(t, app, http.MethodPut, path+"/sessions/"+session.ID+"/hunks/"+hunk.ID+"/decision", map[string]any{
		"decision": "approve",
	})
	approved := decodeCanvas[struct {
		Status   string           `json:"status"`
		HunkID   string           `json:"hunkId"`
		Decision *HunkDecisionDoc `json:"decision"`
		Comment  *Feedback        `json:"comment"`
		Progress ReviewProgress   `json:"progress"`
	}](t, rec, http.StatusOK)
	if approved.Status != "recorded" || approved.HunkID != hunk.ID || approved.Decision == nil || approved.Decision.Decision != "approve" {
		t.Fatalf("approve response = %+v", approved)
	}
	if approved.Comment != nil {
		t.Fatalf("decision without comment must not create feedback: %+v", approved.Comment)
	}
	if approved.Progress.Decided != 1 || approved.Progress.Approved != 1 || approved.Progress.Percent != 100 {
		t.Fatalf("approved progress = %+v", approved.Progress)
	}
	progress := getJSON[ReviewProgress](t, app.Handler(), path+"/sessions/"+session.ID+"/progress")
	if progress.SessionID != session.ID || progress.Decided != 1 || progress.TotalHunks != 1 || progress.Percent != 100 {
		t.Fatalf("progress endpoint = %+v", progress)
	}

	// Persist across a server restart on the same database.
	if err := app.Close(); err != nil {
		t.Fatalf("close first server: %v", err)
	}
	reopened, err := New(repo, WithDBPath(dbPath))
	if err != nil {
		t.Fatalf("reopen server: %v", err)
	}
	defer reopened.Close()
	path = scope(t, reopened)
	catalog = getJSON[HunkCatalog](t, reopened.Handler(), path+"/sessions/"+session.ID+"/hunks")
	if len(catalog.Hunks) != 1 || catalog.Hunks[0].Decision == nil || catalog.Hunks[0].Decision.Decision != "approve" {
		t.Fatalf("decision did not persist across restart: %+v", catalog.Hunks)
	}
	if catalog.Progress.Decided != 1 || catalog.Progress.Percent != 100 {
		t.Fatalf("progress after restart = %+v", catalog.Progress)
	}
	app = reopened

	// Switch to reject with optional feedback; the linked comment is created once
	// and updated on later reject decisions.
	rec = canvasDo(t, app, http.MethodPut, path+"/sessions/"+session.ID+"/hunks/"+hunk.ID+"/decision", map[string]any{
		"decision": "reject", "comment": "Guard the new function.",
	})
	rejected := decodeCanvas[struct {
		Decision *HunkDecisionDoc `json:"decision"`
		Comment  *Feedback        `json:"comment"`
		Progress ReviewProgress   `json:"progress"`
	}](t, rec, http.StatusOK)
	if rejected.Decision == nil || rejected.Decision.Decision != "reject" || rejected.Comment == nil {
		t.Fatalf("reject response = %+v", rejected)
	}
	if rejected.Comment.Body != "Guard the new function." || rejected.Comment.FilePath != "main.go" ||
		rejected.Comment.StartLine != hunk.StartLine || rejected.Comment.EndLine != hunk.EndLine {
		t.Fatalf("reject comment = %+v", rejected.Comment)
	}
	if rejected.Decision.CommentID != rejected.Comment.ID {
		t.Fatalf("decision commentId = %q, comment id = %q", rejected.Decision.CommentID, rejected.Comment.ID)
	}
	if rejected.Progress.Approved != 0 || rejected.Progress.Rejected != 1 || rejected.Progress.Decided != 1 {
		t.Fatalf("rejected progress = %+v", rejected.Progress)
	}

	rec = canvasDo(t, app, http.MethodPut, path+"/sessions/"+session.ID+"/hunks/"+hunk.ID+"/decision", map[string]any{
		"decision": "reject", "comment": "Guard the new function and test it.",
	})
	updated := decodeCanvas[struct {
		Decision *HunkDecisionDoc `json:"decision"`
		Comment  *Feedback        `json:"comment"`
	}](t, rec, http.StatusOK)
	if updated.Comment == nil || updated.Comment.ID != rejected.Comment.ID || updated.Comment.Body != "Guard the new function and test it." {
		t.Fatalf("reject comment was not updated in place: %+v", updated.Comment)
	}
	sessionState := getJSON[Session](t, app.Handler(), path+"/sessions/"+session.ID)
	if len(sessionState.Feedback) != 1 || sessionState.Feedback[0].Body != "Guard the new function and test it." {
		t.Fatalf("session feedback = %+v", sessionState.Feedback)
	}
	catalog = getJSON[HunkCatalog](t, app.Handler(), path+"/sessions/"+session.ID+"/hunks")
	if len(catalog.Hunks[0].Feedback) != 1 || catalog.Hunks[0].Feedback[0].ID != rejected.Comment.ID {
		t.Fatalf("hunk feedback = %+v", catalog.Hunks[0].Feedback)
	}

	// Clearing a decision is undo; feedback history survives.
	rec = canvasDo(t, app, http.MethodDelete, path+"/sessions/"+session.ID+"/hunks/"+hunk.ID+"/decision", nil)
	cleared := decodeCanvas[struct {
		Status   string         `json:"status"`
		Decision any            `json:"decision"`
		Progress ReviewProgress `json:"progress"`
	}](t, rec, http.StatusOK)
	if cleared.Status != "cleared" || cleared.Decision != nil || cleared.Progress.Decided != 0 || cleared.Progress.Percent != 0 {
		t.Fatalf("clear response = %+v", cleared)
	}
	sessionState = getJSON[Session](t, app.Handler(), path+"/sessions/"+session.ID)
	if len(sessionState.Feedback) != 1 {
		t.Fatalf("clearing decision deleted feedback history: %+v", sessionState.Feedback)
	}

	// Validation: unknown hunk 404, invalid decision 400.
	bad := canvasDo(t, app, http.MethodPut, path+"/sessions/"+session.ID+"/hunks/nope/decision", map[string]any{"decision": "approve"})
	if bad.Code != http.StatusNotFound {
		t.Fatalf("unknown hunk = %d, want 404", bad.Code)
	}
	bad = canvasDo(t, app, http.MethodPut, path+"/sessions/"+session.ID+"/hunks/"+hunk.ID+"/decision", map[string]any{"decision": "maybe"})
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid decision = %d, want 400", bad.Code)
	}
}

// HunkDecisionDoc mirrors the decision wire shape for test decoding.
type HunkDecisionDoc struct {
	HunkID    string `json:"hunkId"`
	Decision  string `json:"decision"`
	CommentID string `json:"commentId"`
}

func TestReviewCanvasRisksAndExplanations(t *testing.T) {
	repo := makeRepo(t)
	dir := t.TempDir()
	layersPath := filepath.Join(dir, "layers.json")
	findingsPath := filepath.Join(dir, "findings.json")
	layers := `{
		"layers": [{
			"id": 1,
			"title": "Change the return value",
			"description": "Adjusts what the helper returns and adds a guard.",
			"files": [{
				"path": "main.go",
				"status": "modified",
				"added": 1,
				"deleted": 1,
				"summary": "File summary from describe.",
				"hunkSummaries": [{
					"start": 3, "end": 4, "severity": "high",
					"text": "Changes the return value and adds a guard."
				}]
			}]
		}],
		"overview": {"totals": {"files": 1, "added": 1, "removed": 1}, "summary": {"whatChanged": "w", "whyItMatters": "m", "risk": "Low risk"}}
	}`
	findings := `{
		"findings": [{
			"id": "REV-1", "question": "Is the new return value intended?", "severity": "major", "file": "main.go", "line": 3,
			"title": "Return value change is unguarded", "detail": "Callers expect the old value.",
			"status": "Open", "labels": ["correctness"], "layerId": 1
		}],
		"security": {
			"concerns": [{
				"id": "SEC-1", "title": "Behavior change reaches callers",
				"detail": "The changed return value flows to callers.", "severity": "High",
				"status": "Observed", "files": ["main.go"], "layerId": 1,
				"evidence": ["main.go:3"]
			}],
			"blast": {"stats": [], "nodes": [], "edges": []}
		},
		"diagrams": []
	}`
	if err := os.WriteFile(layersPath, []byte(layers), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(findingsPath, []byte(findings), 0o644); err != nil {
		t.Fatal(err)
	}
	app := newTestServer(t, repo, WithLayersJSON(layersPath), WithFindingsJSON(findingsPath))
	path := scope(t, app)
	session := postJSON[Session](t, app.Handler(), path+"/sessions", map[string]string{"mode": "working"})

	catalog := getJSON[HunkCatalog](t, app.Handler(), path+"/sessions/"+session.ID+"/hunks")
	if len(catalog.Hunks) != 1 {
		t.Fatalf("expected 1 hunk, got %+v", catalog.Hunks)
	}
	h := catalog.Hunks[0]
	if h.LayerID != 1 || h.LayerTitle != "Change the return value" || h.LayerDescription == "" {
		t.Fatalf("layer enrichment = %+v", h)
	}
	if h.FileSummary != "File summary from describe." {
		t.Fatalf("file summary = %q", h.FileSummary)
	}
	if h.Explanation != "Changes the return value and adds a guard." || h.ExplanationSource != "hunk-summary" {
		t.Fatalf("explanation = %q (%q)", h.Explanation, h.ExplanationSource)
	}
	if h.Risk != "high" || !h.RequiresAttention {
		t.Fatalf("risk = %q attention=%v", h.Risk, h.RequiresAttention)
	}
	kinds := map[string]HunkRisk{}
	for _, r := range h.Risks {
		kinds[r.Kind] = r
	}
	if f, ok := kinds["finding"]; !ok || f.RefID != "REV-1" || f.Severity != "high" || len(f.Evidence) == 0 {
		t.Fatalf("finding risk = %+v (all %+v)", f, h.Risks)
	}
	if s, ok := kinds["security"]; !ok || s.RefID != "SEC-1" || s.Severity != "high" || len(s.Evidence) != 1 {
		t.Fatalf("security risk = %+v (all %+v)", s, h.Risks)
	}
	// A summary's attention level names no concrete problem, so it adds no risk.
	if a, ok := kinds["attention"]; ok {
		t.Fatalf("summary severity must not become a risk: %+v", a)
	}
	if catalog.Progress.AttentionTotal != 1 || catalog.Progress.AttentionDecided != 0 {
		t.Fatalf("attention progress = %+v", catalog.Progress)
	}
}

func TestReviewCanvasHunkQuestionsAndAnswers(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	path := scope(t, app)
	session := postJSON[Session](t, app.Handler(), path+"/sessions", map[string]string{"mode": "working"})
	catalog := getJSON[HunkCatalog](t, app.Handler(), path+"/sessions/"+session.ID+"/hunks")
	hunk := catalog.Hunks[0]

	rec := canvasDo(t, app, http.MethodPost, path+"/sessions/"+session.ID+"/hunks/"+hunk.ID+"/questions", map[string]any{
		"question": "Why is the helper called twice?",
	})
	asked := decodeCanvas[struct {
		Question HunkQuestion   `json:"question"`
		Progress ReviewProgress `json:"progress"`
	}](t, rec, http.StatusCreated)
	if asked.Question.ID == "" || asked.Question.Body != "Why is the helper called twice?" || asked.Question.Status != "open" {
		t.Fatalf("asked question = %+v", asked.Question)
	}
	if asked.Progress.QuestionsTotal != 1 || asked.Progress.OpenQuestions != 1 {
		t.Fatalf("question progress = %+v", asked.Progress)
	}

	// Existing event stream carries the hunk question for the agent.
	events := getJSON[[]ReviewEvent](t, app.Handler(), path+"/sessions/"+session.ID+"/events?after=0")
	var eventReq *ExplanationRequest
	for _, e := range events {
		if e.Type == "explanation_requested" && e.ExplanationRequest != nil && e.ExplanationRequest.ID == asked.Question.ID {
			eventReq = e.ExplanationRequest
		}
	}
	if eventReq == nil || eventReq.HunkID != hunk.ID || eventReq.Question != "Why is the helper called twice?" {
		t.Fatalf("expected hunk question in explanation_requested event, got %+v", events)
	}

	// Agent answers through the existing explanations path with requestId.
	explanation := postJSON[Explanation](t, app.Handler(), path+"/sessions/"+session.ID+"/explanations", map[string]any{
		"filePath": hunk.FilePath, "startLine": hunk.StartLine, "endLine": hunk.EndLine,
		"body": "Because the cache is warmed twice.", "requestId": asked.Question.ID,
	})
	if explanation.ID == "" || explanation.HunkID != hunk.ID || explanation.RequestID != asked.Question.ID {
		t.Fatalf("explanation = %+v", explanation)
	}
	catalog = getJSON[HunkCatalog](t, app.Handler(), path+"/sessions/"+session.ID+"/hunks")
	if len(catalog.Hunks[0].Questions) != 1 {
		t.Fatalf("questions = %+v", catalog.Hunks[0].Questions)
	}
	q := catalog.Hunks[0].Questions[0]
	if q.Status != "answered" || q.Answer == nil || q.Answer.ExplanationID != explanation.ID || q.Answer.Body != "Because the cache is warmed twice." {
		t.Fatalf("answered question = %+v", q)
	}
	if catalog.Progress.OpenQuestions != 0 || catalog.Progress.QuestionsTotal != 1 {
		t.Fatalf("answered progress = %+v", catalog.Progress)
	}

	requests := getJSON[[]ExplanationRequest](t, app.Handler(), path+"/sessions/"+session.ID+"/explanation-requests")
	if len(requests) != 1 || !requests[0].Resolved || requests[0].HunkID != hunk.ID || requests[0].Question == "" {
		t.Fatalf("explanation requests = %+v", requests)
	}

	// Validation and unknown hunk.
	bad := canvasDo(t, app, http.MethodPost, path+"/sessions/"+session.ID+"/hunks/"+hunk.ID+"/questions", map[string]any{"question": "  "})
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("empty question = %d, want 400", bad.Code)
	}
	bad = canvasDo(t, app, http.MethodPost, path+"/sessions/"+session.ID+"/hunks/nope/questions", map[string]any{"question": "Why?"})
	if bad.Code != http.StatusNotFound {
		t.Fatalf("unknown hunk question = %d, want 404", bad.Code)
	}
}

func TestReviewCanvasFeedbackEvidenceAndVerification(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	path := scope(t, app)
	session := postJSON[Session](t, app.Handler(), path+"/sessions", map[string]string{"mode": "working"})
	comment := postJSON[Feedback](t, app.Handler(), path+"/sessions/"+session.ID+"/feedback", map[string]any{
		"filePath": "main.go", "startLine": 3, "endLine": 4, "body": "Rename value() to count().",
	})
	sendToAgent(t, app, path, session.ID, comment.ID)

	// Verification before apply is a conflict.
	rec := canvasDo(t, app, http.MethodPost, path+"/sessions/"+session.ID+"/feedback/"+comment.ID+"/verify", map[string]any{"status": "verified"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("verify before apply = %d, want 409", rec.Code)
	}

	// Agent applies with test evidence (the same endpoint the MCP tool calls).
	applied := postJSON[map[string]any](t, app.Handler(), path+"/sessions/"+session.ID+"/feedback/"+comment.ID+"/applied", map[string]any{
		"note": "Renamed value() to count().", "testEvidence": "go test ./... — PASS (3 tests)",
	})
	if applied["status"] != "recorded" || applied["verification"] != "pending" {
		t.Fatalf("applied response = %+v", applied)
	}

	sessionState := getJSON[Session](t, app.Handler(), path+"/sessions/"+session.ID)
	if len(sessionState.Feedback) != 1 {
		t.Fatalf("session feedback = %+v", sessionState.Feedback)
	}
	fb := sessionState.Feedback[0]
	if !fb.Resolved || fb.AppliedAt == nil || fb.AppliedNote != "Renamed value() to count()." ||
		fb.TestEvidence != "go test ./... — PASS (3 tests)" || fb.Verification != "pending" {
		t.Fatalf("applied feedback wire = %+v", fb)
	}

	appliedList := getJSON[[]AppliedFeedback](t, app.Handler(), path+"/sessions/"+session.ID+"/feedback/applied")
	if len(appliedList) != 1 || appliedList[0].TestEvidence != "go test ./... — PASS (3 tests)" ||
		appliedList[0].Verification != "pending" || appliedList[0].Note != "Renamed value() to count()." {
		t.Fatalf("applied list = %+v", appliedList)
	}

	catalog := getJSON[HunkCatalog](t, app.Handler(), path+"/sessions/"+session.ID+"/hunks")
	if catalog.Progress.AppliedFeedback != 1 || catalog.Progress.PendingVerification != 1 || catalog.Progress.VerifiedFeedback != 0 {
		t.Fatalf("progress after apply = %+v", catalog.Progress)
	}
	if len(catalog.Hunks[0].Feedback) != 1 || catalog.Hunks[0].Feedback[0].TestEvidence == "" {
		t.Fatalf("hunk feedback evidence = %+v", catalog.Hunks[0].Feedback)
	}

	// Human verifies.
	rec = canvasDo(t, app, http.MethodPost, path+"/sessions/"+session.ID+"/feedback/"+comment.ID+"/verify", map[string]any{
		"status": "verified", "note": "Matches the comment; tests pass.",
	})
	verified := decodeCanvas[struct {
		Status           string         `json:"status"`
		CommentID        string         `json:"commentId"`
		Resolved         bool           `json:"resolved"`
		Verification     string         `json:"verification"`
		VerificationNote string         `json:"verificationNote"`
		VerifiedAt       *string        `json:"verifiedAt"`
		Progress         ReviewProgress `json:"progress"`
	}](t, rec, http.StatusOK)
	if verified.Status != "verified" || verified.CommentID != comment.ID || !verified.Resolved ||
		verified.Verification != "verified" || verified.VerificationNote != "Matches the comment; tests pass." ||
		verified.VerifiedAt == nil {
		t.Fatalf("verify response = %+v", verified)
	}
	if verified.Progress.PendingVerification != 0 || verified.Progress.VerifiedFeedback != 1 {
		t.Fatalf("verified progress = %+v", verified.Progress)
	}
	appliedList = getJSON[[]AppliedFeedback](t, app.Handler(), path+"/sessions/"+session.ID+"/feedback/applied")
	if appliedList[0].Verification != "verified" || appliedList[0].VerificationNote == "" || appliedList[0].VerifiedAt == nil {
		t.Fatalf("applied list after verify = %+v", appliedList[0])
	}

	// Reopen returns it to the agent's pending queue with context.
	rec = canvasDo(t, app, http.MethodPost, path+"/sessions/"+session.ID+"/feedback/"+comment.ID+"/verify", map[string]any{
		"status": "reopened", "note": "Edge case still fails.",
	})
	reopened := decodeCanvas[struct {
		Status       string  `json:"status"`
		Resolved     bool    `json:"resolved"`
		Verification string  `json:"verification"`
		VerifiedAt   *string `json:"verifiedAt"`
	}](t, rec, http.StatusOK)
	if reopened.Status != "reopened" || reopened.Resolved || reopened.Verification != "reopened" || reopened.VerifiedAt != nil {
		t.Fatalf("reopen response = %+v", reopened)
	}
	sessionState = getJSON[Session](t, app.Handler(), path+"/sessions/"+session.ID)
	if sessionState.Feedback[0].Resolved || sessionState.Feedback[0].Verification != "reopened" {
		t.Fatalf("reopened feedback wire = %+v", sessionState.Feedback[0])
	}
	pending := getJSON[PendingFeedback](t, app.Handler(), path+"/sessions/"+session.ID+"/feedback/pending")
	if len(pending.Comments) != 1 || pending.Comments[0].ID != comment.ID ||
		pending.Comments[0].AppliedNote != "Renamed value() to count()." ||
		pending.Comments[0].TestEvidence != "go test ./... — PASS (3 tests)" ||
		pending.Comments[0].VerificationNote != "Edge case still fails." {
		t.Fatalf("pending reopened feedback = %+v", pending.Comments)
	}

	// Validation and unknown comment.
	bad := canvasDo(t, app, http.MethodPost, path+"/sessions/"+session.ID+"/feedback/"+comment.ID+"/verify", map[string]any{"status": "nope"})
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid verify status = %d, want 400", bad.Code)
	}
	bad = canvasDo(t, app, http.MethodPost, path+"/sessions/"+session.ID+"/feedback/missing/verify", map[string]any{"status": "verified"})
	if bad.Code != http.StatusNotFound {
		t.Fatalf("unknown verify comment = %d, want 404", bad.Code)
	}
}
