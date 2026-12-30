package server

import (
	"context"
	"errors"
	"fmt"
	"github.com/mohammed-io/gitlayers/internal/legacy"
	"go.laravel.com/web"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mohammed-io/gitlayers/internal/store"
)

// Large pull requests. GitHub refuses the single diff endpoint for PRs with
// more than 300 changed files (HTTP 406). Opening such a PR starts a background
// job instead: a bare partial clone per repository and a detached worktree at
// the PR head, both under gitlayers's own cache directory. The diff is
// merge-base(base, head)..head and then flows through the same snapshot,
// project and session code as every other PR. No user repository is touched.

const (
	pullSingleDiffMaxFiles = 300
	largePullRetention     = 14 * 24 * time.Hour

	largePullRunning = "running"
	largePullDone    = "done"
	largePullFailed  = "failed"

	largeStepPending = "pending"
	largeStepRunning = "running"
	largeStepDone    = "done"
	largeStepFailed  = "failed"
)

const (
	largeStepCache = iota
	largeStepFetch
	largeStepWorktree
	largeStepDiff
	largeStepSnapshot
)

var largePullStepDefs = []struct{ id, label string }{
	{"cache", "Prepare repository cache"},
	{"fetch", "Fetch base and pull request head"},
	{"worktree", "Check out pull request head"},
	{"diff", "Build merge-base diff"},
	{"snapshot", "Store snapshot and open project"},
}

// largePullState is per-server state: the cache root and test seams, the
// in-memory jobs, and the lock that serialises registry rewrites.
type largePullState struct {
	mu       sync.Mutex
	root     string
	remote   func(owner, repo string) string
	jobs     map[string]*largePullJob
	active   map[string]string // pull key -> running job id
	registry sync.Mutex
}

var largePullStates sync.Map // map[*Server]*largePullState

func largePullStateFor(s *Server) *largePullState {
	if v, ok := largePullStates.Load(s); ok {
		return v.(*largePullState)
	}
	actual, _ := largePullStates.LoadOrStore(s, &largePullState{
		jobs:   map[string]*largePullJob{},
		active: map[string]string{},
	})
	return actual.(*largePullState)
}

// WithLargePullCache overrides the cache directory (tests).
func WithLargePullCache(dir string) Option {
	return func(s *Server) {
		st := largePullStateFor(s)
		st.mu.Lock()
		st.root = dir
		st.mu.Unlock()
	}
}

// WithLargePullRemote overrides the git remote URL for owner/repo (tests).
func WithLargePullRemote(fn func(owner, repo string) string) Option {
	return func(s *Server) {
		st := largePullStateFor(s)
		st.mu.Lock()
		st.remote = fn
		st.mu.Unlock()
	}
}

// largePullRoot is the cache directory: <UserCacheDir>/gitlayers/large-pulls.
func (s *Server) largePullRoot() (string, error) {
	st := largePullStateFor(s)
	st.mu.Lock()
	root := st.root
	st.mu.Unlock()
	if root != "" {
		return filepath.Abs(root)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve user cache directory: %w", err)
	}
	return filepath.Join(legacy.Dir(cache), "large-pulls"), nil
}

func (s *Server) largePullRemoteURL(owner, repo string) string {
	st := largePullStateFor(s)
	st.mu.Lock()
	fn := st.remote
	st.mu.Unlock()
	if fn != nil {
		return fn(owner, repo)
	}
	return fmt.Sprintf("https://github.com/%s/%s.git", owner, repo)
}

func registerLargePullRoutes(s *Server) {
	s.mux.HandleFunc("GET /api/pulls/jobs/{id}", s.handleLargePullJob)
	s.mux.HandleFunc("DELETE /api/pulls/jobs/{id}", s.handleLargePullJobCancel)
	s.mux.HandleFunc("GET /api/pulls/worktrees", s.handleLargePullWorktrees)
	s.mux.HandleFunc("DELETE /api/pulls/worktrees/{id}", s.handleLargePullWorktreeDelete)
}

