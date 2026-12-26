package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mohammed-io/letsreview/internal/layergen"
)

// Per-pass routes answer by the pass's state: stopping an idle pass is a
// conflict, an unknown pass name is a bad request, and retrying a pass the
// configuration disabled is a conflict that never starts anything.
func TestPerPassRoutesAnswerByPassState(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo, WithPipelineOptions(layergen.Options{
		OutDir:         filepath.Join(t.TempDir(), "pipe"),
		Exec:           execPasses(nil, nil, nil, nil),
		DisabledPasses: map[layergen.PassName]bool{layergen.PassDescribe: true},
	}))
	projectID := onlyProjectID(t, app)

	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, scopedPath(projectID, path), strings.NewReader(body)))
		return rec
	}

	if rec := post("/change-stack/pipeline/stop", `{"pass":"security"}`); rec.Code != http.StatusConflict {
		t.Fatalf("stop idle pass: got %d, want 409 (%s)", rec.Code, rec.Body.String())
	}
	if rec := post("/change-stack/pipeline/stop", `{"pass":"nope"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("stop unknown pass: got %d, want 400 (%s)", rec.Code, rec.Body.String())
	}
	if rec := post("/change-stack/pipeline/retry", `{"pass":"describe"}`); rec.Code != http.StatusConflict {
		t.Fatalf("retry disabled pass: got %d, want 409 (%s)", rec.Code, rec.Body.String())
	}
	if app.Runner.Running(projectID) || app.Runner.Live(projectID) != nil {
		t.Fatal("refused requests must not start a run")
	}
}
