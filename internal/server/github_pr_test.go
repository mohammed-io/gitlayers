package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/githubpr"
)

type fakeGitHubBackend struct {
	pr             githubpr.PullRequest
	files          []githubpr.ChangedFile
	getErr         error
	listErr        error
	createErr      error
	getCalls       int
	fileCalls      int
	createCalls    int
	created        []githubpr.DraftComment
	createRepo     []githubpr.Repo
	createPRNumber []int
	nextID         int64
}

func (f *fakeGitHubBackend) GetPullRequest(_ context.Context, _ githubpr.Repo, _ int) (githubpr.PullRequest, error) {
	f.getCalls++
	if f.getErr != nil {
		return githubpr.PullRequest{}, f.getErr
	}
	return f.pr, nil
}

func (f *fakeGitHubBackend) ListPullRequestFiles(_ context.Context, _ githubpr.Repo, _ int) ([]githubpr.ChangedFile, error) {
	f.fileCalls++
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.files, nil
}

func (f *fakeGitHubBackend) CreateReviewComment(_ context.Context, repo githubpr.Repo, number int, draft githubpr.DraftComment) (githubpr.PostedComment, error) {
	f.createCalls++
	if f.createErr != nil {
		return githubpr.PostedComment{}, f.createErr
	}
	f.created = append(f.created, draft)
	f.createRepo = append(f.createRepo, repo)
	f.createPRNumber = append(f.createPRNumber, number)
	id := f.nextID
	if id == 0 {
		id = 700 + int64(len(f.created))
	} else {
		f.nextID++
	}
	return githubpr.PostedComment{
		ID:      id,
		HTMLURL: fmt.Sprintf("https://github.com/acme/widgets/pull/%d#discussion_r%d", number, id),
	}, nil
}

func useGitHubBackend(t *testing.T, backend githubpr.Backend) {
	t.Helper()
	old := githubBackendFor
	t.Cleanup(func() { githubBackendFor = old })
	githubBackendFor = func(string, func(string) string, string) (githubpr.Backend, error) {
		return backend, nil
	}
}

func useGitHubBackendFactory(t *testing.T, factory func() (githubpr.Backend, error)) {
	t.Helper()
	old := githubBackendFor
	t.Cleanup(func() { githubBackendFor = old })
	githubBackendFor = func(string, func(string) string, string) (githubpr.Backend, error) {
		return factory()
	}
}

func newGitHubTestRepo(t *testing.T) (string, string) {
	t.Helper()
	repo := makeRepo(t)
	run(t, repo, "git", "remote", "add", "origin", "https://github.com/acme/widgets.git")
	head, err := gitOutput(context.Background(), repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("read HEAD: %v", err)
	}
	return repo, head
}

func defaultFakeGitHubBackend(head string) *fakeGitHubBackend {
	return &fakeGitHubBackend{
		pr: githubpr.PullRequest{
			Number:   5,
			HTMLURL:  "https://github.com/acme/widgets/pull/5",
			State:    "open",
			HeadSHA:  head,
			BaseRepo: githubpr.Repo{Host: "github.com", Owner: "acme", Name: "widgets"},
		},
		files: []githubpr.ChangedFile{
			{
				Filename: "main.go",
				Status:   "modified",
				Patch:    "@@ -1,3 +1,4 @@\n package main\n \n-func value() int { return 1 }\n+func value() int { return 2 }\n+func added() bool { return true }\n",
			},
			{
				Filename: "deleted.go",
				Status:   "removed",
				Patch:    "@@ -1,2 +0,0 @@\n-line one\n-line two\n",
			},
		},
	}
}

func newGitHubTestSession(t *testing.T, app *Server) string {
	t.Helper()
	session := postJSON[Session](t, app.Handler(), scope(t, app)+"/sessions", map[string]string{"mode": "working"})
	if session.ID == "" {
		t.Fatal("expected session id")
	}
	return session.ID
}

func addGitHubTestFeedback(t *testing.T, app *Server, sessionID, filePath string, startLine, endLine int, body string) Feedback {
	t.Helper()
	return postJSON[Feedback](t, app.Handler(), scope(t, app)+"/sessions/"+sessionID+"/feedback", map[string]any{
		"filePath":  filePath,
		"startLine": startLine,
		"endLine":   endLine,
		"body":      body,
	})
}

