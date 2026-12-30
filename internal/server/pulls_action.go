package server

import (
	"context"
	"encoding/json"
	"fmt"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PR write actions. Every write goes through the same Host/Origin guard as
// the other mutating routes. Inputs are validated before any GitHub call and
// are sent as JSON bodies or GraphQL variables, never interpolated into a
// command line or a path.

const (
	pullMaxLogins       = 100
	pullMaxLabelRunes   = 50
	pullMaxTitleRunes   = 256
	pullMaxCommentRunes = 65536
	pullSHAPattern      = `^[0-9a-fA-F]{40,64}$`
	pullLoginPattern    = `^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`
	pullMergeConflict   = "head_moved"
)

var (
	pullLoginRe = regexp.MustCompile(pullLoginPattern)
	pullSHARe   = regexp.MustCompile(pullSHAPattern)
	pullMethods = []string{"squash", "merge", "rebase"}
)

const (
	pullDraftMutation  = `mutation($id: ID!) { convertPullRequestToDraft(input: {pullRequestId: $id}) { pullRequest { isDraft } } }`
	pullReadyMutation  = `mutation($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { isDraft } } }`
	pullRevertMutation = `mutation($id: ID!) { revertPullRequest(input: {pullRequestId: $id}) { revertPullRequest { url } } }`
)

// PullAction is a validated write request.
type PullAction struct {
	Action          string
	Logins          []string
	Labels          []string
	Title           string
	Body            string
	Number          int
	Method          string
	ExpectedHeadSHA string
}

// PullActionResult carries output that a write produces beyond the new state.
// RevertURL is set by "revert": the URL of the revert pull request.
type PullActionResult struct {
	RevertURL string
}

type pullActionRequest struct {
	URL             string    `json:"url"`
	Action          string    `json:"action"`
	Logins          *[]string `json:"logins"`
	Labels          *[]string `json:"labels"`
	Title           *string   `json:"title"`
	Body            *string   `json:"body"`
	Number          *int      `json:"number"`
	Method          string    `json:"method"`
	ExpectedHeadSHA string    `json:"expectedHeadSha"`
}

// pullActionResponse is the detail response plus the action's own output.
type pullActionResponse struct {
	PullMeta
	RevertURL string `json:"revertUrl"`
}

type pullURLRequest struct {
	URL string `json:"url"`
}

func badPullRequest(msg string) error {
	return newPullClientError(http.StatusBadRequest, "invalid_request", msg)
}

// normalizeLogins trims, validates and de-duplicates GitHub logins
// (case-insensitively, keeping the first spelling).
func normalizeLogins(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		login := strings.TrimSpace(raw)
		if !pullLoginRe.MatchString(login) {
			return nil, badPullRequest(fmt.Sprintf("invalid GitHub login: %q", login))
		}
		key := strings.ToLower(login)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, login)
	}
	if len(out) > pullMaxLogins {
		return nil, badPullRequest(fmt.Sprintf("at most %d logins per request", pullMaxLogins))
	}
	return out, nil
}

// normalizeLabels trims and validates label names. GitHub label names are
// case-insensitive, so duplicates are dropped case-insensitively.
func normalizeLabels(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		name := strings.TrimSpace(raw)
		switch {
		case name == "":
			return nil, badPullRequest("label names cannot be empty")
		case utf8.RuneCountInString(name) > pullMaxLabelRunes:
			return nil, badPullRequest(fmt.Sprintf("label names are at most %d characters", pullMaxLabelRunes))
		case strings.IndexFunc(name, unicode.IsControl) >= 0:
			return nil, badPullRequest("label names cannot contain control characters")
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
	}
	if len(out) > pullMaxLogins {
		return nil, badPullRequest(fmt.Sprintf("at most %d labels per request", pullMaxLogins))
	}
	return out, nil
}

// normalizeTitle trims a PR title and rejects empty, over-long or multi-line
// values. GitHub titles are single-line.
func normalizeTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	switch {
	case title == "":
		return "", badPullRequest("title cannot be empty")
	case utf8.RuneCountInString(title) > pullMaxTitleRunes:
		return "", badPullRequest(fmt.Sprintf("title is at most %d characters", pullMaxTitleRunes))
	case strings.IndexFunc(title, unicode.IsControl) >= 0:
		return "", badPullRequest("title must be a single line")
	}
	return title, nil
}

