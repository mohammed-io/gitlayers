package server

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

const metaTestListURL = "https://github.com/acme/widget/pulls"

func resolveWith(t *testing.T, fake *fakeGH, body map[string]any) (int, PullResolveResult) {
	t.Helper()
	app := metaTestServer(t, fake)
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", body)
	if rec.Code != http.StatusOK {
		return rec.Code, PullResolveResult{}
	}
	return rec.Code, decodePullResponse[PullResolveResult](t, rec, http.StatusOK)
}

func findPull(t *testing.T, pulls []PullSummary, number int) PullSummary {
	t.Helper()
	for _, p := range pulls {
		if p.Number == number {
			return p
		}
	}
	t.Fatalf("PR %d not in list: %+v", number, pulls)
	return PullSummary{}
}

func TestPullListEnrichesRowsAndCounts(t *testing.T) {
	fake := newFakeGH(t)
	_, result := resolveWith(t, fake, map[string]any{"url": metaTestListURL})

	if result.Counts.Open != 26 || result.Counts.Closed != 20 {
		t.Fatalf("counts = %+v", result.Counts)
	}
	p := findPull(t, result.PullRequests, 24)
	if p.Additions != 10 || p.Deletions != 2 || p.Comments != 4 {
		t.Fatalf("line/comment counts = +%d -%d c%d", p.Additions, p.Deletions, p.Comments)
	}
	if p.TasksDone != 2 || p.TasksTotal != 3 {
		t.Fatalf("tasks = %d/%d, want 2/3 (\"not a task [x]\" is not a task)", p.TasksDone, p.TasksTotal)
	}
	if p.Checks.Passed != 1 || p.Checks.Failed != 1 || p.Checks.Pending != 1 || p.Checks.Total != 3 || len(p.Checks.Items) != 3 {
		t.Fatalf("checks = %+v", p.Checks)
	}
	if p.Checks.Items[1].Name != "lint" || p.Checks.Items[1].State != "failure" || p.Checks.Items[1].Detail != "lint failed" {
		t.Fatalf("check item = %+v", p.Checks.Items[1])
	}
	if p.HeadSHA != "h24" || p.BaseRef != "main" || p.HeadRef != "feat-24" {
		t.Fatalf("refs = %+v", p)
	}
}

func TestPullListRowsWithoutChecksHaveEmptyArrays(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{"url": metaTestListURL})
	decodePullResponse[PullResolveResult](t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("a row without checks must carry items: [], not null: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"counts":{"open":26,"closed":20}`) {
		t.Fatalf("counts shape: %s", rec.Body.String())
	}
}

func TestPullListStackPositionsFromGitHubStacks(t *testing.T) {
	fake := newFakeGH(t)
	fake.routes["GET repos/acme/widget/stacks"] = `[{"id":1,"number":3,"base":{"ref":"main","sha":"b"},"open":true,
	  "pull_requests":[
	    {"number":24,"title":"a","state":"open","head":{"ref":"feat-24","sha":"h24"},"base":{"ref":"main","sha":"b"}},
	    {"number":25,"title":"b","state":"open","head":{"ref":"feat-25","sha":"h25"},"base":{"ref":"feat-24","sha":"h24"}}]}]`
	_, result := resolveWith(t, fake, map[string]any{"url": metaTestListURL})

	if p := findPull(t, result.PullRequests, 24); p.StackPosition != 1 || p.StackSize != 2 {
		t.Fatalf("PR 24 stack = %d/%d", p.StackPosition, p.StackSize)
	}
	if p := findPull(t, result.PullRequests, 25); p.StackPosition != 2 || p.StackSize != 2 {
		t.Fatalf("PR 25 stack = %d/%d", p.StackPosition, p.StackSize)
	}
}

func TestPullListFactsFailureLeavesFieldsEmptyWithNotice(t *testing.T) {
	fake := newFakeGH(t)
	fake.factsDenied = true
	_, result := resolveWith(t, fake, map[string]any{"url": metaTestListURL})

	if len(result.PullRequests) != 2 {
		t.Fatalf("list must still load: %+v", result.PullRequests)
	}
	p := findPull(t, result.PullRequests, 24)
	if p.Additions != 0 || p.Checks.Total != 0 || p.Checks.Items == nil || p.TasksTotal != 0 {
		t.Fatalf("fields should be empty: %+v", p)
	}
	if result.Counts.Open != 26 {
		t.Fatalf("counts are a separate query and should survive: %+v", result.Counts)
	}
	if len(result.Notices) != 1 || !strings.Contains(result.Notices[0], "unavailable") {
		t.Fatalf("notices = %v", result.Notices)
	}
}

