package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/mohammed-io/letsreview/internal/githubpr"
	"github.com/mohammed-io/letsreview/internal/store"
)

// GitHub PR inline comment delivery. Explicit human action only: the route
// below is the only entry point, and it posts nothing unless called. The
// interactive flow is documented in GITHUB-API.md at the repo root.

const githubPendingStaleAfter = 2 * time.Minute

const githubDeliverySchema = `CREATE TABLE IF NOT EXISTS github_comment_deliveries (
	dedup_key TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	session_id TEXT NOT NULL,
	comment_id TEXT NOT NULL,
	repo_full_name TEXT NOT NULL,
	pr_number INTEGER NOT NULL,
	commit_id TEXT NOT NULL,
	path TEXT NOT NULL,
	side TEXT NOT NULL,
	start_line INTEGER NOT NULL DEFAULT 0,
	line INTEGER NOT NULL,
	body TEXT NOT NULL,
	status TEXT NOT NULL,
	github_comment_id TEXT NOT NULL DEFAULT '',
	html_url TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	attempts INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
)`

const githubDeliveryIndex = `CREATE INDEX IF NOT EXISTS idx_github_deliveries_session
	ON github_comment_deliveries(session_id, comment_id)`

// githubBackendFor is the transport factory; tests replace it with a fake
// so no real gh/API call ever happens in unit tests.
var githubBackendFor = func(transport string, env func(string) string, host string) (githubpr.Backend, error) {
	return githubpr.NewBackend(transport, env, host)
}

type githubPRCommentsRequest struct {
	PR         json.RawMessage   `json:"pr"`
	CommentIDs []string          `json:"commentIds"`
	Transport  string            `json:"transport"`
	Sides      map[string]string `json:"sides"`
}

type githubPRInfo struct {
	Number   int    `json:"number"`
	URL      string `json:"url"`
	Owner    string `json:"owner"`
	Repo     string `json:"repo"`
	FullName string `json:"fullName"`
	HeadSHA  string `json:"headSha"`
	State    string `json:"state"`
}

type githubDeliveryCounts struct {
	Posted        int `json:"posted"`
	AlreadyPosted int `json:"alreadyPosted"`
	Skipped       int `json:"skipped"`
	Failed        int `json:"failed"`
	InProgress    int `json:"inProgress"`
}

type githubDeliveryResult struct {
	CommentID       string `json:"commentId"`
	Status          string `json:"status"`
	Reason          string `json:"reason,omitempty"`
	FilePath        string `json:"filePath,omitempty"`
	Side            string `json:"side,omitempty"`
	Line            int    `json:"line,omitempty"`
	StartLine       int    `json:"startLine,omitempty"`
	StartSide       string `json:"startSide,omitempty"`
	GitHubCommentID string `json:"githubCommentId,omitempty"`
	URL             string `json:"url,omitempty"`
	Error           string `json:"error,omitempty"`
}

type githubPRCommentsResponse struct {
	Status    string                 `json:"status"`
	Transport string                 `json:"transport"`
	PR        *githubPRInfo          `json:"pr"`
	CommitID  string                 `json:"commitId"`
	Results   []githubDeliveryResult `json:"results"`
	Counts    githubDeliveryCounts   `json:"counts"`
}