// normalizeCommentBody requires visible text. The body is sent as written.
func normalizeCommentBody(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", badPullRequest("comment body cannot be empty")
	}
	if utf8.RuneCountInString(raw) > pullMaxCommentRunes {
		return "", newPullClientError(http.StatusUnprocessableEntity, "validation", fmt.Sprintf("comment is at most %d characters", pullMaxCommentRunes))
	}
	return raw, nil
}

// validatePullActionRequest validates the fields each action requires, so
// a missing "logins" can never be read as "clear every assignee".
func validatePullActionRequest(ctx context.Context, req *pullActionRequest) error {
	loginAction := req.Action == "set-reviewers" || req.Action == "set-assignees" || req.Action == "request-review-and-assign"
	mergeAction := req.Action == "merge"
	failure, err := validateBoundFields(ctx, req,
		rule.Field(&req.Logins, rule.When(loginAction, requiredValueRule{message: "logins is required"})),
		rule.Field(&req.Labels, rule.When(req.Action == "set-labels", requiredValueRule{message: "labels is required"})),
		rule.Field(&req.Title, rule.When(req.Action == "set-title", requiredValueRule{message: "title is required"})),
		rule.Field(&req.Body, rule.When(req.Action == "comment", requiredValueRule{message: "body is required"})),
		rule.Field(&req.Number, rule.When(req.Action == "set-milestone",
			requiredValueRule{message: "number is required; 0 clears the milestone"},
			nonNegativeIntRule{message: "number is required; 0 clears the milestone"})),
		rule.Field(&req.Method, rule.When(mergeAction, allowedStringsRule{
			message: "method must be squash, merge or rebase",
			allowed: pullMethods,
		})),
		rule.Field(&req.ExpectedHeadSHA, rule.When(mergeAction, requiredRegexRule{
			pattern: pullSHARe,
			message: "expectedHeadSha is required for merge",
		})),
	)
	if err != nil {
		return err
	}
	if failure != nil {
		return badPullRequest(failure.Messages[0])
	}
	return nil
}

// pullActionFromRequest normalizes one validated action request.
func pullActionFromRequest(req pullActionRequest) (PullAction, error) {
	act := PullAction{Action: req.Action}
	switch req.Action {
	case "set-reviewers", "set-assignees", "request-review-and-assign":
		logins, err := normalizeLogins(*req.Logins)
		if err != nil {
			return act, err
		}
		if req.Action == "request-review-and-assign" && len(logins) == 0 {
			return act, badPullRequest("logins must name at least one user")
		}
		act.Logins = logins
		return act, nil
	case "set-labels":
		labels, err := normalizeLabels(*req.Labels)
		if err != nil {
			return act, err
		}
		act.Labels = labels
		return act, nil
	case "set-title":
		title, err := normalizeTitle(*req.Title)
		if err != nil {
			return act, err
		}
		act.Title = title
		return act, nil
	case "comment":
		body, err := normalizeCommentBody(*req.Body)
		if err != nil {
			return act, err
		}
		act.Body = body
		return act, nil
	case "set-milestone":
		act.Number = *req.Number
		return act, nil
	case "merge":
		act.Method = req.Method
		act.ExpectedHeadSHA = req.ExpectedHeadSHA
		return act, nil
	case "convert-to-draft", "ready-for-review", "close", "reopen", "lock", "unlock",
		"restore-branch", "delete-branch", "revert":
		return act, nil
	default:
		return act, newPullClientError(http.StatusBadRequest, "invalid_action", "unknown action: "+req.Action)
	}
}

// pullWriter runs one action against one PR through the shared transport.
type pullWriter struct {
	c      pullAPIClient
	owner  string
	repo   string
	number int
	result PullActionResult
}

func (w *pullWriter) base() string {
	return fmt.Sprintf("/repos/%s/%s", url.PathEscape(w.owner), url.PathEscape(w.repo))
}

func (w *pullWriter) pullPath() string {
	return fmt.Sprintf("%s/pulls/%d", w.base(), w.number)
}

func (w *pullWriter) issuePath() string {
	return fmt.Sprintf("%s/issues/%d", w.base(), w.number)
}

func (w *pullWriter) meta(ctx context.Context) (PullMeta, error) {
	return readPullMeta(ctx, w.c, w.owner, w.repo, w.number)
}

