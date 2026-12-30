package githubpr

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

func TestParseRemoteURL(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want Repo
		ok   bool
	}{
		{"https", "https://github.com/acme/widgets.git", Repo{Host: "github.com", Owner: "acme", Name: "widgets"}, true},
		{"https no git", "https://github.com/acme/widgets", Repo{Host: "github.com", Owner: "acme", Name: "widgets"}, true},
		{"scp", "git@github.com:acme/widgets.git", Repo{Host: "github.com", Owner: "acme", Name: "widgets"}, true},
		{"ssh url", "ssh://git@github.com/acme/widgets.git", Repo{Host: "github.com", Owner: "acme", Name: "widgets"}, true},
		{"ghe", "git@github.example.com:org/repo.git", Repo{Host: "github.example.com", Owner: "org", Name: "repo"}, true},
		{"empty", "", Repo{}, false},
		{"local path", "/tmp/repo", Repo{}, false},
		{"missing repo", "https://github.com/acme", Repo{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseRemoteURL(tc.raw)
			if tc.ok && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatalf("expected error, got %+v", got)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParsePullFieldAndRef(t *testing.T) {
	ref, err := ParsePullField(json.RawMessage(`"https://github.com/acme/widgets/pull/42/files?w=1#discussion"`))
	if err != nil || ref.Number != 42 || ref.Repo == nil || ref.Repo.FullName() != "acme/widgets" {
		t.Fatalf("url ref = %+v, err=%v", ref, err)
	}
	ref, err = ParsePullField(json.RawMessage(`123`))
	if err != nil || ref.Number != 123 || ref.Repo != nil {
		t.Fatalf("numeric ref = %+v, err=%v", ref, err)
	}
	ref, err = ParsePullField(json.RawMessage(`"7"`))
	if err != nil || ref.Number != 7 {
		t.Fatalf("string number ref = %+v, err=%v", ref, err)
	}
	for _, raw := range []string{`""`, `"abc"`, `0`, `-1`, `"https://github.com/acme/widgets/issues/3"`, `true`} {
		if _, err := ParsePullField(json.RawMessage(raw)); err == nil {
			t.Fatalf("expected error for %s", raw)
		}
	}
}

func TestComposeBodyAttributionAndMarker(t *testing.T) {
	body := ComposeBody("  Please add a test.  ", "deadbeef")
	if !strings.HasPrefix(body, "Please add a test.\n\n"+Attribution+"\n\n<!-- letsreview:delivery:deadbeef -->") {
		t.Fatalf("unexpected body:\n%s", body)
	}
	if strings.Count(body, Attribution) != 1 {
		t.Fatalf("attribution count = %d, want 1", strings.Count(body, Attribution))
	}
	already := ComposeBody("note\n\n"+Attribution, "abc")
	if strings.Count(already, Attribution) != 1 {
		t.Fatalf("attribution duplicated:\n%s", already)
	}
}

func TestDedupKeyChangesWithBodyAndAnchor(t *testing.T) {
	repo := Repo{Host: "github.com", Owner: "acme", Name: "widgets"}
	draft := DraftComment{Path: "main.go", Side: SideRight, Line: 4}
	key := DedupKey("s1", "c1", repo, 12, "abc", draft, "body")
	if key == "" {
		t.Fatal("empty dedup key")
	}
	if key != DedupKey("s1", "c1", repo, 12, "abc", draft, "body") {
		t.Fatal("dedup key not deterministic")
	}
	if key == DedupKey("s1", "c1", repo, 12, "abc", draft, "body2") {
		t.Fatal("body edit should change dedup key")
	}
	otherDraft := draft
	otherDraft.Line = 5
	if key == DedupKey("s1", "c1", repo, 12, "abc", otherDraft, "body") {
		t.Fatal("anchor change should change dedup key")
	}
}

func TestPlanCommentCoordinates(t *testing.T) {
	files := []ChangedFile{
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
		{
			Filename:         "new/name.go",
			PreviousFilename: "old/name.go",
			Status:           "renamed",
			Patch:            "@@ -1 +1,2 @@\n package p\n+func x() {}\n",
		},
		{Filename: "binary.png", Status: "added"},
	}
	cases := []struct {
		name       string
		in         CommentInput
		wantSide   string
		wantPath   string
		wantLine   int
		wantStart  int
		wantReason string
	}{
		{
			name:     "single new side",
			in:       CommentInput{CommentID: "c1", FilePath: "main.go", StartLine: 4, EndLine: 4},
			wantSide: SideRight, wantPath: "main.go", wantLine: 4,
		},
		{
			name:     "multiline new side",
			in:       CommentInput{CommentID: "c2", FilePath: "main.go", StartLine: 1, EndLine: 4},
			wantSide: SideRight, wantPath: "main.go", wantLine: 4, wantStart: 1,
		},
		{
			name:     "deletion multiline old side",
			in:       CommentInput{CommentID: "c3", FilePath: "deleted.go", StartLine: 1, EndLine: 2},
			wantSide: SideLeft, wantPath: "deleted.go", wantLine: 2, wantStart: 1,
		},
		{
			name:     "explicit side override",
			in:       CommentInput{CommentID: "c4", FilePath: "main.go", StartLine: 1, EndLine: 1, SideOverride: SideLeft},
			wantSide: SideLeft, wantPath: "main.go", wantLine: 1,
		},
		{
			name:     "renamed previous path maps to new filename",
			in:       CommentInput{CommentID: "c5", FilePath: "old/name.go", StartLine: 2, EndLine: 2},
			wantSide: SideRight, wantPath: "new/name.go", wantLine: 2,
		},
		{
			name:     "missing end collapses to start",
			in:       CommentInput{CommentID: "c6", FilePath: "main.go", StartLine: 4},
			wantSide: SideRight, wantPath: "main.go", wantLine: 4,
		},
		{
			name:       "file not in PR",
			in:         CommentInput{CommentID: "c7", FilePath: "other.go", StartLine: 1, EndLine: 1},
			wantReason: ReasonFileNotInPR,
		},
		{
			name:       "file has no patch",
			in:         CommentInput{CommentID: "c8", FilePath: "binary.png", StartLine: 1, EndLine: 1},
			wantReason: ReasonFilePatchUnavailable,
		},
		{
			name:       "line not in diff",
			in:         CommentInput{CommentID: "c9", FilePath: "main.go", StartLine: 99, EndLine: 99},
			wantReason: ReasonLineNotInDiff,
		},
		{
			name:       "invalid zero range",
			in:         CommentInput{CommentID: "c10", FilePath: "main.go"},
			wantReason: ReasonInvalidRange,
		},
		{
			name:       "override wrong side",
			in:         CommentInput{CommentID: "c11", FilePath: "deleted.go", StartLine: 1, EndLine: 1, SideOverride: SideRight},
			wantReason: ReasonLineNotInDiff,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			anchor, err := PlanComment(files, tc.in)
			if tc.wantReason != "" {
				var cerr *CoordinateError
				if !errors.As(err, &cerr) || cerr.Reason != tc.wantReason {
					t.Fatalf("error = %v, want reason %q", err, tc.wantReason)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if anchor.Side != tc.wantSide || anchor.Path != tc.wantPath || anchor.Line != tc.wantLine || anchor.StartLine != tc.wantStart {
				t.Fatalf("anchor = %+v, want side=%s path=%s line=%d start=%d", anchor, tc.wantSide, tc.wantPath, tc.wantLine, tc.wantStart)
			}
			if anchor.StartLine > 0 && anchor.StartSide != anchor.Side {
				t.Fatalf("start_side = %q, want %q", anchor.StartSide, anchor.Side)
			}
			if anchor.StartLine == 0 && anchor.StartSide != "" {
				t.Fatalf("single-line start_side should be empty, got %q", anchor.StartSide)
			}
		})
	}
}

func TestPlanCommentRangeSpansHunks(t *testing.T) {
	files := []ChangedFile{{
		Filename: "main.go",
		Patch:    "@@ -1,1 +1,1 @@\n-a\n+b\n@@ -10,1 +10,1 @@\n-c\n+d\n",
	}}
	_, err := PlanComment(files, CommentInput{CommentID: "c1", FilePath: "main.go", StartLine: 1, EndLine: 10})
	var cerr *CoordinateError
	if !errors.As(err, &cerr) || cerr.Reason != ReasonRangeSpansHunks {
		t.Fatalf("error = %v, want %s", err, ReasonRangeSpansHunks)
	}
}

type fakeRunner struct {
	args   [][]string
	stdin  [][]byte
	stdout []byte
	stderr []byte
	err    error
}

func (f *fakeRunner) Run(_ context.Context, stdin []byte, args ...string) ([]byte, []byte, error) {
	f.args = append(f.args, append([]string{}, args...))
	f.stdin = append(f.stdin, append([]byte{}, stdin...))
	return f.stdout, f.stderr, f.err
}

func TestGHBackendCreateReviewCommentPayload(t *testing.T) {
	runner := &fakeRunner{stdout: []byte(`{"id":987,"html_url":"https://github.com/acme/widgets/pull/5#discussion_r987"}`)}
	backend := NewGHBackend(runner, "github.com")
	posted, err := backend.CreateReviewComment(context.Background(), Repo{Host: "github.com", Owner: "acme", Name: "widgets"}, 5, DraftComment{
		CommitID:  "abc123",
		Path:      "deleted.go",
		Body:      "body\n\ncomment by letsreview",
		Line:      2,
		Side:      SideLeft,
		StartLine: 1,
		StartSide: SideLeft,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if posted.ID != 987 || !strings.Contains(posted.HTMLURL, "discussion_r987") {
		t.Fatalf("posted = %+v", posted)
	}
	if len(runner.args) != 1 {
		t.Fatalf("args = %v", runner.args)
	}
	gotArgs := strings.Join(runner.args[0], " ")
	if !strings.Contains(gotArgs, "api") || !strings.Contains(gotArgs, "repos/acme/widgets/pulls/5/comments") || !strings.Contains(gotArgs, "--method POST") || !strings.Contains(gotArgs, "--input -") {
		t.Fatalf("unexpected gh args: %s", gotArgs)
	}
	var payload map[string]any
	if err := json.Unmarshal(runner.stdin[0], &payload); err != nil {
		t.Fatalf("stdin JSON: %v", err)
	}
	if payload["side"] != SideLeft || payload["start_side"] != SideLeft || payload["start_line"] != float64(1) || payload["line"] != float64(2) || payload["commit_id"] != "abc123" || payload["path"] != "deleted.go" {
		t.Fatalf("unexpected payload: %#v", payload)
	}
}

func TestGHBackendErrorsAndEnterpriseHost(t *testing.T) {
	runner := &fakeRunner{stderr: []byte("gh: Bad credentials token=ghp_1234567890abcdefghij"), err: errors.New("exit 1")}
	backend := NewGHBackend(runner, "github.example.com")
	_, err := backend.GetPullRequest(context.Background(), Repo{Host: "github.example.com", Owner: "acme", Name: "widgets"}, 9)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "ghp_") || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("error not sanitized: %v", err)
	}
	joined := strings.Join(runner.args[0], " ")
	if !strings.Contains(joined, "--hostname github.example.com") || !strings.Contains(joined, "repos/acme/widgets/pulls/9") {
		t.Fatalf("unexpected enterprise args: %s", joined)
	}

	missing := NewGHBackend(&fakeRunner{err: ErrGHNotFound}, "github.com")
	_, err = missing.GetPullRequest(context.Background(), Repo{Host: "github.com", Owner: "acme", Name: "widgets"}, 9)
	if !errors.Is(err, ErrGHNotFound) || !errors.Is(err, ErrTransportUnavailable) {
		t.Fatalf("missing gh error = %v", err)
	}
}

func TestNewBackendEnvSelection(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	if _, err := NewBackend(TransportAPI, env(map[string]string{}), "github.com"); !errors.Is(err, ErrTokenMissing) || !errors.Is(err, ErrTransportUnavailable) {
		t.Fatalf("missing token error = %v", err)
	}
	if b, err := NewBackend(TransportAPI, env(map[string]string{"GH_TOKEN": "tok"}), "github.com"); err != nil {
		t.Fatalf("GH_TOKEN fallback: %v", err)
	} else if rb, ok := b.(*RESTBackend); !ok || rb.baseURL != "https://api.github.com" || rb.token != "tok" {
		t.Fatalf("unexpected backend: %#v", b)
	}
	if b, err := NewBackend("", nil, "github.com"); err != nil {
		t.Fatalf("default gh: %v", err)
	} else if _, ok := b.(*GHBackend); !ok {
		t.Fatalf("default backend should be GHBackend, got %T", b)
	}
	if _, err := NewBackend("nope", env(nil), "github.com"); err == nil {
		t.Fatal("expected error for unknown transport")
	}
}

func TestRESTBackendFlowAndSanitizedError(t *testing.T) {
	var createPayload map[string]any
	var sawAuth bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatalf("missing/wrong authorization header: %q", r.Header.Get("Authorization"))
		}
		sawAuth = true
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widgets/pulls/5":
			_, _ = w.Write([]byte(`{
				"number": 5,
				"html_url": "https://github.com/acme/widgets/pull/5",
				"state": "open",
				"merged": false,
				"head": {"sha": "headsha", "ref": "feature"},
				"base": {"sha": "basesha", "ref": "main", "repo": {"full_name": "acme/widgets"}}
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widgets/pulls/5/files":
			if r.URL.Query().Get("page") != "1" {
				t.Fatalf("unexpected page: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"filename":"main.go","status":"modified","patch":"@@ -1 +1 @@\n-a\n+b"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/widgets/pulls/5/comments":
			if err := json.NewDecoder(r.Body).Decode(&createPayload); err != nil {
				t.Fatalf("decode payload: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":555,"html_url":"https://github.com/acme/widgets/pull/5#discussion_r555"}`))
		case r.URL.Path == "/repos/acme/widgets/pulls/6":
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"message":"bad token test-token"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	repo := Repo{Host: "github.com", Owner: "acme", Name: "widgets"}
	backend := NewRESTBackend(server.URL, "test-token", server.Client())
	ctx := context.Background()

	pr, err := backend.GetPullRequest(ctx, repo, 5)
	if err != nil {
		t.Fatalf("get PR: %v", err)
	}
	if pr.Number != 5 || pr.HeadSHA != "headsha" || pr.State != "open" || pr.Merged || pr.BaseRepo.FullName() != "acme/widgets" {
		t.Fatalf("PR = %+v", pr)
	}
	files, err := backend.ListPullRequestFiles(ctx, repo, 5)
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %+v, err=%v", files, err)
	}
	posted, err := backend.CreateReviewComment(ctx, repo, 5, DraftComment{
		CommitID: "headsha", Path: "main.go", Body: "hi\n\ncomment by letsreview",
		Line: 1, Side: SideRight, StartLine: 0,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if posted.ID != 555 || !strings.Contains(posted.HTMLURL, "r555") {
		t.Fatalf("posted = %+v", posted)
	}
	if createPayload["line"] != float64(1) || createPayload["side"] != SideRight || createPayload["commit_id"] != "headsha" || createPayload["path"] != "main.go" {
		t.Fatalf("payload = %#v", createPayload)
	}
	if _, hasStart := createPayload["start_line"]; hasStart {
		t.Fatalf("single-line comment should omit start_line: %#v", createPayload)
	}
	if !sawAuth {
		t.Fatal("server never saw auth header")
	}

	_, err = backend.GetPullRequest(ctx, repo, 6)
	if err == nil {
		t.Fatal("expected API error")
	}
	if strings.Contains(err.Error(), "test-token") || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("API error leaked token: %v", err)
	}
}

type restRoundTripFunc func(*http.Request) (*http.Response, error)

func (f restRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type restErrorBody struct{ err error }

func (b restErrorBody) Read([]byte) (int, error) { return 0, b.err }
func (b restErrorBody) Close() error             { return nil }

type restInfiniteBody struct{ read int }

func (b *restInfiniteBody) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	b.read += len(p)
	return len(p), nil
}
func (b *restInfiniteBody) Close() error { return nil }

func TestRESTBackendRequestHeadersAndPagination(t *testing.T) {
	var pages []string
	item := `{"filename":"f.go","status":"modified"}`
	pageOne := "[" + strings.Repeat(item+",", 99) + item + "]"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/vnd.github+json" ||
			r.Header.Get("X-GitHub-Api-Version") != githubAPIVersion ||
			r.Header.Get("User-Agent") != "letsreview" ||
			r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("request headers = %+v", r.Header)
		}
		if r.URL.Path != "/repos/acme/widgets/pulls/5/files" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("per_page") != "100" {
			t.Errorf("per_page = %q", r.URL.Query().Get("per_page"))
		}
		pages = append(pages, r.URL.Query().Get("page"))
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(pageOne))
			return
		}
		_, _ = w.Write([]byte(`[{"filename":"last.go","status":"added"}]`))
	}))
	defer srv.Close()
	backend := NewRESTBackend(srv.URL, "test-token", srv.Client())
	files, err := backend.ListPullRequestFiles(context.Background(), Repo{Host: "github.com", Owner: "acme", Name: "widgets"}, 5)
	if err != nil {
		t.Fatalf("files: %v", err)
	}
	if len(files) != 101 || files[len(files)-1].Filename != "last.go" {
		t.Fatalf("files len=%d last=%+v", len(files), files[len(files)-1])
	}
	if strings.Join(pages, ",") != "1,2" {
		t.Fatalf("pages = %v, want 1,2", pages)
	}
}

