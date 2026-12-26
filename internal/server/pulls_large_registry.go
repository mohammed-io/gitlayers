package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Persisted registry of checked-out large pull requests. It lives at
// <cache>/registry.json and records only identity and timestamps; paths are
// derived from owner, repo and number, so nothing outside the cache is ever
// recorded or deleted.

var errLargePullRefused = errors.New("refusing to delete outside the large-pull cache")

type largePullWorktree struct {
	ID         string    `json:"id"`
	Owner      string    `json:"owner"`
	Repo       string    `json:"repo"`
	Number     int       `json:"number"`
	ProjectID  string    `json:"projectId"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
}

type largePullWorktreeView struct {
	ID         string    `json:"id"`
	Repo       string    `json:"repo"`
	Number     int       `json:"number"`
	Path       string    `json:"path"`
	SizeBytes  int64     `json:"sizeBytes"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
	ProjectID  string    `json:"projectId"`
}

func largePullWorktreeID(owner, repo string, number int) string {
	return fmt.Sprintf("%s-%s-pr-%d", strings.ToLower(owner), strings.ToLower(repo), number)
}

func largeRegistryPath(root string) string {
	return filepath.Join(root, "registry.json")
}

func readLargePullRegistry(root string) ([]largePullWorktree, error) {
	data, err := os.ReadFile(largeRegistryPath(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read large-pull registry: %w", err)
	}
	var entries []largePullWorktree
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("decode large-pull registry: %w", err)
	}
	return entries, nil
}