// sendLogins sends one list to GitHub; an empty list is a no-op.
func (w *pullWriter) sendLogins(ctx context.Context, method, path, key string, logins []string) error {
	if len(logins) == 0 {
		return nil
	}
	return pullCall(ctx, w.c, method, path, map[string][]string{key: logins})
}

// applyPullAction runs one validated action. Errors come back with GitHub's
// message shortened; the caller re-reads metadata for the response.
func applyPullAction(ctx context.Context, c pullAPIClient, owner, repo string, number int, act PullAction) (PullActionResult, error) {
	w := &pullWriter{c: c, owner: owner, repo: repo, number: number}
	err := w.run(ctx, act)
	return w.result, briefPullError(err)
}

func (w *pullWriter) run(ctx context.Context, act PullAction) error {
	switch act.Action {
	case "set-reviewers":
		meta, err := w.meta(ctx)
		if err != nil {
			return err
		}
		requested := loginsInState(meta.Reviewers, "requested")
		remove := minusFold(requested, act.Logins)
		add := minusFold(act.Logins, reviewerLogins(meta.Reviewers))
		if err := w.sendLogins(ctx, http.MethodDelete, w.pullPath()+"/requested_reviewers", "reviewers", remove); err != nil {
			return err
		}
		return w.sendLogins(ctx, http.MethodPost, w.pullPath()+"/requested_reviewers", "reviewers", add)
	case "set-assignees":
		meta, err := w.meta(ctx)
		if err != nil {
			return err
		}
		current := userLogins(meta.Assignees)
		if err := w.sendLogins(ctx, http.MethodDelete, w.issuePath()+"/assignees", "assignees", minusFold(current, act.Logins)); err != nil {
			return err
		}
		return w.sendLogins(ctx, http.MethodPost, w.issuePath()+"/assignees", "assignees", minusFold(act.Logins, current))
	case "request-review-and-assign":
		if err := w.sendLogins(ctx, http.MethodPost, w.pullPath()+"/requested_reviewers", "reviewers", act.Logins); err != nil {
			return err
		}
		return w.sendLogins(ctx, http.MethodPost, w.issuePath()+"/assignees", "assignees", act.Logins)
	case "set-labels":
		return pullCall(ctx, w.c, http.MethodPut, w.issuePath()+"/labels", map[string][]string{"labels": act.Labels})
	case "set-title":
		return pullCall(ctx, w.c, http.MethodPatch, w.pullPath(), map[string]string{"title": act.Title})
	case "comment":
		return pullCall(ctx, w.c, http.MethodPost, w.issuePath()+"/comments", map[string]string{"body": act.Body})
	case "set-milestone":
		var milestone any
		if act.Number > 0 {
			milestone = act.Number
		}
		return pullCall(ctx, w.c, http.MethodPatch, w.issuePath(), map[string]any{"milestone": milestone})
	case "convert-to-draft":
		return w.markDraft(ctx, pullDraftMutation)
	case "ready-for-review":
		return w.markDraft(ctx, pullReadyMutation)
	case "close":
		return pullCall(ctx, w.c, http.MethodPatch, w.pullPath(), map[string]string{"state": "closed"})
	case "reopen":
		return pullCall(ctx, w.c, http.MethodPatch, w.pullPath(), map[string]string{"state": "open"})
	case "lock":
		return pullCall(ctx, w.c, http.MethodPut, w.issuePath()+"/lock", nil)
	case "unlock":
		return pullCall(ctx, w.c, http.MethodDelete, w.issuePath()+"/lock", nil)
	case "restore-branch":
		return w.restoreBranch(ctx)
	case "delete-branch":
		return w.deleteBranch(ctx)
	case "revert":
		return w.revert(ctx)
	case "merge":
		return w.merge(ctx, act)
	default:
		return newPullClientError(http.StatusBadRequest, "invalid_action", "unknown action: "+act.Action)
	}
}

// markDraft toggles draft state. REST cannot change it, so this uses the
// GraphQL mutation with the PR node ID.
func (w *pullWriter) markDraft(ctx context.Context, mutation string) error {
	meta, err := w.meta(ctx)
	if err != nil {
		return err
	}
	if meta.nodeID == "" {
		return newPullClientError(http.StatusBadGateway, "bad_upstream", "GitHub did not return a pull request node ID")
	}
	return pullGraphQL(ctx, w.c, mutation, map[string]any{"id": meta.nodeID}, true, nil)
}

