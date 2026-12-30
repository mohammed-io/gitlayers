package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

type pullRoundTripFunc func(*http.Request) (*http.Response, error)

func (f pullRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func pullHTTPResponse(status int, body string, headers map[string]string) *http.Response {
	h := make(http.Header)
	for k, v := range headers {
		h.Set(k, v)
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func newPullAPIProviderForTest(transport pullRoundTripFunc) *gitHubAPIProvider {
	return &gitHubAPIProvider{
		baseURL:    "https://api.github.test",
		token:      "secret-token",
		client:     &http.Client{Transport: transport},
		apiVersion: pullAPIVersion,
	}
}

func TestGitHubAPIProviderRequestsAndMapping(t *testing.T) {
	prJSON := `{
		"number": 42,
		"node_id": "PR_42",
		"title": "Add passkeys",
		"body": "Adds passkey verification.",
		"state": "open",
		"draft": true,
		"html_url": "https://github.com/acme/widget/pull/42",
		"user": {"login": "octo", "avatar_url": "https://avatars.example/octo", "html_url": "https://github.com/octo"},
		"base": {"ref": "main", "sha": "base-sha", "repo": {"full_name": "acme/widget", "html_url": "https://github.com/acme/widget"}},
		"head": {"ref": "passkeys", "sha": "head-sha", "repo": {"full_name": "acme/widget", "html_url": "https://github.com/acme/widget"}},
		"additions": 10,
		"deletions": 2,
		"changed_files": 3,
		"commits": 2,
		"labels": [{"name": "auth", "color": "ededed"}],
		"stack": {"id": 7, "number": 3, "base": {"ref": "main", "sha": "base-sha"}, "size": 4, "position": 2}
	}`

	var requests []*http.Request
	transport := pullRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widget/pulls":
			return pullHTTPResponse(200, "["+prJSON+"]", nil), nil
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widget/pulls/42" && r.Header.Get("Accept") == pullDiffAccept:
			return pullHTTPResponse(200, pullTestDiff, nil), nil
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widget/pulls/42":
			return pullHTTPResponse(200, prJSON, nil), nil
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widget/pulls/42/commits":
			return pullHTTPResponse(200, `[{
				"sha": "c1",
				"html_url": "https://github.com/acme/widget/commit/c1",
				"commit": {"message": "Add passkeys", "author": {"name": "Octo", "email": "o@example.com", "date": "2026-01-02T03:04:05Z"}, "committer": {"name": "GitHub", "email": "noreply@github.com", "date": "2026-01-02T03:05:06Z"}},
				"author": {"login": "octo"}
			}]`, nil), nil
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widget/stacks":
			return pullHTTPResponse(200, `[{"id":7,"number":3,"url":"https://api.github.test/repos/acme/widget/stacks/3","base":{"ref":"main","sha":"base-sha"},"open":true,"pull_requests":[{"number":41,"state":"open","draft":false,"merged_at":null,"head":{"ref":"a","sha":"s1"}},{"number":42,"state":"open","draft":true,"merged_at":null,"head":{"ref":"b","sha":"s2"}}]}]`, nil), nil
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widget/stacks/3":
			return pullHTTPResponse(200, `{"id":7,"number":3,"base":{"ref":"main","sha":"base-sha"},"open":true,"pull_requests":[{"number":41,"title":"Bottom","state":"open","html_url":"https://github.com/acme/widget/pull/41","head":{"ref":"a","sha":"s1"},"user":{"login":"alice"}},{"number":42,"title":"Top","state":"open","draft":true,"html_url":"https://github.com/acme/widget/pull/42","head":{"ref":"b","sha":"s2"},"user":{"login":"octo"}}]}`, nil), nil
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
			return pullHTTPResponse(500, "{}", nil), nil
		}
	})
	provider := newPullAPIProviderForTest(transport)
	ctx := context.Background()

	pulls, err := provider.ListPullRequests(ctx, "acme", "widget", PullListOptions{})
	if err != nil {
		t.Fatalf("list pulls: %v", err)
	}
	if len(pulls) != 1 {
		t.Fatalf("pulls = %+v", pulls)
	}
	firstReq := requests[0]
	if firstReq.URL.RawQuery != "page=1&per_page=100&state=open" {
		t.Fatalf("list query = %q", firstReq.URL.RawQuery)
	}
	if firstReq.Header.Get("Accept") != pullJSONAccept || firstReq.Header.Get("Authorization") != "Bearer secret-token" ||
		firstReq.Header.Get("X-GitHub-Api-Version") != pullAPIVersion || firstReq.Header.Get("User-Agent") != "letsreview" {
		t.Fatalf("request headers = %+v", firstReq.Header)
	}
	summary := pulls[0]
	if summary.Number != 42 || summary.Title != "Add passkeys" || !summary.Draft || summary.Author != "octo" ||
		summary.BaseRef != "main" || summary.HeadRef != "passkeys" || summary.CrossFork || summary.Stack == nil || summary.Stack.Status != pullMembershipStack {
		t.Fatalf("summary = %+v", summary)
	}

	detail, err := provider.GetPullRequest(ctx, "acme", "widget", 42)
	if err != nil {
		t.Fatalf("get pull: %v", err)
	}
	if detail.Description != "Adds passkey verification." || detail.CommitsCount != 2 || detail.Additions != 10 || detail.ChangedFiles != 3 ||
		detail.Author.Login != "octo" || detail.Base.Repo != "acme/widget" || detail.StackMembership == nil ||
		detail.StackMembership.Status != pullMembershipStack || detail.StackMembership.StackNumber != 3 || detail.StackMembership.Position != 2 || detail.StackMembership.Size != 4 {
		t.Fatalf("detail = %+v", detail)
	}
	if len(detail.Labels) != 1 || detail.Labels[0].Name != "auth" {
		t.Fatalf("labels = %+v", detail.Labels)
	}

	commits, err := provider.ListPullCommits(ctx, "acme", "widget", 42)
	if err != nil {
		t.Fatalf("commits: %v", err)
	}
	if len(commits) != 1 || commits[0].SHA != "c1" || commits[0].Message != "Add passkeys" || commits[0].AuthorName != "Octo" || commits[0].AuthorLogin != "octo" || commits[0].AuthoredAt == nil || commits[0].CommittedAt == nil || commits[0].URL == "" {
		t.Fatalf("commits = %+v", commits)
	}

	diff, err := provider.GetPullDiff(ctx, "acme", "widget", 42)
	if err != nil || diff != pullTestDiff {
		t.Fatalf("diff = %q err=%v", diff, err)
	}
	diffReq := requests[len(requests)-1]
	if diffReq.Header.Get("Accept") != pullDiffAccept {
		t.Fatalf("diff accept header = %q", diffReq.Header.Get("Accept"))
	}

	stacks, err := provider.ListStacks(ctx, "acme", "widget", PullListOptions{Page: 2, PerPage: 10})
	if err != nil {
		t.Fatalf("stacks: %v", err)
	}
	if len(stacks) != 1 || stacks[0].Kind != "github_stack" || stacks[0].Source != "github" || stacks[0].Number != 3 ||
		stacks[0].URL != "https://github.com/acme/widget/stack/3" || len(stacks[0].PullRequests) != 2 ||
		stacks[0].PullRequests[1].Position != 2 || stacks[0].PullRequests[1].HeadRef != "b" {
		t.Fatalf("stacks = %+v", stacks)
	}
	stackReq := requests[len(requests)-1]
	if !strings.HasSuffix(stackReq.URL.Path, "/repos/acme/widget/stacks") || stackReq.URL.RawQuery != "page=2&per_page=10" {
		t.Fatalf("stacks request = %s", stackReq.URL.String())
	}

	stack, err := provider.GetStack(ctx, "acme", "widget", 3)
	if err != nil {
		t.Fatalf("get stack: %v", err)
	}
	if stack.Number != 3 || len(stack.PullRequests) != 2 || stack.PullRequests[0].Title != "Bottom" || stack.PullRequests[0].Author != "alice" || stack.PullRequests[1].Draft != true {
		t.Fatalf("stack detail = %+v", stack)
	}
}

