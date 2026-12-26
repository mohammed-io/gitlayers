package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// largeRemote is a local bare repository standing in for GitHub. main holds
// the base commit; refs/pull/9/head holds a commit that adds feature.txt.
type largeRemote struct {
	url  string
	base string
	head string
}

func makeLargeRemote(t *testing.T) largeRemote {
	t.Helper()
	dir := t.TempDir()
	work := filepath.Join(dir, "work")
	remote := filepath.Join(dir, "remote.git")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, work, "git", "init", "-q", "-b", "main")
	run(t, work, "git", "config", "user.email", "test@example.com")
	run(t, work, "git", "config", "user.name", "Test User")
	run(t, work, "git", "config", "commit.gpgsign", "false")
	writeLargeFile(t, work, "base.txt", "base\n")
	run(t, work, "git", "add", ".")
	run(t, work, "git", "commit", "-q", "-m", "base")
	base := strings.TrimSpace(gitOut(t, work, "rev-parse", "HEAD"))

	run(t, work, "git", "checkout", "-q", "-b", "feature")
	writeLargeFile(t, work, "feature.txt", "feature one\nfeature two\n")
	run(t, work, "git", "add", ".")
	run(t, work, "git", "commit", "-q", "-m", "feature")
	head := strings.TrimSpace(gitOut(t, work, "rev-parse", "HEAD"))

	run(t, dir, "git", "init", "-q", "--bare", remote)
	run(t, remote, "git", "config", "uploadpack.allowFilter", "true")
	run(t, remote, "git", "config", "uploadpack.allowAnySHA1InWant", "true")
	run(t, work, "git", "push", "-q", remote, "main")
	run(t, work, "git", "push", "-q", remote, "feature:refs/pull/9/head")
	return largeRemote{url: "file://" + remote, base: base, head: head}
}

// dir is the bare remote's path, usable for diffs over its objects.
func (r largeRemote) dir() string {
	return strings.TrimPrefix(r.url, "file://")
}

func writeLargeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runLargeGit(context.Background(), dir, 0, nil, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

type largeTestEnv struct {
	app   *Server
	cache string
	fake  *fakePullProvider
	rem   largeRemote
}

func newLargeTestEnv(t *testing.T, changedFiles int) largeTestEnv {
	t.Helper()
	rem := makeLargeRemote(t)
	cache := t.TempDir()
	fake := &fakePullProvider{
		name: "gh",
		detail: PullDetail{
			Number:       9,
			Title:        "Big change",
			State:        "open",
			URL:          "https://github.com/acme/widget/pull/9",
			Head:         PullRef{Ref: "feature", SHA: rem.head},
			Base:         PullRef{Ref: "main", SHA: rem.base},
			ChangedFiles: changedFiles,
		},
		diffErr: newPullProviderError(http.StatusNotAcceptable, "Sorry, the diff exceeded the maximum number of files (300).", false),
	}
	app := newTestServer(t, makeRepo(t),
		WithPullProvider(fake),
		WithPullWorkspaceRoot(t.TempDir()),
		WithLargePullCache(cache),
		WithLargePullRemote(func(owner, repo string) string { return rem.url }),
	)
	app.registerPullRoutes()
	return largeTestEnv{app: app, cache: cache, fake: fake, rem: rem}
}

type largeJobResponse struct {
	State string `json:"state"`
	Steps []struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Percent *int   `json:"percent"`
	} `json:"steps"`
	Project *Project `json:"project"`
	Error   string   `json:"error"`
}

