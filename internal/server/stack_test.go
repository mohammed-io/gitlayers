package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mohammed-io/letsreview/internal/changestack"
	"github.com/mohammed-io/letsreview/internal/store"
)

func getStack[T any](t *testing.T, handler http.Handler, path string) T {
	t.Helper()
	return getJSON[T](t, handler, path)
}

func TestChangeStackOverviewFallback(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)

	overview := getStack[map[string]any](t, app.Handler(), scope(t, app)+"/change-stack/overview")
	pr, _ := overview["pr"].(map[string]any)
	if pr == nil || pr["repo"] != filepath.Base(repo) {
		t.Fatalf("expected pr identity from repo dir, got %#v", overview["pr"])
	}
	layers, _ := overview["layers"].([]any)
	if len(layers) != 1 {
		t.Fatalf("expected single fallback layer, got %d", len(layers))
	}
	layer, _ := layers[0].(map[string]any)
	if layer["title"] != "All changes" {
		t.Fatalf("expected All changes layer, got %#v", layer["title"])
	}
	files, _ := layer["files"].([]any)
	if len(files) != 1 {
		t.Fatalf("expected 1 file in layer, got %d", len(files))
	}
	// Summaries carry metadata but no diff text.
	file, _ := files[0].(map[string]any)
	if d, _ := file["diff"].(string); d != "" {
		t.Fatalf("overview layer file should carry no diff text, got %q", d)
	}
	stats, _ := overview["overviewStats"].(map[string]any)
	if stats == nil {
		t.Fatal("expected overviewStats")
	}
}

func TestChangeStackLayerEndpointServesRawDiff(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)

	payload := getStack[map[string]any](t, app.Handler(), scope(t, app)+"/change-stack/layers/1")
	layer, _ := payload["layer"].(map[string]any)
	if layer == nil {
		t.Fatalf("expected layer payload, got %#v", payload)
	}
	files, _ := layer["files"].([]any)
	file, _ := files[0].(map[string]any)
	diff, _ := file["diff"].(string)
	if diff == "" {
		t.Fatalf("expected raw diff on layer file, got %#v", file)
	}
	if !strings.Contains(diff, "+func added() bool { return true }") {
		t.Fatalf("expected the added line in the raw diff, got %q", diff)
	}
	if _, hasSections := file["sections"]; hasSections {
		t.Fatalf("sections must not ship anymore — the frontend parses the raw diff")
	}

	missing := httptest.NewRequest(http.MethodGet, scope(t, app)+"/change-stack/layers/99", nil)
	mrec := httptest.NewRecorder()
	app.Handler().ServeHTTP(mrec, missing)
	if mrec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown layer, got %d", mrec.Code)
	}
}

func TestChangeStackRevisionChangesWithDiff(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)

	first := getStack[map[string]any](t, app.Handler(), scope(t, app)+"/change-stack/revision")["revision"].(string)
	second := getStack[map[string]any](t, app.Handler(), scope(t, app)+"/change-stack/revision")["revision"].(string)
	if first == "" || first != second {
		t.Fatalf("expected stable revision, got %q then %q", first, second)
	}

	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n\nfunc value() int { return 3 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	third := getStack[map[string]any](t, app.Handler(), scope(t, app)+"/change-stack/revision")["revision"].(string)
	if third == first {
		t.Fatal("expected revision to change after edit")
	}
}

