package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	metaTestHeadSHA = "0123456789abcdef0123456789abcdef01234567"
	metaTestPullURL = "https://github.com/acme/widget/pull/7"
)

const metaTestPullJSON = `{"node_id":"PR_node7","title":"Add widgets","number":7,"state":"open","draft":false,"merged":false,"locked":false,"comments":3,"commits":2,
"head":{"ref":"feat","sha":"` + metaTestHeadSHA + `"},"base":{"ref":"main"},"user":{"login":"alice","avatar_url":"a.png"},
"labels":[{"name":"bug","color":"ff0000"}],"assignees":[{"login":"bob","avatar_url":"b.png"}],
"milestone":{"number":2,"title":"v1"},"requested_reviewers":[{"login":"carol","avatar_url":"c.png"}]}`

const metaTestReviewsJSON = `[
{"id":1,"state":"APPROVED","user":{"login":"dave","avatar_url":"d.png"},"submitted_at":"2026-01-01T00:00:00Z"},
{"id":2,"state":"CHANGES_REQUESTED","user":{"login":"erin","avatar_url":"e.png"},"submitted_at":"2026-01-02T00:00:00Z"},
{"id":3,"state":"COMMENTED","user":{"login":"dave","avatar_url":"d.png"},"submitted_at":"2026-01-03T00:00:00Z"}]`

const metaTestCheckNodes = `{"nodes":[
{"__typename":"CheckRun","name":"build","status":"COMPLETED","conclusion":"FAILURE","title":"Build failed","detailsUrl":"https://ci/1"},
{"__typename":"StatusContext","context":"lint","state":"PENDING","description":"waiting","targetUrl":"https://ci/2"}]}`

const metaTestReadGraphQL = `{"data":{"viewer":{"login":"me"},"repository":{"viewerPermission":"WRITE",
"mergeCommitAllowed":false,"squashMergeAllowed":true,"rebaseMergeAllowed":true,
"pullRequest":{"mergeable":"CONFLICTING","mergeStateStatus":"UNSTABLE","reviewDecision":"REVIEW_REQUIRED",
"mergedAt":null,"mergedBy":null,"mergeCommit":null,"headRef":{"name":"feat"},
"baseRef":{"branchProtectionRule":{"requiredApprovingReviewCount":2}},"isCrossRepository":false,
"participants":{"nodes":[{"login":"alice","avatarUrl":"a.png"}]},
"timelineItems":{"totalCount":1},
"closingIssuesReferences":{"nodes":[{"number":5,"title":"Bug","url":"https://github.com/acme/widget/issues/5"}]},
"commits":{"nodes":[{"commit":{
  "deployments":{"nodes":[{"environment":"preview","latestStatus":{"state":"SUCCESS","environmentUrl":"https://p.example","logUrl":""}}]},
  "statusCheckRollup":{"contexts":` + metaTestCheckNodes + `}}}]}}}}}`

const metaTestProjectsGraphQL = `{"data":{"repository":{"pullRequest":{"projectItems":{"nodes":[{"project":{"title":"Roadmap","url":"https://github.com/orgs/acme/projects/1"}}]}}}}}`

const metaTestThreadsGraphQL = `{"data":{"repository":{"pullRequest":{"reviewThreads":{"pageInfo":{"hasNextPage":false},"nodes":[
{"isResolved":true,"comments":{"nodes":[{"fullDatabaseId":"101"}]}},
{"isResolved":false,"comments":{"nodes":[{"fullDatabaseId":"202"}]}}]}}}}}`

const metaTestListJSON = `[
{"number":24,"title":"Add widgets","state":"open","draft":false,"html_url":"https://github.com/acme/widget/pull/24","user":{"login":"alice"},
 "base":{"ref":"main","sha":"b24","repo":{"full_name":"acme/widget"}},"head":{"ref":"feat-24","sha":"h24","repo":{"full_name":"acme/widget"}},
 "created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"},
{"number":25,"title":"Second","state":"open","draft":true,"html_url":"https://github.com/acme/widget/pull/25","user":{"login":"bob"},
 "base":{"ref":"main","sha":"b25","repo":{"full_name":"acme/widget"}},"head":{"ref":"feat-25","sha":"h25","repo":{"full_name":"acme/widget"}},
 "created_at":"2026-01-03T00:00:00Z","updated_at":"2026-01-04T00:00:00Z"}]`