// ---- open-path hook -------------------------------------------------------

// largePullOpen is what the open handler knows once metadata is read.
type largePullOpen struct {
	Provider   PullProvider
	Target     PullTarget
	Detail     PullDetail
	Membership StackMembership
	Stack      *PullStack
	Support    StackSupport
}

// readPullOpenDiff returns the diff for an open request, or a job id when the
// PR must be checked out locally instead. Only GitHub's 406 (or a PR over the
// file threshold) starts a job. The single-diff read goes straight to the
// endpoint so the 406 is seen here rather than absorbed by a fallback.
func (s *Server) readPullOpenDiff(ctx context.Context, in largePullOpen) (string, string, error) {
	if in.Detail.ChangedFiles > pullSingleDiffMaxFiles {
		id, err := s.startLargePullJob(in)
		return "", id, err
	}
	diff, err := singlePullDiff(ctx, in.Provider, in.Target)
	if isDiffRefused(err) {
		id, jobErr := s.startLargePullJob(in)
		return "", id, jobErr
	}
	return diff, "", err
}

func singlePullDiff(ctx context.Context, provider PullProvider, target PullTarget) (string, error) {
	if c, ok := provider.(pullAPIGetter); ok {
		path := fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(target.Owner), url.PathEscape(target.Repo), target.Number)
		data, err := c.apiGet(ctx, path, nil, pullDiffAccept, maxPullDiffBytes)
		return string(data), err
	}
	return provider.GetPullDiff(ctx, target.Owner, target.Repo, target.Number)
}

// isDiffRefused reports GitHub's HTTP 406 for a single diff over 300 files.
func isDiffRefused(err error) bool {
	var pe *PullProviderError
	return errors.As(err, &pe) && pe.Status == http.StatusNotAcceptable
}

// ---- jobs -----------------------------------------------------------------