type largeWorktreeResponse struct {
	ID        string `json:"id"`
	Repo      string `json:"repo"`
	Number    int    `json:"number"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	ProjectID string `json:"projectId"`
}

func openLargePull(t *testing.T, app *Server) *httptest.ResponseRecorder {
	t.Helper()
	return pullRequest(t, app, http.MethodPost, "/api/pulls/open", map[string]any{"url": "https://github.com/acme/widget/pull/9"})
}

func waitLargeJob(t *testing.T, app *Server, id string) largeJobResponse {
	t.Helper()
	for i := 0; i < 1000; i++ {
		rec := pullRequest(t, app, http.MethodGet, "/api/pulls/jobs/"+id, nil)
		job := decodePullResponse[largeJobResponse](t, rec, http.StatusOK)
		if job.State != largePullRunning {
			return job
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish", id)
	return largeJobResponse{}
}

func jobIDFrom(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	body := decodePullResponse[map[string]string](t, rec, http.StatusAccepted)
	if body["jobId"] == "" {
		t.Fatalf("202 without jobId: %s", rec.Body.String())
	}
	return body["jobId"]
}

func listWorktrees(t *testing.T, app *Server) []largeWorktreeResponse {
	t.Helper()
	return decodePullResponse[[]largeWorktreeResponse](t, pullRequest(t, app, http.MethodGet, "/api/pulls/worktrees", nil), http.StatusOK)
}

func TestLargePullOpenOn406StartsJobAndCheckoutMatchesMergeBaseDiff(t *testing.T) {
	env := newLargeTestEnv(t, 5)
	id := jobIDFrom(t, openLargePull(t, env.app))
	job := waitLargeJob(t, env.app, id)
	if job.State != largePullDone || job.Project == nil || job.Error != "" {
		t.Fatalf("job = %+v, want done with project", job)
	}
	if len(job.Steps) != len(largePullStepDefs) {
		t.Fatalf("steps = %d, want %d", len(job.Steps), len(largePullStepDefs))
	}
	for _, step := range job.Steps {
		if step.Status != largeStepDone {
			t.Fatalf("step %s = %s, want done", step.ID, step.Status)
		}
	}

	stored, err := os.ReadFile(pullDiffPath(job.Project.RepoPath))
	if err != nil {
		t.Fatalf("read snapshot diff: %v", err)
	}
	want := gitOut(t, env.rem.dir(), "diff", "--no-ext-diff", "--no-color", "--unified=3", env.rem.base, env.rem.head, "--")
	if string(stored) != want {
		t.Fatalf("snapshot diff differs from merge-base diff:\n%s\nwant:\n%s", stored, want)
	}

	wts := listWorktrees(t, env.app)
	if len(wts) != 1 || wts[0].Repo != "acme/widget" || wts[0].Number != 9 || wts[0].ProjectID != job.Project.ID {
		t.Fatalf("worktrees = %+v", wts)
	}
	if !pathExists(wts[0].Path) || !strings.HasPrefix(wts[0].Path, env.cache) {
		t.Fatalf("worktree %q missing or outside cache %q", wts[0].Path, env.cache)
	}
	if got := strings.TrimSpace(gitOut(t, wts[0].Path, "rev-parse", "HEAD")); got != env.rem.head {
		t.Fatalf("worktree HEAD = %s, want %s", got, env.rem.head)
	}
}

func TestLargePullOpenOver300FilesSkipsSingleDiff(t *testing.T) {
	env := newLargeTestEnv(t, 301)
	env.fake.diffErr = nil
	id := jobIDFrom(t, openLargePull(t, env.app))
	if job := waitLargeJob(t, env.app, id); job.State != largePullDone {
		t.Fatalf("job = %+v", job)
	}
	for _, call := range env.fake.calls {
		if strings.HasPrefix(call, "diff:") {
			t.Fatalf("single diff requested for a 301-file PR: %v", env.fake.calls)
		}
	}
}

func TestSmallPullKeepsSingleDiffPath(t *testing.T) {
	env := newLargeTestEnv(t, 3)
	env.fake.diffErr = nil
	env.fake.diff = gitOut(t, env.rem.dir(), "diff", "--no-ext-diff", "--no-color", "--unified=3", env.rem.base, env.rem.head, "--")
	rec := openLargePull(t, env.app)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if len(listWorktrees(t, env.app)) != 0 {
		t.Fatal("small PR created a checkout")
	}
}

func TestLargePullJobFailsWhenHeadMoved(t *testing.T) {
	env := newLargeTestEnv(t, 5)
	env.fake.detail.Head.SHA = strings.Repeat("a", 40)
	id := jobIDFrom(t, openLargePull(t, env.app))
	job := waitLargeJob(t, env.app, id)
	if job.State != largePullFailed || !strings.Contains(job.Error, "head changed") {
		t.Fatalf("job = %+v, want failed head change", job)
	}
	if len(listWorktrees(t, env.app)) != 0 {
		t.Fatal("failed job registered a checkout")
	}
}

func TestLargePullJobNotFound(t *testing.T) {
	env := newLargeTestEnv(t, 5)
	rec := pullRequest(t, env.app, http.MethodGet, "/api/pulls/jobs/missing", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func checkoutOfFirstWorktree(t *testing.T, env largeTestEnv) (largeJobResponse, largeWorktreeResponse) {
	t.Helper()
	job := waitLargeJob(t, env.app, jobIDFrom(t, openLargePull(t, env.app)))
	if job.State != largePullDone {
		t.Fatalf("job = %+v", job)
	}
	wts := listWorktrees(t, env.app)
	if len(wts) != 1 {
		t.Fatalf("worktrees = %+v", wts)
	}
	return job, wts[0]
}

func TestLargePullWorktreeDeleteRemovesCheckoutSnapshotAndProject(t *testing.T) {
	env := newLargeTestEnv(t, 5)
	job, wt := checkoutOfFirstWorktree(t, env)
	snapshot := job.Project.RepoPath

	rec := pullRequest(t, env.app, http.MethodDelete, "/api/pulls/worktrees/"+wt.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d: %s", rec.Code, rec.Body.String())
	}
	if pathExists(wt.Path) || pathExists(snapshot) || pathExists(largeRepoDir(env.cache, "acme", "widget")) {
		t.Fatalf("checkout left behind: worktree=%v snapshot=%v repo=%v",
			pathExists(wt.Path), pathExists(snapshot), pathExists(largeRepoDir(env.cache, "acme", "widget")))
	}
	if _, ok := env.app.project(job.Project.ID); ok {
		t.Fatal("project row survived worktree delete")
	}
	if got := listWorktrees(t, env.app); len(got) != 0 {
		t.Fatalf("registry = %+v, want empty", got)
	}
}

func TestLargePullWorktreeDeleteRefusesSymlinkOutsideCache(t *testing.T) {
	env := newLargeTestEnv(t, 5)
	_, wt := checkoutOfFirstWorktree(t, env)

	outside := t.TempDir()
	keep := filepath.Join(outside, "keep.txt")
	writeLargeFile(t, outside, "keep.txt", "do not delete")
	if err := os.RemoveAll(wt.Path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, wt.Path); err != nil {
		t.Fatal(err)
	}

	rec := pullRequest(t, env.app, http.MethodDelete, "/api/pulls/worktrees/"+wt.ID, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("file outside cache was deleted: %v", err)
	}
	if got := listWorktrees(t, env.app); len(got) != 1 {
		t.Fatalf("refused delete changed the registry: %+v", got)
	}
}

func TestLargePullWorktreeDeleteIsOriginGuarded(t *testing.T) {
	env := newLargeTestEnv(t, 5)
	_, wt := checkoutOfFirstWorktree(t, env)
	guarded := withRequestGuards("127.0.0.1", "55492", env.app.Handler())

	req := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:55492/api/pulls/worktrees/"+wt.ID, nil)
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	guarded.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin delete status = %d, want 403", rec.Code)
	}
	if !pathExists(wt.Path) {
		t.Fatal("cross-origin delete removed the checkout")
	}
}

func TestCleanupRemovesCheckoutsUnusedForFourteenDays(t *testing.T) {
	env := newLargeTestEnv(t, 5)
	_, wt := checkoutOfFirstWorktree(t, env)

	cleanupStaleLargePulls(env.app, time.Now().Add(-time.Hour))
	if !pathExists(wt.Path) {
		t.Fatal("recent checkout was cleaned up")
	}

	cleanupStaleLargePulls(env.app, time.Now().Add(largePullRetention+time.Hour))
	if pathExists(wt.Path) {
		t.Fatal("checkout unused for more than 14 days survived cleanup")
	}
	if got := listWorktrees(t, env.app); len(got) != 0 {
		t.Fatalf("registry = %+v, want empty", got)
	}
}

func TestProjectCloseReleasesCheckout(t *testing.T) {
	env := newLargeTestEnv(t, 5)
	job, wt := checkoutOfFirstWorktree(t, env)

	rec := pullRequest(t, env.app, http.MethodDelete, "/api/projects/"+job.Project.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("close status = %d: %s", rec.Code, rec.Body.String())
	}
	if pathExists(wt.Path) {
		t.Fatal("closing the project left its worktree behind")
	}
	if got := listWorktrees(t, env.app); len(got) != 0 {
		t.Fatalf("registry = %+v, want empty", got)
	}
}

func TestParseGitProgress(t *testing.T) {
	cases := []struct {
		line  string
		label string
		pct   int
		ok    bool
	}{
		{"Receiving objects:  45% (1234/2700), 12.00 MiB | 3.00 MiB/s", "Receiving objects", 45, true},
		{"remote: Compressing objects: 100% (5/5), done.", "Compressing objects", 100, true},
		{"Updating files:   7% (100/1400)", "Updating files", 7, true},
		{"Enumerating objects: 2300, done.", "", 0, false},
		{"Cloning into 'x'...", "", 0, false},
		{"Receiving objects: 140% (1/1)", "", 0, false},
	}
	for _, tc := range cases {
		label, pct, ok := parseGitProgress(tc.line)
		if ok != tc.ok || label != tc.label || pct != tc.pct {
			t.Fatalf("parseGitProgress(%q) = (%q, %d, %v), want (%q, %d, %v)", tc.line, label, pct, ok, tc.label, tc.pct, tc.ok)
		}
	}
}

func TestInsideLargePullRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "worktrees"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		path string
		want bool
	}{
		{"nested existing", filepath.Join(root, "worktrees"), true},
		{"nested not yet created", filepath.Join(root, "worktrees", "a", "b"), true},
		{"root itself", root, false},
		{"parent of root", filepath.Dir(root), false},
		{"dotdot escape", filepath.Join(root, "..", filepath.Base(outside)), false},
		{"symlink escape", filepath.Join(root, "escape", "x"), false},
	}
	for _, tc := range cases {
		got, err := insideLargePullRoot(root, tc.path)
		if err != nil || got != tc.want {
			t.Fatalf("%s: insideLargePullRoot = %v, %v; want %v", tc.name, got, err, tc.want)
		}
	}
}
