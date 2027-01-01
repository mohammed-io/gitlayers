package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const pullTestDiff = `diff --git a/greeting.go b/greeting.go
index 1111111..2222222 100644
--- a/greeting.go
+++ b/greeting.go
@@ -1,2 +1,3 @@
 package demo
+const added = true
 func greet() {}
diff --git a/new.go b/new.go
new file mode 100644
index 0000000..3333333
--- /dev/null
+++ b/new.go
@@ -0,0 +1,2 @@
+package demo
+func added() {}
`

const pullExtraTestDiff = `diff --git a/extra.go b/extra.go
new file mode 100644
index 0000000..4444444
--- /dev/null
+++ b/extra.go
@@ -0,0 +1 @@
+package demo
`

type fakePullProvider struct {
	name       string
	pulls      []PullSummary
	pullsErr   error
	detail     PullDetail
	detailErr  error
	commits    []PullCommit
	commitsErr error
	diff       string
	diffErr    error
	stacks     []PullStack
	stacksErr  error
	stack      *PullStack
	stackErr   error
	calls      []string
	updateErr  error

	comments          []PullComment
	commentsErr       error
	reviews           []PullReview
	reviewsErr        error
	reviewComments    []PullReviewComment
	reviewCommentsErr error
}

func (f *fakePullProvider) ListIssueComments(_ context.Context, owner, repo string, number int) ([]PullComment, error) {
	f.record(fmt.Sprintf("issue-comments:%s/%s#%d", owner, repo, number))
	return f.comments, f.commentsErr
}

func (f *fakePullProvider) ListReviews(_ context.Context, owner, repo string, number int) ([]PullReview, error) {
	f.record(fmt.Sprintf("reviews:%s/%s#%d", owner, repo, number))
	return f.reviews, f.reviewsErr
}

func (f *fakePullProvider) ListReviewComments(_ context.Context, owner, repo string, number int) ([]PullReviewComment, error) {
	f.record(fmt.Sprintf("review-comments:%s/%s#%d", owner, repo, number))
	return f.reviewComments, f.reviewCommentsErr
}

func (f *fakePullProvider) record(call string) {
	f.calls = append(f.calls, call)
}

func (f *fakePullProvider) Name() string {
	if f.name == "" {
		return "test"
	}
	return f.name
}

func (f *fakePullProvider) ListPullRequests(_ context.Context, owner, repo string, opts PullListOptions) ([]PullSummary, error) {
	f.record(fmt.Sprintf("list:%s/%s:%s:%d:%d", owner, repo, opts.State, opts.Page, opts.PerPage))
	if f.pullsErr != nil {
		return nil, f.pullsErr
	}
	return f.pulls, nil
}

func (f *fakePullProvider) GetPullRequest(_ context.Context, owner, repo string, number int) (PullDetail, error) {
	f.record(fmt.Sprintf("get:%s/%s#%d", owner, repo, number))
	if f.detailErr != nil {
		return PullDetail{}, f.detailErr
	}
	return f.detail, nil
}

func (f *fakePullProvider) ListPullCommits(_ context.Context, owner, repo string, number int) ([]PullCommit, error) {
	f.record(fmt.Sprintf("commits:%s/%s#%d", owner, repo, number))
	if f.commitsErr != nil {
		return nil, f.commitsErr
	}
	return f.commits, nil
}

func (f *fakePullProvider) GetPullDiff(_ context.Context, owner, repo string, number int) (string, error) {
	f.record(fmt.Sprintf("diff:%s/%s#%d", owner, repo, number))
	if f.diffErr != nil {
		return "", f.diffErr
	}
	return f.diff, nil
}

func (f *fakePullProvider) ListStacks(_ context.Context, owner, repo string, opts PullListOptions) ([]PullStack, error) {
	f.record(fmt.Sprintf("stacks:%s/%s:%d:%d", owner, repo, opts.Page, opts.PerPage))
	if f.stacksErr != nil {
		return nil, f.stacksErr
	}
	return f.stacks, nil
}

func (f *fakePullProvider) GetStack(_ context.Context, owner, repo string, stackNumber int) (PullStack, error) {
	f.record(fmt.Sprintf("stack:%s/%s#%d", owner, repo, stackNumber))
	if f.stackErr != nil {
		return PullStack{}, f.stackErr
	}
	if f.stack == nil {
		return PullStack{}, newPullClientError(http.StatusNotFound, "not_found", "stack not found")
	}
	return *f.stack, nil
}

// UpdatePullDescription mirrors GitHub: a successful write replaces the stored
// body so later reads observe it.
func (f *fakePullProvider) UpdatePullDescription(_ context.Context, owner, repo string, number int, body string) (string, error) {
	f.record(fmt.Sprintf("update:%s/%s#%d", owner, repo, number))
	if f.updateErr != nil {
		return "", f.updateErr
	}
	f.detail.Description = body
	return body, nil
}