func TestRESTBackendPostHeadersAndRedirects(t *testing.T) {
	var postChecked bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widgets/pulls/5":
			http.Redirect(w, r, "/moved/pulls/5", http.StatusFound)
		case r.Method == http.MethodGet && r.URL.Path == "/moved/pulls/5":
			if r.Header.Get("Authorization") != "Bearer test-token" {
				t.Errorf("redirected authorization = %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"number":5,"state":"open","head":{"sha":"h","ref":"f"},"base":{"sha":"b","ref":"main","repo":{"full_name":"acme/widgets"}}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/widgets/pulls/5/comments":
			if r.Header.Get("Content-Type") != "application/json" ||
				r.Header.Get("Accept") != "application/vnd.github+json" ||
				r.Header.Get("X-GitHub-Api-Version") != githubAPIVersion ||
				r.Header.Get("User-Agent") != "letsreview" {
				t.Errorf("post headers = %+v", r.Header)
			}
			postChecked = true
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":9,"html_url":"https://github.com/acme/widgets/pull/5#discussion_r9"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	backend := NewRESTBackend(srv.URL, "test-token", srv.Client())
	repo := Repo{Host: "github.com", Owner: "acme", Name: "widgets"}
	pr, err := backend.GetPullRequest(context.Background(), repo, 5)
	if err != nil || pr.Number != 5 {
		t.Fatalf("redirected PR = %+v err=%v", pr, err)
	}
	posted, err := backend.CreateReviewComment(context.Background(), repo, 5, DraftComment{
		CommitID: "h", Path: "a.go", Body: "body", Line: 1, Side: SideRight,
	})
	if err != nil || posted.ID != 9 {
		t.Fatalf("posted = %+v err=%v", posted, err)
	}
	if !postChecked {
		t.Fatal("POST request was not checked")
	}
}

func TestRESTBackendErrors(t *testing.T) {
	repo := Repo{Host: "github.com", Owner: "acme", Name: "widgets"}
	t.Run("connection", func(t *testing.T) {
		backend := NewRESTBackend("https://api.github.test", "test-token", &http.Client{
			Transport: restRoundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("dial failed with test-token")
			}),
		})
		_, err := backend.GetPullRequest(context.Background(), repo, 5)
		if err == nil || !strings.HasPrefix(err.Error(), "GitHub API request failed: ") ||
			strings.Contains(err.Error(), "test-token") || !strings.Contains(err.Error(), "[redacted]") {
			t.Fatalf("connection error = %v", err)
		}
	})
	t.Run("read", func(t *testing.T) {
		backend := NewRESTBackend("https://api.github.test", "test-token", &http.Client{
			Transport: restRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: 200,
					Header:     make(http.Header),
					Body:       restErrorBody{errors.New("read failed with test-token")},
					Request:    r,
				}, nil
			}),
		})
		_, err := backend.GetPullRequest(context.Background(), repo, 5)
		if err == nil || !strings.HasPrefix(err.Error(), "read GitHub API response: ") ||
			strings.Contains(err.Error(), "test-token") || !strings.Contains(err.Error(), "[redacted]") {
			t.Fatalf("read error = %v", err)
		}
	})
	t.Run("invalid-json", func(t *testing.T) {
		backend := NewRESTBackend("https://api.github.test", "test-token", &http.Client{
			Transport: restRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: 200,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("not json")),
					Request:    r,
				}, nil
			}),
		})
		_, err := backend.GetPullRequest(context.Background(), repo, 5)
		if err == nil || !strings.HasPrefix(err.Error(), "GitHub API returned invalid JSON: ") {
			t.Fatalf("invalid json error = %v", err)
		}
	})
	t.Run("status-messages", func(t *testing.T) {
		cases := []struct {
			status int
			body   string
			want   string
		}{
			{500, "", "GitHub API error (500): Internal Server Error"},
			{403, `{"message":"nope","errors":[{"message":"detail"},{"code":"codeonly"}]}`, "GitHub API error (403): nope: detail: codeonly"},
		}
		for _, tc := range cases {
			backend := NewRESTBackend("https://api.github.test", "test-token", &http.Client{
				Transport: restRoundTripFunc(func(r *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: tc.status,
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader(tc.body)),
						Request:    r,
					}, nil
				}),
			})
			_, err := backend.GetPullRequest(context.Background(), repo, 5)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("status %d error = %v, want %q", tc.status, err, tc.want)
			}
		}
	})
	t.Run("response-body-limit", func(t *testing.T) {
		body := &restInfiniteBody{}
		backend := NewRESTBackend("https://api.github.test", "test-token", &http.Client{
			Transport: restRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: 200,
					Header:     make(http.Header),
					Body:       body,
					Request:    r,
				}, nil
			}),
		})
		_, err := backend.GetPullRequest(context.Background(), repo, 5)
		if err == nil || !strings.HasPrefix(err.Error(), "GitHub API returned invalid JSON: ") {
			t.Fatalf("limited response error = %v", err)
		}
		if body.read != maxAPIResponseBytes {
			t.Fatalf("read %d bytes, want cap %d", body.read, maxAPIResponseBytes)
		}
	})
}
