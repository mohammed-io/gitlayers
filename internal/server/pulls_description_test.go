package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func pullDescriptionFake(t *testing.T) *fakePullProvider {
	t.Helper()
	return &fakePullProvider{
		name: "gh",
		detail: PullDetail{
			Number:      7,
			Title:       "Add greeting",
			Description: "Original body",
			State:       "open",
			URL:         "https://github.com/acme/widget/pull/7",
			Base:        PullRef{Ref: "main", SHA: "base-sha", Repo: "acme/widget"},
			Head:        PullRef{Ref: "greeting", SHA: "head-sha", Repo: "acme/widget"},
		},
		commits: []PullCommit{{SHA: "commit-1", Message: "Add greeting"}},
		diff:    pullTestDiff,
	}
}

func pullDescriptionPatch(t *testing.T, app *Server, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return pullRequest(t, app, http.MethodPatch, "/api/pulls/description", body)
}

func openPullForDescriptionTest(t *testing.T, fake *fakePullProvider) (*Server, string) {
	t.Helper()
	app := newTestServer(t, makeRepo(t), WithPullProvider(fake), WithPullWorkspaceRoot(t.TempDir()))
	app.registerPullRoutes()
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/open", map[string]any{
		"url": "https://github.com/acme/widget/pull/7",
	})
	opened := decodePullResponse[PullOpenResult](t, rec, http.StatusOK)
	return app, opened.Project.ID
}

func TestPullDescriptionPatchReturnsBodyAndRefreshesSavedManifest(t *testing.T) {
	fake := pullDescriptionFake(t)
	app, projectID := openPullForDescriptionTest(t, fake)

	rec := pullDescriptionPatch(t, app, map[string]any{
		"url":          "https://github.com/acme/widget/pull/7",
		"body":         "Edited body",
		"expectedBody": "Original body",
	})
	got := decodePullResponse[pullDescriptionResponse](t, rec, http.StatusOK)
	if got.Body != "Edited body" {
		t.Fatalf("body = %q", got.Body)
	}
	if len(got.Warnings) != 0 {
		t.Fatalf("warnings = %v", got.Warnings)
	}
	if !containsCall(fake.calls, "update:acme/widget#7") {
		t.Fatalf("expected update call, calls = %v", fake.calls)
	}

	saved := decodeSavedPullProject(t, app, projectID)
	if saved.Pull.Description != "Edited body" {
		t.Fatalf("saved manifest description = %q, want refreshed body", saved.Pull.Description)
	}
}

func TestPullDescriptionLeavesOtherPullManifestsUntouched(t *testing.T) {
	fake := pullDescriptionFake(t)
	app, projectID := openPullForDescriptionTest(t, fake)

	rec := pullDescriptionPatch(t, app, map[string]any{
		"url":          "https://github.com/acme/widget/pull/99",
		"body":         "Other PR",
		"expectedBody": "Original body",
	})
	if rec.Code != http.StatusOK {
		// The fake returns the same detail for any number; only the manifest
		// match is under test here, so the request itself must still succeed.
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	saved := decodeSavedPullProject(t, app, projectID)
	if saved.Pull.Description != "Original body" {
		t.Fatalf("manifest for PR #7 changed by edit to PR #99: %q", saved.Pull.Description)
	}
}

func TestPullDescriptionConflictWritesNothing(t *testing.T) {
	fake := pullDescriptionFake(t)
	app, _ := newPullProviderTestServer(t, fake)

	rec := pullDescriptionPatch(t, app, map[string]any{
		"url":          "https://github.com/acme/widget/pull/7",
		"body":         "My edit",
		"expectedBody": "Stale body",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var conflict pullDescriptionConflictResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil {
		t.Fatalf("decode conflict: %v", err)
	}
	if conflict.Code != "conflict" || conflict.Body != "Original body" {
		t.Fatalf("conflict response = %+v", conflict)
	}
	if containsCall(fake.calls, "update:acme/widget#7") {
		t.Fatalf("conflicting edit must not write to GitHub, calls = %v", fake.calls)
	}
	if fake.detail.Description != "Original body" {
		t.Fatalf("remote body changed on conflict: %q", fake.detail.Description)
	}
}

func TestPullDescriptionAuthorizationErrorsMapToHTTP(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"unauthenticated", newPullProviderError(http.StatusUnauthorized, "Bad credentials", false), http.StatusUnauthorized, "unauthorized"},
		{"no push access", newPullProviderError(http.StatusForbidden, "Resource not accessible by integration", false), http.StatusForbidden, "forbidden"},
		{"rate limited", newPullProviderError(http.StatusForbidden, "API rate limit exceeded", true), http.StatusTooManyRequests, "rate_limit"},
		{"missing token", newPullClientError(http.StatusUnauthorized, "auth_missing", "GitHub API token missing"), http.StatusUnauthorized, "auth_missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := pullDescriptionFake(t)
			fake.updateErr = tc.err
			app, _ := newPullProviderTestServer(t, fake)

			rec := pullDescriptionPatch(t, app, map[string]any{
				"url":          "https://github.com/acme/widget/pull/7",
				"body":         "Edit",
				"expectedBody": "Original body",
			})
			status, code := pullErrorResponse(t, rec)
			if status != tc.wantStatus || code != tc.wantCode {
				t.Fatalf("status/code = %d/%s, want %d/%s: %s", status, code, tc.wantStatus, tc.wantCode, rec.Body.String())
			}
		})
	}
}