func pullRequest(t *testing.T, app *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader = http.NoBody
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(payload)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)
	return rec
}

func decodePullResponse[T any](t *testing.T, rec *httptest.ResponseRecorder, want int) T {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("expected status %d, got %d: %s", want, rec.Code, rec.Body.String())
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v (%s)", err, rec.Body.String())
	}
	return out
}

func pullErrorResponse(t *testing.T, rec *httptest.ResponseRecorder) (int, string) {
	t.Helper()
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error response: %v (%s)", err, rec.Body.String())
	}
	return rec.Code, body.Code
}

func TestParsePullTarget(t *testing.T) {
	accepted := []struct {
		in     string
		kind   string
		number int
		url    string
	}{
		{"https://github.com/acme/widget/pulls", "pulls", 0, "https://github.com/acme/widget/pulls"},
		{"github.com/acme/widget/stacks/", "stacks", 0, "https://github.com/acme/widget/stacks"},
		{"http://github.com/acme/widget/pull/42", "pull", 42, "https://github.com/acme/widget/pull/42"},
		{"https://github.com/acme/widget/pull/42/files", "pull", 42, "https://github.com/acme/widget/pull/42"},
		{"https://github.com/acme/.github/pulls", "pulls", 0, "https://github.com/acme/.github/pulls"},
	}
	for _, tc := range accepted {
		target, err := parsePullTarget(tc.in)
		if err != nil {
			t.Fatalf("parsePullTarget(%q) error: %v", tc.in, err)
		}
		wantRepo := strings.Split(strings.TrimPrefix(tc.url, "https://github.com/"), "/")[1]
		if target.Kind != tc.kind || target.Number != tc.number || target.URL != tc.url || target.Host != "github.com" || target.Owner != "acme" || target.Repo != wantRepo {
			t.Fatalf("parsePullTarget(%q) = %+v", tc.in, target)
		}
	}

	rejected := []struct {
		in   string
		code string
	}{
		{"", "invalid_url"},
		{"https://gitlab.com/acme/widget/pull/1", "unsupported_host"},
		{"https://github.com/acme/widget/pull/0", "invalid_url"},
		{"https://github.com/acme/widget/pull/abc", "invalid_url"},
		{"https://github.com/acme/widget/pulls/1", "invalid_url"},
		{"https://github.com/acme/widget/../pulls", "invalid_url"},
		{"https://github.com/acme/widget", "invalid_url"},
		{"https://github.com/acme/widget.git/pulls", "invalid_url"},
		{"https://user@github.com/acme/widget/pull/1", "invalid_url"},
		{"ftp://github.com/acme/widget/pull/1", "invalid_url"},
	}
	for _, tc := range rejected {
		_, err := parsePullTarget(tc.in)
		if err == nil {
			t.Fatalf("expected parse error for %q", tc.in)
		}
		var pe *PullProviderError
		if !errors.As(err, &pe) || pe.Status != http.StatusBadRequest || pe.Code != tc.code {
			t.Fatalf("parsePullTarget(%q) error = %#v", tc.in, err)
		}
	}
}

func TestInferPullChainsSeparatesOfficialAndAmbiguous(t *testing.T) {
	pulls := []PullSummary{
		{Number: 1, HeadRef: "a", BaseRef: "main"},
		{Number: 2, HeadRef: "b", BaseRef: "a"},
		{Number: 3, HeadRef: "c", BaseRef: "b"},
		{Number: 4, HeadRef: "stack-x", BaseRef: "main", Stack: &StackMembership{Status: pullMembershipStack}},
		{Number: 5, HeadRef: "stack-y", BaseRef: "stack-x"},
		{Number: 10, HeadRef: "br1", BaseRef: "main"},
		{Number: 11, HeadRef: "br2", BaseRef: "br1"},
		{Number: 12, HeadRef: "br3", BaseRef: "br1"},
		{Number: 20, HeadRef: "cf", BaseRef: "main", CrossFork: true},
		{Number: 30, HeadRef: "dup", BaseRef: "main"},
		{Number: 31, HeadRef: "dup", BaseRef: "main"},
		{Number: 32, HeadRef: "dup2", BaseRef: "dup"},
		{Number: 40, HeadRef: "d", BaseRef: "main"},
		{Number: 41, HeadRef: "e", BaseRef: "d"},
		{Number: 50, HeadRef: "f", BaseRef: "main"},
		{Number: 51, HeadRef: "g", BaseRef: "f"},
	}
	official := map[int]bool{4: true, 50: true}
	chains := inferPullChains(pulls, official)
	if len(chains) != 2 {
		t.Fatalf("expected 2 inferred chains, got %+v", chains)
	}
	gotNumbers := func(c InferredChain) []int {
		out := make([]int, 0, len(c.PullRequests))
		for _, e := range c.PullRequests {
			out = append(out, e.Number)
		}
		return out
	}
	if fmt.Sprint(gotNumbers(chains[0])) != "[1 2 3]" || chains[0].BaseRef != "main" {
		t.Fatalf("first chain = %+v", chains[0])
	}
	if fmt.Sprint(gotNumbers(chains[1])) != "[40 41]" || chains[1].BaseRef != "main" {
		t.Fatalf("second chain = %+v", chains[1])
	}
	for _, chain := range chains {
		if chain.Kind != "inferred_chain" || chain.Source != "inferred" || chain.Confirmed || chain.Reason == "" {
			t.Fatalf("inferred chain must be explicitly labelled: %+v", chain)
		}
		for i, e := range chain.PullRequests {
			if e.Position != i+1 {
				t.Fatalf("positions must be 1-based bottom-to-top: %+v", chain.PullRequests)
			}
		}
	}
}

