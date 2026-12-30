package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/changestack"
	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// Drawing one layer's diagrams shows them on that layer, keeps the other
// layers' diagrams, and reports 0 when there is no flow.
func TestDrawDiagramsForOneLayer(t *testing.T) {
	app := newTestServer(t, makeRepo(t))
	path, _, _, diffHash, projectID := seedHunkQuestionFixture(t, app, true)
	branch, err := app.store.db.UpsertBranch(projectID, "main")
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.store.db.CreatePipelineRun(store.PipelineRun{
		RunID: "run-1", ProjectID: projectID, BranchID: branch.ID, DiffHash: diffHash,
		State: store.RunRunning, CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	layers := `{"layers":[{"id":1,"title":"Change","shortTitle":"Change","description":"d","files":[{"path":"main.go"}]}]}`
	if err := app.store.db.SetRunArtifact(run, store.ArtifactLayers, []byte(layers)); err != nil {
		t.Fatal(err)
	}
	handler := app.Handler()
	type layerBody struct {
		Layer changestack.Layer `json:"layer"`
	}
	overview := getJSON[struct {
		Layers []changestack.Layer `json:"layers"`
	}](t, handler, path+"/change-stack/overview")
	id := overview.Layers[0].ID
	layerPath := path + "/change-stack/layers/" + strconv.Itoa(id)

	reply := `{"diagrams":[{"layerId":` + strconv.Itoa(id) + `,"diagrams":[{"title":"Save a review","participants":["Reviewer","Workspace"],"messages":[{"from":0,"to":1,"label":"Save the review"}]}]}]}`
	app.answerQuestion = func(_ context.Context, req layergen.QuestionRequest) (layergen.QuestionAnswer, error) {
		// The fixture's tool cannot read files or can: either way the
		// prompt names the index or carries the diff, never neither.
		staged, err := os.ReadFile(filepath.Join(req.FreshCwd, "layer.jsonl"))
		if err == nil {
			if strings.Contains(req.FreshPrompt, `"diff":`) || !strings.Contains(req.FreshPrompt, "@layer.jsonl") {
				t.Errorf("prompt must reference the layer file, not carry it")
			}
			if !strings.Contains(string(staged), `"diff":`) {
				t.Errorf("layer file lacks the diff: %s", staged)
			}
		} else if !strings.Contains(req.FreshPrompt, `"diff":`) {
			t.Errorf("prompt lacks the layer diff")
		}
		return layergen.QuestionAnswer{Text: reply}, nil
	}

	draw := func() (int, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, layerPath+"/diagrams", nil)
		req.Host = "127.0.0.1"
		handler.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, body := draw(); code != http.StatusOK || !strings.Contains(body, `"count":1`) {
		t.Fatalf("draw = %d %s", code, body)
	}
	got := getJSON[layerBody](t, handler, layerPath).Layer.Diagrams
	if len(got) != 1 || got[0].Title != "Save a review" {
		t.Fatalf("diagrams = %+v", got)
	}

	reply = `{"diagrams":[],"empty":true}`
	if code, body := draw(); code != http.StatusOK || !strings.Contains(body, `"count":0`) {
		t.Fatalf("empty draw = %d %s", code, body)
	}
	if got := getJSON[layerBody](t, handler, layerPath).Layer.Diagrams; len(got) != 1 {
		t.Fatalf("an empty result must keep the existing diagram, got %+v", got)
	}

	reply = "not json"
	if code, body := draw(); code != http.StatusBadGateway {
		t.Fatalf("bad reply = %d %s", code, body)
	}

	// Screens come in the same reply, alone or with sequence diagrams. Labels
	// are checked against the layer's files, and bad parts are dropped.
	reply = `{"diagrams":[{"layerId":` + strconv.Itoa(id) + `,"diagrams":[],"screens":{"screens":[{"title":"Main","rows":[[{"kind":"button","label":"added","new":true},{"kind":"button","label":"Delete","line":1},{"kind":"nonsense","label":"x"}],[{"kind":"block","label":"a description of content"}]]}],"arrows":[{"from":0,"to":9,"label":"x"}]}}]}`
	if code, body := draw(); code != http.StatusOK || !strings.Contains(body, `"count":1`) {
		t.Fatalf("screens draw = %d %s", code, body)
	}
	screens := getJSON[layerBody](t, handler, layerPath).Layer.Screens
	if screens == nil || len(screens.Arrows) != 0 || len(screens.Screens[0].Rows[0]) != 2 {
		t.Fatalf("screens = %+v", screens)
	}
	if found := screens.Screens[0].Rows[0][0]; found.File != "main.go" || found.Line != 4 || found.Unverified || !found.New {
		t.Errorf("label in the code = %+v", found)
	}
	if block := screens.Screens[0].Rows[1][0]; block.Unverified {
		t.Errorf("a block's description is not checked = %+v", block)
	}
	if missing := screens.Screens[0].Rows[0][1]; !missing.Unverified || missing.Line != 0 {
		t.Errorf("label not in the code = %+v", missing)
	}
}

func TestMergeLayerDiagramsKeepsOtherContent(t *testing.T) {
	merged, err := mergeLayerDiagrams(
		[]byte(`{"findings":[{"id":"f1"}],"diagrams":[{"layerId":1,"diagrams":[]},{"layerId":2,"diagrams":[]}]}`),
		changestack.LayerDiagramsIn{LayerID: 2, Diagrams: []changestack.DiagramDetailIn{{Title: "New"}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"id":"f1"`, `"layerId":1`, `"New"`} {
		if !strings.Contains(string(merged), want) {
			t.Errorf("merged %s lacks %s", merged, want)
		}
	}
	if strings.Count(string(merged), `"layerId":2`) != 1 {
		t.Errorf("layer 2 must appear once: %s", merged)
	}
}