func TestPullListScopedUsesSearchAndSearchCounts(t *testing.T) {
	fake := newFakeGH(t)
	app := metaTestServer(t, fake)
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{"url": metaTestListURL, "scope": "authored"})
	result := decodePullResponse[PullResolveResult](t, rec, http.StatusOK)

	sawOpenAuthored := false
	for _, c := range fake.calls {
		if strings.HasPrefix(c.Path, "search/issues") && strings.Contains(c.Args[len(c.Args)-1], "is%3Aopen") && strings.Contains(c.Args[len(c.Args)-1], "author%3A%40me") {
			sawOpenAuthored = true
		}
	}
	if !sawOpenAuthored {
		t.Fatalf("no open+authored search issued; calls = %v", fake.calls)
	}
	numbers := []int{}
	for _, p := range result.PullRequests {
		numbers = append(numbers, p.Number)
	}
	if !slices.Equal(numbers, []int{24, 25}) {
		t.Fatalf("scoped rows = %v", numbers)
	}
	if p := findPull(t, result.PullRequests, 24); p.HeadSHA != "h24" || p.Additions != 10 || p.Author != "me" {
		t.Fatalf("scoped row = %+v", p)
	}
	if result.Counts.Open != 2 || result.Counts.Closed != 1 {
		t.Fatalf("scoped counts = %+v, want search totals 2/1", result.Counts)
	}
}

func TestPullListScopeValidation(t *testing.T) {
	app := metaTestServer(t, newFakeGH(t))

	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{"url": metaTestListURL, "scope": "everyone"})
	if status, code := pullErrorResponse(t, rec); status != http.StatusBadRequest || code != "invalid_scope" {
		t.Fatalf("bad scope: status=%d code=%s", status, code)
	}

	rec = pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{"url": "https://github.com/acme/widget/stacks", "scope": "assigned"})
	if status, code := pullErrorResponse(t, rec); status != http.StatusBadRequest || code != "invalid_scope" {
		t.Fatalf("scope on stacks: status=%d code=%s", status, code)
	}
}

func TestPullListScopeNeedsListProvider(t *testing.T) {
	fake := &fakePullProvider{}
	app, _ := newPullProviderTestServer(t, fake)
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/resolve", map[string]any{"url": metaTestListURL, "scope": "review-requested"})
	if status, _ := pullErrorResponse(t, rec); status != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", status)
	}
}

func TestPullListTaskCounts(t *testing.T) {
	cases := []struct {
		body        string
		done, total int
	}{
		{"", 0, 0},
		{"- [ ] a\n- [x] b\n  - [X] nested\n* [ ] c", 2, 4},
		{"text [x] inline\n1. [x] numbered is not a task", 0, 0},
		{"+ [x] plus bullet", 1, 1},
	}
	for _, tc := range cases {
		if done, total := taskCounts(tc.body); done != tc.done || total != tc.total {
			t.Fatalf("taskCounts(%q) = %d/%d, want %d/%d", tc.body, done, total, tc.done, tc.total)
		}
	}
}

func TestPullSearchQueryAndScopeQualifiers(t *testing.T) {
	if got := pullSearchQuery("acme", "widget", "open", "author:@me"); got != "repo:acme/widget is:pr is:open author:@me" {
		t.Fatalf("query = %q", got)
	}
	if got := pullSearchQuery("acme", "widget", "all", ""); got != "repo:acme/widget is:pr" {
		t.Fatalf("all-state query = %q", got)
	}
	for scope, want := range map[string]string{
		"":                 "",
		" Authored ":       "author:@me",
		"assigned":         "assignee:@me",
		"involves":         "involves:@me",
		"review-requested": "review-requested:@me",
	} {
		got, err := pullScopeQualifier(scope)
		if err != nil || got != want {
			t.Fatalf("scope %q = %q err=%v, want %q", scope, got, err, want)
		}
	}
}