func TestStackSupportFromError(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status string
		http   int
	}{
		{"ok", nil, pullStackStatusSupported, 0},
		{"not-found", newPullClientError(http.StatusNotFound, "not_found", "not found"), pullStackStatusUnsupported, 404},
		{"validation", newPullClientError(http.StatusUnprocessableEntity, "validation", "not enabled"), pullStackStatusUnsupported, 422},
		{"forbidden-feature", newPullClientError(http.StatusForbidden, "forbidden", "Stacked pull requests are not enabled for this repository"), pullStackStatusUnsupported, 403},
		{"forbidden-generic", newPullClientError(http.StatusForbidden, "forbidden", "Forbidden"), pullStackStatusUnavailable, 403},
		{"upstream", newPullClientError(http.StatusBadGateway, "unavailable", "timed out"), pullStackStatusUnavailable, 502},
	}
	for _, tc := range cases {
		got := stackSupportFromError(tc.err)
		if got.Status != tc.status || got.HTTPStatus != tc.http {
			t.Fatalf("%s: got %+v, want status=%s http=%d", tc.name, got, tc.status, tc.http)
		}
		if tc.err != nil && got.Reason == "" {
			t.Fatalf("%s: expected honest reason", tc.name)
		}
	}
}

func TestResolvePullRepoDistinguishesStacksAndInferredChains(t *testing.T) {
	fake := &fakePullProvider{
		pulls: []PullSummary{
			{Number: 1, Title: "one", BaseRef: "main", HeadRef: "a"},
			{Number: 2, Title: "two", BaseRef: "a", HeadRef: "b"},
			{Number: 3, Title: "three", BaseRef: "b", HeadRef: "c"},
			{Number: 4, Title: "stack bottom", BaseRef: "main", HeadRef: "s1", Stack: &StackMembership{Status: pullMembershipStack}},
			{Number: 5, Title: "stack top", BaseRef: "s1", HeadRef: "s2"},
		},
		stacks: []PullStack{{
			Kind: "github_stack", Source: "github", ID: 9, Number: 3, URL: "https://github.com/acme/widget/stack/3",
			BaseRef: "main", Open: true,
			PullRequests: []PullStackEntry{
				{Position: 1, Number: 4, Title: "stack bottom"},
				{Position: 2, Number: 5},
			},
		}},
	}
	app, _ := newPullProviderTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{
		"url": "https://github.com/acme/widget/stacks", "page": 2, "perPage": 25,
	})
	result := decodePullResponse[PullResolveResult](t, rec, http.StatusOK)
	if result.Kind != "stacks" || result.Target.Kind != "stacks" || result.Provider != "test" {
		t.Fatalf("unexpected result envelope: %+v", result)
	}
	if result.StackSupport.Status != pullStackStatusSupported {
		t.Fatalf("expected supported stack API, got %+v", result.StackSupport)
	}
	if len(result.Stacks) != 1 || result.Stacks[0].Kind != "github_stack" || result.Stacks[0].Source != "github" || result.Stacks[0].Number != 3 {
		t.Fatalf("actual stacks = %+v", result.Stacks)
	}
	if result.Stacks[0].PullRequests[1].Title != "stack top" {
		t.Fatalf("minimal stack entries were not enriched from listed PRs: %+v", result.Stacks[0].PullRequests)
	}
	if len(result.InferredChains) != 1 {
		t.Fatalf("expected official stack members excluded from inference, got %+v", result.InferredChains)
	}
	chain := result.InferredChains[0]
	if chain.Kind != "inferred_chain" || chain.Source != "inferred" || chain.Confirmed || chain.Reason == "" {
		t.Fatalf("inferred chain labels = %+v", chain)
	}
	if len(chain.PullRequests) != 3 || chain.PullRequests[0].Number != 1 || chain.PullRequests[2].Number != 3 {
		t.Fatalf("inferred chain entries = %+v", chain.PullRequests)
	}
	if result.Pagination == nil || result.Pagination.Page != 2 || result.Pagination.PerPage != 25 {
		t.Fatalf("pagination = %+v", result.Pagination)
	}
	if len(result.PullRequests) != 5 {
		t.Fatalf("expected listed PRs, got %d", len(result.PullRequests))
	}

	// Unsupported stacks API: still honest, still 200, inferred chains labelled.
	fake.calls = nil
	fake.stacksErr = newPullClientError(http.StatusNotFound, "not_found", "GitHub stacks API not found")
	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{
		"url": "github.com/acme/widget/pulls",
	})
	result = decodePullResponse[PullResolveResult](t, rec, http.StatusOK)
	if result.Kind != "pulls" {
		t.Fatalf("kind = %q", result.Kind)
	}
	if result.StackSupport.Status != pullStackStatusUnsupported || result.StackSupport.HTTPStatus != http.StatusNotFound {
		t.Fatalf("stack support = %+v", result.StackSupport)
	}
	if len(result.Stacks) != 0 {
		t.Fatalf("unsupported stack API must not fabricate stacks: %+v", result.Stacks)
	}
	if len(result.Notices) == 0 || !strings.Contains(strings.Join(result.Notices, " "), "unavailable") {
		t.Fatalf("expected honest notice, got %+v", result.Notices)
	}
	// #1-#3 remain inferred; stack members #4/#5 still known from PR payload.
	for _, c := range result.InferredChains {
		if c.Kind != "inferred_chain" || c.Source != "inferred" || c.Confirmed {
			t.Fatalf("all chains must be labelled inferred: %+v", c)
		}
	}

	// Fetch errors map to HTTP errors, never patched over.
	fake.pullsErr = newPullClientError(http.StatusUnauthorized, "unauthorized", "gh authentication required")
	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{"url": "github.com/acme/widget/pulls"})
	status, code := pullErrorResponse(t, rec)
	if status != http.StatusUnauthorized || code != "unauthorized" {
		t.Fatalf("error mapping = %d %s", status, code)
	}
}

