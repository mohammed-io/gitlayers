package server

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
)

// startWriteTimeoutStreamServer serves app with a real listener and a short
// WriteTimeout, so tests can prove SSE handlers extend the per-connection
// write deadline past it.
func startWriteTimeoutStreamServer(t *testing.T, app *Server, timeout time.Duration) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := &http.Server{Handler: app.Handler(), WriteTimeout: timeout}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	return "http://" + ln.Addr().String()
}

// TestPipelineStreamOutlivesServerWriteTimeout connects to the pipeline
// stream on a server with a short WriteTimeout, waits well past that timeout
// with the stream quiet, then publishes an event. The stream must still
// deliver the frame: each SSE write pushes the connection's write deadline
// forward.
func TestPipelineStreamOutlivesServerWriteTimeout(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	base := startWriteTimeoutStreamServer(t, app, 250*time.Millisecond)
	projectID := onlyProjectID(t, app)

	resp, rd := openStream(t, base, projectID, "")
	defer disconnect(t, resp)

	first, err := nextSSEFrame(t, rd)
	if err != nil || first.event != "snapshot" {
		t.Fatalf("expected snapshot first (err=%v event=%q)", err, first.event)
	}

	time.Sleep(600 * time.Millisecond) // 2.4x WriteTimeout, with no heartbeat due

	passID := app.pipelineEvents().publish(projectID, "pass", ssePassPayload{
		Pass:    layergen.PassState{Name: layergen.PassLayers, Title: "Layering", Status: layergen.PassDone},
		Overall: layergen.PassRunning,
	})
	frame, err := nextSSEFrame(t, rd)
	if err != nil {
		t.Fatalf("stream did not outlive WriteTimeout: %v", err)
	}
	if frame.event != "pass" || frame.id != passID {
		t.Fatalf("frame after WriteTimeout = %+v, want pass id %d", frame, passID)
	}
}

// TestHunkQuestionStreamOutlivesServerWriteTimeout proves the hunk question
// stream also pushes the write deadline forward: after an initial delta, a
// long quiet gap past WriteTimeout must not sever the stream before the next
// delta and done arrive.
func TestHunkQuestionStreamOutlivesServerWriteTimeout(t *testing.T) {
	app := newTestServer(t, makeRepo(t))
	path, sessionID, hunkID, _, _ := seedHunkQuestionFixture(t, app, true)

	gate := make(chan struct{})
	started := make(chan struct{})
	app.answerQuestion = func(ctx context.Context, req layergen.QuestionRequest) (layergen.QuestionAnswer, error) {
		req.Sink("first")
		close(started)
		select {
		case <-gate:
		case <-ctx.Done():
			return layergen.QuestionAnswer{}, ctx.Err()
		}
		req.Sink("second")
		return layergen.QuestionAnswer{Text: "firstsecond"}, nil
	}
	srv := startWriteTimeoutStreamServer(t, app, 250*time.Millisecond)

	questionID := askHunkQuestionFor(t, app, path, sessionID, hunkID, "Why?")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("answer never started")
	}

	sc, closeStream := openQuestionStream(t, srv+path+"/sessions/"+sessionID+"/questions/"+questionID+"/stream")
	defer closeStream()
	first := readSSEEvents(t, sc, 1)
	if first[0].Event != "delta" || first[0].Data["text"] != "first" {
		t.Fatalf("first event = %+v, want delta first", first[0])
	}

	time.Sleep(600 * time.Millisecond) // 2.4x WriteTimeout, stream quiet
	close(gate)

	rest := readSSEEvents(t, sc, 2)
	if rest[0].Event != "delta" || rest[0].Data["text"] != "second" {
		t.Fatalf("event after WriteTimeout = %+v, want delta second", rest[0])
	}
	if rest[1].Event != "done" || rest[1].Data["text"] != "firstsecond" {
		t.Fatalf("final event = %+v, want done firstsecond", rest[1])
	}
}
