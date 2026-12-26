package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mohammed-io/letsreview/internal/gitdiff"
	"github.com/mohammed-io/letsreview/internal/layergen"
)

// A pull request project is a read-only snapshot of the remote diff. The
// workspace directory holds only `.letsreview/pull.json` (manifest) and
// `.letsreview/pull.diff` (the GitHub diff, byte for byte). No git repository
// is created or read there: every diff, stack, session and pipeline input for
// the project comes from the stored diff.

const (
	pullManifestKind    = "letsreview.pull"
	pullManifestVersion = 2
	pullSnapshotDirName = ".letsreview"
	pullManifestFile    = "pull.json"
	pullDiffFile        = "pull.diff"
)

// errPullSnapshotTampered means the stored diff no longer matches the hash its
// manifest recorded. The snapshot is never served in that state.
var errPullSnapshotTampered = errors.New("stored pull request diff does not match its manifest; reopen the pull request to rebuild the snapshot")

type pullWorkspaceRequest struct {
	Root            string
	Target          PullTarget
	Provider        string
	Pull            PullDetail
	Stack           *PullStack
	StackMembership StackMembership
	StackSupport    StackSupport
	RemoteDiff      string
	FetchedAt       time.Time
}

// pullProjectManifest records what a snapshot was built from. RemoteDiffHash
// is the hash of the diff GitHub returned; StoredDiffHash is the hash of the
// pull.diff bytes on disk. Reuse and serving check both, independently.
type pullProjectManifest struct {
	Kind            string          `json:"kind"`
	Version         int             `json:"version"`
	Provider        string          `json:"provider"`
	Target          PullTarget      `json:"target"`
	Pull            PullDetail      `json:"pull"`
	Stack           *PullStack      `json:"stack,omitempty"`
	StackMembership StackMembership `json:"stackMembership"`
	StackSupport    StackSupport    `json:"stackSupport"`
	FetchedAt       time.Time       `json:"fetchedAt"`
	RemoteDiffHash  string          `json:"remoteDiffHash"`
	StoredDiffHash  string          `json:"storedDiffHash"`
	Branch          string          `json:"branch"`
}

var pullWorkspaceLocks sync.Map // map[string]*sync.Mutex

func lockPullWorkspace(path string) func() {
	v, _ := pullWorkspaceLocks.LoadOrStore(path, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func pullWorkspacePath(root string, target PullTarget) (string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve pull workspace root: %w", err)
	}
	if !validPullOwner(target.Owner) || !validPullRepo(target.Repo) {
		return "", errors.New("invalid GitHub owner or repository")
	}
	if target.Number <= 0 {
		return "", errors.New("invalid pull request number")
	}
	name := fmt.Sprintf("%s-pr-%d", strings.ToLower(target.Repo), target.Number)
	dir := filepath.Join(rootAbs, "github.com", strings.ToLower(target.Owner), name)
	rel, err := filepath.Rel(rootAbs, dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("pull workspace path escapes the workspace root")
	}
	return dir, nil
}

func pullManifestPath(workspace string) string {
	return filepath.Join(workspace, pullSnapshotDirName, pullManifestFile)
}

func pullDiffPath(workspace string) string {
	return filepath.Join(workspace, pullSnapshotDirName, pullDiffFile)
}

// isPullWorkspace reports whether repoPath is a PR snapshot project.
func isPullWorkspace(repoPath string) bool {
	_, ok := readPullProjectManifest(repoPath)
	return ok
}

func readPullProjectManifest(workspace string) (pullProjectManifest, bool) {
	data, err := os.ReadFile(pullManifestPath(workspace))
	if err != nil {
		return pullProjectManifest{}, false
	}
	var m pullProjectManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return pullProjectManifest{}, false
	}
	if m.Kind != pullManifestKind || m.Version != pullManifestVersion || m.Target.Kind != "pull" || m.Target.Number <= 0 {
		return pullProjectManifest{}, false
	}
	if m.RemoteDiffHash == "" || m.StoredDiffHash == "" {
		return pullProjectManifest{}, false
	}
	return m, true
}

// readVerifiedPullDiff returns the stored diff only when its bytes still hash
// to the manifest's recorded value.
func readVerifiedPullDiff(workspace string, m pullProjectManifest) (string, error) {
	data, err := os.ReadFile(pullDiffPath(workspace))
	if err != nil {
		return "", fmt.Errorf("read stored pull request diff: %w", err)
	}
	if sha256String(string(data)) != m.StoredDiffHash {
		return "", errPullSnapshotTampered
	}
	return string(data), nil
}

// rawDiffForProject is the unified diff a project is reviewed under. A pull
// request snapshot serves its verified stored diff; every other project reads
// git. Callers never run git against a snapshot workspace.
func rawDiffForProject(ctx context.Context, repoPath string, req gitdiff.Request) (string, error) {
	if m, ok := readPullProjectManifest(repoPath); ok {
		return readVerifiedPullDiff(repoPath, m)
	}
	req.RepoPath = repoPath
	return gitdiff.Raw(ctx, req)
}

// withSnapshotDiffFile points pipeline options at a snapshot's stored diff so
// the pipeline reviews the remote diff instead of asking git. The stored bytes
// are verified first: a tampered snapshot never reaches an AI pass. Non-pull
// projects come back unchanged.
func withSnapshotDiffFile(repoPath string, opts layergen.Options) (layergen.Options, error) {
	m, ok := readPullProjectManifest(repoPath)
	if !ok {
		return opts, nil
	}
	if _, err := readVerifiedPullDiff(repoPath, m); err != nil {
		return opts, err
	}
	opts.DiffFile = pullDiffPath(repoPath)
	return opts, nil
}