func TestResolvePullDetailMetadataCommitsAndMembership(t *testing.T) {
	fake := &fakePullProvider{
		detail: PullDetail{
			Number:       42,
			Title:        "Add passkeys",
			Description:  "Adds passkey verification.\n\n- [x] tested",
			State:        "open",
			URL:          "https://github.com/acme/widget/pull/42",
			Author:       PullUser{Login: "octo"},
			Base:         PullRef{Ref: "main", SHA: "base-sha", Repo: "acme/widget"},
			Head:         PullRef{Ref: "passkeys", SHA: "head-sha", Repo: "acme/widget"},
			CommitsCount: 2,
			StackMembership: &StackMembership{
				Status: pullMembershipStack, StackID: 3, StackNumber: 2, Position: 2, Size: 2, BaseRef: "main",
			},
		},
		commits: []PullCommit{
			{SHA: "c1", Message: "first commit", AuthorName: "Octo"},
			{SHA: "c2", Message: "second commit", AuthorName: "Octo"},
		},
		stack: &PullStack{
			Kind: "github_stack", Source: "github", ID: 3, Number: 2, BaseRef: "main", Open: true,
			PullRequests: []PullStackEntry{
				{Position: 1, Number: 41, Title: "base PR"},
				{Position: 2, Number: 42, Title: "Add passkeys"},
			},
		},
	}
	app, _ := newPullProviderTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{
		"url": "https://github.com/acme/widget/pull/42",
	})
	result := decodePullResponse[PullResolveResult](t, rec, http.StatusOK)
	if result.Kind != "pull" || result.Pull == nil {
		t.Fatalf("expected pull detail result, got %+v", result)
	}
	if result.Pull.Description != "Adds passkey verification.\n\n- [x] tested" {
		t.Fatalf("description = %q", result.Pull.Description)
	}
	if len(result.Pull.Commits) != 2 || result.Pull.Commits[1].Message != "second commit" {
		t.Fatalf("commits = %+v", result.Pull.Commits)
	}
	if result.Stack == nil || result.Stack.Number != 2 || len(result.Stack.PullRequests) != 2 {
		t.Fatalf("actual stack = %+v", result.Stack)
	}
	if result.StackMembership == nil || result.StackMembership.Status != pullMembershipStack || result.StackMembership.Position != 2 {
		t.Fatalf("stack membership = %+v", result.StackMembership)
	}
	if result.InferredChain != nil {
		t.Fatalf("an actual stack member must not get an inferred chain: %+v", result.InferredChain)
	}

	// Not in a stack: infer an unconfirmed chain from branch refs.
	fake.detail.StackMembership = &StackMembership{Status: pullMembershipNotInStack}
	fake.detail.Base = PullRef{Ref: "feat-a", SHA: "base-sha", Repo: "acme/widget"}
	fake.detail.Head = PullRef{Ref: "feat-b", SHA: "head-sha", Repo: "acme/widget"}
	fake.pulls = []PullSummary{{Number: 41, Title: "feat a", BaseRef: "main", HeadRef: "feat-a"}}
	fake.calls = nil
	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{
		"url": "https://github.com/acme/widget/pull/42",
	})
	result = decodePullResponse[PullResolveResult](t, rec, http.StatusOK)
	if result.Stack != nil {
		t.Fatalf("not_in_stack PR must not get an actual stack: %+v", result.Stack)
	}
	if result.InferredChain == nil || result.InferredChain.Kind != "inferred_chain" || result.InferredChain.Source != "inferred" || result.InferredChain.Confirmed {
		t.Fatalf("expected unconfirmed inferred chain, got %+v", result.InferredChain)
	}
	if len(result.InferredChain.PullRequests) != 2 || result.InferredChain.PullRequests[0].Number != 41 || result.InferredChain.PullRequests[1].Number != 42 {
		t.Fatalf("inferred entries = %+v", result.InferredChain.PullRequests)
	}

	// Missing stack metadata is reported as unsupported, never guessed.
	fake.detail.StackMembership = &StackMembership{Status: pullMembershipUnsupported, Reason: "stack field absent"}
	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{
		"url": "https://github.com/acme/widget/pull/42",
	})
	result = decodePullResponse[PullResolveResult](t, rec, http.StatusOK)
	if result.StackMembership.Status != pullMembershipUnsupported || result.StackSupport.Status != pullStackStatusUnsupported {
		t.Fatalf("unsupported membership/support = %+v / %+v", result.StackMembership, result.StackSupport)
	}

	// A stack detail lookup failure keeps confirmed membership but reports it.
	fake.detail.StackMembership = &StackMembership{Status: pullMembershipStack, StackNumber: 2}
	fake.stackErr = newPullClientError(http.StatusNotFound, "not_found", "stack missing")
	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{
		"url": "https://github.com/acme/widget/pull/42",
	})
	result = decodePullResponse[PullResolveResult](t, rec, http.StatusOK)
	if result.Stack != nil || result.StackMembership.Status != pullMembershipStack || result.StackSupport.Status != pullStackStatusUnsupported {
		t.Fatalf("failed stack detail handling = stack %+v membership %+v support %+v", result.Stack, result.StackMembership, result.StackSupport)
	}
	if len(result.Notices) == 0 {
		t.Fatal("expected notice for failed stack detail")
	}
}