const metaTestListFactsGraphQL = `{"data":{"repository":{
"p24":{"baseRefName":"main","baseRefOid":"b24","headRefName":"feat-24","headRefOid":"h24","headRepository":{"nameWithOwner":"acme/widget"},
  "isCrossRepository":false,"additions":10,"deletions":2,"totalCommentsCount":4,
  "bodyText":"Notes\n- [x] one\n- [ ] two\n* [X] three\nnot a task [x]",
  "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[
    {"__typename":"CheckRun","name":"build","status":"COMPLETED","conclusion":"SUCCESS"},
    {"__typename":"CheckRun","name":"lint","status":"COMPLETED","conclusion":"FAILURE","title":"lint failed","detailsUrl":"https://ci/l"},
    {"__typename":"StatusContext","context":"deploy","state":"PENDING"}]}}}}]}},
"p25":{"baseRefName":"main","baseRefOid":"b25","headRefName":"feat-25","headRefOid":"h25","headRepository":{"nameWithOwner":"acme/widget"},
  "isCrossRepository":false,"additions":1,"deletions":0,"totalCommentsCount":0,"bodyText":"","commits":{"nodes":[]}}
}}}`

const metaTestScopeError = `{"errors":[{"type":"INSUFFICIENT_SCOPES","message":"Your token has not been granted the required scopes to execute this query. The 'title' field requires one of the following scopes: ['read:project']."}]}`

// fakeGH stands in for the gh CLI. It records every call and answers reads
// from fixed fixtures. Writes succeed with "{}" unless a route says otherwise.
// Like real gh, a GraphQL body with errors exits 1 and prints only the errors.
type fakeGH struct {
	calls           []fakeGHCall
	routes          map[string]string
	projectsDenied  bool
	threadsDenied   bool
	factsDenied     bool
	graphQLOverride string
	lastSearchQuery string
}

type fakeGHCall struct {
	Method string
	Path   string
	Body   string
	Args   []string
}

func newFakeGH(t *testing.T) *fakeGH {
	t.Helper()
	return &fakeGH{
		projectsDenied: true,
		routes: map[string]string{
			"GET repos/acme/widget/pulls/7":           metaTestPullJSON,
			"GET repos/acme/widget/pulls/7/reviews":   metaTestReviewsJSON,
			"GET repos/acme/widget/pulls/7/comments":  `[{"id":101,"path":"a.go","line":3,"body":"nit","user":{"login":"dave"}},{"id":202,"path":"a.go","line":9,"body":"why","user":{"login":"erin"}}]`,
			"GET repos/acme/widget/issues/7/comments": `[]`,
			"GET repos/acme/widget/assignees":         `[{"login":"bob","avatar_url":"b.png"},{"login":"zed","avatar_url":""}]`,
			"GET repos/acme/widget/labels":            `[{"name":"bug","color":"ff0000"},{"name":"docs","color":"00ff00"}]`,
			"GET repos/acme/widget/milestones":        `[{"number":2,"title":"v1"}]`,
			"GET repos/acme/widget/pulls":             metaTestListJSON,
			"GET repos/acme/widget/stacks":            `[]`,
		},
	}
}

func (f *fakeGH) provider() *ghCLIProvider {
	return &ghCLIProvider{runStdin: f.run}
}

func (f *fakeGH) run(_ context.Context, stdin []byte, args ...string) ([]byte, []byte, error) {
	method := http.MethodGet
	for i, a := range args {
		if a == "--method" && i+1 < len(args) {
			method = args[i+1]
		}
	}
	endpoint := args[len(args)-1]
	path, query, _ := strings.Cut(endpoint, "?")
	body := string(stdin)
	f.calls = append(f.calls, fakeGHCall{Method: method, Path: path, Body: body, Args: args})
	if path == "graphql" {
		return f.graphQL(body)
	}
	if path == "search/issues" {
		return f.search(query)
	}
	if resp, ok := f.routes[method+" "+path]; ok {
		return []byte(resp), nil, nil
	}
	if method != http.MethodGet {
		return []byte("{}"), nil, nil
	}
	return nil, []byte("gh: Not Found (HTTP 404)"), errors.New("exit status 1")
}

// search answers /search/issues. Items are chosen by the is:open/is:closed
// qualifier; total_count is the full match count (per_page is ignored).
func (f *fakeGH) search(rawQuery string) ([]byte, []byte, error) {
	q, _ := url.ParseQuery(rawQuery)
	f.lastSearchQuery = q.Get("q")
	items := []string{metaTestSearchItem(24, "open"), metaTestSearchItem(25, "open"), metaTestSearchItem(9, "closed")}
	switch {
	case strings.Contains(f.lastSearchQuery, "is:closed"):
		items = items[2:]
	case strings.Contains(f.lastSearchQuery, "is:open"):
		items = items[:2]
	}
	return []byte(`{"total_count":` + strconv.Itoa(len(items)) + `,"items":[` + strings.Join(items, ",") + `]}`), nil, nil
}

