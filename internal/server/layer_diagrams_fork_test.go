package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/changestack"
	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// Drawing a layer continues the run's Layering session, in that run's own
// directory, only when it ran with the Diagrams step's tool and model.
func TestDrawDiagramsForksLayeringSession(t *testing.T) {
	app := newTestServer(t, makeRepo(t))
	path, _, _, diffHash, projectID := seedHunkQuestionFixture(t, app, false)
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
	layers := `{"layers":[{"id":1,"title":"Change","shortTitle":"Change","description":"d","files":[{"path":"README.md"}]}]}`
	if err := app.store.db.SetRunArtifact(run, store.ArtifactLayers, []byte(layers)); err != nil {
		t.Fatal(err)
	}
	overview := getJSON[struct {
		Layers []changestack.Layer `json:"layers"`
	}](t, app.Handler(), path+"/change-stack/overview")
	url := path + "/change-stack/layers/" + strconv.Itoa(overview.Layers[0].ID) + "/diagrams"

	opts, err := app.pipelineOptions()
	if err != nil {
		t.Fatal(err)
	}
	want := opts.DiagramsSession()
	runDir := filepath.Join(os.TempDir(), "letsreview-run-fork-"+strconv.FormatInt(time.Now().UnixNano(), 10))

	var got layergen.QuestionRequest
	app.answerQuestion = func(_ context.Context, req layergen.QuestionRequest) (layergen.QuestionAnswer, error) {
		got = req
		if st, err := os.Stat(req.FreshCwd); err != nil || !st.IsDir() {
			t.Errorf("working directory missing during the call: %v", err)
		}
		return layergen.QuestionAnswer{Text: `{"diagrams":[],"empty":true}`}, nil
	}
	draw := func(model string) {
		t.Helper()
		if err := app.store.db.UpsertPassACPSession(store.PassACPSession{
			ProjectID: projectID, DiffHash: diffHash, Pass: "layers", Bin: want.Bin,
			Model: model, Reasoning: want.Reasoning, Cwd: runDir, ACPSessionID: "layers-sess",
		}); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, url, nil)
		req.Host = "127.0.0.1"
		app.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("draw = %d %s", rec.Code, rec.Body)
		}
	}

	draw(want.Model)
	if got.Saved.SessionID != "layers-sess" || got.Saved.Cwd != runDir || got.ForkPrompt == "" {
		t.Fatalf("request = %+v, want a fork of layers-sess in %s", got.Saved, runDir)
	}
	if _, err := os.Stat(runDir); !os.IsNotExist(err) {
		t.Fatalf("revived directory left behind: %v", err)
	}

	draw(want.Model + "-other")
	if got.Saved.SessionID != "" {
		t.Fatalf("another model's session must not be forked: %+v", got.Saved)
	}
}