// revert opens a revert pull request for a merged PR and records its URL.
func (w *pullWriter) revert(ctx context.Context) error {
	meta, err := w.meta(ctx)
	if err != nil {
		return err
	}
	if meta.nodeID == "" {
		return newPullClientError(http.StatusBadGateway, "bad_upstream", "GitHub did not return a pull request node ID")
	}
	var out struct {
		RevertPullRequest struct {
			RevertPullRequest *struct {
				URL string `json:"url"`
			} `json:"revertPullRequest"`
		} `json:"revertPullRequest"`
	}
	if err := pullGraphQL(ctx, w.c, pullRevertMutation, map[string]any{"id": meta.nodeID}, true, &out); err != nil {
		return err
	}
	revert := out.RevertPullRequest.RevertPullRequest
	if revert == nil || revert.URL == "" {
		return newPullClientError(http.StatusBadGateway, "bad_upstream", "GitHub did not return the revert pull request")
	}
	w.result.RevertURL = revert.URL
	return nil
}

// restoreBranch recreates the head branch at the PR's last known head commit.
func (w *pullWriter) restoreBranch(ctx context.Context) error {
	meta, err := w.meta(ctx)
	if err != nil {
		return err
	}
	switch {
	case meta.crossRepo:
		return newPullClientError(http.StatusUnprocessableEntity, "cross_repository", "the head branch lives in a fork and cannot be restored here")
	case meta.HeadBranchExists:
		return newPullClientError(http.StatusConflict, "branch_exists", "the head branch already exists")
	case meta.HeadRef == "" || meta.HeadSHA == "":
		return newPullClientError(http.StatusUnprocessableEntity, "branch_unknown", "the head branch name or commit is unknown")
	}
	return pullCall(ctx, w.c, http.MethodPost, w.base()+"/git/refs", map[string]string{
		"ref": "refs/heads/" + meta.HeadRef,
		"sha": meta.HeadSHA,
	})
}

// deleteBranch removes the head branch of a merged or closed same-repo PR.
func (w *pullWriter) deleteBranch(ctx context.Context) error {
	meta, err := w.meta(ctx)
	if err != nil {
		return err
	}
	switch {
	case meta.State == "open":
		return newPullClientError(http.StatusUnprocessableEntity, "pull_open", "delete-branch needs a merged or closed pull request")
	case meta.crossRepo:
		return newPullClientError(http.StatusUnprocessableEntity, "cross_repository", "the head branch lives in a fork and cannot be deleted here")
	case !meta.HeadBranchExists:
		return newPullClientError(http.StatusConflict, "branch_missing", "the head branch does not exist")
	}
	return pullCall(ctx, w.c, http.MethodDelete, w.base()+"/git/refs/heads/"+escapeRefPath(meta.HeadRef), nil)
}

// escapeRefPath escapes each segment of a branch name and keeps the slashes.
func escapeRefPath(name string) string {
	segments := strings.Split(name, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	return strings.Join(segments, "/")
}

// merge refuses when the head moved since the caller loaded the PR, and passes
// the expected SHA to GitHub so the server enforces the same check.
func (w *pullWriter) merge(ctx context.Context, act PullAction) error {
	meta, err := w.meta(ctx)
	if err != nil {
		return err
	}
	if !strings.EqualFold(meta.HeadSHA, act.ExpectedHeadSHA) {
		return newPullClientError(http.StatusConflict, pullMergeConflict, "pull request head changed since it was loaded; reload before merging")
	}
	if !slices.Contains(meta.MergeMethods, act.Method) {
		return newPullClientError(http.StatusUnprocessableEntity, "merge_method_not_allowed", fmt.Sprintf("merge method %q is not allowed for this repository", act.Method))
	}
	return pullCall(ctx, w.c, http.MethodPut, w.pullPath()+"/merge", map[string]string{
		"merge_method": act.Method,
		"sha":          act.ExpectedHeadSHA,
	})
}

// pullCall sends one REST write. A nil body sends no payload at all.
func pullCall(ctx context.Context, c pullAPIClient, method, apiPath string, body any) error {
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return newPullClientError(http.StatusInternalServerError, "encode_error", "encode GitHub request: "+err.Error())
		}
		payload = encoded
	}
	_, err := c.apiCall(ctx, method, apiPath, nil, pullJSONAccept, maxPullJSONBytes, payload)
	return err
}