func newPullProviderTestServer(t *testing.T, fake *fakePullProvider) (*Server, string) {
	t.Helper()
	repo := makeRepo(t)
	app := newTestServer(t, repo, WithPullProvider(fake), WithPullWorkspaceRoot(t.TempDir()))
	app.registerPullRoutes()
	return app, repo
}

func TestOpenPullIntegrationWithExistingViewsAndHunks(t *testing.T) {
	repo := makeRepo(t)
	originalContent, err := os.ReadFile(filepath.Join(repo, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakePullProvider{
		name: "gh",
		detail: PullDetail{
			Number:       7,
			Title:        "Add greeting",
			Description:  "Adds a greeting helper and a new file.",
			State:        "open",
			URL:          "https://github.com/acme/widget/pull/7",
			Author:       PullUser{Login: "octo"},
			Base:         PullRef{Ref: "main", SHA: "base-sha", Repo: "acme/widget"},
			Head:         PullRef{Ref: "greeting", SHA: "head-sha", Repo: "acme/widget"},
			CommitsCount: 1,
			StackMembership: &StackMembership{
				Status: pullMembershipStack, StackID: 3, StackNumber: 2, Position: 1, Size: 2, BaseRef: "main",
			},
		},
		commits: []PullCommit{{SHA: "commit-1", Message: "Add greeting", AuthorName: "Octo"}},
		diff:    pullTestDiff,
		stack: &PullStack{
			Kind: "github_stack", Source: "github", ID: 3, Number: 2, URL: "https://github.com/acme/widget/stack/2",
			BaseRef: "main", Open: true,
			PullRequests: []PullStackEntry{
				{Position: 1, Number: 7, Title: "Add greeting"},
				{Position: 2, Number: 8, Title: "On top"},
			},
		},
	}
	workspaceRoot := t.TempDir()
	app := newTestServer(t, repo, WithPullProvider(fake), WithPullWorkspaceRoot(workspaceRoot))
	app.registerPullRoutes()
	localProjectID := mustProjectID(t, repo)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/open", map[string]any{
		"url": "https://github.com/acme/widget/pull/7",
	})
	opened := decodePullResponse[PullOpenResult](t, rec, http.StatusOK)
	if opened.Project.ID == "" || !opened.Project.Pinned {
		t.Fatalf("expected pinned project, got %+v", opened.Project)
	}
	wantWorkspace := filepath.Join(workspaceRoot, "github.com", "acme", "widget-pr-7")
	if opened.Project.RepoPath != wantWorkspace {
		t.Fatalf("workspace path = %q, want %q", opened.Project.RepoPath, wantWorkspace)
	}
	if opened.Project.Repo != "widget-pr-7" {
		t.Fatalf("project repo label = %q", opened.Project.Repo)
	}
	if opened.Session.ID == "" || opened.Session.Title != "PR #7: Add greeting" {
		t.Fatalf("session = %+v", opened.Session)
	}
	if opened.Session.Meta["pullUrl"] != "https://github.com/acme/widget/pull/7" || opened.Session.Meta["pullNumber"] != "7" || opened.Session.Meta["pullHeadSha"] != "head-sha" {
		t.Fatalf("session meta = %+v", opened.Session.Meta)
	}
	if !opened.Local.Isolated || opened.Local.Synthetic || opened.Local.ReusedCheckout || opened.Local.ReusedSession {
		t.Fatalf("local flags = %+v", opened.Local)
	}
	if opened.Local.Branch != "pull-7" || opened.Local.RemoteDiffHash != sha256String(pullTestDiff) {
		t.Fatalf("local identity = %+v", opened.Local)
	}
	if opened.Provider != "gh" || opened.Stack == nil || opened.Stack.Number != 2 || opened.StackSupport.Status != pullStackStatusSupported {
		t.Fatalf("provider/stack = %q / %+v / %+v", opened.Provider, opened.Stack, opened.StackSupport)
	}
	if opened.Pull.Description == "" || len(opened.Pull.Commits) != 1 {
		t.Fatalf("opened pull metadata = %+v", opened.Pull)
	}
	if len(opened.Warnings) < 2 || !strings.Contains(strings.Join(opened.Warnings, " "), "read-only snapshot") {
		t.Fatalf("warnings = %+v", opened.Warnings)
	}
	// The snapshot stores GitHub's diff verbatim and never creates git state.
	storedDiff, err := os.ReadFile(pullDiffPath(opened.Project.RepoPath))
	if err != nil || string(storedDiff) != pullTestDiff {
		t.Fatalf("stored snapshot diff differs from remote diff: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(opened.Project.RepoPath, ".git")); !os.IsNotExist(err) {
		t.Fatalf("pull snapshot must not contain .git: %v", err)
	}
	if !app.isPullProject(opened.Project.ID) || app.isPullProject(localProjectID) {
		t.Fatalf("isPullProject mismatch: pull=%v local=%v", app.isPullProject(opened.Project.ID), app.isPullProject(localProjectID))
	}

	// User's real repository is untouched.
	afterContent, err := os.ReadFile(filepath.Join(repo, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(afterContent) != string(originalContent) {
		t.Fatalf("original repo file changed during pull open")
	}
	if _, err := os.Stat(filepath.Join(repo, "greeting.go")); !os.IsNotExist(err) {
		t.Fatalf("pull files leaked into the user repo: %v", err)
	}

	// Existing change-stack views work on the isolated PR project.
	prefix := "/api/projects/" + opened.Project.ID
	overview := decodeCanvas[map[string]any](t, pullRequest(t, app, http.MethodGet, prefix+"/change-stack/overview", nil), http.StatusOK)
	layers, _ := overview["layers"].([]any)
	if len(layers) != 1 {
		t.Fatalf("expected fallback layer for PR project, got %+v", overview["layers"])
	}
	layer, _ := layers[0].(map[string]any)
	if layer["title"] != "All changes" {
		t.Fatalf("layer title = %v", layer["title"])
	}
	files, _ := layer["files"].([]any)
	if len(files) != 2 {
		t.Fatalf("expected 2 PR files in overview, got %+v", files)
	}
	layerPayload := decodeCanvas[map[string]any](t, pullRequest(t, app, http.MethodGet, prefix+"/change-stack/layers/1", nil), http.StatusOK)
	layerObj, _ := layerPayload["layer"].(map[string]any)
	layerFiles, _ := layerObj["files"].([]any)
	diffText := ""
	for _, raw := range layerFiles {
		file, _ := raw.(map[string]any)
		if d, _ := file["diff"].(string); d != "" {
			diffText += d
		}
	}
	if !strings.Contains(diffText, "+const added = true") || !strings.Contains(diffText, "+func added() {}") {
		t.Fatalf("layer diff missing PR changes: %q", diffText)
	}
	stackFiles := decodeCanvas[map[string][]map[string]any](t, pullRequest(t, app, http.MethodGet, prefix+"/change-stack/files", nil), http.StatusOK)
	if len(stackFiles["files"]) != 2 {
		t.Fatalf("change-stack files = %+v", stackFiles)
	}

	// Hunk catalog + human decision work through existing review-canvas routes.
	hunks := decodeCanvas[HunkCatalog](t, pullRequest(t, app, http.MethodGet, prefix+"/sessions/"+opened.Session.ID+"/hunks", nil), http.StatusOK)
	if len(hunks.Hunks) != 2 || hunks.Progress.TotalHunks != 2 {
		t.Fatalf("hunk catalog = %+v", hunks)
	}
	var greetingHunk Hunk
	for _, h := range hunks.Hunks {
		if h.FilePath == "greeting.go" {
			greetingHunk = h
		}
	}
	if greetingHunk.ID == "" {
		t.Fatalf("missing greeting hunk in %+v", hunks.Hunks)
	}
	decisionRec := canvasDo(t, app, http.MethodPut, prefix+"/sessions/"+opened.Session.ID+"/hunks/"+greetingHunk.ID+"/decision", map[string]any{"decision": "approve"})
	decided := decodeCanvas[struct {
		Status   string         `json:"status"`
		Progress ReviewProgress `json:"progress"`
	}](t, decisionRec, http.StatusOK)
	if decided.Progress.Decided != 1 || decided.Progress.Approved != 1 {
		t.Fatalf("progress after approval = %+v", decided.Progress)
	}

	// A pull request's ID is the path it has in the browser.
	if !regexp.MustCompile(`^gh/[^/]+/[^/]+/pulls/[0-9]+$`).MatchString(opened.Project.ID) {
		t.Fatalf("pull project id = %q, want gh/owner/repo/pulls/N", opened.Project.ID)
	}

	// Stored manifest endpoint reads local state only (no provider calls).
	fake.calls = nil
	manifest := decodeCanvas[map[string]any](t, pullRequest(t, app, http.MethodGet, "/api/pulls/project/"+opened.Project.ID, nil), http.StatusOK)
	if len(fake.calls) != 0 {
		t.Fatalf("project manifest endpoint made provider calls: %+v", fake.calls)
	}
	if manifest["projectId"] != opened.Project.ID {
		t.Fatalf("manifest projectId = %v", manifest["projectId"])
	}
	pullMap, _ := manifest["pull"].(map[string]any)
	if pullMap["description"] != "Adds a greeting helper and a new file." {
		t.Fatalf("manifest description = %v", pullMap["description"])
	}
	if commits, _ := pullMap["commits"].([]any); len(commits) != 1 {
		t.Fatalf("manifest commits = %v", pullMap["commits"])
	}
	if membership, _ := manifest["stackMembership"].(map[string]any); membership["status"] != pullMembershipStack {
		t.Fatalf("manifest membership = %v", manifest["stackMembership"])
	}
	// Non-pull project is 404 on the manifest endpoint.
	notPull := pullRequest(t, app, http.MethodGet, "/api/pulls/project/"+localProjectID, nil)
	if status, code := pullErrorResponse(t, notPull); status != http.StatusNotFound || code != "not_pull_project" {
		t.Fatalf("local project manifest = %d %s", status, code)
	}

	// Opening again reuses checkout + session and preserves decisions.
	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/open", map[string]any{
		"url": "https://github.com/acme/widget/pull/7",
	})
	reopened := decodePullResponse[PullOpenResult](t, rec, http.StatusOK)
	if reopened.Project.ID != opened.Project.ID || reopened.Session.ID != opened.Session.ID {
		t.Fatalf("expected reused project/session, got %s/%s", reopened.Project.ID, reopened.Session.ID)
	}
	if !reopened.Local.ReusedCheckout || !reopened.Local.ReusedSession {
		t.Fatalf("reuse flags = %+v", reopened.Local)
	}
	hunks = decodeCanvas[HunkCatalog](t, pullRequest(t, app, http.MethodGet, prefix+"/sessions/"+opened.Session.ID+"/hunks", nil), http.StatusOK)
	if hunks.Progress.Decided != 1 || hunks.Hunks[0].Decision == nil && hunks.Hunks[1].Decision == nil {
		t.Fatalf("decision not preserved on reopen: %+v", hunks.Progress)
	}

	// A tampered stored diff is never served: the chain-level read fails, and
	// reopening rebuilds the snapshot from GitHub's diff while keeping the
	// project and session.
	if err := os.WriteFile(pullDiffPath(opened.Project.RepoPath), []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := canvasDo(t, app, http.MethodGet, prefix+"/change-stack/overview", nil); rec.Code == http.StatusOK {
		t.Fatal("tampered snapshot must not be served")
	}
	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/open", map[string]any{
		"url": "https://github.com/acme/widget/pull/7",
	})
	repaired := decodePullResponse[PullOpenResult](t, rec, http.StatusOK)
	if repaired.Local.ReusedCheckout || repaired.Project.ID != opened.Project.ID || repaired.Session.ID != opened.Session.ID {
		t.Fatalf("tampered snapshot should rebuild and keep project/session: %+v", repaired.Local)
	}
	restored, err := os.ReadFile(pullDiffPath(opened.Project.RepoPath))
	if err != nil || string(restored) != pullTestDiff {
		t.Fatalf("snapshot was not rebuilt cleanly: %q err=%v", restored, err)
	}

	// A PR update rebuilds the isolated checkout, creates a new session, and
	// carries the untouched hunk decision forward.
	fake.diff = pullTestDiff + pullExtraTestDiff
	fake.detail.Title = "Add greeting v2"
	fake.detail.Head.SHA = "head-sha-2"
	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/open", map[string]any{
		"url": "https://github.com/acme/widget/pull/7",
	})
	updated := decodePullResponse[PullOpenResult](t, rec, http.StatusOK)
	if updated.Project.ID != opened.Project.ID {
		t.Fatalf("project id changed across PR update: %s -> %s", opened.Project.ID, updated.Project.ID)
	}
	if updated.Session.ID == opened.Session.ID {
		t.Fatal("expected new session for changed PR diff")
	}
	if updated.Local.ReusedCheckout || updated.Local.ReusedSession || updated.Session.Title != "PR #7: Add greeting v2" {
		t.Fatalf("updated local/session = %+v / %+v", updated.Local, updated.Session)
	}
	updatedHunks := decodeCanvas[HunkCatalog](t, pullRequest(t, app, http.MethodGet, prefix+"/sessions/"+updated.Session.ID+"/hunks", nil), http.StatusOK)
	if updatedHunks.Progress.TotalHunks != 3 {
		t.Fatalf("updated hunk total = %+v", updatedHunks.Progress)
	}
	if updatedHunks.Progress.Decided != 1 || updatedHunks.Progress.Approved != 1 {
		t.Fatalf("untouched hunk decision was not carried forward: %+v", updatedHunks.Progress)
	}
}