func TestGitHubAPIProviderStackStatesAndErrors(t *testing.T) {
	t.Run("missing-stack-field-vs-null", func(t *testing.T) {
		bodies := map[string]string{
			"/repos/acme/widget/pulls/1": `{"number":1,"title":"no field","base":{"ref":"main"},"head":{"ref":"feat"}}`,
			"/repos/acme/widget/pulls/2": `{"number":2,"title":"null","base":{"ref":"main"},"head":{"ref":"feat","repo":{"full_name":"acme/widget"}},"stack":null}`,
			"/repos/acme/widget/pulls/3": `{"number":3,"title":"fork","base":{"ref":"main","repo":{"full_name":"acme/widget"}},"head":{"ref":"feat","repo":{"full_name":"fork/widget"}},"stack":null}`,
		}
		provider := newPullAPIProviderForTest(func(r *http.Request) (*http.Response, error) {
			return pullHTTPResponse(200, bodies[r.URL.Path], nil), nil
		})
		ctx := context.Background()
		d1, err := provider.GetPullRequest(ctx, "acme", "widget", 1)
		if err != nil || d1.StackMembership == nil || d1.StackMembership.Status != pullMembershipUnsupported {
			t.Fatalf("missing stack field detail = %+v err=%v", d1.StackMembership, err)
		}
		d2, err := provider.GetPullRequest(ctx, "acme", "widget", 2)
		if err != nil || d2.StackMembership == nil || d2.StackMembership.Status != pullMembershipNotInStack || d2.CrossFork {
			t.Fatalf("null stack detail = %+v err=%v", d2, err)
		}
		d3, err := provider.GetPullRequest(ctx, "acme", "widget", 3)
		if err != nil || d3.StackMembership == nil || d3.StackMembership.Status != pullMembershipNotInStack || !d3.CrossFork || !strings.Contains(d3.StackMembership.Reason, "Cross-fork") {
			t.Fatalf("cross-fork detail = %+v err=%v", d3, err)
		}
	})

	t.Run("token-required", func(t *testing.T) {
		called := false
		provider := &gitHubAPIProvider{
			baseURL: "https://api.github.test",
			client: &http.Client{Transport: pullRoundTripFunc(func(*http.Request) (*http.Response, error) {
				called = true
				return pullHTTPResponse(200, "[]", nil), nil
			})},
		}
		_, err := provider.ListPullRequests(context.Background(), "acme", "widget", PullListOptions{})
		var pe *PullProviderError
		if !errors.As(err, &pe) || pe.Status != http.StatusUnauthorized || pe.Code != "auth_missing" {
			t.Fatalf("missing token error = %#v", err)
		}
		if called {
			t.Fatal("missing token must not send a request")
		}
	})

	for _, tc := range []struct {
		name       string
		status     int
		body       string
		headers    map[string]string
		wantStatus int
		wantCode   string
	}{
		{"not-found", 404, `{"message":"Not Found"}`, nil, 404, "not_found"},
		{"unauthorized", 401, `{"message":"Bad credentials"}`, nil, 401, "unauthorized"},
		{"forbidden-rate-limit", 403, `{"message":"API rate limit exceeded"}`, map[string]string{"X-RateLimit-Remaining": "0"}, 403, "rate_limit"},
		{"too-many-requests", 429, `{"message":"slow down"}`, nil, 429, "rate_limit"},
		{"validation", 422, `{"message":"Validation Failed"}`, nil, 422, "validation"},
		{"server-error", 502, `bad gateway`, nil, 502, "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := newPullAPIProviderForTest(func(*http.Request) (*http.Response, error) {
				return pullHTTPResponse(tc.status, tc.body, tc.headers), nil
			})
			_, err := provider.ListPullRequests(context.Background(), "acme", "widget", PullListOptions{})
			var pe *PullProviderError
			if !errors.As(err, &pe) || pe.Status != tc.wantStatus || pe.Code != tc.wantCode || pe.Message == "" {
				t.Fatalf("error = %#v, want status=%d code=%s", err, tc.wantStatus, tc.wantCode)
			}
			if tc.status == 404 && !strings.Contains(pe.Message, "Not Found") {
				t.Fatalf("upstream message lost: %q", pe.Message)
			}
		})
	}

	t.Run("invalid-json", func(t *testing.T) {
		provider := newPullAPIProviderForTest(func(*http.Request) (*http.Response, error) {
			return pullHTTPResponse(200, "not json", nil), nil
		})
		_, err := provider.ListPullRequests(context.Background(), "acme", "widget", PullListOptions{})
		var pe *PullProviderError
		if !errors.As(err, &pe) || pe.Status != http.StatusBadGateway || pe.Code != "bad_upstream" {
			t.Fatalf("invalid json error = %#v", err)
		}
	})

	t.Run("response-too-large", func(t *testing.T) {
		provider := newPullAPIProviderForTest(func(*http.Request) (*http.Response, error) {
			return pullHTTPResponse(200, strings.Repeat("x", 32), nil), nil
		})
		_, err := provider.apiGet(context.Background(), "/repos/acme/widget/pulls", nil, pullJSONAccept, 16)
		var pe *PullProviderError
		if !errors.As(err, &pe) || pe.Status != http.StatusRequestEntityTooLarge || pe.Code != "too_large" {
			t.Fatalf("too-large error = %#v", err)
		}
	})
}

