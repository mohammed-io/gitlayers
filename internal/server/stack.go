package server

import (
	"context"
	"errors"
	"go.laravel.com/web"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mohammed-io/letsreview/internal/changestack"
	"github.com/mohammed-io/letsreview/internal/gitdiff"
	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// The change-stack endpoints serve the view model behind the web UI: an
// overview payload (identity, stats, summary, layer list without diff
// sections), per-layer payloads with full diff sections, the blast-radius
// graph, and a cheap revision counter the UI polls to detect diff changes.
//
// The stack is rebuilt from the live working-tree diff whenever its content
// changes (revision = hash of the raw diff + pipeline JSON file state), so a
// browser polling every 2s only triggers a rebuild when the diff moved.

// Option configures optional Server behaviour.
type Option func(*Server)

// WithLayersJSON points at a review-pipeline layers-output.json file. When
// absent, the whole diff renders as a single "All changes" layer.
func WithLayersJSON(path string) Option {
	return func(s *Server) { s.layersJSONPath = path }
}

// WithFindingsJSON points at a review-pipeline findings-output.json file.
func WithFindingsJSON(path string) Option {
	return func(s *Server) { s.findingsJSONPath = path }
}

// WithBaseRef reviews a branch range (e.g. "main...HEAD") instead of the
// working tree. The same scope applies to the live diff and change stack.
func WithBaseRef(ref string) Option {
	return func(s *Server) { s.baseRef = ref }
}

// ownsStartupRepo reports whether repoPath is the repository this server
// process was started for. The CLI's layers/findings files and base ref
// describe that repo only; projects joined later must not inherit them.
func (s *Server) ownsStartupRepo(repoPath string) bool {
	return s.startupRepo != "" && filepath.Clean(repoPath) == filepath.Clean(s.startupRepo)
}

// baseRefFor returns the server-wide base ref for the startup repo and ""
// for every other repo.
func (s *Server) baseRefFor(repoPath string) string {
	if !s.ownsStartupRepo(repoPath) {
		return ""
	}
	return s.baseRef
}

// diffRequest returns the git scope a repo is reviewed under.
func (s *Server) diffRequest(repoPath string) gitdiff.Request {
	if ref := s.baseRefFor(repoPath); ref != "" {
		return gitdiff.Request{Mode: gitdiff.ModeRefs, BaseRef: ref}
	}
	return gitdiff.Request{Mode: gitdiff.ModeWorking}
}

type stackCacheEntry struct {
	revision string
	diffHash string
	stack    *changestack.Stack
}

// stackFor returns the project's stack for the current working tree, using the
// revision-keyed cache when nothing changed.
func (s *Server) stackFor(ctx context.Context, projectID string) (*changestack.Stack, string, error) {
	project, ok := s.project(projectID)
	if !ok {
		return nil, "", errors.New("project not found")
	}

	raw, err := rawDiffForProject(ctx, project.RepoPath, s.diffRequest(project.RepoPath))
	if err != nil {
		return nil, "", err
	}
	content := s.stackContentFor(projectID)
	revision := content.revision(raw)

	s.stackMu.Lock()
	entry, cached := s.stackCache[projectID]
	s.stackMu.Unlock()
	if cached && entry.revision == revision {
		return entry.stack, revision, nil
	}

	// Serialize builds; re-check the cache once the build lock is held so
	// concurrent pollers reuse the winner's stack.
	s.stackBuildMu.Lock()
	defer s.stackBuildMu.Unlock()
	s.stackMu.Lock()
	entry, cached = s.stackCache[projectID]
	s.stackMu.Unlock()
	if cached && entry.revision == revision {
		return entry.stack, revision, nil
	}

	var layers *changestack.LayersJSON
	if len(content.layers) > 0 {
		// DB content (or a legacy file read to bytes) only exists once the
		// layers pass finished; before that, build the stack without
		// layers instead of failing the request.
		layers, err = changestack.LoadLayersJSONReader(string(content.layers))
		if err != nil {
			return nil, "", err
		}
	}
	var findings *changestack.FindingsJSON
	if len(content.findings) > 0 {
		findings, err = changestack.LoadFindingsJSONReader(string(content.findings))
		if err != nil {
			return nil, "", err
		}
	} else {
		findings = &changestack.FindingsJSON{}
	}

	meta := changestack.RepoMeta{
		Repo:    project.Repo,
		Branch:  gitdiff.Branch(ctx, project.RepoPath),
		BaseRef: s.baseRefFor(project.RepoPath),
	}
	// Snapshots have no git repository to consult for ignore rules.
	if paths := changestack.DiffPaths(raw); len(paths) > 0 && !isPullWorkspace(project.RepoPath) {
		meta.Ignored = gitdiff.CheckIgnore(ctx, project.RepoPath, paths)
	}
	stack := changestack.Build(raw, layers, findings, meta)
	// Until layering lands for the current diff, ungrouped files read as
	// the whole change ("All changes"), not leftovers ("Additional
	// changes") of a grouping from a previous run.
	if layers != nil && !content.layersReady(s, projectID, layergen.HashDiff(raw)) {
		retitlePendingCatchAll(stack)
	}

	s.stackMu.Lock()
	s.stackCache[projectID] = &stackCacheEntry{revision: revision, diffHash: layergen.HashDiff(raw), stack: stack}
	s.stackMu.Unlock()
	return stack, revision, nil
}

// stackContent is the artifact content serving one project's change
// stack: DB-stored run content (QALAMIO-54) when any run carries it,
// otherwise the legacy file layout (startup replay flags, then the
// pre-DB shared artifact directory). Layers and findings resolve
// independently so a partial run (layers done, a later pass failed)
// still serves what exists.
type stackContent struct {
	layers   []byte
	findings []byte
	// dbLayers marks store-served layers: freshness then compares the
	// run row's diff hash instead of the on-disk snapshot.
	dbLayers    bool
	runDiffHash string
	// legacy paths (diagnostics + the legacy readiness check).
	legacyLayersPath   string
	legacyFindingsPath string
}

// stackContentFor resolves the newest content for a project. DB wins per
// document; the legacy fallbacks are the startup replay flags, then the
// pre-DB shared artifact directory.
func (s *Server) stackContentFor(projectID string) stackContent {
	c := stackContent{}
	if run, bs, err := s.store.db.LatestRunArtifact(projectID, store.ArtifactLayers); err == nil {
		c.layers, c.dbLayers, c.runDiffHash = bs, true, run.DiffHash
	}
	if _, bs, err := s.store.db.LatestRunArtifact(projectID, store.ArtifactFindings); err == nil {
		c.findings = bs
	}
	if len(c.layers) == 0 {
		c.layers, c.legacyLayersPath = readLegacyLayers(s, projectID)
	}
	if len(c.findings) == 0 {
		c.findings, c.legacyFindingsPath = readLegacyFindings(s, projectID)
	}
	return c
}

// ownsStartupProject reports whether projectID is the startup project, the
// only one the CLI's layers/findings file flags apply to.
func (s *Server) ownsStartupProject(projectID string) bool {
	project, ok := s.project(projectID)
	return ok && s.ownsStartupRepo(project.RepoPath)
}

func readLegacyLayers(s *Server, projectID string) ([]byte, string) {
	if s.layersJSONPath != "" && s.ownsStartupProject(projectID) && fileExists(s.layersJSONPath) {
		if bs, err := os.ReadFile(s.layersJSONPath); err == nil {
			return bs, s.layersJSONPath
		}
	}
	if dir, ok := s.stackArtifactDir(projectID); ok {
		p := filepath.Join(dir, "layers-output.json")
		if bs, err := os.ReadFile(p); err == nil {
			return bs, p
		}
	}
	return nil, ""
}

func readLegacyFindings(s *Server, projectID string) ([]byte, string) {
	if s.findingsJSONPath != "" && s.ownsStartupProject(projectID) && fileExists(s.findingsJSONPath) {
		if bs, err := os.ReadFile(s.findingsJSONPath); err == nil {
			return bs, s.findingsJSONPath
		}
	}
	if dir, ok := s.stackArtifactDir(projectID); ok {
		p := filepath.Join(dir, "findings-output.json")
		if bs, err := os.ReadFile(p); err == nil {
			return bs, p
		}
	}
	return nil, ""
}

// revision fingerprints the diff plus the live artifact bytes — one
// scheme for both sources, so a DB rewrite or a legacy file change
// invalidates the cached stack the same way.
func (c stackContent) revision(raw string) string {
	return changestack.RevisionContent(raw, c.layers, c.findings)
}

// layersReady reports whether the layers content describes the current
// diff: a DB run matches by its recorded diff hash; a legacy file keeps
// the snapshot-based check.
func (c stackContent) layersReady(s *Server, projectID, diffHash string) bool {
	if c.dbLayers {
		return c.runDiffHash != "" && c.runDiffHash == diffHash
	}
	return s.layersReadyFor(projectID, c.legacyLayersPath, diffHash)
}

// retitlePendingCatchAll renames the "Additional changes" bucket to
// "All changes" while the layers artifact isn't ready: ungrouped files
// are the whole change until layering lands, not leftovers.
func retitlePendingCatchAll(stack *changestack.Stack) {
	for i := range stack.Layers {
		if strings.EqualFold(strings.TrimSpace(stack.Layers[i].Title), "additional changes") {
			stack.Layers[i].Title = "All changes"
			stack.Layers[i].ShortTitle = "All changes"
			stack.Layers[i].Description = "These files have no group for the current changes yet. Regenerate the layers to group them."
		}
	}
}

// applySuggestionRequest is the body of the apply-suggestion endpoint.
type applySuggestionRequest struct {
	FilePath  string `json:"filePath"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Code      string `json:"code"`
}

// projectApplySuggestion writes a suggested change straight into the
// reviewer's working tree: lines [startLine..endLine] (1-based, inclusive) of
// filePath are replaced with Code. Backs the UI's "Apply changes" button on
// suggestion code blocks. The next overview poll rebuilds the stack from the
// changed diff, so the applied edit shows up like any other change (and the
// pipeline card flags the run as stale).
func (s *Server) projectApplySuggestion(r *web.Request) *web.Response {
	if s.isPullProject(r.PathValue("projectID")) {
		return textResponse(http.StatusConflict, "Pull request snapshots are read-only")
	}
	project, ok := s.project(r.PathValue("projectID"))
	if !ok {
		return textResponse(http.StatusNotFound, "project not found")
	}
	var req applySuggestionRequest
	if err := bindJSON(r, 1<<20, &req); err != nil {
		return textResponse(http.StatusBadRequest, "bad request body")
	}
	abs, err := resolveRepoFile(project.RepoPath, req.FilePath)
	if errors.Is(err, errBadFilePath) {
		return textResponse(http.StatusBadRequest, "bad file path")
	}
	if err != nil {
		return textResponse(http.StatusNotFound, "file not found")
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return textResponse(http.StatusNotFound, "file not found")
	}
	out, err := spliceLines(data, req.StartLine, req.EndLine, req.Code)
	if err != nil {
		return textResponse(http.StatusBadRequest, err.Error())
	}
	if err := os.WriteFile(abs, out, 0o644); err != nil {
		return textResponse(http.StatusInternalServerError, "write failed")
	}
	return jsonResponse(http.StatusOK, map[string]bool{"ok": true})
}

var (
	errBadFilePath  = errors.New("bad file path")
	errBadLineRange = errors.New("bad line range")
)

// resolveRepoFile maps a repo-relative path to the regular file it names on
// disk, following symlinks. Anything that resolves outside repoPath (through
// ".." segments or a symlink) is rejected with errBadFilePath.
func resolveRepoFile(repoPath, rel string) (string, error) {
	clean := filepath.Clean(rel)
	if filepath.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errBadFilePath
	}
	root, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(root, clean))
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(resolved, root+string(filepath.Separator)) {
		return "", errBadFilePath
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errBadFilePath
	}
	return resolved, nil
}

// spliceLines replaces lines [start..end] (1-based, inclusive) of data with
// code. Empty code deletes the range. Line endings follow the file: a CRLF
// file gets CRLF replacement lines, and a missing final newline stays missing.
// Ranges outside the file are rejected rather than clamped.
func spliceLines(data []byte, start, end int, code string) ([]byte, error) {
	text := string(data)
	lines := splitFileLines(text)
	if start < 1 || end < start || end > len(lines) {
		return nil, errBadLineRange
	}
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	var replacement []string
	if code != "" {
		replacement = strings.Split(strings.TrimSuffix(strings.ReplaceAll(code, "\r\n", "\n"), "\n"), "\n")
	}
	out := make([]string, 0, len(lines)-(end-start+1)+len(replacement))
	out = append(out, lines[:start-1]...)
	out = append(out, replacement...)
	out = append(out, lines[end:]...)
	joined := strings.Join(out, eol)
	if strings.HasSuffix(text, "\n") && len(out) > 0 {
		joined += eol
	}
	return []byte(joined), nil
}

// splitFileLines returns the content lines of text without their line
// terminators. A trailing newline ends the last line rather than starting an
// empty one.
func splitFileLines(text string) []string {
	if text == "" {
		return nil
	}
	body := strings.TrimSuffix(text, "\n")
	lines := strings.Split(body, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

// currentDiffHash returns the hash of the live review diff, reusing the
// stack cache so pollers never render the diff twice. Fails (ok=false) when
// the diff cannot be rendered at all (e.g. a clean working tree). A changed
// hash also refreshes the project's branch row, so a branch switch is
// picked up by the UI's polling without a restart.
func (s *Server) currentDiffHash(ctx context.Context, projectID string) (string, bool) {
	if _, _, err := s.stackFor(ctx, projectID); err != nil {
		return "", false
	}
	s.stackMu.Lock()
	entry, ok := s.stackCache[projectID]
	s.stackMu.Unlock()
	if !ok {
		return "", false
	}
	if project, ok := s.project(projectID); ok {
		s.refreshBranchOnDiffChange(ctx, projectID, project.RepoPath, entry.diffHash)
	}
	return entry.diffHash, true
}

func (s *Server) projectStackOverview(r *web.Request) *web.Response {
	return s.stackOverviewFor(r, r.PathValue("projectID"))
}

func (s *Server) stackOverviewFor(r *web.Request, projectID string) *web.Response {
	stack, _, err := s.stackFor(r.Context(), projectID)
	if err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	return jsonResponse(http.StatusOK, stack.Summarized())
}

func (s *Server) projectStackRevision(r *web.Request) *web.Response {
	return s.stackRevisionFor(r, r.PathValue("projectID"))
}

func (s *Server) stackRevisionFor(r *web.Request, projectID string) *web.Response {
	_, revision, err := s.stackFor(r.Context(), projectID)
	if err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	return jsonResponse(http.StatusOK, map[string]string{"revision": revision})
}

func (s *Server) projectStackLayer(r *web.Request) *web.Response {
	return s.stackLayerFor(r, r.PathValue("projectID"))
}

func (s *Server) projectStackFile(r *web.Request) *web.Response {
	return s.stackFileFor(r, r.PathValue("projectID"))
}

func (s *Server) projectStackFiles(r *web.Request) *web.Response {
	return s.stackFilesFor(r, r.PathValue("projectID"))
}

// stackFilesFor serves every changed file WITH its full diff in one
// response. The files view bulk-loads this once on open: the polled
// overview stays summarized (diffs stripped) to keep it small, and files
// must never be fetched one by one. The single-file endpoint remains as a
// fallback for cards that arrive without a diff.
func (s *Server) stackFilesFor(r *web.Request, projectID string) *web.Response {
	stack, _, err := s.stackFor(r.Context(), projectID)
	if err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	files := make([]changestack.File, 0, 256)
	for i := range stack.Layers {
		files = append(files, stack.Layers[i].Files...)
	}
	return jsonResponse(http.StatusOK, map[string][]changestack.File{"files": files})
}

// stackContextFromQuery parses the optional ?context=N widening request for
// the single-file stack endpoint. Absent means the project's default diff
// context (0); explicit values clamp to 1..200.
func stackContextFromQuery(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("context"))
	if raw == "" {
		return 0, nil
	}
	lines, err := strconv.Atoi(raw)
	if err != nil {
		return 0, errors.New("context must be an integer")
	}
	if lines < 1 {
		lines = 1
	}
	if lines > 200 {
		lines = 200
	}
	return lines, nil
}

// stackFileFor serves one file's full diff (sections included) no matter
// which layer holds it — the layer-independent files view fetches this on
// file selection. An optional ?context=N re-runs the project diff with N
// context lines and returns this file's wider diff; pull snapshots keep
// their stored diff because they cannot widen it.
func (s *Server) stackFileFor(r *web.Request, projectID string) *web.Response {
	contextLines, err := stackContextFromQuery(r.Request)
	if err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	stack, _, err := s.stackFor(r.Context(), projectID)
	if err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	path := r.PathValue("path")
	file, ok := stack.FullFile(path)
	if !ok {
		return errorResponse(http.StatusNotFound, errors.New("file not found in this diff"))
	}
	if contextLines > 0 {
		if project, ok := s.project(projectID); ok && !isPullWorkspace(project.RepoPath) {
			req := s.diffRequest(project.RepoPath)
			req.ContextLines = contextLines
			if raw, err := rawDiffForProject(r.Context(), project.RepoPath, req); err == nil {
				for _, wide := range gitdiff.ParseUnified(raw) {
					if wide.Path == path && wide.Raw != "" {
						file.Diff = wide.Raw
						break
					}
				}
			}
		}
	}
	return jsonResponse(http.StatusOK, map[string]changestack.File{"file": file})
}

func (s *Server) stackLayerFor(r *web.Request, projectID string) *web.Response {
	stack, _, err := s.stackFor(r.Context(), projectID)
	if err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		return errorResponse(http.StatusBadRequest, errors.New("layer id must be a number"))
	}
	layer, ok := stack.FullLayer(id)
	if !ok {
		return errorResponse(http.StatusNotFound, errors.New("layer not found"))
	}
	if project, ok := s.project(projectID); ok {
		verifyScreens(project.RepoPath, layer)
	}
	return jsonResponse(http.StatusOK, map[string]changestack.Layer{"layer": layer})
}

func (s *Server) projectStackBlast(r *web.Request) *web.Response {
	return s.stackBlastFor(r, r.PathValue("projectID"))
}

func (s *Server) stackBlastFor(r *web.Request, projectID string) *web.Response {
	stack, _, err := s.stackFor(r.Context(), projectID)
	if err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	return jsonResponse(http.StatusOK, map[string]any{
		"stats":            stack.BlastStats,
		"nodes":            stack.BlastNodes,
		"edges":            stack.BlastEdges,
		"securityConcerns": stack.Concerns,
	})
}
