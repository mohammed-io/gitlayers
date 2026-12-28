package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go.laravel.com/web"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mohammed-io/letsreview/internal/changestack"
	"github.com/mohammed-io/letsreview/internal/gitdiff"
	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// Review canvas: hunk-by-hunk human review. Hunks are derived
// deterministically from the session's stored unified diff; human decisions,
// questions/answers, test evidence and verification persist in SQLite so a
// reviewer can leave and resume without losing progress. Decisions and
// verification are human-only (HTTP/UI) — no MCP tool writes them.

// EventFeedbackVerified is published when a reviewer verifies or reopens
// applied feedback. Like feedback_applied it rides the events table.
const EventFeedbackVerified = "feedback_verified"

var reviewHunkHeaderRe = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// HunkRisk is one evidence-backed reason a hunk needs human judgment.
type HunkRisk struct {
	Kind     string   `json:"kind"` // finding|security|attention
	Severity string   `json:"severity"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Evidence []string `json:"evidence"`
	RefID    string   `json:"refId,omitempty"`
	Question string   `json:"question,omitempty"`
}

// HunkAnswer is the agent's answer to one hunk question.
type HunkAnswer struct {
	ExplanationID string    `json:"explanationId"`
	Body          string    `json:"body"`
	AnsweredAt    time.Time `json:"answeredAt"`
}

// HunkQuestion is a reviewer question anchored to a hunk, answered through
// the existing explanation_requested / explanation_submitted path.
type HunkQuestion struct {
	ID      string      `json:"id"`
	Body    string      `json:"body"`
	Status  string      `json:"status"` // open|answered
	AskedAt time.Time   `json:"askedAt"`
	Answer  *HunkAnswer `json:"answer,omitempty"`
	// Answering is true while the server is streaming the answer; Forked
	// reports the answer came from a fork of the describe pass session;
	// Error is why the server-side answer failed (empty otherwise).
	Answering bool   `json:"answering"`
	Forked    bool   `json:"forked"`
	Error     string `json:"error"`
}

// Hunk is one reviewable hunk in the session catalog.
type Hunk struct {
	ID                string              `json:"id"`
	FilePath          string              `json:"filePath"`
	Header            string              `json:"header"`
	OldStart          int                 `json:"oldStart"`
	OldLines          int                 `json:"oldLines"`
	NewStart          int                 `json:"newStart"`
	NewLines          int                 `json:"newLines"`
	StartLine         int                 `json:"startLine"`
	EndLine           int                 `json:"endLine"`
	Added             int                 `json:"added"`
	Deleted           int                 `json:"deleted"`
	LayerID           int                 `json:"layerId,omitempty"`
	LayerTitle        string              `json:"layerTitle,omitempty"`
	LayerDescription  string              `json:"layerDescription,omitempty"`
	FileSummary       string              `json:"fileSummary,omitempty"`
	Explanation       string              `json:"explanation,omitempty"`
	ExplanationSource string              `json:"explanationSource,omitempty"`
	Risk              string              `json:"risk"`
	RequiresAttention bool                `json:"requiresAttention"`
	Risks             []HunkRisk          `json:"risks"`
	Decision          *store.HunkDecision `json:"decision"`
	Questions         []HunkQuestion      `json:"questions"`
	Feedback          []Feedback          `json:"feedback"`
}

// FileProgress is one file's hunk-decision progress.
type FileProgress struct {
	FilePath   string `json:"filePath"`
	TotalHunks int    `json:"totalHunks"`
	Decided    int    `json:"decided"`
	Approved   int    `json:"approved"`
	Rejected   int    `json:"rejected"`
}

// ReviewProgress summarizes persistent review state for one session.
type ReviewProgress struct {
	SessionID           string         `json:"sessionId"`
	TotalFiles          int            `json:"totalFiles"`
	TotalHunks          int            `json:"totalHunks"`
	Decided             int            `json:"decided"`
	Approved            int            `json:"approved"`
	Rejected            int            `json:"rejected"`
	Undecided           int            `json:"undecided"`
	Percent             int            `json:"percent"`
	AttentionTotal      int            `json:"attentionTotal"`
	AttentionDecided    int            `json:"attentionDecided"`
	QuestionsTotal      int            `json:"questionsTotal"`
	OpenQuestions       int            `json:"openQuestions"`
	CommentsTotal       int            `json:"commentsTotal"`
	UnresolvedComments  int            `json:"unresolvedComments"`
	SentComments        int            `json:"sentComments"`
	AppliedFeedback     int            `json:"appliedFeedback"`
	PendingVerification int            `json:"pendingVerification"`
	VerifiedFeedback    int            `json:"verifiedFeedback"`
	ReopenedFeedback    int            `json:"reopenedFeedback"`
	PerFile             []FileProgress `json:"perFile"`
}

// HunkCatalog is the GET .../hunks response.
type HunkCatalog struct {
	SessionID string         `json:"sessionId"`
	DiffHash  string         `json:"diffHash"`
	Progress  ReviewProgress `json:"progress"`
	Hunks     []Hunk         `json:"hunks"`
}

type reviewHunk struct {
	id       string
	filePath string
	header   string
	oldStart int
	oldLines int
	newStart int
	newLines int
	start    int
	end      int
	added    int
	deleted  int
	lines    []gitdiff.Line
}

// sessionReviewHunks derives the ordered hunk catalog from a stored unified
// diff. IDs hash path + header + line contents so edits turn into new hunks.
func sessionReviewHunks(raw string) []reviewHunk {
	files := gitdiff.ParseUnified(raw)
	out := []reviewHunk{}
	for _, f := range files {
		for _, h := range f.Hunks {
			m := reviewHunkHeaderRe.FindStringSubmatch(h.Header)
			if m == nil {
				continue
			}
			oldStart, _ := strconv.Atoi(m[1])
			oldLines := 1
			if m[2] != "" {
				oldLines, _ = strconv.Atoi(m[2])
			}
			newStart, _ := strconv.Atoi(m[3])
			newLines := 1
			if m[4] != "" {
				newLines, _ = strconv.Atoi(m[4])
			}
			end := newStart + newLines - 1
			if newLines <= 0 || end < newStart {
				end = newStart
			}
			rh := reviewHunk{
				filePath: f.Path,
				header:   h.Header,
				oldStart: oldStart,
				oldLines: oldLines,
				newStart: newStart,
				newLines: newLines,
				start:    newStart,
				end:      end,
				lines:    h.Lines,
			}
			for _, ln := range h.Lines {
				switch ln.Kind {
				case "add":
					rh.added++
				case "del":
					rh.deleted++
				}
			}
			rh.id = hunkID(rh)
			out = append(out, rh)
		}
	}
	return out
}

// covers reports whether a new-side line belongs to the hunk. A deleted file
// has no new-side lines: its hunk starts at 0 and findings on it use line 1.
func (h reviewHunk) covers(line int) bool {
	return line >= h.start && line <= max(h.end, 1)
}

func hunkID(h reviewHunk) string {
	sum := sha256.New()
	sum.Write([]byte(h.filePath))
	sum.Write([]byte{0})
	sum.Write([]byte(h.header))
	sum.Write([]byte{0})
	for _, ln := range h.lines {
		sum.Write([]byte(ln.Kind))
		sum.Write([]byte{':'})
		sum.Write([]byte(ln.Text))
		sum.Write([]byte{0})
	}
	return hex.EncodeToString(sum.Sum(nil))[:16]
}

func findReviewHunk(hunks []reviewHunk, id string) (reviewHunk, bool) {
	for _, h := range hunks {
		if h.id == id {
			return h, true
		}
	}
	return reviewHunk{}, false
}

// normalizeRisk maps source severities (finding critical/major/minor/trivial,
// security High/Critical, describe high/medium/low) onto the review canvas
// scale critical > high > medium > low.
func normalizeRisk(severity string) string {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "critical":
		return "critical"
	case "major", "high":
		return "high"
	case "medium", "minor":
		return "medium"
	case "trivial", "low", "info":
		return "low"
	default:
		return "low"
	}
}

func riskRank(risk string) int {
	switch risk {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}

func maxRisk(risks []HunkRisk) string {
	best := "none"
	for _, r := range risks {
		if riskRank(r.Severity) > riskRank(best) {
			best = r.Severity
		}
	}
	return best
}

func rangesOverlap(aStart, aEnd, bStart, bEnd int) bool {
	if aEnd < aStart {
		aEnd = aStart
	}
	if bEnd < bStart {
		bEnd = bStart
	}
	return aStart <= bEnd && bStart <= aEnd
}

// reviewStackFor builds the latest stack view model against a session's
// stored diff (not the live tree), so hunk explanations/risks belong to the
// exact snapshot being reviewed.
func (s *Server) reviewStackFor(ctx context.Context, projectID, raw string) *changestack.Stack {
	project, ok := s.project(projectID)
	if !ok {
		return nil
	}
	content := s.stackContentFor(projectID)
	var layers *changestack.LayersJSON
	if len(content.layers) > 0 {
		if l, err := changestack.LoadLayersJSONReader(string(content.layers)); err == nil {
			layers = l
		}
	}
	findings := &changestack.FindingsJSON{}
	if len(content.findings) > 0 {
		if f, err := changestack.LoadFindingsJSONReader(string(content.findings)); err == nil {
			findings = f
		}
	}
	meta := changestack.RepoMeta{
		Repo:    project.Repo,
		Branch:  gitdiff.Branch(ctx, project.RepoPath),
		BaseRef: s.baseRefFor(project.RepoPath),
	}
	return changestack.Build(raw, layers, findings, meta)
}

type layerFileInfo struct {
	layerID     int
	title       string
	description string
	file        changestack.File
	summarySet  bool
}

func stackFileIndex(stack *changestack.Stack) map[string]layerFileInfo {
	out := map[string]layerFileInfo{}
	if stack == nil {
		return out
	}
	for _, layer := range stack.Layers {
		for _, f := range layer.Files {
			if _, exists := out[f.Path]; !exists {
				out[f.Path] = layerFileInfo{
					layerID:     layer.ID,
					title:       layer.Title,
					description: layer.Description,
					file:        f,
				}
			}
		}
	}
	return out
}

func enrichReviewHunk(h reviewHunk, stack *changestack.Stack, index map[string]layerFileInfo) Hunk {
	out := Hunk{
		ID:        h.id,
		FilePath:  h.filePath,
		Header:    h.header,
		OldStart:  h.oldStart,
		OldLines:  h.oldLines,
		NewStart:  h.newStart,
		NewLines:  h.newLines,
		StartLine: h.start,
		EndLine:   h.end,
		Added:     h.added,
		Deleted:   h.deleted,
		Risks:     []HunkRisk{},
		Questions: []HunkQuestion{},
		Feedback:  []Feedback{},
	}
	info, ok := index[h.filePath]
	if ok {
		out.LayerID = info.layerID
		out.LayerTitle = info.title
		out.LayerDescription = info.description
		out.FileSummary = info.file.Summary
	}

	var explanations []string
	if ok {
		for _, sum := range info.file.HunkSummaries {
			if !rangesOverlap(sum.Start, sum.End, h.start, h.end) {
				continue
			}
			if text := strings.TrimSpace(sum.Text); text != "" {
				explanations = append(explanations, text)
			}
		}
	}
	if len(explanations) > 0 {
		out.Explanation = strings.Join(explanations, " ")
		out.ExplanationSource = "hunk-summary"
	}

	if stack != nil {
		for _, f := range stack.Findings {
			if f.File != h.filePath {
				continue
			}
			if f.Line != 0 && !h.covers(f.Line) {
				continue
			}
			evidence := append([]string{}, f.Labels...)
			out.Risks = append(out.Risks, HunkRisk{
				Kind:     "finding",
				Severity: normalizeRisk(f.Severity),
				Title:    f.Title,
				Detail:   f.Detail,
				Evidence: evidence,
				RefID:    f.ID,
				Question: f.Question,
			})
		}
		for _, concern := range stack.Concerns {
			applies := false
			for _, p := range concern.Files {
				if p == h.filePath {
					applies = true
					break
				}
			}
			if !applies && len(concern.Files) == 0 && concern.LayerID != 0 && ok && concern.LayerID == info.layerID {
				applies = true
			}
			if !applies {
				continue
			}
			evidence := append([]string{}, concern.Evidence...)
			// The concern informs every hunk of its file, but its question is
			// asked only where it was raised.
			question := concern.Question
			if concern.Line != 0 && len(concern.Files) > 0 && (concern.Files[0] != h.filePath || !h.covers(concern.Line)) {
				question = ""
			}
			out.Risks = append(out.Risks, HunkRisk{
				Kind:     "security",
				Severity: normalizeRisk(concern.Severity),
				Title:    concern.Title,
				Detail:   concern.Detail,
				Evidence: evidence,
				RefID:    concern.ID,
				Question: question,
			})
		}
	}

	out.Risk = maxRisk(out.Risks)
	// A severe finding is not by itself a decision: only a stated question is.
	out.RequiresAttention = slices.ContainsFunc(out.Risks, func(r HunkRisk) bool { return r.Question != "" })
	return out
}

func questionsByHunk(reqs []store.ExplanationRequest, exps []store.Explanation) map[string][]HunkQuestion {
	answerByRequest := map[string]store.Explanation{}
	for _, e := range exps {
		if e.RequestID != "" {
			if _, exists := answerByRequest[e.RequestID]; !exists {
				answerByRequest[e.RequestID] = e
			}
		}
	}
	out := map[string][]HunkQuestion{}
	for _, r := range reqs {
		if r.HunkID == "" || r.Question == "" {
			continue
		}
		q := HunkQuestion{
			ID:      r.ID,
			Body:    r.Question,
			Status:  "open",
			AskedAt: r.CreatedAt,
		}
		if e, ok := answerByRequest[r.ID]; ok {
			q.Status = "answered"
			q.Answer = &HunkAnswer{ExplanationID: e.ID, Body: e.Body, AnsweredAt: e.CreatedAt}
		}
		out[r.HunkID] = append(out[r.HunkID], q)
	}
	return out
}

func hunkFeedback(h reviewHunk, feedback []Feedback) []Feedback {
	out := []Feedback{}
	for _, fb := range feedback {
		if fb.FilePath != h.filePath {
			continue
		}
		if fb.StartLine <= 0 && fb.EndLine <= 0 {
			continue
		}
		if rangesOverlap(fb.StartLine, fb.EndLine, h.start, h.end) {
			out = append(out, fb)
		}
	}
	return out
}

// buildHunkCatalog assembles the hunk catalog and progress from the session
// diff plus stored decisions, questions, explanations and feedback.
func (s *Server) buildHunkCatalog(ctx context.Context, projectID string, row store.Session, comments []store.Comment) HunkCatalog {
	rhunks := sessionReviewHunks(row.Diff)
	decisions, err := s.store.db.ListHunkDecisions(row.ID)
	if err != nil {
		Log.Error("list hunk decisions", "session", row.ID, "err", err)
	}
	decisionByHunk := map[string]store.HunkDecision{}
	for _, d := range decisions {
		decisionByHunk[d.HunkID] = d
	}
	reqs, err := s.store.db.ListExplanationRequests(row.ID)
	if err != nil {
		Log.Error("list explanation requests", "session", row.ID, "err", err)
	}
	exps, err := s.store.db.ListExplanations(row.ID)
	if err != nil {
		Log.Error("list explanations", "session", row.ID, "err", err)
	}
	questions := questionsByHunk(reqs, exps)
	for _, qs := range questions {
		for i := range qs {
			s.decorateHunkQuestion(&qs[i])
		}
	}

	feedback := wireComments(comments)
	s.stampSentAt(feedback)

	stack := s.reviewStackFor(ctx, projectID, row.Diff)
	index := stackFileIndex(stack)

	catalog := HunkCatalog{
		SessionID: row.ID,
		DiffHash:  layergen.HashDiff(row.Diff),
		Hunks:     make([]Hunk, 0, len(rhunks)),
	}
	perFileOrder := []string{}
	perFile := map[string]*FileProgress{}
	for _, rh := range rhunks {
		h := enrichReviewHunk(rh, stack, index)
		if d, ok := decisionByHunk[rh.id]; ok {
			dd := d
			h.Decision = &dd
		}
		if qs := questions[rh.id]; len(qs) > 0 {
			h.Questions = qs
		}
		h.Feedback = hunkFeedback(rh, feedback)
		catalog.Hunks = append(catalog.Hunks, h)

		fp, ok := perFile[rh.filePath]
		if !ok {
			fp = &FileProgress{FilePath: rh.filePath}
			perFile[rh.filePath] = fp
			perFileOrder = append(perFileOrder, rh.filePath)
		}
		fp.TotalHunks++
		catalog.Progress.TotalHunks++
		if h.RequiresAttention {
			catalog.Progress.AttentionTotal++
		}
		if h.Decision != nil {
			catalog.Progress.Decided++
			fp.Decided++
			if h.Decision.Decision == "reject" {
				catalog.Progress.Rejected++
				fp.Rejected++
			} else {
				catalog.Progress.Approved++
				fp.Approved++
			}
			if h.RequiresAttention {
				catalog.Progress.AttentionDecided++
			}
		}
	}
	catalog.Progress.SessionID = row.ID
	catalog.Progress.TotalFiles = len(perFileOrder)
	catalog.Progress.Undecided = catalog.Progress.TotalHunks - catalog.Progress.Decided
	if catalog.Progress.TotalHunks > 0 {
		catalog.Progress.Percent = (catalog.Progress.Decided*100 + catalog.Progress.TotalHunks/2) / catalog.Progress.TotalHunks
	}
	catalog.Progress.PerFile = make([]FileProgress, 0, len(perFileOrder))
	for _, p := range perFileOrder {
		catalog.Progress.PerFile = append(catalog.Progress.PerFile, *perFile[p])
	}
	for _, h := range catalog.Hunks {
		catalog.Progress.QuestionsTotal += len(h.Questions)
		for _, q := range h.Questions {
			if q.Status == "open" {
				catalog.Progress.OpenQuestions++
			}
		}
	}
	catalog.Progress.CommentsTotal = len(feedback)
	for _, fb := range feedback {
		if !fb.Resolved {
			catalog.Progress.UnresolvedComments++
		}
		if fb.SentAt != nil {
			catalog.Progress.SentComments++
		}
		if fb.AppliedAt != nil {
			catalog.Progress.AppliedFeedback++
		}
		switch fb.Verification {
		case "pending":
			catalog.Progress.PendingVerification++
		case "verified":
			catalog.Progress.VerifiedFeedback++
		case "reopened":
			catalog.Progress.ReopenedFeedback++
		}
	}
	return catalog
}

// reviewContext loads the project's session for a review handler. The
// returned response is non-nil when the lookup failed and must be returned.
func (s *Server) reviewContext(r *web.Request, projectID string) (store.Session, []store.Comment, *web.Response) {
	sessionID := r.PathValue("id")
	if _, ok := s.project(projectID); !ok {
		return store.Session{}, nil, errorResponse(http.StatusNotFound, errors.New("project not found"))
	}
	row, comments, ok := s.sessionRow(projectID, sessionID)
	if !ok {
		return store.Session{}, nil, errorResponse(http.StatusNotFound, errors.New("session not found"))
	}
	return row, comments, nil
}

func (s *Server) projectReviewHunks(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	row, comments, failed := s.reviewContext(r, projectID)
	if failed != nil {
		return failed
	}
	return jsonResponse(http.StatusOK, s.buildHunkCatalog(r.Context(), projectID, row, comments))
}

func (s *Server) projectReviewProgress(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	row, comments, failed := s.reviewContext(r, projectID)
	if failed != nil {
		return failed
	}
	return jsonResponse(http.StatusOK, s.buildHunkCatalog(r.Context(), projectID, row, comments).Progress)
}

func (s *Server) projectSetHunkDecision(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	row, comments, failed := s.reviewContext(r, projectID)
	if failed != nil {
		return failed
	}
	hunks := sessionReviewHunks(row.Diff)
	hunkID := r.PathValue("hunkID")
	h, ok := findReviewHunk(hunks, hunkID)
	if !ok {
		return errorResponse(http.StatusNotFound, errors.New("hunk not found"))
	}
	var req struct {
		Decision string `json:"decision"`
		Comment  string `json:"comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	if req.Decision != "approve" && req.Decision != "reject" {
		return errorResponse(http.StatusBadRequest, errors.New("decision must be approve or reject"))
	}

	existing, _ := s.store.db.GetHunkDecision(row.ID, hunkID)
	commentID := existing.CommentID
	if text := strings.TrimSpace(req.Comment); text != "" {
		linked := false
		if commentID != "" {
			for _, c := range comments {
				if c.ID == commentID {
					if err := s.store.db.UpdateCommentBody(commentID, text); err != nil {
						return errorResponse(http.StatusInternalServerError, err)
					}
					linked = true
					break
				}
			}
		}
		if !linked {
			now := time.Now().UTC()
			created, err := s.store.db.AddComment(store.Comment{
				ID:        newID(),
				SessionID: row.ID,
				BranchID:  row.BranchID,
				ProjectID: projectID,
				FilePath:  h.filePath,
				StartLine: h.start,
				EndLine:   h.end,
				Body:      text,
				Source:    store.CommentSourceHuman,
				CreatedAt: now,
			})
			if err != nil {
				return errorResponse(http.StatusInternalServerError, err)
			}
			commentID = created.ID
		}
	}

	decision, err := s.store.db.UpsertHunkDecision(row.ID, hunkID, req.Decision, commentID, time.Now().UTC())
	if err != nil {
		return errorResponse(http.StatusInternalServerError, err)
	}
	row, comments, ok = s.sessionRow(projectID, row.ID)
	if !ok {
		return errorResponse(http.StatusInternalServerError, errors.New("session disappeared"))
	}
	catalog := s.buildHunkCatalog(r.Context(), projectID, row, comments)
	var comment *Feedback
	if commentID != "" {
		fbs := wireComments(comments)
		s.stampSentAt(fbs)
		for i := range fbs {
			if fbs[i].ID == commentID {
				c := fbs[i]
				comment = &c
				break
			}
		}
	}
	return jsonResponse(http.StatusOK, map[string]any{
		"status":   "recorded",
		"hunkId":   hunkID,
		"decision": decision,
		"comment":  comment,
		"progress": catalog.Progress,
	})
}

