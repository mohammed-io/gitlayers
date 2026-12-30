package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/store"
)

type testSSEEvent struct {
	Event string
	Data  map[string]string
}

// readSSEEvents reads n complete SSE events from sc.
func readSSEEvents(t *testing.T, sc *bufio.Scanner, n int) []testSSEEvent {
	t.Helper()
	var out []testSSEEvent
	var ev testSSEEvent
	for len(out) < n && sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			ev.Event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev.Data); err != nil {
				t.Fatalf("decode sse data: %v", err)
			}
		case line == "" && ev.Event != "":
			out = append(out, ev)
			ev = testSSEEvent{}
		}
	}
	if len(out) < n {
		t.Fatalf("stream ended after %d events, want %d (scan err %v)", len(out), n, sc.Err())
	}
	return out
}

func openQuestionStream(t *testing.T, url string) (*bufio.Scanner, func()) {
	t.Helper()
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", resp.StatusCode)
	}
	return bufio.NewScanner(resp.Body), func() { _ = resp.Body.Close() }
}

// seedHunkQuestionFixture creates a review session with its first hunk and,
// when withDescribe is set, a saved describe session for the same diff.
func seedHunkQuestionFixture(t *testing.T, app *Server, withDescribe bool) (path, sessionID, hunkID, diffHash, projectID string) {
	t.Helper()
	projectID = onlyProjectID(t, app)
	path = scope(t, app)
	session := postJSON[Session](t, app.Handler(), path+"/sessions", map[string]string{"mode": "working"})
	catalog := getJSON[HunkCatalog](t, app.Handler(), path+"/sessions/"+session.ID+"/hunks")
	if withDescribe {
		if err := app.store.db.UpsertPassACPSession(store.PassACPSession{
			ProjectID: projectID, DiffHash: catalog.DiffHash, Pass: "describe",
			Bin: "codex-acp", Model: "gpt-test", Cwd: t.TempDir(), ACPSessionID: "describe-sess",
		}); err != nil {
			t.Fatalf("seed describe session: %v", err)
		}
	}
	return path, session.ID, catalog.Hunks[0].ID, catalog.DiffHash, projectID
}

func askHunkQuestionFor(t *testing.T, app *Server, path, sessionID, hunkID, question string) string {
	t.Helper()
	rec := canvasDo(t, app, http.MethodPost, path+"/sessions/"+sessionID+"/hunks/"+hunkID+"/questions", map[string]any{
		"question": question,
	})
	asked := decodeCanvas[struct {
		Question HunkQuestion `json:"question"`
	}](t, rec, http.StatusCreated)
	if !asked.Question.Answering {
		t.Fatalf("new question should report answering: %+v", asked.Question)
	}
	return asked.Question.ID
}

// A question forks the saved describe session with the hunk and question. The
// stream replays the text so far on reconnect, then finishes with done. The
// final answer is stored as an explanation linked to the request, and the
// question reports forked with nothing in flight.
func TestHunkQuestionForksDescribeSessionAndStreams(t *testing.T) {
	app := newTestServer(t, makeRepo(t))
	path, sessionID, hunkID, _, _ := seedHunkQuestionFixture(t, app, true)

	gate := make(chan struct{})
	asked := make(chan layergen.QuestionRequest, 1)
	app.answerQuestion = func(ctx context.Context, req layergen.QuestionRequest) (layergen.QuestionAnswer, error) {
		asked <- req
		req.Sink("Hel")
		select {
		case <-gate:
		case <-ctx.Done():
			return layergen.QuestionAnswer{}, ctx.Err()
		}
		req.Sink("lo")
		return layergen.QuestionAnswer{Text: "Hello", Forked: true}, nil
	}
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()

	questionID := askHunkQuestionFor(t, app, path, sessionID, hunkID, "Why twice?")
	req := <-asked
	if req.Saved.SessionID != "describe-sess" || req.Saved.Cwd == "" {
		t.Fatalf("saved session = %+v, want describe-sess", req.Saved)
	}
	if !strings.Contains(req.ForkPrompt, "Reviewer question: Why twice?") || !strings.Contains(req.ForkPrompt, "```diff") {
		t.Fatalf("fork prompt missing question or hunk diff:\n%s", req.ForkPrompt)
	}
	if strings.Contains(req.ForkPrompt, "Analysis already produced") {
		t.Fatal("fork prompt should not carry the fresh-session analysis")
	}

	url := srv.URL + path + "/sessions/" + sessionID + "/questions/" + questionID + "/stream"
	live, closeLive := openQuestionStream(t, url)
	defer closeLive()
	first := readSSEEvents(t, live, 1)
	if first[0].Event != "delta" || first[0].Data["text"] != "Hel" {
		t.Fatalf("first live event = %+v, want delta Hel", first[0])
	}

	replay, closeReplay := openQuestionStream(t, url)
	defer closeReplay()
	replayed := readSSEEvents(t, replay, 1)
	if replayed[0].Event != "delta" || replayed[0].Data["text"] != "Hel" {
		t.Fatalf("reconnect event = %+v, want replayed delta Hel", replayed[0])
	}

	close(gate)
	rest := readSSEEvents(t, live, 2)
	if rest[0].Event != "delta" || rest[0].Data["text"] != "lo" {
		t.Fatalf("second live event = %+v, want delta lo", rest[0])
	}
	if rest[1].Event != "done" || rest[1].Data["text"] != "Hello" {
		t.Fatalf("final event = %+v, want done Hello", rest[1])
	}

	exps, err := app.store.db.ListExplanations(sessionID)
	if err != nil {
		t.Fatalf("list explanations: %v", err)
	}
	if len(exps) != 1 || exps[0].RequestID != questionID || exps[0].Body != "Hello" {
		t.Fatalf("explanations = %+v, want one answer linked to the question", exps)
	}

	catalog := getJSON[HunkCatalog](t, app.Handler(), path+"/sessions/"+sessionID+"/hunks")
	q := catalog.Hunks[0].Questions[0]
	if q.Status != "answered" || q.Answering || !q.Forked || q.Error != "" {
		t.Fatalf("question state = %+v, want answered, forked, not answering", q)
	}
}