func resolveGitHubTestFeedback(t *testing.T, app *Server, sessionID, feedbackID string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPatch, scope(t, app)+"/sessions/"+sessionID+"/feedback/"+feedbackID+"/resolve", nil)
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve feedback returned %d: %s", rec.Code, rec.Body.String())
	}
}

func postGitHubComments(t *testing.T, handler http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decodeGitHubResponse(t *testing.T, rec *httptest.ResponseRecorder) githubPRCommentsResponse {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var out githubPRCommentsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v (%s)", err, rec.Body.String())
	}
	return out
}

func decodeGitHubError(t *testing.T, rec *httptest.ResponseRecorder) githubErrorResponse {
	t.Helper()
	var out githubErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode error response: %v (%s)", err, rec.Body.String())
	}
	return out
}

func TestGitHubPostCommentsMultilineAttributionAndDedup(t *testing.T) {
	repo, head := newGitHubTestRepo(t)
	app := newTestServer(t, repo)
	backend := defaultFakeGitHubBackend(head)
	useGitHubBackend(t, backend)
	sessionID := newGitHubTestSession(t, app)
	single := addGitHubTestFeedback(t, app, sessionID, "main.go", 4, 4, "  Please rename value.  ")
	multiline := addGitHubTestFeedback(t, app, sessionID, "main.go", 2, 4, "This range needs a comment.")
	resolved := addGitHubTestFeedback(t, app, sessionID, "main.go", 4, 4, "Already handled.")
	resolveGitHubTestFeedback(t, app, sessionID, resolved.ID)

	path := scope(t, app) + "/sessions/" + sessionID + "/github/pr-comments"
	rec := postGitHubComments(t, app.Handler(), path, map[string]any{"pr": 5})
	first := decodeGitHubResponse(t, rec)
	if first.Status != "posted" || first.Transport != "gh" || first.CommitID != head {
		t.Fatalf("unexpected first response: %+v", first)
	}
	if first.Counts.Posted != 2 || first.Counts.AlreadyPosted != 0 || first.Counts.Skipped != 0 || first.Counts.Failed != 0 {
		t.Fatalf("unexpected counts: %+v", first.Counts)
	}
	if first.PR == nil || first.PR.Number != 5 || first.PR.FullName != "acme/widgets" || first.PR.HeadSHA != head || first.PR.URL != backend.pr.HTMLURL {
		t.Fatalf("unexpected PR info: %+v", first.PR)
	}
	if len(first.Results) != 2 || first.Results[0].CommentID != single.ID || first.Results[1].CommentID != multiline.ID {
		t.Fatalf("results should select unresolved comments in order: %+v", first.Results)
	}
	if len(backend.created) != 2 {
		t.Fatalf("expected 2 backend creates, got %d", len(backend.created))
	}
	d0, d1 := backend.created[0], backend.created[1]
	if d0.CommitID != head || d0.Path != "main.go" || d0.Side != githubpr.SideRight || d0.Line != 4 || d0.StartLine != 0 || d0.StartSide != "" {
		t.Fatalf("single-line draft = %+v", d0)
	}
	if d1.CommitID != head || d1.Path != "main.go" || d1.Side != githubpr.SideRight || d1.Line != 4 || d1.StartLine != 2 || d1.StartSide != githubpr.SideRight {
		t.Fatalf("multiline draft = %+v", d1)
	}
	for _, draft := range backend.created {
		if !strings.Contains(draft.Body, "\n\ncomment by letsreview\n\n") {
			t.Fatalf("missing exact attribution paragraph in body:\n%s", draft.Body)
		}
		if !strings.Contains(draft.Body, "<!-- letsreview:delivery:") {
			t.Fatalf("missing dedup marker in body:\n%s", draft.Body)
		}
	}
	if !strings.HasPrefix(d0.Body, "Please rename value.\n\ncomment by letsreview") {
		t.Fatalf("body should be trimmed and attributed:\n%s", d0.Body)
	}
	if backend.createRepo[0].FullName() != "acme/widgets" || backend.createPRNumber[0] != 5 {
		t.Fatalf("posted to %+v #%d", backend.createRepo[0], backend.createPRNumber[0])
	}
	if first.Results[0].URL == "" || first.Results[0].GitHubCommentID == "" || first.Results[1].URL == first.Results[0].URL {
		t.Fatalf("missing github ids/urls: %+v", first.Results)
	}
	if first.Results[0].Line != 4 || first.Results[0].Side != githubpr.SideRight {
		t.Fatalf("result should echo coordinates: %+v", first.Results[0])
	}
	if first.Results[1].StartLine != 2 || first.Results[1].StartSide != githubpr.SideRight || first.Results[1].Line != 4 {
		t.Fatalf("multiline result should echo coordinates: %+v", first.Results[1])
	}

	// Retrying the exact same request must dedup and not post again.
	rec = postGitHubComments(t, app.Handler(), path, map[string]any{"pr": "5"})
	second := decodeGitHubResponse(t, rec)
	if second.Status != "up_to_date" || second.Counts.AlreadyPosted != 2 || second.Counts.Posted != 0 {
		t.Fatalf("unexpected retry response: %+v", second)
	}
	if backend.createCalls != 2 || len(backend.created) != 2 {
		t.Fatalf("retry posted again: createCalls=%d", backend.createCalls)
	}
	for i, want := range first.Results {
		got := second.Results[i]
		if got.Status != "already_posted" || got.GitHubCommentID != want.GitHubCommentID || got.URL != want.URL {
			t.Fatalf("retry result %d = %+v, want already_posted matching %+v", i, got, want)
		}
	}

	// Unknown explicit comment id is a 404 before any GitHub call.
	beforeGetCalls := backend.getCalls
	rec = postGitHubComments(t, app.Handler(), path, map[string]any{"pr": 5, "commentIds": []string{"missing"}})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown comment status = %d: %s", rec.Code, rec.Body.String())
	}
	errBody := decodeGitHubError(t, rec)
	if errBody.Code != "comment_not_found" || errBody.CommentID != "missing" {
		t.Fatalf("unknown comment error = %+v", errBody)
	}
	if backend.getCalls != beforeGetCalls {
		t.Fatal("unknown comment id should fail before GitHub fetch")
	}
}