type largePullStep struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Status  string `json:"status"`
	Percent *int   `json:"percent,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

type largePullJobView struct {
	State   string          `json:"state"`
	Steps   []largePullStep `json:"steps"`
	Project *Project        `json:"project,omitempty"`
	Error   string          `json:"error,omitempty"`
}

type largePullJob struct {
	id     string
	key    string
	mu     sync.Mutex
	view   largePullJobView
	cancel context.CancelFunc
}

func (j *largePullJob) snapshot() largePullJobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := j.view
	out.Steps = append([]largePullStep(nil), j.view.Steps...)
	return out
}

func (j *largePullJob) update(fn func(v *largePullJobView)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	fn(&j.view)
}

// runStep marks step i running, runs fn with a progress reporter, and records
// done or failed. Returns fn's error.
func (j *largePullJob) runStep(i int, fn func(report func(label string, pct int)) error) error {
	j.update(func(v *largePullJobView) { v.Steps[i].Status = largeStepRunning })
	report := func(label string, pct int) {
		j.update(func(v *largePullJobView) {
			p := pct
			v.Steps[i].Percent = &p
			v.Steps[i].Detail = label
		})
	}
	err := fn(report)
	j.update(func(v *largePullJobView) {
		if err != nil {
			v.Steps[i].Status = largeStepFailed
			v.Steps[i].Detail = err.Error()
			return
		}
		v.Steps[i].Status = largeStepDone
		if v.Steps[i].Percent != nil {
			full := 100
			v.Steps[i].Percent = &full
		}
	})
	return err
}

func newLargePullView() largePullJobView {
	steps := make([]largePullStep, 0, len(largePullStepDefs))
	for _, def := range largePullStepDefs {
		steps = append(steps, largePullStep{ID: def.id, Label: def.label, Status: largeStepPending})
	}
	return largePullJobView{State: largePullRunning, Steps: steps}
}

// startLargePullJob starts the checkout job, or returns the running job for
// the same PR so a double click never checks out twice.
func (s *Server) startLargePullJob(in largePullOpen) (string, error) {
	if _, err := s.largePullRoot(); err != nil {
		return "", newPullClientError(http.StatusInternalServerError, "workspace_error", err.Error())
	}
	key := largePullKey(in.Target.Owner, in.Target.Repo, in.Target.Number)
	st := largePullStateFor(s)
	st.mu.Lock()
	defer st.mu.Unlock()
	if id, ok := st.active[key]; ok {
		return id, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &largePullJob{id: newID(), key: key, cancel: cancel, view: newLargePullView()}
	st.jobs[job.id] = job
	st.active[key] = job.id
	go s.runLargePullJob(ctx, job, in)
	return job.id, nil
}

func largePullKey(owner, repo string, number int) string {
	return fmt.Sprintf("%s/%s#%d", strings.ToLower(owner), strings.ToLower(repo), number)
}

func (s *Server) runLargePullJob(ctx context.Context, job *largePullJob, in largePullOpen) {
	project, err := s.buildLargePullProject(ctx, job, in)
	st := largePullStateFor(s)
	st.mu.Lock()
	delete(st.active, job.key)
	st.mu.Unlock()
	job.update(func(v *largePullJobView) {
		if err != nil {
			v.State = largePullFailed
			v.Error = err.Error()
			if ctx.Err() != nil {
				v.Error = "cancelled"
			}
			return
		}
		v.State = largePullDone
		v.Project = &project
	})
	if err == nil {
		// The large checkout's snapshot is complete: generation may start.
		s.autoGenerateInBackground(project.ID, true)
	}
	job.cancel()
}

// buildLargePullProject runs the five steps and returns the project row the
// review UI opens. A worktree created by a failed run is removed again.
func (s *Server) buildLargePullProject(ctx context.Context, job *largePullJob, in largePullOpen) (project Project, err error) {
	if err := validLargePullTarget(in.Target); err != nil {
		return Project{}, err
	}
	root, err := s.largePullRoot()
	if err != nil {
		return Project{}, err
	}
	owner, repo := strings.ToLower(in.Target.Owner), strings.ToLower(in.Target.Repo)
	repoDir := largeRepoDir(root, owner, repo)
	wtPath := largeWorktreePath(root, owner, repo, in.Target.Number)

	if err := job.runStep(largeStepCache, func(report func(string, int)) error {
		if pathExists(repoDir) {
			return nil
		}
		return cloneBareRepo(ctx, s.largePullRemoteURL(owner, repo), repoDir, report)
	}); err != nil {
		return Project{}, err
	}

	if err := job.runStep(largeStepFetch, func(report func(string, int)) error {
		return fetchPullRefs(ctx, repoDir, in, report)
	}); err != nil {
		return Project{}, err
	}

	// A worktree this run created is removed again if a later step fails.
	defer func() {
		if err != nil {
			_ = removeLargeWorktreeDir(context.Background(), root, repoDir, wtPath)
		}
	}()
	if err := job.runStep(largeStepWorktree, func(report func(string, int)) error {
		if err := removeLargeWorktreeDir(ctx, root, repoDir, wtPath); err != nil {
			return err
		}
		return addLargeWorktree(ctx, repoDir, wtPath, in.Detail.Head.SHA, report)
	}); err != nil {
		return Project{}, err
	}

	var diff string
	if err := job.runStep(largeStepDiff, func(report func(string, int)) error {
		d, derr := mergeBaseDiff(ctx, repoDir, in.Detail.Base.SHA, in.Detail.Head.SHA)
		diff = d
		return derr
	}); err != nil {
		return Project{}, err
	}

	err = job.runStep(largeStepSnapshot, func(report func(string, int)) error {
		now := time.Now().UTC()
		workspace, _, _, werr := ensurePullWorkspace(pullWorkspaceRequest{
			Root:            filepath.Join(root, "snapshots"),
			Target:          in.Target,
			Provider:        in.Provider.Name(),
			Pull:            in.Detail,
			Stack:           in.Stack,
			StackMembership: in.Membership,
			StackSupport:    in.Support,
			RemoteDiff:      diff,
			FetchedAt:       now,
		})
		if werr != nil {
			return werr
		}
		row, rerr := s.registerProjectRow(ctx, workspace, store.ProjectPinned)
		if rerr != nil {
			return newPullClientError(http.StatusInternalServerError, "project_error", "register pull project: "+rerr.Error())
		}
		if _, _, serr := s.ensurePullSession(ctx, row.ID, workspace, in.Detail, diff, in.Provider.Name()); serr != nil {
			return serr
		}
		project = storeProject(row)
		return s.recordLargePullWorktree(root, owner, repo, in.Target.Number, row.ID, now)
	})
	if err != nil {
		return Project{}, err
	}
	return project, nil
}

func validLargePullTarget(t PullTarget) error {
	if !validPullOwner(t.Owner) || !validPullRepo(t.Repo) || t.Number <= 0 {
		return newPullClientError(http.StatusBadRequest, "invalid_url", "invalid GitHub owner, repository or number")
	}
	return nil
}

// ---- git steps ------------------------------------------------------------

// cloneBareRepo clones into a sibling temp directory and renames it into place,
// so an interrupted clone never leaves a half-built repository at dest.
func cloneBareRepo(ctx context.Context, remote, dest string, report func(string, int)) error {
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("create repository cache: %w", err)
	}
	tmp, err := os.MkdirTemp(parent, filepath.Base(dest)+".partial-*")
	if err != nil {
		return fmt.Errorf("create partial clone directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	target := filepath.Join(tmp, "repo.git")
	args := append(append([]string{}, largePullGitAuth...), "clone", "--bare", "--filter=blob:none", "--progress", remote, target)
	if _, err := runLargeGit(ctx, "", 0, report, args...); err != nil {
		return err
	}
	if err := os.Rename(target, dest); err != nil {
		return fmt.Errorf("publish repository cache: %w", err)
	}
	return nil
}

// fetchPullRefs fetches the PR head and the base branch, then checks that the
// head is still the SHA the PR metadata reported and that the base commit is
// present locally (fetching it by SHA when it is not reachable from the branch).
func fetchPullRefs(ctx context.Context, repoDir string, in largePullOpen, report func(string, int)) error {
	n := in.Target.Number
	if in.Detail.Head.SHA == "" || in.Detail.Base.SHA == "" {
		return newPullClientError(http.StatusBadGateway, "unknown_sha", "pull request metadata has no head or base SHA")
	}
	headRef := fmt.Sprintf("refs/gitlayers/pull/%d/head", n)
	refspecs := []string{fmt.Sprintf("+refs/pull/%d/head:%s", n, headRef)}
	if in.Detail.Base.Ref != "" {
		refspecs = append(refspecs, fmt.Sprintf("+refs/heads/%s:refs/gitlayers/base/%s", in.Detail.Base.Ref, in.Detail.Base.Ref))
	}
	args := append(append([]string{}, largePullGitAuth...), "fetch", "--filter=blob:none", "--progress", "origin")
	if _, err := runLargeGit(ctx, repoDir, 0, report, append(args, refspecs...)...); err != nil {
		return err
	}
	head, err := gitOutputTrimmed(ctx, repoDir, "rev-parse", "--verify", headRef+"^{commit}")
	if err != nil {
		return fmt.Errorf("resolve fetched pull request head: %w", err)
	}
	if head != in.Detail.Head.SHA {
		return newPullClientError(http.StatusConflict, "head_moved", "pull request head changed while fetching; reopen the pull request to retry")
	}
	if _, err := gitOutputTrimmed(ctx, repoDir, "cat-file", "-e", in.Detail.Base.SHA+"^{commit}"); err != nil {
		fetchBase := append(append([]string{}, largePullGitAuth...), "fetch", "--filter=blob:none", "origin", in.Detail.Base.SHA)
		if _, ferr := runLargeGit(ctx, repoDir, 0, report, fetchBase...); ferr != nil {
			return fmt.Errorf("fetch base commit %s: %w", in.Detail.Base.SHA, ferr)
		}
	}
	return nil
}

func addLargeWorktree(ctx context.Context, repoDir, wtPath, head string, report func(string, int)) error {
	if err := os.MkdirAll(filepath.Dir(wtPath), 0o700); err != nil {
		return fmt.Errorf("create worktree directory: %w", err)
	}
	args := append(append([]string{}, largePullGitAuth...), "worktree", "add", "--detach", wtPath, head)
	if _, err := runLargeGit(ctx, repoDir, 0, report, args...); err != nil {
		return err
	}
	got, err := gitOutputTrimmed(ctx, wtPath, "rev-parse", "HEAD")
	if err != nil {
		return fmt.Errorf("verify worktree head: %w", err)
	}
	if got != head {
		return fmt.Errorf("worktree is at %s, want %s", got, head)
	}
	return nil
}

// mergeBaseDiff is merge-base(base, head)..head, the diff GitHub shows for a PR.
func mergeBaseDiff(ctx context.Context, repoDir, baseSHA, headSHA string) (string, error) {
	mb, err := gitOutputTrimmed(ctx, repoDir, "merge-base", baseSHA, headSHA)
	if err != nil || mb == "" {
		return "", newPullClientError(http.StatusUnprocessableEntity, "no_merge_base", "pull request base and head have no merge base")
	}
	args := append(append([]string{}, largePullGitAuth...), "diff", "--no-ext-diff", "--no-color", "--unified=3", mb, headSHA, "--")
	diff, err := runLargeGit(ctx, repoDir, maxPullDiffBytes, nil, args...)
	if errors.Is(err, errOutputTooLarge) {
		return "", newPullClientError(http.StatusRequestEntityTooLarge, "diff_too_large", "pull request diff is too large")
	}
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(diff) == "" {
		return "", newPullClientError(http.StatusUnprocessableEntity, "empty_diff", "pull request has no reviewable diff")
	}
	return diff, nil
}

func pathExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// ---- paths ----------------------------------------------------------------

func largeRepoDir(root, owner, repo string) string {
	return filepath.Join(root, "repos", owner, repo+".git")
}

func largeWorktreePath(root, owner, repo string, number int) string {
	return filepath.Join(root, "worktrees", owner, fmt.Sprintf("%s-pr-%d", repo, number))
}

func largeSnapshotRoot(root string) string {
	return filepath.Join(root, "snapshots")
}

// ---- HTTP -----------------------------------------------------------------

func (s *Server) handleLargePullJob(r *web.Request) *web.Response {
	job, ok := s.largePullJob(r.PathValue("id"))
	if !ok {
		return writePullError(newPullClientError(http.StatusNotFound, "not_found", "pull job not found"))
	}
	return jsonResponse(http.StatusOK, job.snapshot())
}

// handleLargePullJobCancel cancels a running job. The worktree and clone it
// was building are cleaned up by the job itself.
func (s *Server) handleLargePullJobCancel(r *web.Request) *web.Response {
	job, ok := s.largePullJob(r.PathValue("id"))
	if !ok {
		return writePullError(newPullClientError(http.StatusNotFound, "not_found", "pull job not found"))
	}
	job.cancel()
	return jsonResponse(http.StatusOK, job.snapshot())
}

func (s *Server) largePullJob(id string) (*largePullJob, bool) {
	st := largePullStateFor(s)
	st.mu.Lock()
	defer st.mu.Unlock()
	job, ok := st.jobs[id]
	return job, ok
}