func metaTestSearchItem(number int, state string) string {
	return fmt.Sprintf(`{"number":%d,"title":"PR %d","state":%q,"draft":false,"html_url":"https://github.com/acme/widget/pull/%d","user":{"login":"me"},"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z","pull_request":{"merged_at":null}}`, number, number, state, number)
}

func (f *fakeGH) graphQL(body string) ([]byte, []byte, error) {
	switch {
	case strings.Contains(body, "fragment listFields"):
		if f.factsDenied {
			return []byte(metaTestScopeError), []byte("gh: facts unavailable"), errors.New("exit status 1")
		}
		return []byte(metaTestListFactsGraphQL), nil, nil
	case strings.Contains(body, "open: pullRequests"):
		return []byte(`{"data":{"repository":{"open":{"totalCount":26},"closed":{"totalCount":20}}}}`), nil, nil
	case strings.Contains(body, "revertPullRequest"):
		return []byte(`{"data":{"revertPullRequest":{"revertPullRequest":{"url":"https://github.com/acme/widget/pull/99"}}}}`), nil, nil
	case strings.Contains(body, "mutation("):
		return []byte(`{"data":{"convertPullRequestToDraft":{"pullRequest":{"isDraft":true}}}}`), nil, nil
	case strings.Contains(body, "reviewThreads"):
		if f.threadsDenied {
			return []byte(metaTestScopeError), []byte("gh: threads unavailable"), errors.New("exit status 1")
		}
		return []byte(metaTestThreadsGraphQL), nil, nil
	case strings.Contains(body, "projectItems"):
		if f.projectsDenied {
			return []byte(metaTestScopeError), []byte("gh: scope"), errors.New("exit status 1")
		}
		return []byte(metaTestProjectsGraphQL), nil, nil
	default:
		if f.graphQLOverride != "" {
			return []byte(f.graphQLOverride), nil, nil
		}
		return []byte(metaTestReadGraphQL), nil, nil
	}
}

// writes returns the non-read calls in order, as "METHOD path" strings.
func (f *fakeGH) writes() []string {
	out := []string{}
	for _, c := range f.calls {
		if c.Method != http.MethodGet && c.Path != "graphql" {
			out = append(out, c.Method+" "+c.Path)
		}
	}
	return out
}

func (f *fakeGH) bodyOf(method, path string) (string, bool) {
	for _, c := range f.calls {
		if c.Method == method && c.Path == path {
			return c.Body, true
		}
	}
	return "", false
}

func (f *fakeGH) mutationBody(needle string) (string, bool) {
	for _, c := range f.calls {
		if c.Path == "graphql" && strings.Contains(c.Body, needle) {
			return c.Body, true
		}
	}
	return "", false
}

func metaTestServer(t *testing.T, fake *fakeGH) *Server {
	t.Helper()
	return newTestServer(t, makeRepo(t), WithPullProvider(fake.provider()), WithPullWorkspaceRoot(t.TempDir()))
}

// metaTestPullWith sets the PR's state and merged flag on the base fixture.
func metaTestPullWith(fake *fakeGH, state string, merged bool) {
	pull := strings.Replace(metaTestPullJSON, `"state":"open"`, `"state":"`+state+`"`, 1)
	if merged {
		pull = strings.Replace(pull, `"merged":false`, `"merged":true`, 1)
	}
	fake.routes["GET repos/acme/widget/pulls/7"] = pull
}

