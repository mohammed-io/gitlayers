package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/changestack"
	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// A draw is reported while it runs, survives the page that asked for it
// going away, refuses a second start, and keeps its outcome.
func TestDiagramDrawOutlivesItsRequest(t *testing.T) {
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
	overview := getJSON[struct {
		Layers []changestack.Layer `json:"layers"`
	}](t, handler, path+"/change-stack/overview")
	url := path + "/change-stack/layers/" + strconv.Itoa(overview.Layers[0].ID) + "/diagrams"

	started, release := make(chan struct{}), make(chan struct{})
	app.answerQuestion = func(ctx context.Context, _ layergen.QuestionRequest) (layergen.QuestionAnswer, error) {
		close(started)
		<-release
		return layergen.QuestionAnswer{Text: `{"diagrams":[],"empty":true}`}, ctx.Err()
	}
	post := func(ctx context.Context) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, url, nil).WithContext(ctx)
		req.Host = "127.0.0.1"
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	ctx, leave := context.WithCancel(context.Background())
	done := make(chan int)
	go func() { done <- post(ctx) }()
	<-started
	leave()

	if got := getJSON[diagramJob](t, handler, url); !got.Drawing {
		t.Fatalf("status while drawing = %+v", got)
	}
	if code := post(context.Background()); code != http.StatusConflict {
		t.Fatalf("second draw = %d, want 409", code)
	}
	close(release)
	if code := <-done; code != http.StatusOK {
		t.Fatalf("draw after its page left = %d, want 200", code)
	}
	if got := getJSON[diagramJob](t, handler, url); got.Drawing || got.Count == nil || *got.Count != 0 || got.Error != "" {
		t.Fatalf("status after drawing = %+v", got)
	}
}