func TestGitHubPostCommentsDeletionsAndExplicitSides(t *testing.T) {
	repo, head := newGitHubTestRepo(t)
	app := newTestServer(t, repo)
	backend := defaultFakeGitHubBackend(head)
	useGitHubBackend(t, backend)
	sessionID := newGitHubTestSession(t, app)
	deletion := addGitHubTestFeedback(t, app, sessionID, "deleted.go", 1, 2, "Both deleted lines are stale.")
	override := addGitHubTestFeedback(t, app, sessionID, "main.go", 1, 1, "Comment on old side context.")
	resolved := addGitHubTestFeedback(t, app, sessionID, "main.go", 4, 4, "Done.")
	resolveGitHubTestFeedback(t, app, sessionID, resolved.ID)

	path := scope(t, app) + "/sessions/" + sessionID + "/github/pr-comments"
	rec := postGitHubComments(t, app.Handler(), path, map[string]any{
		"pr":         "https://github.com/acme/widgets/pull/5/files",
		"commentIds": []string{deletion.ID, override.ID, resolved.ID, deletion.ID},
		"sides":      map[string]string{override.ID: "left"},
	})
	out := decodeGitHubResponse(t, rec)
	if out.Status != "posted" || out.Counts.Posted != 2 || out.Counts.Skipped != 1 || len(out.Results) != 3 {
		t.Fatalf("unexpected response: %+v", out)
	}
	if out.Results[0].CommentID != deletion.ID || out.Results[0].Status != "posted" || out.Results[0].Side != githubpr.SideLeft || out.Results[0].Line != 2 || out.Results[0].StartLine != 1 || out.Results[0].StartSide != githubpr.SideLeft {
		t.Fatalf("deletion result = %+v", out.Results[0])
	}
	if out.Results[1].CommentID != override.ID || out.Results[1].Status != "posted" || out.Results[1].Side != githubpr.SideLeft || out.Results[1].Line != 1 {
		t.Fatalf("override result = %+v", out.Results[1])
	}
	if out.Results[2].CommentID != resolved.ID || out.Results[2].Status != "skipped" || out.Results[2].Reason != "resolved" {
		t.Fatalf("resolved result = %+v", out.Results[2])
	}
	if len(backend.created) != 2 {
		t.Fatalf("expected 2 created drafts, got %d", len(backend.created))
	}
	d0, d1 := backend.created[0], backend.created[1]
	if d0.Path != "deleted.go" || d0.Side != githubpr.SideLeft || d0.Line != 2 || d0.StartLine != 1 || d0.StartSide != githubpr.SideLeft {
		t.Fatalf("deletion draft = %+v", d0)
	}
	if d1.Path != "main.go" || d1.Side != githubpr.SideLeft || d1.Line != 1 || d1.StartLine != 0 || d1.StartSide != "" {
		t.Fatalf("override draft = %+v", d1)
	}
}