// When the answer fails, nothing is stored as an explanation, the question
// reports the error, and a stream opened afterwards gets failed with it.
func TestHunkQuestionFailureStreamsFailed(t *testing.T) {
	app := newTestServer(t, makeRepo(t))
	path, sessionID, hunkID, _, _ := seedHunkQuestionFixture(t, app, true)
	app.answerQuestion = func(context.Context, layergen.QuestionRequest) (layergen.QuestionAnswer, error) {
		return layergen.QuestionAnswer{}, errors.New("codex ACP session/prompt: boom")
	}
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()

	questionID := askHunkQuestionFor(t, app, path, sessionID, hunkID, "Why?")
	sc, closeStream := openQuestionStream(t, srv.URL+path+"/sessions/"+sessionID+"/questions/"+questionID+"/stream")
	defer closeStream()
	ev := readSSEEvents(t, sc, 1)
	if ev[0].Event != "failed" || !strings.Contains(ev[0].Data["error"], "boom") {
		t.Fatalf("event = %+v, want failed with the agent error", ev[0])
	}

	exps, err := app.store.db.ListExplanations(sessionID)
	if err != nil || len(exps) != 0 {
		t.Fatalf("explanations = %+v (err %v), want none", exps, err)
	}
	catalog := getJSON[HunkCatalog](t, app.Handler(), path+"/sessions/"+sessionID+"/hunks")
	q := catalog.Hunks[0].Questions[0]
	if q.Status != "open" || q.Answering || q.Forked || !strings.Contains(q.Error, "boom") {
		t.Fatalf("question state = %+v, want open with error", q)
	}
}

// Only the describe and layers sessions are kept for forking; other passes are
// ignored, and the next hook call for the same pass replaces the earlier one.
func TestRecordPassSessionsKeepsForkedPassesOnly(t *testing.T) {
	app := newTestServer(t, makeRepo(t))
	projectID := onlyProjectID(t, app)
	hook := app.recordPassSessions(projectID, "diff-x", nil)

	hook(layergen.PassReview, layergen.ACPSession{SessionID: "review-sess", Bin: "codex-acp", Cwd: "/r"})
	if _, ok, _ := app.store.db.GetPassACPSession(projectID, "diff-x", "review"); ok {
		t.Fatal("review pass session must not be recorded")
	}

	hook(layergen.PassLayers, layergen.ACPSession{SessionID: "layers-sess", Bin: "codex-acp", Cwd: "/l"})
	if got, ok, _ := app.store.db.GetPassACPSession(projectID, "diff-x", "layers"); !ok || got.ACPSessionID != "layers-sess" {
		t.Fatalf("layers session = %+v ok=%v, want layers-sess", got, ok)
	}

	hook(layergen.PassDescribe, layergen.ACPSession{SessionID: "first", Bin: "codex-acp", Cwd: "/a"})
	hook(layergen.PassDescribe, layergen.ACPSession{SessionID: "second", Bin: "codex-acp", Cwd: "/b"})
	got, ok, err := app.store.db.GetPassACPSession(projectID, "diff-x", "describe")
	if err != nil || !ok || got.ACPSessionID != "second" || got.Cwd != "/b" {
		t.Fatalf("describe session = %+v ok=%v err=%v, want second", got, ok, err)
	}
}