type githubCoordinateError struct {
	CommentID string `json:"commentId"`
	FilePath  string `json:"filePath"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Reason    string `json:"reason"`
}

type githubErrorResponse struct {
	Error     string                  `json:"error"`
	Code      string                  `json:"code"`
	Reason    string                  `json:"reason,omitempty"`
	CommentID string                  `json:"commentId,omitempty"`
	Details   any                     `json:"details,omitempty"`
	Errors    []githubCoordinateError `json:"errors,omitempty"`
}

func writeGitHubError(w http.ResponseWriter, status int, body githubErrorResponse) {
	writeJSON(w, status, body)
}

func writeGitHubSimpleError(w http.ResponseWriter, status int, code, message string) {
	writeGitHubError(w, status, githubErrorResponse{Error: message, Code: code})
}

// projectPostGitHubPRComments posts selected unresolved human feedback as
// inline GitHub PR review comments. It is the only GitHub delivery route.
func (s *Server) projectPostGitHubPRComments(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectID")
	sessionID := r.PathValue("id")

	var req githubPRCommentsRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := decoder.Decode(&req); err != nil {
		writeGitHubSimpleError(w, http.StatusBadRequest, "invalid_request", "invalid JSON request body")
		return
	}
	pullRef, err := githubpr.ParsePullField(req.PR)
	if err != nil {
		writeGitHubSimpleError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	transport, err := githubpr.NormalizeTransport(req.Transport)
	if err != nil {
		writeGitHubSimpleError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	sides := make(map[string]string, len(req.Sides))
	for commentID, side := range req.Sides {
		normalized := strings.ToUpper(strings.TrimSpace(side))
		if normalized != githubpr.SideLeft && normalized != githubpr.SideRight {
			writeGitHubSimpleError(w, http.StatusBadRequest, "invalid_request", fmt.Sprintf("sides[%q] must be LEFT or RIGHT", commentID))
			return
		}
		sides[commentID] = normalized
	}

	project, ok := s.project(projectID)
	if !ok {
		writeGitHubSimpleError(w, http.StatusNotFound, "project_not_found", "project not found")
		return
	}
	_, comments, ok := s.sessionRow(projectID, sessionID)
	if !ok {
		writeGitHubSimpleError(w, http.StatusNotFound, "session_not_found", "session not found")
		return
	}

	selected, errResp := selectGitHubComments(comments, req.CommentIDs)
	if errResp != nil {
		writeGitHubError(w, http.StatusNotFound, *errResp)
		return
	}
	if len(selected) == 0 {
		writeJSON(w, http.StatusOK, githubPRCommentsResponse{
			Status:    "nothing_to_post",
			Transport: transport,
			Results:   []githubDeliveryResult{},
		})
		return
	}

	ctx := r.Context()

	// Pre-flight verification: source repo and head, PR metadata, state,
	// commit, and changed-file coordinates. Nothing is posted and no dedup
	// claim is written until every check passes.
	localRepo, localHead, srcErr := publishSourceFor(ctx, project.RepoPath)
	if srcErr != nil {
		writeGitHubError(w, http.StatusConflict, *srcErr)
		return
	}

	backend, err := githubBackendFor(transport, os.Getenv, localRepo.Host)
	if err != nil {
		if errors.Is(err, githubpr.ErrTransportUnavailable) {
			writeGitHubError(w, http.StatusServiceUnavailable, githubErrorResponse{
				Error:  "GitHub API transport is unavailable: GITHUB_TOKEN (or GH_TOKEN) is not set",
				Code:   "transport_unavailable",
				Reason: "token_missing",
			})
			return
		}
		writeGitHubError(w, http.StatusServiceUnavailable, githubErrorResponse{
			Error:  githubpr.SanitizeError(err.Error()),
			Code:   "transport_unavailable",
			Reason: "unavailable",
		})
		return
	}

	pr, err := backend.GetPullRequest(ctx, localRepo, pullRef.Number)
	if err != nil {
		if errors.Is(err, githubpr.ErrGHNotFound) || errors.Is(err, githubpr.ErrTransportUnavailable) {
			writeGitHubError(w, http.StatusServiceUnavailable, githubErrorResponse{
				Error:  "GitHub CLI (gh) was not found in PATH; install gh or use transport \"api\" with GITHUB_TOKEN",
				Code:   "transport_unavailable",
				Reason: "gh_not_found",
			})
			return
		}
		writeGitHubError(w, http.StatusBadGateway, githubErrorResponse{
			Error: "could not load pull request from GitHub: " + githubpr.SanitizeError(err.Error()),
			Code:  "github_unavailable",
		})
		return
	}
	// Verify the PR belongs to this repo. A PR URL in the request must name
	// the same local repo too.
	if !pr.BaseRepo.EqualRepo(localRepo) || (pullRef.Repo != nil && !pullRef.Repo.EqualRepo(localRepo)) {
		details := map[string]string{
			"localRepo": localRepo.FullName(),
			"prRepo":    pr.BaseRepo.FullName(),
		}
		if pullRef.Repo != nil {
			details["prUrlRepo"] = pullRef.Repo.FullName()
		}
		writeGitHubError(w, http.StatusConflict, githubErrorResponse{
			Error:   "pull request repository does not match the local repository origin",
			Code:    "pr_verification_failed",
			Reason:  "repo_mismatch",
			Details: details,
		})
		return
	}
	if pr.State != "open" || pr.Merged {
		state := pr.State
		if state == "" {
			state = "unknown"
		}
		writeGitHubError(w, http.StatusConflict, githubErrorResponse{
			Error:  "pull request is not open",
			Code:   "pr_verification_failed",
			Reason: "pr_not_open",
			Details: map[string]any{
				"state":  state,
				"merged": pr.Merged,
			},
		})
		return
	}
	if !strings.EqualFold(strings.TrimSpace(localHead), strings.TrimSpace(pr.HeadSHA)) {
		writeGitHubError(w, http.StatusConflict, githubErrorResponse{
			Error:  "local HEAD does not match the pull request head commit",
			Code:   "pr_verification_failed",
			Reason: "commit_mismatch",
			Details: map[string]string{
				"localHead": localHead,
				"prHead":    pr.HeadSHA,
			},
		})
		return
	}

	files, err := backend.ListPullRequestFiles(ctx, localRepo, pr.Number)
	if err != nil {
		if errors.Is(err, githubpr.ErrGHNotFound) || errors.Is(err, githubpr.ErrTransportUnavailable) {
			writeGitHubError(w, http.StatusServiceUnavailable, githubErrorResponse{
				Error:  "GitHub CLI (gh) was not found in PATH; install gh or use transport \"api\" with GITHUB_TOKEN",
				Code:   "transport_unavailable",
				Reason: "gh_not_found",
			})
			return
		}
		writeGitHubError(w, http.StatusBadGateway, githubErrorResponse{
			Error: "could not load pull request files from GitHub: " + githubpr.SanitizeError(err.Error()),
			Code:  "github_unavailable",
		})
		return
	}

	type plannedDelivery struct {
		comment store.Comment
		skipped bool
		draft   githubpr.DraftComment
	}
	plan := make([]plannedDelivery, 0, len(selected))
	var coordErrors []githubCoordinateError
	for _, comment := range selected {
		if comment.Resolved {
			plan = append(plan, plannedDelivery{comment: comment, skipped: true})
			continue
		}
		anchor, planErr := githubpr.PlanComment(files, githubpr.CommentInput{
			CommentID:    comment.ID,
			FilePath:     comment.FilePath,
			StartLine:    comment.StartLine,
			EndLine:      comment.EndLine,
			SideOverride: sides[comment.ID],
		})
		if planErr != nil {
			reason := githubpr.ReasonLineNotInDiff
			var cerr *githubpr.CoordinateError
			if errors.As(planErr, &cerr) {
				reason = cerr.Reason
			}
			coordErrors = append(coordErrors, githubCoordinateError{
				CommentID: comment.ID,
				FilePath:  comment.FilePath,
				StartLine: comment.StartLine,
				EndLine:   comment.EndLine,
				Reason:    reason,
			})
			continue
		}
		plan = append(plan, plannedDelivery{
			comment: comment,
			draft: githubpr.DraftComment{
				CommitID:  pr.HeadSHA,
				Path:      anchor.Path,
				Line:      anchor.Line,
				Side:      anchor.Side,
				StartLine: anchor.StartLine,
				StartSide: anchor.StartSide,
			},
		})
	}
	if len(coordErrors) > 0 {
		writeGitHubError(w, http.StatusUnprocessableEntity, githubErrorResponse{
			Error:  "one or more comments cannot be anchored in the pull request diff",
			Code:   "invalid_coordinates",
			Errors: coordErrors,
		})
		return
	}

	if err := ensureGitHubDeliveryTable(s.store.db); err != nil {
		writeGitHubSimpleError(w, http.StatusInternalServerError, "internal_error", "failed to initialize GitHub delivery state")
		return
	}

	response := githubPRCommentsResponse{
		Transport: transport,
		PR: &githubPRInfo{
			Number:   pr.Number,
			URL:      pr.HTMLURL,
			Owner:    localRepo.Owner,
			Repo:     localRepo.Name,
			FullName: localRepo.FullName(),
			HeadSHA:  pr.HeadSHA,
			State:    pr.State,
		},
		CommitID: pr.HeadSHA,
		Results:  make([]githubDeliveryResult, 0, len(plan)),
	}

	for _, item := range plan {
		comment := item.comment
		if item.skipped {
			result := githubDeliveryResult{
				CommentID: comment.ID,
				Status:    "skipped",
				Reason:    "resolved",
				FilePath:  comment.FilePath,
			}
			response.Results = append(response.Results, result)
			response.Counts.Skipped++
			continue
		}

		draft := item.draft
		dedupKey := githubpr.DedupKey(sessionID, comment.ID, localRepo, pr.Number, pr.HeadSHA, draft, comment.Body)
		draft.Body = githubpr.ComposeBody(comment.Body, dedupKey)
		now := time.Now().UTC()
		record := githubDeliveryRecord{
			DedupKey:     dedupKey,
			ProjectID:    projectID,
			SessionID:    sessionID,
			CommentID:    comment.ID,
			RepoFullName: localRepo.FullName(),
			PRNumber:     pr.Number,
			CommitID:     pr.HeadSHA,
			Path:         draft.Path,
			Side:         draft.Side,
			StartLine:    draft.StartLine,
			Line:         draft.Line,
			Body:         draft.Body,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		existing, claim, err := claimGitHubDelivery(s.store.db, record, now)
		if err != nil {
			writeGitHubSimpleError(w, http.StatusInternalServerError, "internal_error", "failed to record GitHub delivery state")
			return
		}
		baseResult := githubDeliveryResult{
			CommentID: comment.ID,
			FilePath:  draft.Path,
			Side:      draft.Side,
			Line:      draft.Line,
			StartLine: draft.StartLine,
			StartSide: draft.StartSide,
		}
		switch claim {
		case githubClaimAlreadyPosted:
			baseResult.Status = "already_posted"
			baseResult.GitHubCommentID = existing.GitHubCommentID
			baseResult.URL = existing.HTMLURL
			response.Results = append(response.Results, baseResult)
			response.Counts.AlreadyPosted++
			continue
		case githubClaimInProgress:
			baseResult.Status = "in_progress"
			baseResult.Reason = "delivery_in_progress"
			response.Results = append(response.Results, baseResult)
			response.Counts.InProgress++
			continue
		case githubClaimAcquired:
			posted, postErr := backend.CreateReviewComment(ctx, localRepo, pr.Number, draft)
			if postErr != nil {
				safeError := githubpr.SanitizeError(postErr.Error())
				_ = markGitHubDeliveryFailed(s.store.db, dedupKey, safeError, time.Now().UTC())
				baseResult.Status = "failed"
				baseResult.Error = safeError
				response.Results = append(response.Results, baseResult)
				response.Counts.Failed++
				continue
			}
			commentIDText := strconv.FormatInt(posted.ID, 10)
			_ = markGitHubDeliveryPosted(s.store.db, dedupKey, commentIDText, posted.HTMLURL, time.Now().UTC())
			baseResult.Status = "posted"
			baseResult.GitHubCommentID = commentIDText
			baseResult.URL = posted.HTMLURL
			response.Results = append(response.Results, baseResult)
			response.Counts.Posted++
		}
	}

	switch {
	case len(response.Results) == 0:
		response.Status = "nothing_to_post"
	case response.Counts.Failed > 0 || response.Counts.InProgress > 0:
		if response.Counts.Posted > 0 {
			response.Status = "partial"
		} else {
			response.Status = "failed"
		}
	case response.Counts.Posted > 0:
		response.Status = "posted"
	default:
		response.Status = "up_to_date"
	}
	writeJSON(w, http.StatusOK, response)
}

// selectGitHubComments resolves the request's comment ids against the
// session's human comments. Empty/omitted ids select all unresolved human
// comments. Explicit unknown ids return a 404 error body.
func selectGitHubComments(comments []store.Comment, requested []string) ([]store.Comment, *githubErrorResponse) {
	byID := make(map[string]store.Comment, len(comments))
	for _, c := range comments {
		byID[c.ID] = c
	}
	if len(requested) == 0 {
		selected := make([]store.Comment, 0, len(comments))
		for _, c := range comments {
			if !c.Resolved {
				selected = append(selected, c)
			}
		}
		return selected, nil
	}
	selected := make([]store.Comment, 0, len(requested))
	seen := make(map[string]bool, len(requested))
	for _, id := range requested {
		if seen[id] {
			continue
		}
		seen[id] = true
		comment, ok := byID[id]
		if !ok {
			return nil, &githubErrorResponse{
				Error:     fmt.Sprintf("comment %s was not found in this session", id),
				Code:      "comment_not_found",
				CommentID: id,
			}
		}
		selected = append(selected, comment)
	}
	return selected, nil
}

// gitOutput runs one local git command with a bounded timeout.
// publishSourceFor returns the GitHub repository and head commit that a
// project's comments anchor to. A pull request snapshot has no origin remote:
// its target and fetched head SHA are the source. The live PR head check in
// the caller still rejects a snapshot that went stale.
func publishSourceFor(ctx context.Context, repoPath string) (githubpr.Repo, string, *githubErrorResponse) {
	if manifest, ok := readPullProjectManifest(repoPath); ok {
		repo, err := githubpr.ParseRemoteURL("https://github.com/" + manifest.Target.Owner + "/" + manifest.Target.Repo)
		if err != nil {
			return githubpr.Repo{}, "", &githubErrorResponse{
				Error:  "pull request snapshot target is not a GitHub repository",
				Code:   "pr_verification_failed",
				Reason: "local_repo_unavailable",
			}
		}
		return repo, manifest.Pull.Head.SHA, nil
	}
	remoteURL, err := gitOutput(ctx, repoPath, "remote", "get-url", "origin")
	if err != nil {
		return githubpr.Repo{}, "", &githubErrorResponse{
			Error:  "local repository has no readable origin remote",
			Code:   "pr_verification_failed",
			Reason: "local_repo_unavailable",
		}
	}
	localRepo, err := githubpr.ParseRemoteURL(remoteURL)
	if err != nil {
		return githubpr.Repo{}, "", &githubErrorResponse{
			Error:  "local origin remote is not a GitHub repository",
			Code:   "pr_verification_failed",
			Reason: "local_repo_unavailable",
		}
	}
	localHead, err := gitOutput(ctx, repoPath, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(localHead) == "" {
		return githubpr.Repo{}, "", &githubErrorResponse{
			Error:  "could not read local HEAD commit",
			Code:   "pr_verification_failed",
			Reason: "head_commit_unavailable",
		}
	}
	return localRepo, strings.TrimSpace(localHead), nil
}

func gitOutput(parent context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return strings.TrimSpace(string(out)), nil
}

// ---------------------------------------------------------------------------
// Persistent delivery dedup (SQLite; lazily created so no store migration
// edits are needed and no secrets are stored).

type githubDeliveryRecord struct {
	DedupKey        string
	ProjectID       string
	SessionID       string
	CommentID       string
	RepoFullName    string
	PRNumber        int
	CommitID        string
	Path            string
	Side            string
	StartLine       int
	Line            int
	Body            string
	Status          string
	GitHubCommentID string
	HTMLURL         string
	Error           string
	Attempts        int
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type githubClaim int

const (
	githubClaimAcquired githubClaim = iota
	githubClaimAlreadyPosted
	githubClaimInProgress
)

func ensureGitHubDeliveryTable(db *store.DB) error {
	if _, err := db.Exec(githubDeliverySchema); err != nil {
		return err
	}
	if _, err := db.Exec(githubDeliveryIndex); err != nil {
		return err
	}
	return nil
}

// claimGitHubDelivery atomically claims a dedup key for a posting attempt.
// A posted key is never claimed again; a fresh pending claim returns
// in_progress; failed or stale pending claims are re-claimed.
func claimGitHubDelivery(db *store.DB, rec githubDeliveryRecord, now time.Time) (githubDeliveryRecord, githubClaim, error) {
	staleCutoff := now.Add(-githubPendingStaleAfter).Unix()
	result, err := db.Exec(
		`INSERT INTO github_comment_deliveries (
			dedup_key, project_id, session_id, comment_id, repo_full_name, pr_number,
			commit_id, path, side, start_line, line, body, status, github_comment_id,
			html_url, error, attempts, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', '', '', '', 1, ?, ?)
		ON CONFLICT(dedup_key) DO UPDATE SET
			project_id = excluded.project_id,
			session_id = excluded.session_id,
			comment_id = excluded.comment_id,
			repo_full_name = excluded.repo_full_name,
			pr_number = excluded.pr_number,
			commit_id = excluded.commit_id,
			path = excluded.path,
			side = excluded.side,
			start_line = excluded.start_line,
			line = excluded.line,
			body = excluded.body,
			status = 'pending',
			error = '',
			attempts = github_comment_deliveries.attempts + 1,
			updated_at = excluded.updated_at
		WHERE github_comment_deliveries.status != 'posted'
			AND (github_comment_deliveries.status != 'pending' OR github_comment_deliveries.updated_at <= ?)`,
		rec.DedupKey, rec.ProjectID, rec.SessionID, rec.CommentID, rec.RepoFullName, rec.PRNumber,
		rec.CommitID, rec.Path, rec.Side, rec.StartLine, rec.Line, rec.Body,
		rec.CreatedAt.Unix(), rec.UpdatedAt.Unix(), staleCutoff,
	)
	if err != nil {
		return githubDeliveryRecord{}, githubClaimAcquired, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return githubDeliveryRecord{}, githubClaimAcquired, err
	}
	if affected > 0 {
		return githubDeliveryRecord{}, githubClaimAcquired, nil
	}
	existing, found, err := getGitHubDelivery(db, rec.DedupKey)
	if err != nil {
		return githubDeliveryRecord{}, githubClaimAcquired, err
	}
	if !found {
		return githubDeliveryRecord{}, githubClaimAcquired, sql.ErrNoRows
	}
	if existing.Status == "posted" {
		return existing, githubClaimAlreadyPosted, nil
	}
	return existing, githubClaimInProgress, nil
}

func getGitHubDelivery(db *store.DB, dedupKey string) (githubDeliveryRecord, bool, error) {
	var rec githubDeliveryRecord
	var createdAt, updatedAt int64
	err := db.QueryRow(
		`SELECT dedup_key, project_id, session_id, comment_id, repo_full_name, pr_number,
			commit_id, path, side, start_line, line, body, status, github_comment_id,
			html_url, error, attempts, created_at, updated_at
		FROM github_comment_deliveries WHERE dedup_key = ?`, dedupKey,
	).Scan(
		&rec.DedupKey, &rec.ProjectID, &rec.SessionID, &rec.CommentID, &rec.RepoFullName, &rec.PRNumber,
		&rec.CommitID, &rec.Path, &rec.Side, &rec.StartLine, &rec.Line, &rec.Body, &rec.Status,
		&rec.GitHubCommentID, &rec.HTMLURL, &rec.Error, &rec.Attempts, &createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return githubDeliveryRecord{}, false, nil
	}
	if err != nil {
		return githubDeliveryRecord{}, false, err
	}
	rec.CreatedAt = time.Unix(createdAt, 0).UTC()
	rec.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	return rec, true, nil
}

func markGitHubDeliveryPosted(db *store.DB, dedupKey, githubCommentID, htmlURL string, now time.Time) error {
	_, err := db.Exec(
		`UPDATE github_comment_deliveries
		SET status = 'posted', github_comment_id = ?, html_url = ?, error = '', updated_at = ?
		WHERE dedup_key = ?`,
		githubCommentID, htmlURL, now.Unix(), dedupKey,
	)
	return err
}

func markGitHubDeliveryFailed(db *store.DB, dedupKey, message string, now time.Time) error {
	_, err := db.Exec(
		`UPDATE github_comment_deliveries
		SET status = 'failed', error = ?, updated_at = ?
		WHERE dedup_key = ? AND status = 'pending'`,
		message, now.Unix(), dedupKey,
	)
	return err
}