func TestGitHubPostCommentsVerificationFailures(t *testing.T) {
	cases := []struct {
		name       string
		mutate     func(f *fakeGitHubBackend)
		prField    any
		wantCode   string
		wantReason string
	}{
		{
			name: "repo mismatch",
			mutate: func(f *fakeGitHubBackend) {
				f.pr.BaseRepo = githubpr.Repo{Host: "github.com", Owner: "other", Name: "repo"}
			},
			prField:    5,
			wantCode:   "pr_verification_failed",
			wantReason: "repo_mismatch",
		},
		{
			name:       "PR URL repo mismatch",
			mutate:     func(f *fakeGitHubBackend) {},
			prField:    "https://github.com/other/repo/pull/5",
			wantCode:   "pr_verification_failed",
			wantReason: "repo_mismatch",
		},
		{
			name: "commit mismatch",
			mutate: func(f *fakeGitHubBackend) {
				f.pr.HeadSHA = "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
			},
			prField:    5,
			wantCode:   "pr_verification_failed",
			wantReason: "commit_mismatch",
		},
		{
			name: "PR closed",
			mutate: func(f *fakeGitHubBackend) {
				f.pr.State = "closed"
			},
			prField:    5,
			wantCode:   "pr_verification_failed",
			wantReason: "pr_not_open",
		},
		{
			name: "PR merged",
			mutate: func(f *fakeGitHubBackend) {
				f.pr.Merged = true
			},
			prField:    5,
			wantCode:   "pr_verification_failed",
			wantReason: "pr_not_open",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, head := newGitHubTestRepo(t)
			app := newTestServer(t, repo)
			backend := defaultFakeGitHubBackend(head)
			tc.mutate(backend)
			useGitHubBackend(t, backend)
			sessionID := newGitHubTestSession(t, app)
			addGitHubTestFeedback(t, app, sessionID, "main.go", 4, 4, "Please fix.")
			path := scope(t, app) + "/sessions/" + sessionID + "/github/pr-comments"
			rec := postGitHubComments(t, app.Handler(), path, map[string]any{"pr": tc.prField})
			if rec.Code != http.StatusConflict {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			errBody := decodeGitHubError(t, rec)
			if errBody.Code != tc.wantCode || errBody.Reason != tc.wantReason {
				t.Fatalf("error = %+v, want code=%s reason=%s", errBody, tc.wantCode, tc.wantReason)
			}
			if backend.createCalls != 0 || len(backend.created) != 0 {
				t.Fatalf("failed verification must not post: %d", backend.createCalls)
			}
		})
	}
}

func TestGitHubPostCommentsInvalidCoordinatesDoNotPost(t *testing.T) {
	repo, head := newGitHubTestRepo(t)
	app := newTestServer(t, repo)
	backend := defaultFakeGitHubBackend(head)
	useGitHubBackend(t, backend)
	sessionID := newGitHubTestSession(t, app)
	bad := addGitHubTestFeedback(t, app, sessionID, "main.go", 99, 99, "Line is not in PR.")
	addGitHubTestFeedback(t, app, sessionID, "main.go", 4, 4, "This one is valid.")

	path := scope(t, app) + "/sessions/" + sessionID + "/github/pr-comments"
	rec := postGitHubComments(t, app.Handler(), path, map[string]any{"pr": 5})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	errBody := decodeGitHubError(t, rec)
	if errBody.Code != "invalid_coordinates" || len(errBody.Errors) != 1 {
		t.Fatalf("error = %+v", errBody)
	}
	ce := errBody.Errors[0]
	if ce.CommentID != bad.ID || ce.FilePath != "main.go" || ce.StartLine != 99 || ce.EndLine != 99 || ce.Reason != githubpr.ReasonLineNotInDiff {
		t.Fatalf("coordinate error = %+v", ce)
	}
	if backend.createCalls != 0 || len(backend.created) != 0 {
		t.Fatalf("invalid coordinates must not post: %d", backend.createCalls)
	}
}

