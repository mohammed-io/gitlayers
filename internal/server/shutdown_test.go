package server

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestShutdownCancelsBackgroundWorkAndWaitsForIt(t *testing.T) {
	var l lifetime
	finished := make(chan struct{})
	l.run(func() {
		<-l.context().Done()
		time.Sleep(20 * time.Millisecond) // a tool process exiting
		close(finished)
	})

	l.stop()
	l.wait(time.Second)

	select {
	case <-finished:
	default:
		t.Fatal("wait returned before the cancelled work finished")
	}
}

func TestShutdownDoesNotWaitForUnusedConnections(t *testing.T) {
	app := newTestServer(t, makeRepo(t))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- app.ServeWithShutdown(serveCtx, listener) }()

	// A browser preconnect: opened, never used.
	unused, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer unused.Close()
	// Make sure the server has accepted it before shutting down.
	response, err := http.Get("http://" + listener.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()

	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown waited on an unused connection")
	}
}

func TestShutdownWaitIsBounded(t *testing.T) {
	var l lifetime
	release := make(chan struct{})
	defer close(release)
	l.run(func() { <-release })
	l.stop()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { l.wait(10 * time.Millisecond); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("wait must give up on work that ignores cancellation")
	}
}