func (s *Server) projectClearHunkDecision(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	row, comments, failed := s.reviewContext(r, projectID)
	if failed != nil {
		return failed
	}
	hunkID := r.PathValue("hunkID")
	if _, ok := findReviewHunk(sessionReviewHunks(row.Diff), hunkID); !ok {
		return errorResponse(http.StatusNotFound, errors.New("hunk not found"))
	}
	if err := s.store.db.DeleteHunkDecision(row.ID, hunkID); err != nil {
		return errorResponse(http.StatusInternalServerError, err)
	}
	catalog := s.buildHunkCatalog(r.Context(), projectID, row, comments)
	return jsonResponse(http.StatusOK, map[string]any{
		"status":   "cleared",
		"hunkId":   hunkID,
		"decision": nil,
		"progress": catalog.Progress,
	})
}

func (s *Server) projectAskHunkQuestion(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	row, comments, failed := s.reviewContext(r, projectID)
	if failed != nil {
		return failed
	}
	hunkID := r.PathValue("hunkID")
	h, ok := findReviewHunk(sessionReviewHunks(row.Diff), hunkID)
	if !ok {
		return errorResponse(http.StatusNotFound, errors.New("hunk not found"))
	}
	var req struct {
		Question string `json:"question"`
		Body     string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	text := strings.TrimSpace(req.Question)
	if text == "" {
		text = strings.TrimSpace(req.Body)
	}
	if text == "" {
		return errorResponse(http.StatusBadRequest, errors.New("question is required"))
	}
	created, err := s.createExplanationRequest(projectID, row.ID, h.filePath, h.start, h.end, hunkID, text, time.Now().UTC())
	if err != nil {
		return errorResponse(http.StatusInternalServerError, err)
	}
	q := HunkQuestion{ID: created.ID, Body: text, Status: "open", AskedAt: created.CreatedAt, Answering: true}
	s.startHunkAnswer(projectID, row, h, created)
	catalog := s.buildHunkCatalog(r.Context(), projectID, row, comments)
	return jsonResponse(http.StatusCreated, map[string]any{
		"question": q,
		"progress": catalog.Progress,
	})
}

// createExplanationRequest stores an explanation request and publishes the
// explanation_requested event (with hunk id/question when present).
func (s *Server) createExplanationRequest(projectID, sessionID, filePath string, startLine, endLine int, hunkID, question string, now time.Time) (store.ExplanationRequest, error) {
	stored, err := s.store.db.AddExplanationRequest(store.ExplanationRequest{
		ID:        newID(),
		SessionID: sessionID,
		FilePath:  filePath,
		StartLine: startLine,
		EndLine:   endLine,
		HunkID:    hunkID,
		Question:  question,
		CreatedAt: now,
	})
	if err != nil {
		return store.ExplanationRequest{}, err
	}
	explanationReq := ExplanationRequest{
		ID:        stored.ID,
		FilePath:  stored.FilePath,
		StartLine: stored.StartLine,
		EndLine:   stored.EndLine,
		HunkID:    stored.HunkID,
		Question:  stored.Question,
		CreatedAt: stored.CreatedAt,
	}
	s.store.PublishReviewEvent(ReviewEvent{
		Type:               "explanation_requested",
		ProjectID:          projectID,
		SessionID:          sessionID,
		ExplanationRequest: &explanationReq,
	})
	return stored, nil
}