func TestGitHubPostCommentsFailureSanitizedAndRetried(t *testing.T) {
	repo, head := newGitHubTestRepo(t)
	app := newTestServer(t, repo)
	backend := defaultFakeGitHubBackend(head)
	backend.createErr = errors.New("GitHub API error: Authorization Bearer ghp_1234567890abcdefghij")
	useGitHubBackend(t, backend)
	sessionID := newGitHubTestSession(t, app)
	addGitHubTestFeedback(t, app, sessionID, "main.go", 4, 4, "Please fix.")
	path := scope(t, app) + "/sessions/" + sessionID + "/github/pr-comments"

	rec := postGitHubComments(t, app.Handler(), path, map[string]any{"pr": 5})
	out := decodeGitHubResponse(t, rec)
	if out.Status != "failed" || out.Counts.Failed != 1 || len(out.Results) != 1 {
		t.Fatalf("unexpected failed response: %+v", out)
	}
	failed := out.Results[0]
	if failed.Status != "failed" || failed.Error == "" {
		t.Fatalf("failed result = %+v", failed)
	}
	if strings.Contains(failed.Error, "ghp_") || !strings.Contains(failed.Error, "[redacted]") {
		t.Fatalf("error leaked token: %q", failed.Error)
	}
	if backend.createCalls != 1 || len(backend.created) != 0 {
		t.Fatalf("expected one failed attempt, got %d", backend.createCalls)
	}

	// A failed delivery is retried on the next call and then deduped.
	backend.createErr = nil
	rec = postGitHubComments(t, app.Handler(), path, map[string]any{"pr": 5})
	retried := decodeGitHubResponse(t, rec)
	if retried.Status != "posted" || retried.Counts.Posted != 1 || retried.Results[0].Status != "posted" {
		t.Fatalf("unexpected retry response: %+v", retried)
	}
	if backend.createCalls != 2 || len(backend.created) != 1 {
		t.Fatalf("expected retry attempt, createCalls=%d created=%d", backend.createCalls, len(backend.created))
	}
	rec = postGitHubComments(t, app.Handler(), path, map[string]any{"pr": 5})
	third := decodeGitHubResponse(t, rec)
	if third.Status != "up_to_date" || third.Counts.AlreadyPosted != 1 || backend.createCalls != 2 {
		t.Fatalf("expected dedup after retry: %+v createCalls=%d", third, backend.createCalls)
	}
}

