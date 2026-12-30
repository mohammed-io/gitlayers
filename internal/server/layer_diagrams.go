package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"github.com/mohammed-io/letsreview/internal/changestack"
	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// projectLayerDiagrams serves POST .../change-stack/layers/{id}/diagrams:
// it draws the diagrams for that one layer with the Diagrams step's harness
// and stores them beside the run's findings. Other layers are untouched.
// Answers {"count": n}; 0 means the layer has no flow to draw.
func (s *Server) projectLayerDiagrams(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	if _, ok := s.project(projectID); !ok {
		return errorResponse(http.StatusNotFound, errors.New("project not found"))
	}
	layerID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		return errorResponse(http.StatusBadRequest, errors.New("layer id must be a number"))
	}
	if live := s.Runner.Live(projectID); live != nil && live.Running() {
		return errorResponse(http.StatusConflict, errors.New("a review is running; draw diagrams when it finishes"))
	}
	stack, _, err := s.stackFor(r.Context(), projectID)
	if err != nil {
		return errorResponse(http.StatusBadRequest, err)
	}
	layer, ok := stack.FullLayer(layerID)
	if !ok {
		return errorResponse(http.StatusNotFound, errors.New("layer not found"))
	}
	key := diagramJobKey(projectID, layerID)
	ctx, ok := s.diagramJobs.start(r.Context(), key)
	if !ok {
		return errorResponse(http.StatusConflict, errors.New("this layer is already being drawn"))
	}
	count, status, err := s.drawAndSave(ctx, projectID, layer)
	s.diagramJobs.finish(key, count, err)
	if err != nil {
		return errorResponse(status, err)
	}
	return jsonResponse(http.StatusOK, map[string]int{"count": count})
}

// drawAndSave draws one layer and stores what came back. On failure it also
// gives the HTTP status that describes it.
func (s *Server) drawAndSave(ctx context.Context, projectID string, layer changestack.Layer) (int, int, error) {
	drawn, err := s.drawLayerDiagrams(ctx, projectID, layer)
	if errors.Is(err, layergen.ErrLayerTooLarge) {
		return 0, http.StatusRequestEntityTooLarge, err
	}
	if err != nil {
		return 0, http.StatusBadGateway, err
	}
	count := len(drawn.Diagrams)
	if drawn.Screens != nil {
		count++
	}
	if count > 0 {
		if err := s.saveLayerDiagrams(projectID, drawn); errors.Is(err, store.ErrNotFound) {
			return 0, http.StatusConflict, errors.New("run a review before drawing diagrams")
		} else if err != nil {
			return 0, http.StatusInternalServerError, err
		}
	}
	return count, http.StatusOK, nil
}

// drawLayerDiagrams asks the Diagrams step's tool about one layer, in one ACP
// session: a fork of the run's Layering session when the tool can, else a
// fresh one. It runs in a temporary directory holding only the layer's file,
// so the agent sees nothing else.
func (s *Server) drawLayerDiagrams(ctx context.Context, projectID string, layer changestack.Layer) (changestack.LayerDiagramsIn, error) {
	none := changestack.LayerDiagramsIn{LayerID: layer.ID}
	opts, err := s.pipelineOptions()
	if err != nil {
		return none, err
	}
	session := opts.DiagramsSession()
	if session.Bin == "" {
		return none, errors.New("no AI tool is set up for Diagrams")
	}
	cwd := ""
	if saved, ok := s.layeringSession(projectID, session); ok && reviveRunDir(saved.Cwd) {
		session, cwd = saved, saved.Cwd
	} else if cwd, err = os.MkdirTemp("", "letsreview-diagrams-"); err != nil {
		return none, fmt.Errorf("diagrams workspace: %w", err)
	}
	defer os.RemoveAll(cwd)
	// The ACP read guard compares resolved paths (macOS /var is a symlink).
	if cwd, err = filepath.EvalSymlinks(cwd); err != nil {
		return none, fmt.Errorf("diagrams workspace: %w", err)
	}
	repo := ""
	if project, ok := s.project(projectID); ok {
		repo = project.RepoPath
	}
	prompt, err := layergen.LayerDiagramsPrompt(session.Bin, layer.ID, layer.Files, cwd, layergen.ProjectContext(repo), opts.ForEngineer(layergen.PassDiagrams))
	if err != nil {
		return none, err
	}
	answer := s.answerQuestion
	if answer == nil {
		answer = layergen.AskQuestion
	}
	res, err := answer(ctx, layergen.QuestionRequest{Saved: session, ForkPrompt: prompt, FreshPrompt: prompt, FreshCwd: cwd})
	if err != nil {
		return none, err
	}
	if res.ForkErr != "" {
		Log.Info("layer diagrams drawn with a fresh session", "layer", layer.ID, "reason", res.ForkErr)
	}
	return layergen.ParseLayerDiagrams(layer.ID, res.Text)
}