func TestPullDetailMapsReviewersChecksAndPermissions(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/detail", map[string]any{"url": metaTestPullURL})
	meta := decodePullResponse[PullMeta](t, rec, http.StatusOK)

	if meta.State != "open" || meta.HeadSHA != metaTestHeadSHA || meta.HeadRef != "feat" || meta.BaseRef != "main" || meta.Title != "Add widgets" {
		t.Fatalf("refs/state = %+v", meta)
	}
	if meta.Mergeable != "conflicting" || meta.ViewerLogin != "me" || !meta.CanWrite {
		t.Fatalf("mergeable/viewer = %+v", meta)
	}
	if meta.MergeState != "unstable" || meta.ReviewDecision != "review_required" || meta.RequiredApprovals != 2 || !meta.HeadBranchExists {
		t.Fatalf("merge state = %q decision=%q required=%d branch=%v", meta.MergeState, meta.ReviewDecision, meta.RequiredApprovals, meta.HeadBranchExists)
	}
	if !slices.Equal(meta.MergeMethods, []string{"squash", "rebase"}) {
		t.Fatalf("merge methods = %v", meta.MergeMethods)
	}
	states := map[string]string{}
	for _, r := range meta.Reviewers {
		states[r.Login] = r.State
	}
	// dave approved, then left a comment: the approval stands.
	want := map[string]string{"carol": "requested", "dave": "approved", "erin": "changes_requested"}
	if len(states) != len(want) {
		t.Fatalf("reviewers = %+v", meta.Reviewers)
	}
	for login, state := range want {
		if states[login] != state {
			t.Fatalf("reviewer %s state = %q, want %q", login, states[login], state)
		}
	}
	if meta.Approvals != 1 || meta.Comments != 3 || meta.Commits != 2 || meta.ForcePushes != 1 {
		t.Fatalf("counts = approvals:%d comments:%d commits:%d forcePushes:%d", meta.Approvals, meta.Comments, meta.Commits, meta.ForcePushes)
	}
	if meta.Milestone == nil || meta.Milestone.Title != "v1" || len(meta.Labels) != 1 || meta.Labels[0].Name != "bug" {
		t.Fatalf("milestone/labels = %+v %+v", meta.Milestone, meta.Labels)
	}
	if len(meta.Checks) != 2 || meta.Checks[0].State != "failure" || meta.Checks[0].Detail != "Build failed" || meta.Checks[1].State != "pending" {
		t.Fatalf("checks = %+v", meta.Checks)
	}
	if len(meta.LinkedIssues) != 1 || meta.LinkedIssues[0].Number != 5 || len(meta.Deployments) != 1 || meta.Deployments[0].State != "success" {
		t.Fatalf("linked/deployments = %+v %+v", meta.LinkedIssues, meta.Deployments)
	}
	if !strings.Contains(rec.Body.String(), `"projects":[]`) {
		t.Fatalf("projects must be an empty array when GitHub withholds them: %s", rec.Body.String())
	}
}

func TestPullDetailProjectsWhenScopeGranted(t *testing.T) {
	fake := newFakeGH(t)
	fake.projectsDenied = false
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/detail", map[string]any{"url": metaTestPullURL})
	meta := decodePullResponse[PullMeta](t, rec, http.StatusOK)
	if len(meta.Projects) != 1 || meta.Projects[0].Title != "Roadmap" {
		t.Fatalf("projects = %+v", meta.Projects)
	}
}

func TestPullDetailMergedFacts(t *testing.T) {
	fake := newFakeGH(t)
	fake.routes["GET repos/acme/widget/pulls/7"] = `{"node_id":"PR_node7","title":"Done","state":"closed","merged":true,"head":{"ref":"feat","sha":"` + metaTestHeadSHA + `"},"base":{"ref":"main"}}`
	fake.graphQLOverride = `{"data":{"viewer":{"login":"me"},"repository":{"viewerPermission":"ADMIN","mergeCommitAllowed":true,"squashMergeAllowed":true,"rebaseMergeAllowed":true,"pullRequest":{"mergeable":"UNKNOWN","mergeStateStatus":"HAS_HOOKS","reviewDecision":"APPROVED","mergedAt":"2026-02-02T10:00:00Z","mergedBy":{"login":"carol","avatarUrl":"c.png"},"mergeCommit":{"oid":"abc123","url":"https://github.com/acme/widget/commit/abc123"},"headRef":null,"baseRef":{"branchProtectionRule":null},"isCrossRepository":true,"participants":{"nodes":[]},"timelineItems":{"totalCount":0},"closingIssuesReferences":{"nodes":[]},"commits":{"nodes":[]}}}}}`
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/detail", map[string]any{"url": metaTestPullURL})
	meta := decodePullResponse[PullMeta](t, rec, http.StatusOK)
	if meta.State != "merged" || meta.MergeState != "clean" || meta.ReviewDecision != "approved" || meta.RequiredApprovals != 0 {
		t.Fatalf("state = %+v", meta)
	}
	if meta.MergedBy == nil || meta.MergedBy.Login != "carol" || meta.MergedAt != "2026-02-02T10:00:00Z" || meta.MergeCommitSHA != "abc123" || meta.MergeCommitURL == "" {
		t.Fatalf("merge facts = %+v", meta)
	}
	if meta.HeadBranchExists || len(meta.Checks) != 0 || len(meta.Deployments) != 0 {
		t.Fatalf("branch/checks = %v %+v %+v", meta.HeadBranchExists, meta.Checks, meta.Deployments)
	}
}

func TestPullDetailEmptyCollectionsAreArraysNotNull(t *testing.T) {
	fake := newFakeGH(t)
	fake.routes["GET repos/acme/widget/pulls/7"] = `{"node_id":"PR_node7","state":"closed","merged":true,"head":{"ref":"feat","sha":"` + metaTestHeadSHA + `"},"base":{"ref":"main"}}`
	fake.routes["GET repos/acme/widget/pulls/7/reviews"] = `[]`
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/detail", map[string]any{"url": metaTestPullURL})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, key := range []string{"reviewers", "assignees", "labels", "projects", "linkedIssues", "deployments", "participants", "checks", "mergeMethods"} {
		if string(raw[key]) == "null" || len(raw[key]) == 0 {
			t.Fatalf("%s = %s, want an array", key, raw[key])
		}
	}
}