func TestGitHubPostCommentsAPITransportWithTokenEnv(t *testing.T) {
	repo, head := newGitHubTestRepo(t)
	app := newTestServer(t, repo)
	var postedPayload map[string]any
	var sawAuth bool
	ghServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer env-secret-token" {
			t.Fatalf("unexpected auth header: %q", r.Header.Get("Authorization"))
		}
		sawAuth = true
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widgets/pulls/5":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":   5,
				"html_url": "https://github.com/acme/widgets/pull/5",
				"state":    "open",
				"head":     map[string]any{"sha": head},
				"base": map[string]any{
					"repo": map[string]any{"full_name": "acme/widgets"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widgets/pulls/5/files":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"filename": "main.go",
				"status":   "modified",
				"patch":    "@@ -1,3 +1,4 @@\n package main\n \n-func value() int { return 1 }\n+func value() int { return 2 }\n+func added() bool { return true }\n",
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/widgets/pulls/5/comments":
			if err := json.NewDecoder(r.Body).Decode(&postedPayload); err != nil {
				t.Fatalf("decode posted payload: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       4242,
				"html_url": "https://github.com/acme/widgets/pull/5#discussion_r4242",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghServer.Close()
	t.Setenv("GITHUB_API_URL", ghServer.URL)
	t.Setenv("GITHUB_TOKEN", "env-secret-token")
	sessionID := newGitHubTestSession(t, app)
	addGitHubTestFeedback(t, app, sessionID, "main.go", 4, 4, "Use the REST API.")
	path := scope(t, app) + "/sessions/" + sessionID + "/github/pr-comments"
	rec := postGitHubComments(t, app.Handler(), path, map[string]any{"pr": 5, "transport": "api"})
	out := decodeGitHubResponse(t, rec)
	if out.Status != "posted" || out.Transport != "api" || out.Counts.Posted != 1 || !sawAuth {
		t.Fatalf("unexpected API transport response: %+v sawAuth=%v", out, sawAuth)
	}
	if out.Results[0].GitHubCommentID != "4242" || !strings.Contains(out.Results[0].URL, "r4242") {
		t.Fatalf("result = %+v", out.Results[0])
	}
	if postedPayload["path"] != "main.go" || postedPayload["line"] != float64(4) || postedPayload["side"] != githubpr.SideRight || postedPayload["commit_id"] != head {
		t.Fatalf("unexpected posted payload: %#v", postedPayload)
	}
	body, _ := postedPayload["body"].(string)
	if !strings.Contains(body, "\n\ncomment by letsreview\n\n") {
		t.Fatalf("missing attribution in posted body: %q", body)
	}
	// The token must not be stored in the delivery table.
	var storedBody, storedError, storedCommentID, storedURL string
	if err := app.store.db.QueryRow(`SELECT body, error, github_comment_id, html_url FROM github_comment_deliveries WHERE comment_id = ?`, out.Results[0].CommentID).
		Scan(&storedBody, &storedError, &storedCommentID, &storedURL); err != nil {
		t.Fatalf("read delivery row: %v", err)
	}
	for _, value := range []string{storedBody, storedError, storedCommentID, storedURL} {
		if strings.Contains(value, "env-secret-token") {
			t.Fatalf("token persisted in delivery row: %q", value)
		}
	}
}

func TestGitHubPostCommentsAPITransportMissingToken(t *testing.T) {
	repo, _ := newGitHubTestRepo(t)
	app := newTestServer(t, repo)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	sessionID := newGitHubTestSession(t, app)
	addGitHubTestFeedback(t, app, sessionID, "main.go", 4, 4, "Use the REST API.")
	path := scope(t, app) + "/sessions/" + sessionID + "/github/pr-comments"
	rec := postGitHubComments(t, app.Handler(), path, map[string]any{"pr": 5, "transport": "api"})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	errBody := decodeGitHubError(t, rec)
	if errBody.Code != "transport_unavailable" || errBody.Reason != "token_missing" {
		t.Fatalf("error = %+v", errBody)
	}
}

func TestGitHubPostCommentsTransportUnavailable(t *testing.T) {
	t.Run("missing token", func(t *testing.T) {
		repo, _ := newGitHubTestRepo(t)
		app := newTestServer(t, repo)
		useGitHubBackendFactory(t, func() (githubpr.Backend, error) {
			return nil, fmt.Errorf("%w: %w", githubpr.ErrTransportUnavailable, githubpr.ErrTokenMissing)
		})
		sessionID := newGitHubTestSession(t, app)
		addGitHubTestFeedback(t, app, sessionID, "main.go", 4, 4, "Please fix.")
		path := scope(t, app) + "/sessions/" + sessionID + "/github/pr-comments"
		rec := postGitHubComments(t, app.Handler(), path, map[string]any{"pr": 5, "transport": "api"})
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		errBody := decodeGitHubError(t, rec)
		if errBody.Code != "transport_unavailable" || errBody.Reason != "token_missing" {
			t.Fatalf("error = %+v", errBody)
		}
	})

	t.Run("missing gh", func(t *testing.T) {
		repo, head := newGitHubTestRepo(t)
		app := newTestServer(t, repo)
		backend := defaultFakeGitHubBackend(head)
		backend.getErr = fmt.Errorf("%w: %w", githubpr.ErrTransportUnavailable, githubpr.ErrGHNotFound)
		useGitHubBackend(t, backend)
		sessionID := newGitHubTestSession(t, app)
		addGitHubTestFeedback(t, app, sessionID, "main.go", 4, 4, "Please fix.")
		path := scope(t, app) + "/sessions/" + sessionID + "/github/pr-comments"
		rec := postGitHubComments(t, app.Handler(), path, map[string]any{"pr": 5})
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		errBody := decodeGitHubError(t, rec)
		if errBody.Code != "transport_unavailable" || errBody.Reason != "gh_not_found" {
			t.Fatalf("error = %+v", errBody)
		}
	})
}

func TestGitHubPostCommentsExplicitOnlyAndNothingToPost(t *testing.T) {
	repo, head := newGitHubTestRepo(t)
	app := newTestServer(t, repo)
	backend := defaultFakeGitHubBackend(head)
	useGitHubBackend(t, backend)
	sessionID := newGitHubTestSession(t, app)
	addGitHubTestFeedback(t, app, sessionID, "main.go", 4, 4, "Please fix.")
	if backend.getCalls != 0 || backend.createCalls != 0 {
		t.Fatalf("creating session/feedback must not contact GitHub: get=%d create=%d", backend.getCalls, backend.createCalls)
	}
	path := scope(t, app) + "/sessions/" + sessionID + "/github/pr-comments"

	getReq := httptest.NewRequest(http.MethodGet, path, nil)
	getRec := httptest.NewRecorder()
	app.Handler().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusNotFound {
		t.Fatalf("GET delivery route should not exist, got %d", getRec.Code)
	}
	if backend.getCalls != 0 || backend.createCalls != 0 {
		t.Fatalf("GET must not contact GitHub: get=%d create=%d", backend.getCalls, backend.createCalls)
	}

	// A session with no unresolved feedback returns nothing_to_post without
	// calling GitHub.
	session2 := postJSON[Session](t, app.Handler(), scope(t, app)+"/sessions", map[string]string{"mode": "working"})
	resolved := addGitHubTestFeedback(t, app, session2.ID, "main.go", 4, 4, "Done.")
	resolveGitHubTestFeedback(t, app, session2.ID, resolved.ID)
	path2 := scope(t, app) + "/sessions/" + session2.ID + "/github/pr-comments"
	rec := postGitHubComments(t, app.Handler(), path2, map[string]any{"pr": 5})
	out := decodeGitHubResponse(t, rec)
	if out.Status != "nothing_to_post" || len(out.Results) != 0 || out.PR != nil || backend.getCalls != 0 {
		t.Fatalf("unexpected nothing_to_post response: %+v getCalls=%d", out, backend.getCalls)
	}
}

func TestGitHubDeliveryClaimTransitions(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	db := app.store.db
	if err := ensureGitHubDeliveryTable(db); err != nil {
		t.Fatalf("ensure table: %v", err)
	}
	now := time.Now().UTC()
	rec := githubDeliveryRecord{
		DedupKey: "key-1", ProjectID: "p1", SessionID: "s1", CommentID: "c1",
		RepoFullName: "acme/widgets", PRNumber: 5, CommitID: "abc", Path: "main.go",
		Side: githubpr.SideRight, StartLine: 0, Line: 4, Body: "body",
		CreatedAt: now, UpdatedAt: now,
	}
	if _, claim, err := claimGitHubDelivery(db, rec, now); err != nil || claim != githubClaimAcquired {
		t.Fatalf("first claim = %v, err=%v", claim, err)
	}
	fresh := rec
	fresh.UpdatedAt = now.Add(time.Second)
	if _, claim, err := claimGitHubDelivery(db, fresh, now.Add(time.Second)); err != nil || claim != githubClaimInProgress {
		t.Fatalf("fresh pending claim = %v, err=%v", claim, err)
	}
	if err := markGitHubDeliveryFailed(db, rec.DedupKey, "failed once", now.Add(2*time.Second)); err != nil {
		t.Fatalf("mark failed: %v", err)
	}
	if _, claim, err := claimGitHubDelivery(db, rec, now.Add(3*time.Second)); err != nil || claim != githubClaimAcquired {
		t.Fatalf("failed retry claim = %v, err=%v", claim, err)
	}
	// A pending claim older than the stale cutoff can be re-claimed.
	staleNow := now.Add(githubPendingStaleAfter + time.Minute)
	if _, claim, err := claimGitHubDelivery(db, rec, staleNow); err != nil || claim != githubClaimAcquired {
		t.Fatalf("stale pending claim = %v, err=%v", claim, err)
	}
	if err := markGitHubDeliveryPosted(db, rec.DedupKey, "999", "https://example.test/r999", staleNow); err != nil {
		t.Fatalf("mark posted: %v", err)
	}
	existing, claim, err := claimGitHubDelivery(db, rec, staleNow.Add(time.Minute))
	if err != nil || claim != githubClaimAlreadyPosted {
		t.Fatalf("posted claim = %v, err=%v", claim, err)
	}
	if existing.GitHubCommentID != "999" || existing.HTMLURL != "https://example.test/r999" {
		t.Fatalf("posted record = %+v", existing)
	}
}