// mutateLargePullRegistry rewrites the registry under the registry lock and
// returns the entries it stored.
func (s *Server) mutateLargePullRegistry(root string, fn func([]largePullWorktree) []largePullWorktree) ([]largePullWorktree, error) {
	st := largePullStateFor(s)
	st.registry.Lock()
	defer st.registry.Unlock()
	entries, err := readLargePullRegistry(root)
	if err != nil {
		return nil, err
	}
	next := fn(entries)
	if next == nil {
		next = []largePullWorktree{}
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writePullFileAtomic(largeRegistryPath(root), data, 0o600); err != nil {
		return nil, fmt.Errorf("write large-pull registry: %w", err)
	}
	return next, nil
}

// recordLargePullWorktree upserts the entry for a PR, keeping its first
// createdAt when the same PR is checked out again.
func (s *Server) recordLargePullWorktree(root, owner, repo string, number int, projectID string, now time.Time) error {
	id := largePullWorktreeID(owner, repo, number)
	_, err := s.mutateLargePullRegistry(root, func(entries []largePullWorktree) []largePullWorktree {
		created := now
		out := make([]largePullWorktree, 0, len(entries)+1)
		for _, e := range entries {
			if e.ID == id {
				if !e.CreatedAt.IsZero() {
					created = e.CreatedAt
				}
				continue
			}
			out = append(out, e)
		}
		return append(out, largePullWorktree{
			ID: id, Owner: strings.ToLower(owner), Repo: strings.ToLower(repo), Number: number,
			ProjectID: projectID, CreatedAt: created, LastUsedAt: now,
		})
	})
	return err
}

// insideLargePullRoot reports whether p, after resolving every symlink in its
// existing prefix, lies strictly inside the cache root.
func insideLargePullRoot(root, p string) (bool, error) {
	rootReal, err := filepath.EvalSymlinks(root)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	real, err := resolveExistingPrefix(p)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(rootReal, real)
	if err != nil {
		return false, nil
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel), nil
}

// resolveExistingPrefix resolves symlinks in the longest existing prefix of p
// and re-attaches the rest, so a path that does not exist yet still resolves.
func resolveExistingPrefix(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	var tail []string
	cur := abs
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			return filepath.Join(append([]string{real}, tail...)...), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

func guardLargePullPath(root, p string) error {
	ok, err := insideLargePullRoot(root, p)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s", errLargePullRefused, p)
	}
	return nil
}

// removeLargeWorktreeDir removes a worktree via git (so the bare repository
// forgets it) and then the directory itself. Both paths are checked first.
func removeLargeWorktreeDir(ctx context.Context, root, repoDir, wtPath string) error {
	if err := guardLargePullPath(root, wtPath); err != nil {
		return err
	}
	if pathExists(repoDir) {
		if err := guardLargePullPath(root, repoDir); err != nil {
			return err
		}
		_, _ = runLargeGit(ctx, repoDir, 0, nil, "worktree", "remove", "--force", wtPath)
		_, _ = runLargeGit(ctx, repoDir, 0, nil, "worktree", "prune")
	}
	return os.RemoveAll(wtPath)
}

// removeLargePullEntry deletes one checkout: worktree, snapshot, the bare clone
// when this was its last PR, the registry row and the project row.
func (s *Server) removeLargePullEntry(ctx context.Context, root string, e largePullWorktree) error {
	target := PullTarget{Kind: "pull", Owner: e.Owner, Repo: e.Repo, Number: e.Number}
	if err := validLargePullTarget(target); err != nil {
		return err
	}
	owner, repo := strings.ToLower(e.Owner), strings.ToLower(e.Repo)
	repoDir := largeRepoDir(root, owner, repo)
	wtPath := largeWorktreePath(root, owner, repo, e.Number)
	snapPath, err := pullWorkspacePath(largeSnapshotRoot(root), target)
	if err != nil {
		return err
	}
	for _, p := range []string{wtPath, snapPath} {
		if err := guardLargePullPath(root, p); err != nil {
			return err
		}
	}
	if err := removeLargeWorktreeDir(ctx, root, repoDir, wtPath); err != nil {
		return err
	}
	if err := os.RemoveAll(snapPath); err != nil {
		return fmt.Errorf("remove snapshot: %w", err)
	}
	remaining, err := s.mutateLargePullRegistry(root, func(entries []largePullWorktree) []largePullWorktree {
		return filterLargePull(entries, func(x largePullWorktree) bool { return x.ID != e.ID })
	})
	if err != nil {
		return err
	}
	sharesRepo := len(filterLargePull(remaining, func(x largePullWorktree) bool {
		return strings.EqualFold(x.Owner, owner) && strings.EqualFold(x.Repo, repo)
	})) > 0
	if !sharesRepo && !s.largeRepoBusy(owner, repo) && pathExists(repoDir) {
		if err := guardLargePullPath(root, repoDir); err != nil {
			return err
		}
		if err := os.RemoveAll(repoDir); err != nil {
			return fmt.Errorf("remove repository cache: %w", err)
		}
	}
	if e.ProjectID != "" {
		s.store.RemoveProject(e.ProjectID)
	}
	return nil
}

func filterLargePull(entries []largePullWorktree, keep func(largePullWorktree) bool) []largePullWorktree {
	out := make([]largePullWorktree, 0, len(entries))
	for _, e := range entries {
		if keep(e) {
			out = append(out, e)
		}
	}
	return out
}

// releaseLargePullsForProject runs when a project is closed in the UI.
func (s *Server) releaseLargePullsForProject(projectID string) {
	root, err := s.largePullRoot()
	if err != nil {
		return
	}
	entries, err := readLargePullRegistry(root)
	if err != nil {
		Log.Error("read large-pull registry", "err", err)
		return
	}
	for _, e := range entries {
		if e.ProjectID != projectID || s.largePullEntryBusy(e) {
			continue
		}
		if err := s.removeLargePullEntry(context.Background(), root, e); err != nil {
			Log.Error("release large pull checkout", "id", e.ID, "err", err)
		}
	}
}

// cleanupStaleLargePulls removes checkouts unused for longer than the
// retention window. It runs once at server start.
func cleanupStaleLargePulls(s *Server, now time.Time) {
	root, err := s.largePullRoot()
	if err != nil {
		return
	}
	entries, err := readLargePullRegistry(root)
	if err != nil {
		Log.Error("read large-pull registry", "err", err)
		return
	}
	for _, e := range entries {
		if now.Sub(e.LastUsedAt) <= largePullRetention || s.largePullEntryBusy(e) {
			continue
		}
		if err := s.removeLargePullEntry(context.Background(), root, e); err != nil {
			Log.Error("clean stale large pull checkout", "id", e.ID, "err", err)
		}
	}
}

// largePullEntryBusy reports whether a job is building this PR or its repo.
func (s *Server) largePullEntryBusy(e largePullWorktree) bool {
	return s.largeRepoBusy(e.Owner, e.Repo)
}

func (s *Server) largeRepoBusy(owner, repo string) bool {
	st := largePullStateFor(s)
	st.mu.Lock()
	defer st.mu.Unlock()
	prefix := strings.ToLower(owner) + "/" + strings.ToLower(repo) + "#"
	for key := range st.active {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

func dirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if info, ierr := d.Info(); ierr == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// ---- HTTP -----------------------------------------------------------------

func (s *Server) handleLargePullWorktrees(w http.ResponseWriter, r *http.Request) {
	root, err := s.largePullRoot()
	if err != nil {
		writePullError(w, newPullClientError(http.StatusInternalServerError, "workspace_error", err.Error()))
		return
	}
	entries, err := readLargePullRegistry(root)
	if err != nil {
		writePullError(w, newPullClientError(http.StatusInternalServerError, "registry_error", err.Error()))
		return
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].CreatedAt.Before(entries[j].CreatedAt) })
	views := make([]largePullWorktreeView, 0, len(entries))
	for _, e := range entries {
		views = append(views, s.largePullWorktreeView(root, e))
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) largePullWorktreeView(root string, e largePullWorktree) largePullWorktreeView {
	owner, repo := strings.ToLower(e.Owner), strings.ToLower(e.Repo)
	wtPath := largeWorktreePath(root, owner, repo, e.Number)
	snapPath, _ := pullWorkspacePath(largeSnapshotRoot(root), PullTarget{Kind: "pull", Owner: owner, Repo: repo, Number: e.Number})
	return largePullWorktreeView{
		ID:         e.ID,
		Repo:       owner + "/" + repo,
		Number:     e.Number,
		Path:       wtPath,
		SizeBytes:  dirSize(wtPath) + dirSize(snapPath),
		CreatedAt:  e.CreatedAt,
		LastUsedAt: e.LastUsedAt,
		ProjectID:  e.ProjectID,
	}
}

func (s *Server) handleLargePullWorktreeDelete(w http.ResponseWriter, r *http.Request) {
	root, err := s.largePullRoot()
	if err != nil {
		writePullError(w, newPullClientError(http.StatusInternalServerError, "workspace_error", err.Error()))
		return
	}
	id := r.PathValue("id")
	entries, err := readLargePullRegistry(root)
	if err != nil {
		writePullError(w, newPullClientError(http.StatusInternalServerError, "registry_error", err.Error()))
		return
	}
	idx := -1
	for i, e := range entries {
		if e.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		writePullError(w, newPullClientError(http.StatusNotFound, "not_found", "pull worktree not found"))
		return
	}
	entry := entries[idx]
	if s.largePullEntryBusy(entry) {
		writePullError(w, newPullClientError(http.StatusConflict, "job_running", "a checkout job is running for this repository; cancel it first"))
		return
	}
	if err := s.removeLargePullEntry(r.Context(), root, entry); err != nil {
		if errors.Is(err, errLargePullRefused) {
			writePullError(w, newPullClientError(http.StatusConflict, "delete_refused", err.Error()))
			return
		}
		writePullError(w, newPullClientError(http.StatusInternalServerError, "delete_failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted", "id": id})
}