func TestPullOptionsListAssignableUsersLabelsAndMilestones(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/options", map[string]any{"url": "https://github.com/acme/widget/pulls"})
	options := decodePullResponse[PullOptions](t, rec, http.StatusOK)
	if len(options.Users) != 2 || options.Users[1].Login != "zed" || len(options.Labels) != 2 || len(options.Milestones) != 1 {
		t.Fatalf("options = %+v", options)
	}
}

func TestPullActionSetReviewersOnlyChangesTheDiff(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	// carol is requested and stays desired; frank is new; dave already reviewed
	// (matched case-insensitively); erin is not requested so she is not removed.
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url":    metaTestPullURL,
		"action": "set-reviewers",
		"logins": []string{"carol", "frank", "DAVE"},
	})
	decodePullResponse[PullMeta](t, rec, http.StatusOK)

	if got := fake.writes(); !slices.Equal(got, []string{"POST repos/acme/widget/pulls/7/requested_reviewers"}) {
		t.Fatalf("writes = %v", got)
	}
	body, _ := fake.bodyOf(http.MethodPost, "repos/acme/widget/pulls/7/requested_reviewers")
	if body != `{"reviewers":["frank"]}` {
		t.Fatalf("body = %s", body)
	}
}

func TestPullActionSetReviewersRemovesRequestedNotDesired(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url":    metaTestPullURL,
		"action": "set-reviewers",
		"logins": []string{},
	})
	decodePullResponse[PullMeta](t, rec, http.StatusOK)
	body, ok := fake.bodyOf(http.MethodDelete, "repos/acme/widget/pulls/7/requested_reviewers")
	if !ok || body != `{"reviewers":["carol"]}` {
		t.Fatalf("delete body = %q ok=%v", body, ok)
	}
	if _, posted := fake.bodyOf(http.MethodPost, "repos/acme/widget/pulls/7/requested_reviewers"); posted {
		t.Fatalf("nothing should be requested when the desired set is empty")
	}
}

func TestPullActionSetAssigneesDiffsAgainstCurrent(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url":    metaTestPullURL,
		"action": "set-assignees",
		"logins": []string{"zed"},
	})
	decodePullResponse[PullMeta](t, rec, http.StatusOK)
	if body, _ := fake.bodyOf(http.MethodDelete, "repos/acme/widget/issues/7/assignees"); body != `{"assignees":["bob"]}` {
		t.Fatalf("remove body = %s", body)
	}
	if body, _ := fake.bodyOf(http.MethodPost, "repos/acme/widget/issues/7/assignees"); body != `{"assignees":["zed"]}` {
		t.Fatalf("add body = %s", body)
	}
}

func TestPullActionLabelsAreJSONNotCommandArguments(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)
	hostile := `x"; rm -rf $HOME; echo "`

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url":    metaTestPullURL,
		"action": "set-labels",
		"labels": []string{"docs", hostile},
	})
	decodePullResponse[PullMeta](t, rec, http.StatusOK)
	body, ok := fake.bodyOf(http.MethodPut, "repos/acme/widget/issues/7/labels")
	if !ok {
		t.Fatalf("label PUT not sent; writes = %v", fake.writes())
	}
	var sent struct {
		Labels []string `json:"labels"`
	}
	if err := json.Unmarshal([]byte(body), &sent); err != nil || !slices.Equal(sent.Labels, []string{"docs", hostile}) {
		t.Fatalf("labels body = %s err=%v", body, err)
	}
	for _, call := range fake.calls {
		if strings.Contains(strings.Join(call.Args, " "), "rm -rf") {
			t.Fatalf("label text reached gh arguments: %v", call.Args)
		}
	}
}

func TestPullActionSetTitlePatchesTrimmedTitle(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url":    metaTestPullURL,
		"action": "set-title",
		"title":  "  Fix the parser  ",
	})
	decodePullResponse[PullMeta](t, rec, http.StatusOK)
	if body, _ := fake.bodyOf(http.MethodPatch, "repos/acme/widget/pulls/7"); body != `{"title":"Fix the parser"}` {
		t.Fatalf("title body = %s", body)
	}
}

