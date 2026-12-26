package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func conversationFake(t *testing.T) *fakePullProvider {
	t.Helper()
	fake := pullDescriptionFake(t)
	fake.comments = []PullComment{
		{ID: 2, Author: PullUser{Login: "bob"}, Body: "Later comment", CreatedAt: timePtr(t, "2026-01-02T10:00:00Z")},
		{ID: 1, Author: PullUser{Login: "alice"}, Body: "First comment", CreatedAt: timePtr(t, "2026-01-01T10:00:00Z")},
	}
	fake.reviews = []PullReview{
		{ID: 11, Author: PullUser{Login: "carol"}, State: "APPROVED", SubmittedAt: timePtr(t, "2026-01-03T10:00:00Z")},
		{ID: 10, Author: PullUser{Login: "dave"}, State: "CHANGES_REQUESTED", Body: "Please rename", SubmittedAt: timePtr(t, "2026-01-02T12:00:00Z")},
	}
	fake.reviewComments = []PullReviewComment{
		{ID: 21, ReviewID: 10, Author: PullUser{Login: "eve"}, Body: "Reply", Path: "greeting.go", Line: intPtr(3), InReplyToID: int64Ptr(20), CreatedAt: timePtr(t, "2026-01-02T13:00:00Z")},
		{ID: 20, ReviewID: 10, Author: PullUser{Login: "dave"}, Body: "Rename this", Path: "greeting.go", StartLine: intPtr(2), Line: intPtr(3), Side: "RIGHT", CreatedAt: timePtr(t, "2026-01-02T12:30:00Z")},
	}
	return fake
}

func timePtr(t *testing.T, raw string) *time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		t.Fatalf("parse time %q: %v", raw, err)
	}
	return &parsed
}

func intPtr(v int) *int       { return &v }
func int64Ptr(v int64) *int64 { return &v }

func hasCall(calls []string, want string) bool {
	for _, c := range calls {
		if c == want {
			return true
		}
	}
	return false
}

func TestPullConversationReadsAllListsSortedAndWritesNothing(t *testing.T) {
	fake := conversationFake(t)
	app := newTestServer(t, makeRepo(t), WithPullProvider(fake), WithPullWorkspaceRoot(t.TempDir()))
	app.registerPullRoutes()

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/conversation", map[string]any{
		"url": "https://github.com/acme/widget/pull/7",
	})
	got := decodePullResponse[PullConversation](t, rec, http.StatusOK)

	if got.Number != 7 || got.URL != "https://github.com/acme/widget/pull/7" {
		t.Fatalf("identity = #%d %q", got.Number, got.URL)
	}
	if ids := []int64{got.Comments[0].ID, got.Comments[1].ID}; ids[0] != 1 || ids[1] != 2 {
		t.Fatalf("comment order = %v, want oldest first", ids)
	}
	if ids := []int64{got.Reviews[0].ID, got.Reviews[1].ID}; ids[0] != 10 || ids[1] != 11 {
		t.Fatalf("review order = %v, want oldest first", ids)
	}
	if got.ReviewComments[0].ID != 20 || got.ReviewComments[1].InReplyToID == nil || *got.ReviewComments[1].InReplyToID != 20 {
		t.Fatalf("review comments = %+v, want root then reply", got.ReviewComments)
	}
	root := got.ReviewComments[0]
	if root.Path != "greeting.go" || root.StartLine == nil || *root.StartLine != 2 || root.Line == nil || *root.Line != 3 || root.Side != "RIGHT" {
		t.Fatalf("line range not preserved: %+v", root)
	}
	for _, want := range []string{"issue-comments:acme/widget#7", "reviews:acme/widget#7", "review-comments:acme/widget#7"} {
		if !hasCall(fake.calls, want) {
			t.Fatalf("calls = %v, missing %s", fake.calls, want)
		}
	}
	for _, call := range fake.calls {
		if strings.HasPrefix(call, "update:") || strings.HasPrefix(call, "open") {
			t.Fatalf("conversation read performed a write or open: %s", call)
		}
	}
}

func TestPullConversationRejectsNonPullURLsWithoutCallingGitHub(t *testing.T) {
	fake := conversationFake(t)
	app := newTestServer(t, makeRepo(t), WithPullProvider(fake), WithPullWorkspaceRoot(t.TempDir()))
	app.registerPullRoutes()

	for _, raw := range []string{"https://github.com/acme/widget/pulls", "https://github.com/acme/widget/stacks", "https://example.com/acme/widget/pull/7", ""} {
		rec := pullRequest(t, app, http.MethodPost, "/api/pulls/conversation", map[string]any{"url": raw})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("url %q: status = %d, want 400: %s", raw, rec.Code, rec.Body.String())
		}
	}
	if len(fake.calls) != 0 {
		t.Fatalf("provider called for rejected URLs: %v", fake.calls)
	}
}

func TestPullConversationMapsProviderErrors(t *testing.T) {
	fake := conversationFake(t)
	fake.reviewCommentsErr = newPullClientError(http.StatusNotFound, "not_found", "Not Found")
	app := newTestServer(t, makeRepo(t), WithPullProvider(fake), WithPullWorkspaceRoot(t.TempDir()))
	app.registerPullRoutes()

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/conversation", map[string]any{
		"url": "https://github.com/acme/widget/pull/7",
	})
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if rec.Code != http.StatusNotFound || body.Code != "not_found" {
		t.Fatalf("status = %d code = %q, want 404 not_found: %s", rec.Code, body.Code, rec.Body.String())
	}
}