func TestGHCLIProviderUsesMockedRunnerOnly(t *testing.T) {
	var calls [][]string
	fakeRun := func(_ context.Context, args ...string) ([]byte, []byte, error) {
		calls = append(calls, append([]string{}, args...))
		accept := ""
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-H" && strings.HasPrefix(args[i+1], "Accept: ") {
				accept = strings.TrimPrefix(args[i+1], "Accept: ")
			}
		}
		if accept == pullDiffAccept {
			return []byte(pullTestDiff), nil, nil
		}
		switch {
		case strings.Contains(strings.Join(args, " "), "/pulls?") || strings.Contains(args[len(args)-1], "repos/acme/widget/pulls?"):
			return []byte(`[{"number":1,"title":"T","state":"open","base":{"ref":"main"},"head":{"ref":"feat"},"stack":null}]`), nil, nil
		case strings.HasSuffix(args[len(args)-1], "repos/acme/widget/pulls/1"):
			return []byte(`{"number":1,"title":"T","body":"desc","state":"open","base":{"ref":"main"},"head":{"ref":"feat"},"stack":null}`), nil, nil
		case strings.Contains(args[len(args)-1], "repos/acme/widget/pulls/1/commits"):
			return []byte(`[{"sha":"c1","commit":{"message":"m","author":{"name":"A"}}}]`), nil, nil
		case strings.HasSuffix(args[len(args)-1], "repos/acme/widget/stacks"):
			return []byte(`[]`), nil, nil
		default:
			t.Fatalf("unexpected gh args: %v", args)
			return nil, nil, errors.New("unexpected")
		}
	}
	provider := &ghCLIProvider{run: fakeRun}
	ctx := context.Background()

	pulls, err := provider.ListPullRequests(ctx, "acme", "widget", PullListOptions{})
	if err != nil || len(pulls) != 1 || pulls[0].Number != 1 {
		t.Fatalf("pulls = %+v err=%v", pulls, err)
	}
	joined := strings.Join(calls[0], "\x00")
	for _, want := range []string{
		"api\x00--hostname\x00github.com\x00--method\x00GET",
		"Accept: " + pullJSONAccept,
		"X-GitHub-Api-Version: " + pullAPIVersion,
		"repos/acme/widget/pulls?page=1&per_page=100&state=open",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("gh args missing %q: %#v", want, calls[0])
		}
	}
	if strings.Contains(joined, "/repos/") {
		t.Fatalf("gh endpoint should not have a leading slash: %#v", calls[0])
	}

	detail, err := provider.GetPullRequest(ctx, "acme", "widget", 1)
	if err != nil || detail.Description != "desc" {
		t.Fatalf("detail = %+v err=%v", detail, err)
	}
	commits, err := provider.ListPullCommits(ctx, "acme", "widget", 1)
	if err != nil || len(commits) != 1 || commits[0].SHA != "c1" {
		t.Fatalf("commits = %+v err=%v", commits, err)
	}
	diff, err := provider.GetPullDiff(ctx, "acme", "widget", 1)
	if err != nil || diff != pullTestDiff {
		t.Fatalf("diff = %q err=%v", diff, err)
	}
	last := calls[len(calls)-1]
	if !strings.Contains(strings.Join(last, "\x00"), "Accept: "+pullDiffAccept) {
		t.Fatalf("gh diff args missing diff accept: %#v", last)
	}
}