func TestPullActionSetTitleRejectsInvalidBeforeGitHub(t *testing.T) {
	cases := map[string]any{
		"missing":  nil,
		"empty":    "   ",
		"newline":  "two\nlines",
		"too-long": strings.Repeat("a", pullMaxTitleRunes+1),
	}
	for name, title := range cases {
		t.Run(name, func(t *testing.T) {
			fake := newFakeGH(t)
			app := metaTestServer(t, fake)
			body := map[string]any{"url": metaTestPullURL, "action": "set-title"}
			if title != nil {
				body["title"] = title
			}
			rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", body)
			if status, code := pullErrorResponse(t, rec); status != http.StatusBadRequest || code != "invalid_request" {
				t.Fatalf("status=%d code=%s body=%s", status, code, rec.Body.String())
			}
			if len(fake.calls) != 0 {
				t.Fatalf("GitHub was called for invalid title: %v", fake.calls)
			}
		})
	}
}

func TestPullActionCommentPostsBodyAndRejectsBlankOrOversize(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url": metaTestPullURL, "action": "comment", "body": "looks good\n\n- ship it",
	})
	decodePullResponse[pullActionResponse](t, rec, http.StatusOK)
	if body, _ := fake.bodyOf(http.MethodPost, "repos/acme/widget/issues/7/comments"); body != `{"body":"looks good\n\n- ship it"}` {
		t.Fatalf("comment body = %s", body)
	}

	for name, body := range map[string]string{"blank": "  \n ", "oversize": strings.Repeat("x", pullMaxCommentRunes+1)} {
		fresh := newFakeGH(t)
		app := metaTestServer(t, fresh)
		rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{"url": metaTestPullURL, "action": "comment", "body": body})
		if status, _ := pullErrorResponse(t, rec); status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status = %d", name, status)
		}
		if len(fresh.calls) != 0 {
			t.Fatalf("%s: GitHub was called: %v", name, fresh.calls)
		}
	}
}

func TestPullActionRestoreBranchRecreatesMissingHead(t *testing.T) {
	fake := newFakeGH(t)
	metaTestPullWith(fake, "closed", false)
	fake.graphQLOverride = strings.Replace(metaTestReadGraphQL, `"headRef":{"name":"feat"}`, `"headRef":null`, 1)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{"url": metaTestPullURL, "action": "restore-branch"})
	decodePullResponse[pullActionResponse](t, rec, http.StatusOK)
	body, ok := fake.bodyOf(http.MethodPost, "repos/acme/widget/git/refs")
	if !ok || body != `{"ref":"refs/heads/feat","sha":"`+metaTestHeadSHA+`"}` {
		t.Fatalf("restore body = %q ok=%v", body, ok)
	}
}

func TestPullActionRestoreBranchRefusesExistingHead(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{"url": metaTestPullURL, "action": "restore-branch"})
	if status, code := pullErrorResponse(t, rec); status != http.StatusConflict || code != "branch_exists" {
		t.Fatalf("status=%d code=%s", status, code)
	}
	if len(fake.writes()) != 0 {
		t.Fatalf("no write expected, got %v", fake.writes())
	}
}

func TestPullActionDeleteBranchOnlyForClosedSameRepoPR(t *testing.T) {
	t.Run("merged-same-repo-deletes-escaped-branch", func(t *testing.T) {
		fake := newFakeGH(t)
		metaTestPullWith(fake, "closed", true)
		fake.routes["GET repos/acme/widget/pulls/7"] = strings.Replace(fake.routes["GET repos/acme/widget/pulls/7"], `"ref":"feat"`, `"ref":"t3/feat #1"`, 1)
		app := metaTestServer(t, fake)

		rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{"url": metaTestPullURL, "action": "delete-branch"})
		decodePullResponse[pullActionResponse](t, rec, http.StatusOK)
		if _, ok := fake.bodyOf(http.MethodDelete, "repos/acme/widget/git/refs/heads/t3/feat%20%231"); !ok {
			t.Fatalf("branch delete not sent; writes = %v", fake.writes())
		}
	})
	t.Run("open-pr-refused", func(t *testing.T) {
		fake := newFakeGH(t)
		app := metaTestServer(t, fake)
		rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{"url": metaTestPullURL, "action": "delete-branch"})
		if status, code := pullErrorResponse(t, rec); status != http.StatusUnprocessableEntity || code != "pull_open" {
			t.Fatalf("status=%d code=%s", status, code)
		}
		if len(fake.writes()) != 0 {
			t.Fatalf("no write expected, got %v", fake.writes())
		}
	})
	t.Run("fork-refused", func(t *testing.T) {
		fake := newFakeGH(t)
		metaTestPullWith(fake, "closed", true)
		fake.graphQLOverride = strings.Replace(metaTestReadGraphQL, `"isCrossRepository":false`, `"isCrossRepository":true`, 1)
		app := metaTestServer(t, fake)
		rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{"url": metaTestPullURL, "action": "delete-branch"})
		if status, code := pullErrorResponse(t, rec); status != http.StatusUnprocessableEntity || code != "cross_repository" {
			t.Fatalf("status=%d code=%s", status, code)
		}
		if len(fake.writes()) != 0 {
			t.Fatalf("no write expected, got %v", fake.writes())
		}
	})
}