// layeringSession is the Layering session of the run whose layers are shown.
// It is only forked when it ran on the tool, model and effort the Diagrams
// step is set to, since a fork keeps its parent's.
func (s *Server) layeringSession(projectID string, want layergen.ACPSession) (layergen.ACPSession, bool) {
	run, _, err := s.store.db.LatestRunArtifact(projectID, store.ArtifactLayers)
	if err != nil {
		return layergen.ACPSession{}, false
	}
	rec, ok, err := s.store.db.GetPassACPSession(projectID, run.DiffHash, string(layergen.PassLayers))
	if err != nil {
		Log.Error("load layering session", "project", projectID, "err", err)
	}
	if !ok || rec.Bin != want.Bin || rec.Model != want.Model || rec.Reasoning != want.Reasoning {
		return layergen.ACPSession{}, false
	}
	return layergen.ACPSession{SessionID: rec.ACPSessionID, Bin: rec.Bin, Model: rec.Model, Reasoning: rec.Reasoning, Cwd: rec.Cwd}, true
}

// reviveRunDir recreates a finished run's directory, empty: tools find a saved
// session by the directory it ran in. It only creates a letsreview run
// directory directly under the temp directory, and never reuses one.
func reviveRunDir(dir string) bool {
	parent, err := filepath.EvalSymlinks(filepath.Dir(dir))
	if err != nil {
		return false
	}
	temp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil || parent != temp || !strings.HasPrefix(filepath.Base(dir), "letsreview-run-") {
		return false
	}
	return os.Mkdir(dir, 0o700) == nil
}

// saveLayerDiagrams replaces one layer's diagrams in the findings document
// the stack is served from, creating it on the layers run when no pass has
// written one yet.
func (s *Server) saveLayerDiagrams(projectID string, drawn changestack.LayerDiagramsIn) error {
	s.diagramsMu.Lock()
	defer s.diagramsMu.Unlock()
	run, content, err := s.store.db.LatestRunArtifact(projectID, store.ArtifactFindings)
	if errors.Is(err, store.ErrNotFound) {
		run, _, err = s.store.db.LatestRunArtifact(projectID, store.ArtifactLayers)
		content = []byte("{}")
	}
	if err != nil {
		return err
	}
	merged, err := mergeLayerDiagrams(content, drawn)
	if err != nil {
		return err
	}
	return s.store.db.SetRunArtifact(run.ID, store.ArtifactFindings, merged)
}

// mergeLayerDiagrams swaps in one layer's entry and keeps every other field
// of the findings document as it was.
func mergeLayerDiagrams(findings []byte, next changestack.LayerDiagramsIn) ([]byte, error) {
	doc := map[string]json.RawMessage{}
	if err := json.Unmarshal(findings, &doc); err != nil {
		return nil, fmt.Errorf("read findings: %w", err)
	}
	var layers []changestack.LayerDiagramsIn
	if raw, ok := doc["diagrams"]; ok {
		if err := json.Unmarshal(raw, &layers); err != nil {
			return nil, fmt.Errorf("read diagrams: %w", err)
		}
	}
	kept := []changestack.LayerDiagramsIn{next}
	for _, l := range layers {
		if l.LayerID != next.LayerID {
			kept = append(kept, l)
		}
	}
	raw, err := json.Marshal(kept)
	if err != nil {
		return nil, err
	}
	doc["diagrams"] = raw
	return json.Marshal(doc)
}
