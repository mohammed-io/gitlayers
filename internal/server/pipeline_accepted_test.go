package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
)

// The status read right after a 202 already says the step is running, for a
// first run and for a retry of the held one.
func TestRetryReadsAsRunningAsSoonAsAccepted(t *testing.T) {
	repo := makeRepo(t)
	opts := layergen.Options{Bin: cannedAgent(t), Timeout: 30 * time.Second}
	app := newTestServer(t, repo, WithPipelineOptionsFunc(func() (layergen.Options, error) { return opts, nil }))
	status := scopedPath(onlyProjectID(t, app), "/change-stack/pipeline")

	for _, attempt := range []string{"first run", "retry"} {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, status+"/retry", strings.NewReader(`{"pass":"layers"}`))
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("%s: %d %s", attempt, rec.Code, rec.Body.String())
		}
		now := pipelineStatus(t, app.Handler(), status)
		if now["overall"] != "running" || passByName(now, "layers")["status"] != "running" {
			t.Fatalf("%s: right after 202: %v", attempt, now)
		}
		waitForOverall(t, app.Handler(), status, "done", 30*time.Second)
	}
}