func TestPullActionRevertReturnsRevertURL(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{"url": metaTestPullURL, "action": "revert"})
	resp := decodePullResponse[pullActionResponse](t, rec, http.StatusOK)
	if resp.RevertURL != "https://github.com/acme/widget/pull/99" {
		t.Fatalf("revertUrl = %q", resp.RevertURL)
	}
	if _, ok := fake.mutationBody("revertPullRequest"); !ok {
		t.Fatalf("revert mutation not sent")
	}
}

func TestPullActionSetMilestoneZeroClears(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url":    metaTestPullURL,
		"action": "set-milestone",
		"number": 0,
	})
	decodePullResponse[PullMeta](t, rec, http.StatusOK)
	if body, _ := fake.bodyOf(http.MethodPatch, "repos/acme/widget/issues/7"); body != `{"milestone":null}` {
		t.Fatalf("milestone body = %s", body)
	}
}

func TestPullActionDraftAndCloseUseNodeIDAndState(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{"url": metaTestPullURL, "action": "convert-to-draft"})
	decodePullResponse[PullMeta](t, rec, http.StatusOK)
	body, ok := fake.mutationBody("convertPullRequestToDraft")
	if !ok || !strings.Contains(body, `"id":"PR_node7"`) {
		t.Fatalf("draft mutation = %s", body)
	}

	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{"url": metaTestPullURL, "action": "close"})
	decodePullResponse[PullMeta](t, rec, http.StatusOK)
	if body, _ := fake.bodyOf(http.MethodPatch, "repos/acme/widget/pulls/7"); body != `{"state":"closed"}` {
		t.Fatalf("close body = %s", body)
	}
}

func TestPullActionLockAndUnlock(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	for action, method := range map[string]string{"lock": http.MethodPut, "unlock": http.MethodDelete} {
		rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{"url": metaTestPullURL, "action": action})
		decodePullResponse[PullMeta](t, rec, http.StatusOK)
		if _, ok := fake.bodyOf(method, "repos/acme/widget/issues/7/lock"); !ok {
			t.Fatalf("%s did not send %s; writes = %v", action, method, fake.writes())
		}
	}
}

func TestPullActionMergeSendsExpectedShaAndMethod(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url":             metaTestPullURL,
		"action":          "merge",
		"method":          "squash",
		"expectedHeadSha": metaTestHeadSHA,
	})
	decodePullResponse[PullMeta](t, rec, http.StatusOK)
	body, ok := fake.bodyOf(http.MethodPut, "repos/acme/widget/pulls/7/merge")
	if !ok || body != `{"merge_method":"squash","sha":"`+metaTestHeadSHA+`"}` {
		t.Fatalf("merge body = %q ok=%v", body, ok)
	}
}

func TestPullActionMergeRefusesMovedHead(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url":             metaTestPullURL,
		"action":          "merge",
		"method":          "squash",
		"expectedHeadSha": strings.Repeat("f", 40),
	})
	status, code := pullErrorResponse(t, rec)
	if status != http.StatusConflict || code != pullMergeConflict {
		t.Fatalf("status=%d code=%s body=%s", status, code, rec.Body.String())
	}
	if _, merged := fake.bodyOf(http.MethodPut, "repos/acme/widget/pulls/7/merge"); merged {
		t.Fatalf("merge must not be sent when the head moved")
	}
}

func TestPullActionMergeRejectsDisallowedMethod(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url":             metaTestPullURL,
		"action":          "merge",
		"method":          "merge",
		"expectedHeadSha": metaTestHeadSHA,
	})
	if status, code := pullErrorResponse(t, rec); status != http.StatusUnprocessableEntity || code != "merge_method_not_allowed" {
		t.Fatalf("status=%d code=%s", status, code)
	}
	if len(fake.writes()) != 0 {
		t.Fatalf("no write expected, got %v", fake.writes())
	}
}