func TestOpenPullRejectsUnsupportedStates(t *testing.T) {
	fake := &fakePullProvider{
		detail: PullDetail{
			Number: 7, Title: "x", URL: "https://github.com/acme/widget/pull/7",
			Base: PullRef{Ref: "main"}, Head: PullRef{Ref: "feat"},
			StackMembership: &StackMembership{Status: pullMembershipNotInStack},
		},
		diff:   pullTestDiff,
		stacks: []PullStack{},
	}
	app, _ := newPullProviderTestServer(t, fake)

	// Wrong URL kind for open.
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/open", map[string]any{"url": "github.com/acme/widget/pulls"})
	if status, code := pullErrorResponse(t, rec); status != http.StatusBadRequest || code != "invalid_url" {
		t.Fatalf("wrong URL kind = %d %s", status, code)
	}
	// Empty diff is honestly rejected.
	fake.diff = ""
	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/open", map[string]any{"url": "https://github.com/acme/widget/pull/7"})
	if status, code := pullErrorResponse(t, rec); status != http.StatusUnprocessableEntity || code != "empty_diff" {
		t.Fatalf("empty diff = %d %s", status, code)
	}
	// Unsafe path in remote diff never escapes the workspace.
	fake.diff = "diff --git a/../escape.go b/../escape.go\nnew file mode 100644\n--- /dev/null\n+++ b/../escape.go\n@@ -0,0 +1 @@\n+x\n"
	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/open", map[string]any{"url": "https://github.com/acme/widget/pull/7"})
	if status, code := pullErrorResponse(t, rec); status != http.StatusUnprocessableEntity || code != "invalid_diff" {
		t.Fatalf("path traversal = %d %s", status, code)
	}
	// Provider errors surface with mapped status.
	fake.diff = pullTestDiff
	fake.detailErr = newPullClientError(http.StatusNotFound, "not_found", "pull request not found")
	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/open", map[string]any{"url": "https://github.com/acme/widget/pull/7"})
	if status, code := pullErrorResponse(t, rec); status != http.StatusNotFound || code != "not_found" {
		t.Fatalf("provider error = %d %s", status, code)
	}
}

func TestRegisterPullRoutesIdempotent(t *testing.T) {
	fake := &fakePullProvider{}
	app, _ := newPullProviderTestServer(t, fake)
	app.registerPullRoutes() // second call must not panic on duplicate patterns
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{})
	if status, code := pullErrorResponse(t, rec); status != http.StatusBadRequest || code != "invalid_url" {
		t.Fatalf("empty url = %d %s", status, code)
	}
}

func TestPullProviderTimeoutAndTokenConfig(t *testing.T) {
	t.Setenv("GH_TOKEN", "token-1")
	t.Setenv("GITHUB_TOKEN", "token-2")
	if got := pullTokenFromEnv(); got != "token-1" {
		t.Fatalf("token precedence = %q", got)
	}
	t.Setenv("GH_TOKEN", "")
	if got := pullTokenFromEnv(); got != "token-2" {
		t.Fatalf("fallback token = %q", got)
	}
	if pullDefaultHTTPTimeout != 30*time.Second {
		t.Fatalf("unexpected default timeout %v", pullDefaultHTTPTimeout)
	}
}