func TestGHCLIProviderErrorMapping(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name       string
		runErr     error
		stderr     string
		wantStatus int
		wantCode   string
	}{
		{"http-404", errors.New("exit status 1"), "gh: Not Found (HTTP 404)\n", 404, "not_found"},
		{"http-422", errors.New("exit status 1"), "gh: Validation Failed (HTTP 422)", 422, "validation"},
		{"auth", errors.New("exit status 1"), "To get started with GitHub CLI, please run:  gh auth login", 401, "unauthorized"},
		{"missing-gh", exec.ErrNotFound, "", 503, "gh_missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := &ghCLIProvider{run: func(context.Context, ...string) ([]byte, []byte, error) {
				return nil, []byte(tc.stderr), tc.runErr
			}}
			_, err := provider.ListPullRequests(ctx, "acme", "widget", PullListOptions{})
			var pe *PullProviderError
			if !errors.As(err, &pe) || pe.Status != tc.wantStatus || pe.Code != tc.wantCode {
				t.Fatalf("error = %#v, want status=%d code=%s", err, tc.wantStatus, tc.wantCode)
			}
		})
	}
}

func TestPullAPIProviderFromEnvConfiguration(t *testing.T) {
	t.Setenv("GITHUB_API_URL", "https://api.example.test/")
	t.Setenv("GH_TOKEN", "tok")
	t.Setenv("GITHUB_TOKEN", "other")
	provider := newGitHubAPIProviderFromEnv()
	if provider.Name() != "api" || provider.baseURL != "https://api.example.test" || provider.token != "tok" || provider.apiVersion != pullAPIVersion {
		t.Fatalf("api provider config = %+v", provider)
	}
	if provider.client == nil || provider.client.Timeout != pullDefaultHTTPTimeout {
		t.Fatalf("api provider client = %+v", provider.client)
	}
}