func TestPullActionRejectsInvalidInputBeforeGitHub(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
		code string
	}{
		{"bad-login", map[string]any{"action": "set-reviewers", "logins": []string{"bad login!"}}, "invalid_request"},
		{"missing-logins", map[string]any{"action": "set-assignees"}, "invalid_request"},
		{"request-empty", map[string]any{"action": "request-review-and-assign", "logins": []string{}}, "invalid_request"},
		{"missing-labels", map[string]any{"action": "set-labels"}, "invalid_request"},
		{"empty-label", map[string]any{"action": "set-labels", "labels": []string{"  "}}, "invalid_request"},
		{"negative-milestone", map[string]any{"action": "set-milestone", "number": -1}, "invalid_request"},
		{"merge-without-sha", map[string]any{"action": "merge", "method": "squash"}, "invalid_request"},
		{"merge-bad-method", map[string]any{"action": "merge", "method": "fast-forward", "expectedHeadSha": metaTestHeadSHA}, "invalid_request"},
		{"unknown-action", map[string]any{"action": "delete-repo"}, "invalid_action"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeGH(t)
			app := metaTestServer(t, fake)
			body := map[string]any{"url": metaTestPullURL}
			for k, v := range tc.body {
				body[k] = v
			}
			rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", body)
			status, code := pullErrorResponse(t, rec)
			if status != http.StatusBadRequest || code != tc.code {
				t.Fatalf("status=%d code=%s body=%s", status, code, rec.Body.String())
			}
			if len(fake.calls) != 0 {
				t.Fatalf("GitHub was called for invalid input: %v", fake.calls)
			}
		})
	}
}

func TestPullActionRequiresPullRequestURL(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url": "https://github.com/acme/widget/pulls", "action": "lock",
	})
	if status, code := pullErrorResponse(t, rec); status != http.StatusBadRequest || code != "invalid_url" {
		t.Fatalf("status=%d code=%s", status, code)
	}
}

func TestPullActionRejectsCrossOriginWrites(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)
	guarded := withRequestGuards("127.0.0.1", "55492", app.Handler())

	payload := `{"url":"` + metaTestPullURL + `","action":"lock"}`
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:55492/api/pulls/action", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	guarded.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("cross-origin write reached GitHub: %v", fake.calls)
	}
}

func TestPullMetaNeedsMetadataProvider(t *testing.T) {
	fake := &fakePullProvider{}
	app, _ := newPullProviderTestServer(t, fake)
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/detail", map[string]any{"url": metaTestPullURL})
	if status, _ := pullErrorResponse(t, rec); status != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", status)
	}
}

func TestPullConversationMarksInlineCommentsResolved(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/conversation", map[string]any{"url": metaTestPullURL})
	conv := decodePullResponse[PullConversation](t, rec, http.StatusOK)
	resolved := map[int64]bool{}
	for _, c := range conv.ReviewComments {
		resolved[c.ID] = c.Resolved
	}
	if len(conv.ReviewComments) != 2 || !resolved[101] || resolved[202] {
		t.Fatalf("resolved = %+v", conv.ReviewComments)
	}
	if len(conv.Notices) != 0 {
		t.Fatalf("notices = %v", conv.Notices)
	}
}

func TestPullConversationToleratesThreadFailure(t *testing.T) {
	fake := newFakeGH(t)
	fake.threadsDenied = true
	app := metaTestServer(t, fake)

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/conversation", map[string]any{"url": metaTestPullURL})
	conv := decodePullResponse[PullConversation](t, rec, http.StatusOK)
	if len(conv.ReviewComments) != 2 || conv.ReviewComments[0].Resolved || conv.ReviewComments[1].Resolved {
		t.Fatalf("comments = %+v", conv.ReviewComments)
	}
	if len(conv.Notices) != 1 || !strings.Contains(conv.Notices[0], "resolved") {
		t.Fatalf("notices = %v", conv.Notices)
	}
}

func TestPullActionMapsGitHubErrorBriefly(t *testing.T) {
	fake := newFakeGH(t)
	long := strings.Repeat("reviewer cannot be requested ", 40)
	provider := &ghCLIProvider{runStdin: func(ctx context.Context, stdin []byte, args ...string) ([]byte, []byte, error) {
		if args[len(args)-1] == "repos/acme/widget/issues/7/labels" {
			return nil, []byte("gh: " + long + " (HTTP 422)\nsecond line"), errors.New("exit status 1")
		}
		return fake.run(ctx, stdin, args...)
	}}
	app := newTestServer(t, makeRepo(t), WithPullProvider(provider), WithPullWorkspaceRoot(t.TempDir()))
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/action", map[string]any{
		"url": metaTestPullURL, "action": "set-labels", "labels": []string{"docs"},
	})
	status, code := pullErrorResponse(t, rec)
	if status != http.StatusUnprocessableEntity || code != "validation" {
		t.Fatalf("status=%d code=%s", status, code)
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body.Error, "second line") || len([]rune(body.Error)) > pullBriefMessageMax+1 {
		t.Fatalf("message not briefed: %q", body.Error)
	}
}
