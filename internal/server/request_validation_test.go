package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
)

var errNoPipelineOpts = errors.New("no pipeline options")

// rawDo sends a request with an exact raw body and optional Content-Type, so
// tests can pin the server's request-body binding behavior byte for byte.
func rawDo(t *testing.T, handler http.Handler, method, path, contentType, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func assertResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantBody string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, wantStatus, rec.Body.String())
	}
	if rec.Body.String() != wantBody {
		t.Fatalf("body = %q, want %q", rec.Body.String(), wantBody)
	}
}

func TestRegisterProjectBodyBindingParity(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	handler := app.Handler()

	assertResponse(t, rawDo(t, handler, http.MethodPost, "/api/projects", "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"EOF\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, "/api/projects", "", ""),
		http.StatusBadRequest, "{\"error\":\"EOF\"}\n")

	// Wrong JSON type is rejected as a 400 API error.
	wrong := rawDo(t, handler, http.MethodPost, "/api/projects", "application/json", `{"repoPath":1}`)
	if wrong.Code != http.StatusBadRequest || !strings.HasPrefix(wrong.Body.String(), `{"error":"`) {
		t.Fatalf("wrong type = %d %q, want 400 JSON error", wrong.Code, wrong.Body.String())
	}

	// Unknown fields are ignored, even a multi-megabyte one: this handler has
	// no body size limit of its own.
	big := `{"repoPath":` + mustJSONString(repo) + `,"pad":"` + strings.Repeat("x", 3<<20) + `"}`
	if rec := rawDo(t, handler, http.MethodPost, "/api/projects", "application/json", big); rec.Code != http.StatusOK {
		t.Fatalf("large unknown field = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

func TestSessionAndFeedbackBodyBindingParity(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	path := scope(t, app)
	handler := app.Handler()

	session := postJSON[Session](t, handler, path+"/sessions", map[string]string{"mode": "working"})
	sid := session.ID

	// Session creation: empty body is EOF, unknown fields are ignored.
	assertResponse(t, rawDo(t, handler, http.MethodPost, path+"/sessions", "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"EOF\"}\n")
	if rec := rawDo(t, handler, http.MethodPost, path+"/sessions", "application/json", `{"mode":"working","extra":1}`); rec.Code != http.StatusCreated {
		t.Fatalf("session with unknown field = %d %s", rec.Code, rec.Body.String())
	}

	// Explain: empty body is EOF, unknown fields ignored.
	assertResponse(t, rawDo(t, handler, http.MethodPost, path+"/sessions/"+sid+"/explain", "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"EOF\"}\n")
	if rec := rawDo(t, handler, http.MethodPost, path+"/sessions/"+sid+"/explain", "application/json",
		`{"filePath":"main.go","startLine":1,"endLine":1,"question":"What?","extra":1}`); rec.Code != http.StatusOK {
		t.Fatalf("explain with unknown field = %d %s", rec.Code, rec.Body.String())
	}

	// Feedback: empty body is EOF; an empty body string is the authored
	// validation error; whitespace is a non-empty body; unknown fields ignored.
	feedbackPath := path + "/sessions/" + sid + "/feedback"
	assertResponse(t, rawDo(t, handler, http.MethodPost, feedbackPath, "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"EOF\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, feedbackPath, "application/json", `{"filePath":"main.go","body":""}`),
		http.StatusBadRequest, "{\"error\":\"feedback body is required\"}\n")
	if rec := rawDo(t, handler, http.MethodPost, feedbackPath, "application/json", `{"filePath":"main.go","body":"   "}`); rec.Code != http.StatusCreated {
		t.Fatalf("whitespace feedback body = %d %s, want 201", rec.Code, rec.Body.String())
	}
	comment := postJSON[Feedback](t, handler, feedbackPath, map[string]any{
		"filePath": "main.go", "startLine": 1, "endLine": 1, "body": "Fix it.", "extra": true,
	})

	// Send-to-agent: empty body is EOF.
	assertResponse(t, rawDo(t, handler, http.MethodPost, path+"/sessions/"+sid+"/feedback/send-to-agent", "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"EOF\"}\n")

	// Applied note: empty body is EOF; unknown fields ignored.
	appliedPath := feedbackPath + "/" + comment.ID + "/applied"
	assertResponse(t, rawDo(t, handler, http.MethodPost, appliedPath, "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"EOF\"}\n")
	if rec := rawDo(t, handler, http.MethodPost, appliedPath, "application/json", `{"note":"done","extra":1}`); rec.Code != http.StatusOK {
		t.Fatalf("applied with unknown field = %d %s", rec.Code, rec.Body.String())
	}

	// Verify: empty body is EOF; missing or invalid status is the authored
	// validation error.
	verifyPath := feedbackPath + "/" + comment.ID + "/verify"
	assertResponse(t, rawDo(t, handler, http.MethodPost, verifyPath, "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"EOF\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, verifyPath, "application/json", `{}`),
		http.StatusBadRequest, "{\"error\":\"status must be verified or reopened\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, verifyPath, "application/json", `{"status":"nope"}`),
		http.StatusBadRequest, "{\"error\":\"status must be verified or reopened\"}\n")

	// Explanations: empty body is EOF; empty body string is authored error;
	// whitespace is non-empty; unknown fields are ignored.
	explainPath := path + "/sessions/" + sid + "/explanations"
	assertResponse(t, rawDo(t, handler, http.MethodPost, explainPath, "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"EOF\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, explainPath, "application/json", `{"filePath":"main.go","body":""}`),
		http.StatusBadRequest, "{\"error\":\"explanation body is required\"}\n")
	if rec := rawDo(t, handler, http.MethodPost, explainPath, "application/json",
		`{"filePath":"main.go","startLine":1,"endLine":1,"body":"   ","extra":1}`); rec.Code != http.StatusCreated {
		t.Fatalf("explanation with whitespace body = %d %s, want 201", rec.Code, rec.Body.String())
	}
}

func TestReviewCanvasInputValidationParity(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	path := scope(t, app)
	handler := app.Handler()
	session := postJSON[Session](t, handler, path+"/sessions", map[string]string{"mode": "working"})
	catalog := getJSON[HunkCatalog](t, handler, path+"/sessions/"+session.ID+"/hunks")
	hunk := catalog.Hunks[0]
	decisionPath := path + "/sessions/" + session.ID + "/hunks/" + hunk.ID + "/decision"

	// Hunk decision: empty body EOF; missing/invalid decision authored error;
	// unknown fields ignored.
	assertResponse(t, rawDo(t, handler, http.MethodPut, decisionPath, "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"EOF\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPut, decisionPath, "application/json", `{}`),
		http.StatusBadRequest, "{\"error\":\"decision must be approve or reject\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPut, decisionPath, "application/json", `{"decision":"maybe"}`),
		http.StatusBadRequest, "{\"error\":\"decision must be approve or reject\"}\n")
	if rec := rawDo(t, handler, http.MethodPut, decisionPath, "application/json", `{"decision":"approve","extra":1}`); rec.Code != http.StatusOK {
		t.Fatalf("decision with unknown field = %d %s", rec.Code, rec.Body.String())
	}

	// Hunk question: empty body EOF; whitespace-only question/body is the
	// authored error; body is a fallback question; unknown fields ignored.
	app.answerQuestion = func(context.Context, layergen.QuestionRequest) (layergen.QuestionAnswer, error) {
		return layergen.QuestionAnswer{Text: "ok"}, nil
	}
	questionPath := path + "/sessions/" + session.ID + "/hunks/" + hunk.ID + "/questions"
	assertResponse(t, rawDo(t, handler, http.MethodPost, questionPath, "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"EOF\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, questionPath, "application/json", `{"question":"  "}`),
		http.StatusBadRequest, "{\"error\":\"question is required\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, questionPath, "application/json", `{"question":" ","body":" "}`),
		http.StatusBadRequest, "{\"error\":\"question is required\"}\n")
	if rec := rawDo(t, handler, http.MethodPost, questionPath, "application/json", `{"body":"Why?","extra":1}`); rec.Code != http.StatusCreated {
		t.Fatalf("question via body fallback = %d %s, want 201", rec.Code, rec.Body.String())
	}
	// Let the background answer persist before the test closes the store.
	deadline := time.Now().Add(5 * time.Second)
	for {
		cat := getJSON[HunkCatalog](t, handler, path+"/sessions/"+session.ID+"/hunks")
		if len(cat.Hunks[0].Questions) == 1 && cat.Hunks[0].Questions[0].Status == "answered" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("hunk question was never answered")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPipelineBodiesBindingParity(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo, WithPipelineOptionsFunc(func() (layergen.Options, error) {
		return layergen.Options{}, errNoPipelineOpts
	}))
	handler := app.Handler()
	pipelinePath := scope(t, app) + "/change-stack/pipeline"

	assertResponse(t, rawDo(t, handler, http.MethodPost, pipelinePath+"/retry", "application/json", `{"mode":"bogus"}`),
		http.StatusBadRequest, "{\"error\":\"retry mode must be continue or retry\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, pipelinePath+"/retry", "application/json", `{"pass":"nope"}`),
		http.StatusBadRequest, "{\"error\":\"pass must be layers, describe, security, review, diagrams, or empty\"}\n")
	// Mode is validated before pass, so only the mode message is returned.
	assertResponse(t, rawDo(t, handler, http.MethodPost, pipelinePath+"/retry", "application/json", `{"pass":"nope","mode":"bogus"}`),
		http.StatusBadRequest, "{\"error\":\"retry mode must be continue or retry\"}\n")
	// Empty and malformed bodies are tolerated by retry (the decode error is
	// ignored) and reach pipeline option resolution.
	assertResponse(t, rawDo(t, handler, http.MethodPost, pipelinePath+"/retry", "application/json", ""),
		http.StatusUnprocessableEntity, "{\"error\":\"no pipeline options\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, pipelinePath+"/retry", "", `{`),
		http.StatusUnprocessableEntity, "{\"error\":\"no pipeline options\"}\n")
	if rec := rawDo(t, handler, http.MethodPost, pipelinePath+"/retry", "application/json", `{"extra":1}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("retry with unknown field = %d %s", rec.Code, rec.Body.String())
	}

	// Stop: empty body is tolerated; invalid pass is the authored error;
	// malformed body is a decode error; unknown fields ignored.
	assertResponse(t, rawDo(t, handler, http.MethodPost, pipelinePath+"/stop", "application/json", ""),
		http.StatusConflict, "{\"error\":\"no pipeline run in progress\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, pipelinePath+"/stop", "application/json", `{"pass":"nope"}`),
		http.StatusBadRequest, "{\"error\":\"pass must be layers, describe, security, review, or diagrams\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, pipelinePath+"/stop", "", `{`),
		http.StatusBadRequest, "{\"error\":\"decode stop request: unexpected EOF\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, pipelinePath+"/stop", "application/json", `{"pass":"nope","extra":1}`),
		http.StatusBadRequest, "{\"error\":\"pass must be layers, describe, security, review, or diagrams\"}\n")

	// Log and inputs query pass validation.
	for _, suffix := range []string{"/log", "/inputs"} {
		assertResponse(t, rawDo(t, handler, http.MethodGet, pipelinePath+suffix+"?pass=bogus", "", ""),
			http.StatusBadRequest, "{\"error\":\"pass must be layers, describe, security, review, or diagrams\"}\n")
		assertResponse(t, rawDo(t, handler, http.MethodGet, pipelinePath+suffix, "", ""),
			http.StatusBadRequest, "{\"error\":\"pass must be layers, describe, security, review, or diagrams\"}\n")
	}
}

func TestModelSettingsBodyBindingParity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	handler := app.Handler()

	assertResponse(t, rawDo(t, handler, http.MethodPut, "/api/settings/models", "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"decode model settings: EOF\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPut, "/api/settings/models", "application/json", `{"zzz":1}`),
		http.StatusBadRequest, "{\"error\":\"decode model settings: json: unknown field \\\"zzz\\\"\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPut, "/api/settings/models", "application/json", `{"providers":{"codex":{"bogus":1}}}`),
		http.StatusBadRequest, "{\"error\":\"decode model settings: json: unknown field \\\"bogus\\\"\"}\n")
	oversize := `{"defaultProvider":"agy","pad":"` + strings.Repeat("x", maxModelSettingsBody) + `"}`
	assertResponse(t, rawDo(t, handler, http.MethodPut, "/api/settings/models", "application/json", oversize),
		http.StatusBadRequest, "{\"error\":\"decode model settings: unexpected EOF\"}\n")
}

func TestPullBodiesBindingParity(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	handler := app.Handler()

	assertResponse(t, rawDo(t, handler, http.MethodPost, "/api/pulls/resolve", "application/json", ""),
		http.StatusBadRequest, "{\"code\":\"bad_request\",\"error\":\"invalid JSON body: EOF\"}\n")
	oversize := `{"pad":"` + strings.Repeat("x", pullMaxRequestBodyBytes) + `"}`
	assertResponse(t, rawDo(t, handler, http.MethodPost, "/api/pulls/resolve", "application/json", oversize),
		http.StatusBadRequest, "{\"code\":\"bad_request\",\"error\":\"invalid JSON body: unexpected EOF\"}\n")
	// Unknown fields are ignored and JSON bodies decode without Content-Type.
	assertResponse(t, rawDo(t, handler, http.MethodPost, "/api/pulls/resolve", "application/json", `{"url":"","extra":1}`),
		http.StatusBadRequest, "{\"code\":\"invalid_url\",\"error\":\"url is required\"}\n")
	assertResponse(t, rawDo(t, handler, http.MethodPost, "/api/pulls/resolve", "", `{"url":"","extra":1}`),
		http.StatusBadRequest, "{\"code\":\"invalid_url\",\"error\":\"url is required\"}\n")
}

func TestGitHubPRCommentsBodyBindingParity(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	handler := app.Handler()
	path := "/api/projects/p/sessions/s/github/pr-comments"

	assertResponse(t, rawDo(t, handler, http.MethodPost, path, "application/json", ""),
		http.StatusBadRequest, "{\"error\":\"invalid JSON request body\",\"code\":\"invalid_request\"}\n")
	oversize := `{"pad":"` + strings.Repeat("x", 1<<20) + `"}`
	assertResponse(t, rawDo(t, handler, http.MethodPost, path, "application/json", oversize),
		http.StatusBadRequest, "{\"error\":\"invalid JSON request body\",\"code\":\"invalid_request\"}\n")
	// Unknown fields are ignored; the decoded pr field gets its usual check.
	assertResponse(t, rawDo(t, handler, http.MethodPost, path, "application/json", `{"pr":"bad","extra":1}`),
		http.StatusBadRequest, "{\"error\":\"pr must be a positive number or a GitHub pull request URL\",\"code\":\"invalid_request\"}\n")
	// Sides must be LEFT or RIGHT.
	assertResponse(t, rawDo(t, handler, http.MethodPost, path, "application/json", `{"pr":7,"sides":{"c1":"MIDDLE"}}`),
		http.StatusBadRequest, "{\"error\":\"sides[\\\"c1\\\"] must be LEFT or RIGHT\",\"code\":\"invalid_request\"}\n")
}

func TestApplySuggestionBodyBindingParity(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	handler := app.Handler()
	path := scope(t, app) + "/apply-suggestion"

	assertResponse(t, rawDo(t, handler, http.MethodPost, path, "application/json", ""),
		http.StatusBadRequest, "bad request body\n")
	oversize := `{"filePath":"main.go","startLine":1,"endLine":1,"code":"x","pad":"` + strings.Repeat("x", 1<<20) + `"}`
	assertResponse(t, rawDo(t, handler, http.MethodPost, path, "application/json", oversize),
		http.StatusBadRequest, "bad request body\n")
	if rec := rawDo(t, handler, http.MethodPost, path, "application/json",
		`{"filePath":"main.go","startLine":1,"endLine":1,"code":"package main","extra":1}`); rec.Code != http.StatusOK {
		t.Fatalf("apply with unknown field = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

func TestPullInputValidationParity(t *testing.T) {
	descApp, _ := newPullProviderTestServer(t, pullDescriptionFake(t))
	assertResponse(t, pullDescriptionPatch(t, descApp, map[string]any{
		"url": "https://github.com/acme/widget/pull/7", "expectedBody": "Original body",
	}), http.StatusBadRequest, "{\"code\":\"invalid_request\",\"error\":\"body is required\"}\n")
	assertResponse(t, pullDescriptionPatch(t, descApp, map[string]any{
		"url": "https://github.com/acme/widget/pull/7", "body": "Edit",
	}), http.StatusBadRequest, "{\"code\":\"invalid_request\",\"error\":\"expectedBody is required\"}\n")

	fake := newFakeGH(t)
	app := metaTestServer(t, fake)
	actionPath := "/api/pulls/action"
	assertResponse(t, pullRequest(t, app, http.MethodPost, actionPath, map[string]any{
		"url": metaTestPullURL, "action": "set-assignees",
	}), http.StatusBadRequest, "{\"code\":\"invalid_request\",\"error\":\"logins is required\"}\n")
	assertResponse(t, pullRequest(t, app, http.MethodPost, actionPath, map[string]any{
		"url": metaTestPullURL, "action": "set-labels",
	}), http.StatusBadRequest, "{\"code\":\"invalid_request\",\"error\":\"labels is required\"}\n")
	assertResponse(t, pullRequest(t, app, http.MethodPost, actionPath, map[string]any{
		"url": metaTestPullURL, "action": "set-milestone", "number": -1,
	}), http.StatusBadRequest, "{\"code\":\"invalid_request\",\"error\":\"number is required; 0 clears the milestone\"}\n")
	assertResponse(t, pullRequest(t, app, http.MethodPost, actionPath, map[string]any{
		"url": metaTestPullURL, "action": "merge", "method": "fast-forward", "expectedHeadSha": metaTestHeadSHA,
	}), http.StatusBadRequest, "{\"code\":\"invalid_request\",\"error\":\"method must be squash, merge or rebase\"}\n")
	assertResponse(t, pullRequest(t, app, http.MethodPost, actionPath, map[string]any{
		"url": metaTestPullURL, "action": "delete-repo",
	}), http.StatusBadRequest, "{\"code\":\"invalid_action\",\"error\":\"unknown action: delete-repo\"}\n")

	resolvePath := "/api/pulls/resolve"
	assertResponse(t, pullRequest(t, app, http.MethodPost, resolvePath, map[string]any{
		"url": metaTestListURL, "state": "merged",
	}), http.StatusBadRequest, "{\"code\":\"invalid_state\",\"error\":\"state must be open, closed, or all\"}\n")
	assertResponse(t, pullRequest(t, app, http.MethodPost, resolvePath, map[string]any{
		"url": metaTestListURL, "page": -1,
	}), http.StatusBadRequest, "{\"code\":\"invalid_pagination\",\"error\":\"page must be \\u003e= 1 and perPage must be between 1 and 100\"}\n")
	assertResponse(t, pullRequest(t, app, http.MethodPost, resolvePath, map[string]any{
		"url": metaTestListURL, "scope": "everyone",
	}), http.StatusBadRequest, "{\"code\":\"invalid_scope\",\"error\":\"scope must be one of: authored, assigned, involves, review-requested\"}\n")
	assertResponse(t, pullRequest(t, app, http.MethodPost, resolvePath, map[string]any{
		"url": "https://github.com/acme/widget/stacks", "scope": "assigned",
	}), http.StatusBadRequest, "{\"code\":\"invalid_scope\",\"error\":\"scope applies to pull request lists only\"}\n")
}

func mustJSONString(s string) string {
	quoted := strings.ReplaceAll(s, `\`, `\\`)
	quoted = strings.ReplaceAll(quoted, `"`, `\"`)
	return `"` + quoted + `"`
}
