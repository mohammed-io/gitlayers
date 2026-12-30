package server

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/changestack"
	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

// Drawing a diagram that takes longer than the server's WriteTimeout still
// delivers its answer instead of dropping the connection.
func TestSlowDiagramOutlivesServerWriteTimeout(t *testing.T) {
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
	layers := `{"layers":[{"id":1,"title":"Change","shortTitle":"Change","description":"d","files":[{"path":"README.md"}]}]}`
	if err := app.store.db.SetRunArtifact(run, store.ArtifactLayers, []byte(layers)); err != nil {
		t.Fatal(err)
	}
	overview := getJSON[struct {
		Layers []changestack.Layer `json:"layers"`
	}](t, app.Handler(), path+"/change-stack/overview")
	app.answerQuestion = func(context.Context, layergen.QuestionRequest) (layergen.QuestionAnswer, error) {
		time.Sleep(600 * time.Millisecond)
		return layergen.QuestionAnswer{Text: `{"diagrams":[],"empty":true}`}, nil
	}
	base := startWriteTimeoutStreamServer(t, app, 250*time.Millisecond)

	url := base + path + "/change-stack/layers/" + strconv.Itoa(overview.Layers[0].ID) + "/diagrams"
	resp, err := http.Post(url, "application/json", nil)
	if err != nil {
		t.Fatalf("slow diagram lost its answer: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d body %q err %v, want 200", resp.StatusCode, body, err)
	}
}
