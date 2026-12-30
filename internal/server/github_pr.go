package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/mohammed-io/letsreview/internal/proc"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"net/http"
	"os"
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

// githubBackendFor is the transport factory; tests replace it with a fake
// so no real gh/API call ever happens in unit tests.
var githubBackendFor = func(transport string, env func(string) string, host string) (githubpr.Backend, error) {
	return githubpr.NewBackend(transport, env, host)
}

type githubPRCommentsRequest struct {
	PR         any               `json:"pr"`
	CommentIDs []string          `json:"commentIds"`
	Transport  string            `json:"transport"`
	Sides      map[string]string `json:"sides"`
}

type githubSidesRule struct{}

func (githubSidesRule) Validate(_ context.Context, f validation.Field) error {
	sides, ok := f.Value.(map[string]string)
	if !ok {
		return nil
	}
	for commentID, side := range sides {
		normalized := strings.ToUpper(strings.TrimSpace(side))
		if normalized != githubpr.SideLeft && normalized != githubpr.SideRight {
			return f.Fail(fmt.Sprintf("sides[%q] must be LEFT or RIGHT", commentID))
		}
	}
	return nil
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

func writeGitHubError(status int, body githubErrorResponse) *web.Response {
	return jsonResponse(status, body)
}

func writeGitHubSimpleError(status int, code, message string) *web.Response {
	return writeGitHubError(status, githubErrorResponse{Error: message, Code: code})
}

// projectPostGitHubPRComments posts selected unresolved human feedback as
// inline GitHub PR review comments. It is the only GitHub delivery route.
func (s *Server) projectPostGitHubPRComments(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	sessionID := r.PathValue("id")

	var req githubPRCommentsRequest
	if err := bindJSON(r, 1<<20, &req); err != nil {
		return writeGitHubSimpleError(http.StatusBadRequest, "invalid_request", "invalid JSON request body")
	}
	var rawPR json.RawMessage
	if req.PR != nil {
		encoded, err := json.Marshal(req.PR)
		if err != nil {
			return writeGitHubSimpleError(http.StatusBadRequest, "invalid_request", "pr is invalid")
		}
		rawPR = encoded
	}
	pullRef, err := githubpr.ParsePullField(rawPR)
	if err != nil {
		return writeGitHubSimpleError(http.StatusBadRequest, "invalid_request", err.Error())
	}
	transport, err := githubpr.NormalizeTransport(req.Transport)
	if err != nil {
		return writeGitHubSimpleError(http.StatusBadRequest, "invalid_request", err.Error())
	}
	if err := validateBoundForm(r.Context(), &req, rule.Field(&req.Sides, githubSidesRule{})); err != nil {
		return writeGitHubSimpleError(http.StatusBadRequest, "invalid_request", err.Error())
	}
	sides := make(map[string]string, len(req.Sides))
	for commentID, side := range req.Sides {
		sides[commentID] = strings.ToUpper(strings.TrimSpace(side))
	}

	project, ok := s.project(projectID)
	if !ok {
		return writeGitHubSimpleError(http.StatusNotFound, "project_not_found", "project not found")
	}
	_, comments, ok := s.sessionRow(projectID, sessionID)
	if !ok {
		return writeGitHubSimpleError(http.StatusNotFound, "session_not_found", "session not found")
	}

	selected, errResp := selectGitHubComments(comments, req.CommentIDs)
	if errResp != nil {
		return writeGitHubError(http.StatusNotFound, *errResp)
	}
	if len(selected) == 0 {
		return jsonResponse(http.StatusOK, githubPRCommentsResponse{
			Status:    "nothing_to_post",
			Transport: transport,
			Results:   []githubDeliveryResult{},
		})
	}

	ctx := r.Context()

	// Pre-flight verification: source repo and head, PR metadata, state,
	// commit, and changed-file coordinates. Nothing is posted and no dedup
	// claim is written until every check passes.
	localRepo, localHead, srcErr := publishSourceFor(ctx, project.RepoPath)
	if srcErr != nil {
		return writeGitHubError(http.StatusConflict, *srcErr)
	}

	backend, err := githubBackendFor(transport, os.Getenv, localRepo.Host)
	if err != nil {
		if errors.Is(err, githubpr.ErrTransportUnavailable) {
			return writeGitHubError(http.StatusServiceUnavailable, githubErrorResponse{
				Error:  "GitHub API transport is unavailable: GITHUB_TOKEN (or GH_TOKEN) is not set",
				Code:   "transport_unavailable",
				Reason: "token_missing",
			})
		}
		return writeGitHubError(http.StatusServiceUnavailable, githubErrorResponse{
			Error:  githubpr.SanitizeError(err.Error()),
			Code:   "transport_unavailable",
			Reason: "unavailable",
		})
	}

	pr, err := backend.GetPullRequest(ctx, localRepo, pullRef.Number)
	if err != nil {
		if errors.Is(err, githubpr.ErrGHNotFound) || errors.Is(err, githubpr.ErrTransportUnavailable) {
			return writeGitHubError(http.StatusServiceUnavailable, githubErrorResponse{
				Error:  "GitHub CLI (gh) was not found in PATH; install gh or use transport \"api\" with GITHUB_TOKEN",
				Code:   "transport_unavailable",
				Reason: "gh_not_found",
			})
		}
		return writeGitHubError(http.StatusBadGateway, githubErrorResponse{
			Error: "could not load pull request from GitHub: " + githubpr.SanitizeError(err.Error()),
			Code:  "github_unavailable",
		})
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
		return writeGitHubError(http.StatusConflict, githubErrorResponse{
			Error:   "pull request repository does not match the local repository origin",
			Code:    "pr_verification_failed",
			Reason:  "repo_mismatch",
			Details: details,
		})
	}
	if pr.State != "open" || pr.Merged {
		state := pr.State
		if state == "" {
			state = "unknown"
		}
		return writeGitHubError(http.StatusConflict, githubErrorResponse{
			Error:  "pull request is not open",
			Code:   "pr_verification_failed",
			Reason: "pr_not_open",
			Details: map[string]any{
				"state":  state,
				"merged": pr.Merged,
			},
		})
	}
	if !strings.EqualFold(strings.TrimSpace(localHead), strings.TrimSpace(pr.HeadSHA)) {
		return writeGitHubError(http.StatusConflict, githubErrorResponse{
			Error:  "local HEAD does not match the pull request head commit",
			Code:   "pr_verification_failed",
			Reason: "commit_mismatch",
			Details: map[string]string{
				"localHead": localHead,
				"prHead":    pr.HeadSHA,
			},
		})
	}

	files, err := backend.ListPullRequestFiles(ctx, localRepo, pr.Number)
	if err != nil {
		if errors.Is(err, githubpr.ErrGHNotFound) || errors.Is(err, githubpr.ErrTransportUnavailable) {
			return writeGitHubError(http.StatusServiceUnavailable, githubErrorResponse{
				Error:  "GitHub CLI (gh) was not found in PATH; install gh or use transport \"api\" with GITHUB_TOKEN",
				Code:   "transport_unavailable",
				Reason: "gh_not_found",
			})
		}
		return writeGitHubError(http.StatusBadGateway, githubErrorResponse{
			Error: "could not load pull request files from GitHub: " + githubpr.SanitizeError(err.Error()),
			Code:  "github_unavailable",
		})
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
		return writeGitHubError(http.StatusUnprocessableEntity, githubErrorResponse{
			Error:  "one or more comments cannot be anchored in the pull request diff",
			Code:   "invalid_coordinates",
			Errors: coordErrors,
		})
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
			return writeGitHubSimpleError(http.StatusInternalServerError, "internal_error", "failed to record GitHub delivery state")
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
	return jsonResponse(http.StatusOK, response)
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
	res, err := proc.Run(ctx, "git", args, proc.Options{Dir: dir})
	if err != nil {
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return strings.TrimSpace(string(res.Stdout)), nil
}

// ---------------------------------------------------------------------------
// Persistent delivery dedup (SQLite; lazily created so no store migration
// edits are needed and no secrets are stored).

// githubDeliveryRecord is one posted inline comment as the store keeps it.
type githubDeliveryRecord = store.GitHubDelivery

// githubClaim is the outcome of claiming a delivery's dedup key.
type githubClaim = store.GitHubClaim

const (
	githubClaimAcquired      = store.GitHubClaimAcquired
	githubClaimAlreadyPosted = store.GitHubClaimAlreadyPosted
	githubClaimInProgress    = store.GitHubClaimInProgress
)

// claimGitHubDelivery claims a dedup key for a posting attempt. A pending
// claim older than githubPendingStaleAfter counts as abandoned.
func claimGitHubDelivery(db *store.DB, rec githubDeliveryRecord, now time.Time) (githubDeliveryRecord, githubClaim, error) {
	return db.ClaimGitHubDelivery(rec, now.Add(-githubPendingStaleAfter))
}

func markGitHubDeliveryPosted(db *store.DB, dedupKey, githubCommentID, htmlURL string, now time.Time) error {
	return db.MarkGitHubDeliveryPosted(dedupKey, githubCommentID, htmlURL, now)
}

func markGitHubDeliveryFailed(db *store.DB, dedupKey, message string, now time.Time) error {
	return db.MarkGitHubDeliveryFailed(dedupKey, message, now)
}