type pullErrReader struct{}

func (pullErrReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }
func (pullErrReader) Close() error             { return nil }

func TestGitHubAPIProviderFollowsRedirectsAndKeepsAuth(t *testing.T) {
	var finalAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/widget/pulls":
			http.Redirect(w, r, "/moved/pulls", http.StatusFound)
		case "/moved/pulls":
			finalAuth = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(`[{"number":1,"title":"T","state":"open","base":{"ref":"main"},"head":{"ref":"feat"},"stack":null}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	provider := &gitHubAPIProvider{
		baseURL:    srv.URL,
		token:      "secret-token",
		client:     srv.Client(),
		apiVersion: pullAPIVersion,
	}
	pulls, err := provider.ListPullRequests(context.Background(), "acme", "widget", PullListOptions{})
	if err != nil || len(pulls) != 1 || pulls[0].Number != 1 {
		t.Fatalf("redirected list = %+v err=%v", pulls, err)
	}
	if finalAuth != "Bearer secret-token" {
		t.Fatalf("redirected authorization = %q", finalAuth)
	}
}

func TestGitHubAPIProviderListsAllCommitPages(t *testing.T) {
	var pages []string
	commit := `{"sha":"c","commit":{"message":"m","author":{"name":"A"}}}`
	pageOne := "[" + strings.Repeat(commit+",", 99) + commit + "]"
	provider := newPullAPIProviderForTest(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/repos/acme/widget/pulls/1/commits" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		pages = append(pages, r.URL.Query().Get("page"))
		if r.URL.Query().Get("per_page") != "100" {
			t.Fatalf("per_page = %q", r.URL.Query().Get("per_page"))
		}
		if r.URL.Query().Get("page") == "1" {
			return pullHTTPResponse(200, pageOne, nil), nil
		}
		return pullHTTPResponse(200, `[{"sha":"last","commit":{"message":"m","author":{"name":"A"}}}]`, nil), nil
	})
	commits, err := provider.ListPullCommits(context.Background(), "acme", "widget", 1)
	if err != nil {
		t.Fatalf("commits: %v", err)
	}
	if len(commits) != 101 || commits[len(commits)-1].SHA != "last" {
		t.Fatalf("commits len=%d last=%+v", len(commits), commits[len(commits)-1])
	}
	if strings.Join(pages, ",") != "1,2" {
		t.Fatalf("pages = %v, want 1,2", pages)
	}
}

func TestGitHubAPIProviderTransportAndReadErrors(t *testing.T) {
	t.Run("transport", func(t *testing.T) {
		provider := newPullAPIProviderForTest(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial failed")
		})
		_, err := provider.ListPullRequests(context.Background(), "acme", "widget", PullListOptions{})
		var pe *PullProviderError
		if !errors.As(err, &pe) || pe.Status != http.StatusBadGateway || pe.Code != "unavailable" ||
			!strings.HasPrefix(pe.Message, "GitHub API request failed: ") || !strings.Contains(pe.Message, "dial failed") {
			t.Fatalf("transport error = %#v", err)
		}
	})
	t.Run("read", func(t *testing.T) {
		provider := newPullAPIProviderForTest(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: 200,
				Header:     make(http.Header),
				Body:       pullErrReader{},
			}, nil
		})
		_, err := provider.ListPullRequests(context.Background(), "acme", "widget", PullListOptions{})
		var pe *PullProviderError
		if !errors.As(err, &pe) || pe.Status != http.StatusBadGateway || pe.Code != "unavailable" ||
			!strings.HasPrefix(pe.Message, "read GitHub API response: ") || !strings.Contains(pe.Message, "read failed") {
			t.Fatalf("read error = %#v", err)
		}
	})
}

func TestGitHubAPIProviderRedactsTokensInErrors(t *testing.T) {
	t.Run("transport", func(t *testing.T) {
		provider := newPullAPIProviderForTest(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial failed with secret-token")
		})
		_, err := provider.ListPullRequests(context.Background(), "acme", "widget", PullListOptions{})
		if err == nil || strings.Contains(err.Error(), "secret-token") || !strings.Contains(err.Error(), "[redacted]") {
			t.Fatalf("transport error leaked token: %v", err)
		}
	})
	t.Run("upstream-message", func(t *testing.T) {
		provider := newPullAPIProviderForTest(func(*http.Request) (*http.Response, error) {
			return pullHTTPResponse(401, `{"message":"bad secret-token"}`, nil), nil
		})
		_, err := provider.ListPullRequests(context.Background(), "acme", "widget", PullListOptions{})
		if err == nil || strings.Contains(err.Error(), "secret-token") || !strings.Contains(err.Error(), "[redacted]") {
			t.Fatalf("upstream error leaked token: %v", err)
		}
	})
}