// safePullDiffPath rejects file paths that are absolute, traverse upward,
// contain control or backslash characters, or name git internals. Paths are
// never written to disk, but they are shown in the review UI.
func safePullDiffPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("empty file path")
	}
	if strings.ContainsRune(p, '\x00') || strings.Contains(p, "\\") {
		return "", errors.New("unsafe character in file path")
	}
	if strings.HasPrefix(p, "/") || filepath.IsAbs(p) {
		return "", errors.New("absolute file path")
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", errors.New("path traversal in file path")
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == "" || seg == "." || seg == ".." || seg == ".git" {
			return "", fmt.Errorf("unsafe path segment in %q", p)
		}
	}
	return clean, nil
}

func validatePullDiffPaths(files []gitdiff.File) error {
	for _, f := range files {
		for _, p := range []string{f.Path, f.OldPath} {
			if p == "" {
				continue
			}
			if _, err := safePullDiffPath(p); err != nil {
				return newPullClientError(http.StatusUnprocessableEntity, "invalid_diff", "unsafe file path in pull request diff: "+err.Error())
			}
		}
	}
	return nil
}

func writePullFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// writePullManifest rewrites only the manifest. The stored diff is immutable
// once written, so metadata refreshes never touch it.
func writePullManifest(workspace string, m pullProjectManifest) error {
	m.Kind = pullManifestKind
	m.Version = pullManifestVersion
	encoded, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writePullFileAtomic(pullManifestPath(workspace), encoded, 0o644)
}

// writePullSnapshot writes the diff first and the manifest last, so a manifest
// never points at a diff that was not written.
func writePullSnapshot(workspace string, m pullProjectManifest, rawDiff string) error {
	if err := writePullFileAtomic(pullDiffPath(workspace), []byte(rawDiff), 0o644); err != nil {
		return err
	}
	return writePullManifest(workspace, m)
}

// ensurePullWorkspace stores the remote diff as the project's snapshot. An
// existing snapshot is reused only when its stored bytes equal the diff GitHub
// just returned; otherwise the snapshot is rebuilt in a sibling directory and
// swapped in.
func ensurePullWorkspace(req pullWorkspaceRequest) (workspace, branch string, reused bool, err error) {
	workspace, err = pullWorkspacePath(req.Root, req.Target)
	if err != nil {
		return "", "", false, newPullClientError(http.StatusBadRequest, "invalid_workspace", err.Error())
	}
	files := gitdiff.ParseUnified(req.RemoteDiff)
	if len(files) == 0 {
		return "", "", false, newPullClientError(http.StatusUnprocessableEntity, "unsupported_diff", "pull request diff contains no parseable file sections")
	}
	if err := validatePullDiffPaths(files); err != nil {
		return "", "", false, err
	}
	branch = fmt.Sprintf("pull-%d", req.Target.Number)
	unlock := lockPullWorkspace(workspace)
	defer unlock()

	remoteHash := sha256String(req.RemoteDiff)
	manifest := pullProjectManifest{
		Provider:        req.Provider,
		Target:          req.Target,
		Pull:            req.Pull,
		Stack:           req.Stack,
		StackMembership: req.StackMembership,
		StackSupport:    req.StackSupport,
		FetchedAt:       req.FetchedAt,
		RemoteDiffHash:  remoteHash,
		StoredDiffHash:  remoteHash,
		Branch:          branch,
	}

	if existing, ok := readPullProjectManifest(workspace); ok && existing.RemoteDiffHash == remoteHash {
		if stored, verr := readVerifiedPullDiff(workspace, existing); verr == nil && stored == req.RemoteDiff {
			if err := writePullManifest(workspace, manifest); err != nil {
				return "", "", false, newPullClientError(http.StatusInternalServerError, "workspace_error", "update pull manifest: "+err.Error())
			}
			return workspace, branch, true, nil
		}
	}

	parent := filepath.Dir(workspace)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", "", false, newPullClientError(http.StatusInternalServerError, "workspace_error", "create pull workspace: "+err.Error())
	}
	buildDir, err := os.MkdirTemp(parent, ".pull-build-*")
	if err != nil {
		return "", "", false, newPullClientError(http.StatusInternalServerError, "workspace_error", "create pull build directory: "+err.Error())
	}
	moved := false
	defer func() {
		if !moved {
			_ = os.RemoveAll(buildDir)
		}
	}()
	if err := writePullSnapshot(buildDir, manifest, req.RemoteDiff); err != nil {
		return "", "", false, newPullClientError(http.StatusInternalServerError, "workspace_error", "write pull snapshot: "+err.Error())
	}
	oldPath := ""
	if _, statErr := os.Lstat(workspace); statErr == nil {
		oldPath = buildDir + ".old"
		if err := os.Rename(workspace, oldPath); err != nil {
			return "", "", false, newPullClientError(http.StatusInternalServerError, "workspace_error", "replace pull snapshot: "+err.Error())
		}
	}
	if err := os.Rename(buildDir, workspace); err != nil {
		if oldPath != "" {
			_ = os.Rename(oldPath, workspace)
		}
		return "", "", false, newPullClientError(http.StatusInternalServerError, "workspace_error", "activate pull snapshot: "+err.Error())
	}
	moved = true
	if oldPath != "" {
		_ = os.RemoveAll(oldPath)
	}
	return workspace, branch, false, nil
}