func reviewerLogins(reviewers []PullReviewer) []string {
	out := make([]string, 0, len(reviewers))
	for _, r := range reviewers {
		out = append(out, r.Login)
	}
	return out
}

func loginsInState(reviewers []PullReviewer, state string) []string {
	out := []string{}
	for _, r := range reviewers {
		if r.State == state {
			out = append(out, r.Login)
		}
	}
	return out
}

func userLogins(users []PullMetaUser) []string {
	out := make([]string, 0, len(users))
	for _, u := range users {
		out = append(out, u.Login)
	}
	return out
}

// minusFold returns the items of a that are not in b, comparing logins
// case-insensitively.
func minusFold(a, b []string) []string {
	drop := map[string]bool{}
	for _, item := range b {
		drop[strings.ToLower(item)] = true
	}
	out := []string{}
	for _, item := range a {
		if !drop[strings.ToLower(item)] {
			out = append(out, item)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

// pullPRTarget parses a URL that must name one pull request.
func pullPRTarget(raw string) (PullTarget, error) {
	target, err := parsePullTarget(raw)
	if err != nil {
		return PullTarget{}, err
	}
	if target.Kind != "pull" {
		return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "this endpoint requires a pull request URL: github.com/{owner}/{repo}/pull/{number}")
	}
	return target, nil
}

// pullMetaProvider returns the injected or configured provider when it supports
// metadata and writes; other providers answer 501.
func (s *Server) pullMetaProvider() (PullMetaProvider, error) {
	provider, err := s.pullProvider()
	if err != nil {
		return nil, err
	}
	meta, ok := provider.(PullMetaProvider)
	if !ok {
		return nil, newPullClientError(http.StatusNotImplemented, "unsupported", "pull request metadata is not available from provider "+provider.Name())
	}
	return meta, nil
}

// handlePullDetail reads PR metadata for POST /api/pulls/detail {url}.
func (s *Server) handlePullDetail(r *web.Request) *web.Response {
	var req pullURLRequest
	if err := decodePullJSON(r, &req); err != nil {
		return writePullError(err)
	}
	target, err := pullPRTarget(req.URL)
	if err != nil {
		return writePullError(err)
	}
	provider, err := s.pullMetaProvider()
	if err != nil {
		return writePullError(err)
	}
	meta, err := provider.GetPullMeta(r.Context(), target.Owner, target.Repo, target.Number)
	if err != nil {
		return writePullError(err)
	}
	return jsonResponse(http.StatusOK, meta)
}

// handlePullOptions lists assignable users, labels and open milestones for the
// repository behind {url}.
func (s *Server) handlePullOptions(r *web.Request) *web.Response {
	var req pullURLRequest
	if err := decodePullJSON(r, &req); err != nil {
		return writePullError(err)
	}
	target, err := parsePullTarget(req.URL)
	if err != nil {
		return writePullError(err)
	}
	provider, err := s.pullMetaProvider()
	if err != nil {
		return writePullError(err)
	}
	options, err := provider.ListPullOptions(r.Context(), target.Owner, target.Repo)
	if err != nil {
		return writePullError(err)
	}
	return jsonResponse(http.StatusOK, options)
}

// handlePullAction applies one write to the PR and answers with fresh metadata
// plus the action's output (revertUrl; empty for other actions).
func (s *Server) handlePullAction(r *web.Request) *web.Response {
	var req pullActionRequest
	if err := decodePullJSON(r, &req); err != nil {
		return writePullError(err)
	}
	target, err := pullPRTarget(req.URL)
	if err != nil {
		return writePullError(err)
	}
	if err := validatePullActionRequest(r.Context(), &req); err != nil {
		return writePullError(err)
	}
	act, err := pullActionFromRequest(req)
	if err != nil {
		return writePullError(err)
	}
	provider, err := s.pullMetaProvider()
	if err != nil {
		return writePullError(err)
	}
	result, err := provider.ApplyPullAction(r.Context(), target.Owner, target.Repo, target.Number, act)
	if err != nil {
		return writePullError(err)
	}
	meta, err := provider.GetPullMeta(r.Context(), target.Owner, target.Repo, target.Number)
	if err != nil {
		return writePullError(err)
	}
	return jsonResponse(http.StatusOK, pullActionResponse{PullMeta: meta, RevertURL: result.RevertURL})
}