func TestPullDescriptionRejectsInvalidRequests(t *testing.T) {
	long := strings.Repeat("é", pullDescriptionMaxChars+1)
	cases := []struct {
		name       string
		body       map[string]any
		wantStatus int
		wantCode   string
	}{
		{"missing body", map[string]any{"url": "https://github.com/acme/widget/pull/7", "expectedBody": "Original body"}, http.StatusBadRequest, "invalid_request"},
		{"missing expectedBody", map[string]any{"url": "https://github.com/acme/widget/pull/7", "body": "Edit"}, http.StatusBadRequest, "invalid_request"},
		{"pulls list url", map[string]any{"url": "https://github.com/acme/widget/pulls", "body": "Edit", "expectedBody": "Original body"}, http.StatusBadRequest, "invalid_url"},
		{"unsupported host", map[string]any{"url": "https://gitlab.com/acme/widget/pull/7", "body": "Edit", "expectedBody": "Original body"}, http.StatusBadRequest, "unsupported_host"},
		{"too long", map[string]any{"url": "https://github.com/acme/widget/pull/7", "body": long, "expectedBody": "Original body"}, http.StatusUnprocessableEntity, "validation"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := pullDescriptionFake(t)
			app, _ := newPullProviderTestServer(t, fake)

			rec := pullDescriptionPatch(t, app, tc.body)
			status, code := pullErrorResponse(t, rec)
			if status != tc.wantStatus || code != tc.wantCode {
				t.Fatalf("status/code = %d/%s, want %d/%s", status, code, tc.wantStatus, tc.wantCode)
			}
			if containsCall(fake.calls, "update:acme/widget#7") {
				t.Fatalf("invalid request must not write, calls = %v", fake.calls)
			}
		})
	}
}

func TestGitHubAPIProviderUpdatePullDescriptionPatchesBody(t *testing.T) {
	var gotMethod, gotPath, gotContentType, gotAuth string
	var gotBody map[string]string
	provider := newPullAPIProviderForTest(func(r *http.Request) (*http.Response, error) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Fatalf("request body not JSON: %s", raw)
		}
		return pullHTTPResponse(http.StatusOK, `{"number":7,"body":"New body"}`, nil), nil
	})

	body, err := provider.UpdatePullDescription(context.Background(), "acme", "widget", 7, "New body")
	if err != nil {
		t.Fatalf("UpdatePullDescription error: %v", err)
	}
	if body != "New body" {
		t.Fatalf("body = %q", body)
	}
	if gotMethod != http.MethodPatch || gotPath != "/repos/acme/widget/pulls/7" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotContentType != "application/json" || gotAuth != "Bearer secret-token" {
		t.Fatalf("headers content-type=%q auth=%q", gotContentType, gotAuth)
	}
	if gotBody["body"] != "New body" {
		t.Fatalf("payload = %+v", gotBody)
	}
}

func TestGitHubAPIProviderUpdatePullDescriptionMapsForbidden(t *testing.T) {
	provider := newPullAPIProviderForTest(func(r *http.Request) (*http.Response, error) {
		return pullHTTPResponse(http.StatusForbidden, `{"message":"Must have push access"}`, nil), nil
	})
	_, err := provider.UpdatePullDescription(context.Background(), "acme", "widget", 7, "x")
	var pe *PullProviderError
	if !errors.As(err, &pe) || pe.Status != http.StatusForbidden || pe.Code != "forbidden" {
		t.Fatalf("err = %#v", err)
	}
}

func TestGHCLIProviderUpdatePullDescriptionSendsBodyOnStdin(t *testing.T) {
	var gotArgs []string
	var gotStdin []byte
	provider := &ghCLIProvider{runStdin: func(_ context.Context, stdin []byte, args ...string) ([]byte, []byte, error) {
		gotArgs = append([]string{}, args...)
		gotStdin = stdin
		return []byte(`{"number":7,"body":"New body"}`), nil, nil
	}}

	body, err := provider.UpdatePullDescription(context.Background(), "acme", "widget", 7, "New body with secret-ish text")
	if err != nil {
		t.Fatalf("UpdatePullDescription error: %v", err)
	}
	if body != "New body" {
		t.Fatalf("body = %q", body)
	}
	joined := strings.Join(gotArgs, "\x00")
	for _, want := range []string{"--method\x00PATCH", "--input\x00-", "Content-Type: application/json", "repos/acme/widget/pulls/7"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("gh args missing %q: %#v", want, gotArgs)
		}
	}
	if strings.Contains(joined, "secret-ish") {
		t.Fatalf("PR text must travel on stdin, not argv: %#v", gotArgs)
	}
	var payload map[string]string
	if err := json.Unmarshal(gotStdin, &payload); err != nil || payload["body"] != "New body with secret-ish text" {
		t.Fatalf("stdin payload = %s (err %v)", gotStdin, err)
	}
}

func TestGHCLIProviderUpdatePullDescriptionMapsAuthErrors(t *testing.T) {
	provider := &ghCLIProvider{runStdin: func(_ context.Context, _ []byte, _ ...string) ([]byte, []byte, error) {
		return nil, []byte("gh: Resource not accessible by personal access token (HTTP 403)"), errors.New("exit status 1")
	}}
	_, err := provider.UpdatePullDescription(context.Background(), "acme", "widget", 7, "x")
	var pe *PullProviderError
	if !errors.As(err, &pe) || pe.Status != http.StatusForbidden || pe.Code != "forbidden" {
		t.Fatalf("err = %#v", err)
	}
}

func decodeSavedPullProject(t *testing.T, app *Server, projectID string) struct {
	Pull PullDetail `json:"pull"`
} {
	t.Helper()
	rec := pullRequest(t, app, http.MethodGet, "/api/pulls/project/"+projectID, nil)
	return decodePullResponse[struct {
		Pull PullDetail `json:"pull"`
	}](t, rec, http.StatusOK)
}

func containsCall(calls []string, want string) bool {
	for _, c := range calls {
		if c == want {
			return true
		}
	}
	return false
}
