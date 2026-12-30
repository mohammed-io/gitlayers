package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
)

// Regenerating a stale review starts over: the current code, and the steps
// switched on since the earlier run.
func TestRegenerateStaleReviewUsesCurrentCodeAndSettings(t *testing.T) {
	repo := makeRepo(t)
	opts := layergen.Options{
		Bin:            cannedAgent(t),
		Timeout:        30 * time.Second,
		DisabledPasses: map[layergen.PassName]bool{layergen.PassReview: true},
	}
	app := newTestServer(t, repo, WithPipelineOptionsFunc(func() (layergen.Options, error) { return opts, nil }))
	projectID := onlyProjectID(t, app)
	status := scopedPath(projectID, "/change-stack/pipeline")

	regenerate := func() {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, status+"/retry", strings.NewReader(`{"pass":"layers"}`))
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("regenerate: %d %s", rec.Code, rec.Body.String())
		}
	}

	regenerate()
	first := waitForOverall(t, app.Handler(), status, "done", 30*time.Second)

	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n\nfunc value() int { return 3 }\n"), 0o644); err != nil {
		t.Fatalf("change the code: %v", err)
	}
	opts.DisabledPasses = nil
	regenerate()

	deadline := time.Now().Add(30 * time.Second)
	for {
		now := pipelineStatus(t, app.Handler(), status)
		if now["overall"] == "done" && now["diffHash"] != first["diffHash"] && passByName(now, "review")["status"] == "done" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the stale review was not regenerated in full: %v", now)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