func TestPullConversationProjectEndpointUsesSavedTarget(t *testing.T) {
	fake := conversationFake(t)
	app, projectID := openPullForDescriptionTest(t, fake)
	fake.calls = nil

	rec := pullRequest(t, app, http.MethodGet, "/api/pulls/project/"+projectID+"/conversation", nil)
	got := decodePullResponse[PullConversation](t, rec, http.StatusOK)
	if len(got.Comments) != 2 || len(got.Reviews) != 2 || len(got.ReviewComments) != 2 {
		t.Fatalf("lists = %d/%d/%d, want 2/2/2", len(got.Comments), len(got.Reviews), len(got.ReviewComments))
	}
	if !hasCall(fake.calls, "review-comments:acme/widget#7") {
		t.Fatalf("calls = %v, want saved target acme/widget#7", fake.calls)
	}
}

func TestPullConversationProjectEndpointRejectsNonPullProjects(t *testing.T) {
	fake := conversationFake(t)
	app := newTestServer(t, makeRepo(t), WithPullProvider(fake), WithPullWorkspaceRoot(t.TempDir()))
	app.registerPullRoutes()

	rec := pullRequest(t, app, http.MethodGet, "/api/pulls/project/does-not-exist/conversation", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if len(fake.calls) != 0 {
		t.Fatalf("provider called for non-PR project: %v", fake.calls)
	}
}

func TestGHCLIConversationReadsMapInlineFieldsFromGET(t *testing.T) {
	responses := map[string]string{
		"issues/7/comments": `[{"id":1,"body":"Hi","html_url":"https://github.com/acme/widget/pull/7#issuecomment-1","user":{"login":"alice","avatar_url":"a","html_url":"u"},"created_at":"2026-01-01T10:00:00Z"}]`,
		"pulls/7/reviews":   `[{"id":10,"body":"","state":"APPROVED","html_url":"r","user":null,"submitted_at":"2026-01-02T10:00:00Z","commit_id":"abc"}]`,
		"pulls/7/comments":  `[{"id":20,"pull_request_review_id":10,"body":"Rename","path":"greeting.go","line":null,"original_line":3,"start_line":null,"side":"LEFT","commit_id":"abc","in_reply_to_id":null,"html_url":"c","user":{"login":"dave"},"created_at":"2026-01-02T12:00:00Z"}]`,
	}
	var calls []string
	provider := &ghCLIProvider{run: func(_ context.Context, args ...string) ([]byte, []byte, error) {
		joined := strings.Join(args, " ")
		calls = append(calls, joined)
		for path, body := range responses {
			if strings.Contains(joined, "repos/acme/widget/"+path+"?") {
				return []byte(body), nil, nil
			}
		}
		return []byte("[]"), nil, nil
	}}
	ctx := context.Background()

	comments, err := provider.ListIssueComments(ctx, "acme", "widget", 7)
	if err != nil || len(comments) != 1 || comments[0].Author.Login != "alice" || comments[0].URL == "" {
		t.Fatalf("comments = %+v err=%v", comments, err)
	}
	reviews, err := provider.ListReviews(ctx, "acme", "widget", 7)
	if err != nil || len(reviews) != 1 || reviews[0].State != "APPROVED" || reviews[0].Author.Login != "" {
		t.Fatalf("reviews = %+v err=%v", reviews, err)
	}
	inline, err := provider.ListReviewComments(ctx, "acme", "widget", 7)
	if err != nil || len(inline) != 1 {
		t.Fatalf("inline = %+v err=%v", inline, err)
	}
	outdated := inline[0]
	if outdated.Line != nil || outdated.OriginalLine == nil || *outdated.OriginalLine != 3 || outdated.Side != "LEFT" || outdated.ReviewID != 10 {
		t.Fatalf("outdated comment mapped wrong: %+v", outdated)
	}
	for _, call := range calls {
		if !strings.Contains(call, "--method GET") {
			t.Fatalf("conversation read is not GET: %s", call)
		}
	}
}

func TestCollectPullPagesStopsAtCap(t *testing.T) {
	fetches := 0
	out, err := collectPullPages(func(page int) ([]int, error) {
		fetches++
		batch := make([]int, pullConversationPerPage)
		return batch, nil
	})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if fetches != pullConversationMaxPages || len(out) != pullConversationMaxPages*pullConversationPerPage {
		t.Fatalf("fetches = %d items = %d, want %d pages capped", fetches, len(out), pullConversationMaxPages)
	}
}

func TestCollectPullPagesStopsOnShortPage(t *testing.T) {
	fetches := 0
	out, err := collectPullPages(func(page int) ([]int, error) {
		fetches++
		if page == 1 {
			return make([]int, pullConversationPerPage), nil
		}
		return []int{1, 2}, nil
	})
	if err != nil || fetches != 2 || len(out) != pullConversationPerPage+2 {
		t.Fatalf("fetches=%d items=%d err=%v", fetches, len(out), err)
	}
}