func TestChangeStackWithLayersJSON(t *testing.T) {
	repo := makeRepo(t)
	layersPath := filepath.Join(t.TempDir(), "layers-output.json")
	body := `{
		"layers": [{
			"id": 1,
			"title": "Harden the value function",
			"description": "Changed the return value.",
			"files": [{"path": "main.go", "status": "modified", "added": 1, "deleted": 1, "summary": "Returns 2."}]
		}],
		"overview": {"totals": {"files": 1, "added": 1, "removed": 1}, "summary": {"whatChanged": "w", "whyItMatters": "m", "risk": "Low risk"}}
	}`
	if err := os.WriteFile(layersPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	app := newTestServer(t, repo, WithLayersJSON(layersPath))

	overview := getStack[map[string]any](t, app.Handler(), scope(t, app)+"/change-stack/overview")
	layers, _ := overview["layers"].([]any)
	if len(layers) != 1 {
		t.Fatalf("expected 1 layer from JSON, got %d", len(layers))
	}
	layer, _ := layers[0].(map[string]any)
	if layer["title"] != "Harden the value function" {
		t.Fatalf("unexpected layer title: %#v", layer["title"])
	}
	summary, _ := overview["summary"].(map[string]any)
	// The model's domain-language summary wins, closed with the scope.
	if summary["whatChanged"] != "w Across 1 file in 1 layer." {
		t.Fatalf("expected summary from JSON, got %#v", summary)
	}
}

// A layers file given at startup describes the startup repo only: a project
// joined later must not render its layers, and the startup project still
// does.
func TestStartupLayersFileDoesNotLeakIntoJoinedProject(t *testing.T) {
	startupRepo := makeRepo(t)
	layersPath := filepath.Join(t.TempDir(), "layers-output.json")
	body := `{
		"layers": [{"id": 1, "title": "Startup-only layer", "description": "d",
			"files": [{"path": "main.go", "status": "modified", "added": 1, "deleted": 1, "summary": "s"}]}],
		"overview": {"totals": {"files": 1, "added": 1, "removed": 1}, "summary": {"whatChanged": "w", "whyItMatters": "m", "risk": "Low risk"}}
	}`
	if err := os.WriteFile(layersPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	app := newTestServer(t, startupRepo, WithLayersJSON(layersPath))

	joinedRepo := makeRepo(t)
	joined, err := app.registerProjectRow(context.Background(), joinedRepo, store.ProjectActive)
	if err != nil {
		t.Fatalf("register joined project: %v", err)
	}

	titles := func(projectID string) []string {
		overview := getStack[map[string]any](t, app.Handler(), "/api/projects/"+projectID+"/change-stack/overview")
		var out []string
		for _, l := range overview["layers"].([]any) {
			out = append(out, l.(map[string]any)["title"].(string))
		}
		return out
	}

	if got := titles(onlyProjectIDForRepo(t, app, startupRepo)); len(got) != 1 || got[0] != "Startup-only layer" {
		t.Fatalf("startup project should serve the startup layers file, got %v", got)
	}
	for _, title := range titles(joined.ID) {
		if title == "Startup-only layer" {
			t.Fatalf("joined project leaked the startup layers file: %v", title)
		}
	}
}

func TestChangeStackLayersJSONCoverageLayer(t *testing.T) {
	repo := makeRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "extra.txt"), []byte("new content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "git", "add", "extra.txt")
	layersPath := filepath.Join(t.TempDir(), "layers-output.json")
	body := `{"layers": [{"id": 3, "title": "Only main", "description": "d", "files": [{"path": "main.go", "status": "modified", "added": 1, "deleted": 1, "summary": ""}]}], "overview": {"totals": {"files": 1, "added": 1, "removed": 1}, "summary": {"whatChanged": "w", "whyItMatters": "m", "risk": "Low risk"}}}`
	if err := os.WriteFile(layersPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	app := newTestServer(t, repo, WithLayersJSON(layersPath))

	overview := getStack[map[string]any](t, app.Handler(), scope(t, app)+"/change-stack/overview")
	layers, _ := overview["layers"].([]any)
	if len(layers) != 2 {
		t.Fatalf("expected coverage layer, got %d layers", len(layers))
	}
	last, _ := layers[1].(map[string]any)
	if last["title"] != "Additional changes" {
		t.Fatalf("expected Additional changes layer, got %#v", last["title"])
	}
	if files, _ := last["files"].([]any); len(files) != 1 {
		t.Fatalf("expected extra.txt in coverage layer, got %#v", files)
	}
}

func TestChangeStackBlastShape(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)

	blast := getStack[map[string]any](t, app.Handler(), scope(t, app)+"/change-stack/blast")
	stats, _ := blast["stats"].([]any)
	nodes, _ := blast["nodes"].([]any)
	edges, _ := blast["edges"].([]any)
	if len(stats) != 4 || len(nodes) != 1 {
		t.Fatalf("unexpected blast shape: %d stats, %d nodes", len(stats), len(nodes))
	}
	if edges == nil {
		t.Fatal("expected edges array (possibly empty)")
	}
	first, _ := nodes[0].(map[string]any)
	if first["kind"] != "layer" || !strings.Contains(first["id"].(string), "1") {
		t.Fatalf("expected synthesized layer node, got %#v", first)
	}
}

func TestChangeStackProjectScopedEndpoints(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)

	projectID := mustProjectID(t, repo)

	overview := getStack[map[string]any](t, app.Handler(), "/api/projects/"+projectID+"/change-stack/overview")
	if overview["pr"] == nil {
		t.Fatal("expected project-scoped overview")
	}
	layer := getStack[map[string]any](t, app.Handler(), "/api/projects/"+projectID+"/change-stack/layers/1")
	if layer["layer"] == nil {
		t.Fatal("expected project-scoped layer payload")
	}
}

func TestChangeStackWithBaseRef(t *testing.T) {
	repo := makeRepo(t)
	// Commit the working changes, branch, and add a commit on the branch so
	// main...feature carries the change while the working tree stays clean.
	run(t, repo, "git", "add", "-A")
	run(t, repo, "git", "commit", "-m", "second")
	run(t, repo, "git", "checkout", "-q", "-b", "feature")
	if err := os.WriteFile(filepath.Join(repo, "branch.txt"), []byte("from the branch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "git", "add", "-A")
	run(t, repo, "git", "commit", "-m", "branch commit")

	app := newTestServer(t, repo, WithBaseRef("main...HEAD"))

	overview := getStack[map[string]any](t, app.Handler(), scope(t, app)+"/change-stack/overview")
	pr, _ := overview["pr"].(map[string]any)
	if pr["title"] != "Branch review" {
		t.Fatalf("expected branch review title, got %#v", pr["title"])
	}
	layers, _ := overview["layers"].([]any)
	layer, _ := layers[0].(map[string]any)
	files, _ := layer["files"].([]any)
	if len(files) != 1 {
		t.Fatalf("expected only the branch file, got %d", len(files))
	}
	file, _ := files[0].(map[string]any)
	if file["path"] != "branch.txt" {
		t.Fatalf("expected branch.txt in review, got %#v", file["path"])
	}
	session := postJSON[Session](t, app.Handler(), scope(t, app)+"/sessions", map[string]string{"mode": "stack"})
	hunks := getJSON[struct{ Hunks []Hunk }](t, app.Handler(), scope(t, app)+"/sessions/"+session.ID+"/hunks")
	if len(hunks.Hunks) != 1 || hunks.Hunks[0].FilePath != "branch.txt" {
		t.Fatalf("review decisions must target the same branch change as the layer: %+v", hunks)
	}
}

func TestChangeStackFilesEndpointServesFullDiffsBulk(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)

	payload := getStack[map[string]any](t, app.Handler(), scope(t, app)+"/change-stack/files")
	files, _ := payload["files"].([]any)
	if len(files) != 1 {
		t.Fatalf("expected 1 file in bulk payload, got %d", len(files))
	}
	file, _ := files[0].(map[string]any)
	diff, _ := file["diff"].(string)
	if diff == "" || !strings.Contains(diff, "+func added() bool { return true }") {
		t.Fatalf("bulk files must carry the full raw diff, got %q", diff)
	}
}

func hunkContextSpan(t *testing.T, diff string) (before, after int) {
	t.Helper()
	lines := strings.Split(diff, "\n")
	start := -1
	for i, line := range lines {
		if strings.HasPrefix(line, "@@ ") {
			start = i + 1
			break
		}
	}
	if start < 0 {
		t.Fatalf("no hunk header in diff: %q", diff)
	}
	var rows []string
	for _, line := range lines[start:] {
		if line == "" || strings.HasPrefix(line, "diff --git ") || strings.HasPrefix(line, "@@ ") {
			break
		}
		rows = append(rows, line)
	}
	first, last := -1, -1
	for i, row := range rows {
		if strings.HasPrefix(row, "+") || strings.HasPrefix(row, "-") {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		t.Fatalf("no changed rows in diff: %q", diff)
	}
	return first, len(rows) - 1 - last
}

func TestStackFileContextParameter(t *testing.T) {
	repo := makeRepo(t)
	base := make([]string, 30)
	for i := range base {
		base[i] = fmt.Sprintf("line %d", i+1)
	}
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte(strings.Join(base, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "git", "add", "main.go")
	run(t, repo, "git", "commit", "-m", "base file")
	changed := append([]string(nil), base...)
	changed[14] = "line 15 changed"
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte(strings.Join(changed, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := newTestServer(t, repo)
	url := scope(t, app) + "/change-stack/files/main.go"

	cases := []struct {
		name       string
		query      string
		status     int
		wantBefore int
		wantAfter  int
	}{
		{name: "default keeps three context lines", query: "", status: http.StatusOK, wantBefore: 3, wantAfter: 3},
		{name: "wider context", query: "?context=8", status: http.StatusOK, wantBefore: 8, wantAfter: 8},
		{name: "zero clamps to one", query: "?context=0", status: http.StatusOK, wantBefore: 1, wantAfter: 1},
		{name: "over max clamps to 200", query: "?context=500", status: http.StatusOK, wantBefore: 14, wantAfter: 15},
		{name: "invalid is rejected", query: "?context=nope", status: http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, url+tc.query, nil)
			rec := httptest.NewRecorder()
			app.Handler().ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.status, rec.Body.String())
			}
			if tc.status != http.StatusOK {
				return
			}
			var payload struct {
				File struct {
					Diff string `json:"diff"`
				} `json:"file"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode: %v (%s)", err, rec.Body.String())
			}
			before, after := hunkContextSpan(t, payload.File.Diff)
			if before != tc.wantBefore || after != tc.wantAfter {
				t.Fatalf("context span = (%d, %d), want (%d, %d)\n%s", before, after, tc.wantBefore, tc.wantAfter, payload.File.Diff)
			}
		})
	}
}

func TestPullSnapshotStackFileContextStaysAsStored(t *testing.T) {
	fake := &fakePullProvider{
		name: "gh",
		detail: PullDetail{
			Number: 1,
			Title:  "Snapshot",
			State:  "open",
			URL:    "https://github.com/acme/widget/pull/1",
			Author: PullUser{Login: "octo"},
			Base:   PullRef{Ref: "main", SHA: "base-sha", Repo: "acme/widget"},
			Head:   PullRef{Ref: "feature", SHA: "head-sha", Repo: "acme/widget"},
		},
		diff: pullTestDiff,
	}
	app, _ := newPullProviderTestServer(t, fake)
	rec := pullRequest(t, app, http.MethodPost, "/api/pulls/open", map[string]any{
		"url": "https://github.com/acme/widget/pull/1",
	})
	opened := decodePullResponse[PullOpenResult](t, rec, http.StatusOK)
	prefix := "/api/projects/" + opened.Project.ID + "/change-stack/files/greeting.go"

	type filePayload struct {
		File struct {
			Diff string `json:"diff"`
		} `json:"file"`
	}
	plain := getStack[filePayload](t, app.Handler(), prefix)
	wide := getStack[filePayload](t, app.Handler(), prefix+"?context=50")
	if wide.File.Diff != plain.File.Diff {
		t.Fatalf("pull snapshot widened its stored diff:\nplain=%q\nwide=%q", plain.File.Diff, wide.File.Diff)
	}
	if !strings.Contains(wide.File.Diff, "+const added = true") {
		t.Fatalf("stored diff missing change: %q", wide.File.Diff)
	}
}

func TestRetitlePendingCatchAll(t *testing.T) {
	stack := &changestack.Stack{Layers: []changestack.Layer{
		{ID: 1, Title: "Video library", ShortTitle: "Video…"},
		{ID: 2, Title: "Additional changes", ShortTitle: "Additional changes", Description: "old"},
	}}
	retitlePendingCatchAll(stack)
	if stack.Layers[1].Title != "All changes" || stack.Layers[1].ShortTitle != "All changes" {
		t.Fatalf("catch-all not retitled: %+v", stack.Layers[1])
	}
	if stack.Layers[0].Title != "Video library" {
		t.Fatalf("real layer must keep its title: %+v", stack.Layers[0])
	}
}

func TestLayersReadyForStaticFile(t *testing.T) {
	repo := makeRepo(t)
	layersPath := filepath.Join(t.TempDir(), "layers-output.json")
	if err := os.WriteFile(layersPath, []byte(`{"layers":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	app := newTestServer(t, repo, WithLayersJSON(layersPath))

	// No pipeline history: a static file counts as ready.
	if !app.layersReadyFor(onlyProjectID(t, app), layersPath, "abc") {
		t.Fatal("static layers file should count as ready")
	}
	// A missing file is never ready.
	if app.layersReadyFor(onlyProjectID(t, app), filepath.Join(t.TempDir(), "missing.json"), "abc") {
		t.Fatal("missing layers file must not count as ready")
	}
}
