package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"
)

// waitFixture is a session on a server whose waits tick fast.
type waitFixture struct {
	srv       *MCPServer
	sessionID string
	afterSeq  int64
	base      string
	scope     string
}

func newWaitFixture(t *testing.T) waitFixture {
	t.Helper()
	repo := makeMCPRepo(t)
	srv := newTestMCPServer(t, "127.0.0.1:0")
	srv.pollEvery = 5 * time.Millisecond
	srv.progressEvery = 20 * time.Millisecond
	sessionID, afterSeq := startSession(t, srv, repo)
	base := srv.httpAddr()
	return waitFixture{srv, sessionID, afterSeq, base, projectScope(t, base, repo)}
}

func (f waitFixture) askToExplain(t *testing.T) {
	t.Helper()
	postAPI(t, f.base, f.scope+"/sessions/"+f.sessionID+"/explain", map[string]any{
		"filePath": "main.go", "startLine": 1, "endLine": 3,
	}, &map[string]any{})
}

type waitOutcome struct {
	Status string `json:"status"`
	pendingEvents
}

func decodeWait(t *testing.T, out any) waitOutcome {
	t.Helper()
	encoded, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal wait result: %v", err)
	}
	var decoded waitOutcome
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("decode wait result: %v", err)
	}
	return decoded
}

func (f waitFixture) wait(t *testing.T, afterSeq int64, timeout time.Duration) waitOutcome {
	t.Helper()
	out, err := f.srv.doWaitForReview(context.Background(), f.sessionID, afterSeq, timeout, func(time.Duration) {})
	if err != nil {
		t.Fatalf("wait for review: %v", err)
	}
	return decodeWait(t, out)
}

func TestMCPWaitForReviewReturnsWhenTheReviewerActs(t *testing.T) {
	f := newWaitFixture(t)
	done := make(chan waitOutcome, 1)
	go func() {
		out, err := f.srv.doWaitForReview(context.Background(), f.sessionID, f.afterSeq, time.Minute, func(time.Duration) {})
		if err != nil {
			t.Errorf("wait for review: %v", err)
		}
		done <- decodeWait(t, out)
	}()

	select {
	case got := <-done:
		t.Fatalf("returned before the reviewer did anything: %+v", got)
	case <-time.After(50 * time.Millisecond):
	}
	f.askToExplain(t)

	select {
	case got := <-done:
		if got.Status != "events" || got.Count != 1 || got.Events[0].Type != "explanation_requested" || got.LastSeq <= f.afterSeq {
			t.Fatalf("unexpected result: %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not return after the reviewer asked a question")
	}
}

func TestMCPWaitForReviewIgnoresTheAgentsOwnEvents(t *testing.T) {
	f := newWaitFixture(t)
	f.askToExplain(t)
	asked := f.wait(t, f.afterSeq, time.Second)

	if _, err := f.srv.doSubmitExplanation(context.Background(), f.sessionID, "main.go", 1, 3, "because"); err != nil {
		t.Fatalf("submit explanation: %v", err)
	}
	got := f.wait(t, asked.LastSeq, 100*time.Millisecond)

	if got.Status != "timeout" || got.LastSeq <= asked.LastSeq {
		t.Fatalf("own answer must not end the wait, and the cursor must pass it: %+v", got)
	}
}

func TestMCPWaitForReviewTimesOut(t *testing.T) {
	f := newWaitFixture(t)
	got := f.wait(t, f.afterSeq, 50*time.Millisecond)
	if got.Status != "timeout" || got.Count != 0 || got.LastSeq != f.afterSeq {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestMCPWaitForReviewStopsWhenCancelled(t *testing.T) {
	f := newWaitFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := f.srv.doWaitForReview(ctx, f.sessionID, f.afterSeq, time.Minute, func(time.Duration) {})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected the context error, got %v", err)
	}
}

func TestMCPWaitTimeoutBounds(t *testing.T) {
	for seconds, want := range map[int]time.Duration{
		0: defaultWaitTimeout, -1: defaultWaitTimeout, 30: 30 * time.Second, 1 << 40: maxWaitTimeout,
	} {
		if got := waitTimeout(seconds); got != want {
			t.Errorf("waitTimeout(%d) = %v, want %v", seconds, got, want)
		}
	}
}

// Over real stdio: a blocked wait reports progress, other tools still answer,
// and the wait then returns the reviewer's action.
func TestMCPWaitForReviewOverStdio(t *testing.T) {
	f := newWaitFixture(t)
	inRead, in := io.Pipe()
	out, outWrite := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.srv.Run(ctx, inRead, outWrite)

	messages := make(chan map[string]any, 100)
	go func() {
		lines := bufio.NewScanner(out)
		lines.Buffer(nil, 1<<20)
		for lines.Scan() {
			var msg map[string]any
			if json.Unmarshal(lines.Bytes(), &msg) == nil {
				messages <- msg
			}
		}
	}()
	send := func(msg map[string]any) {
		t.Helper()
		msg["jsonrpc"] = "2.0"
		if err := json.NewEncoder(in).Encode(msg); err != nil {
			t.Fatalf("send: %v", err)
		}
	}
	until := func(match func(map[string]any) bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case msg := <-messages:
				if match(msg) {
					return
				}
			case <-deadline:
				t.Fatal("expected message did not arrive")
			}
		}
	}
	response := func(id float64) func(map[string]any) bool {
		return func(msg map[string]any) bool { return msg["id"] == id }
	}
	call := func(id int, name string, meta map[string]any) {
		send(map[string]any{"id": id, "method": "tools/call", "params": map[string]any{
			"name": name, "_meta": meta,
			"arguments": map[string]any{"sessionId": f.sessionID, "afterSeq": f.afterSeq},
		}})
	}

	send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test", "version": "0"},
	}})
	until(response(1))
	send(map[string]any{"method": "notifications/initialized"})

	call(2, "wait_for_review", map[string]any{"progressToken": "wait-1"})
	until(func(msg map[string]any) bool { return msg["method"] == "notifications/progress" })
	call(3, "get_pending_events", nil)
	until(response(3))
	f.askToExplain(t)
	until(response(2))
}
