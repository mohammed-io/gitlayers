// Package tunnel runs the programs that make this computer reachable from a
// phone and reads their address from their output.
package tunnel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// stopGrace is how long a tunnel program gets to exit before it is killed.
const stopGrace = 3 * time.Second

// Tunnel is one running tunnel.
type Tunnel struct {
	url  string
	cmd  *exec.Cmd
	held io.Closer // closing it ends the program, as our own death would
	done chan struct{}
}

// URL is the https address, without a trailing slash.
func (t *Tunnel) URL() string { return t.url }

// Done is closed when the program has exited.
func (t *Tunnel) Done() <-chan struct{} { return t.done }

// Stop ends the program and waits for it. It is safe to call twice.
func (t *Tunnel) Stop() {
	t.end()
	select {
	case <-t.done:
	case <-time.After(stopGrace + time.Second):
		kill(t.cmd)
		<-t.done
	}
}

// Start runs the provider's program bin as a tunnel to the local target and
// returns once the address is known and connected. ctx bounds only the start:
// the tunnel then runs until Stop, or until this process dies. It only reads
// the program's output and never calls the address itself.
func Start(ctx context.Context, p Provider, bin, target string) (*Tunnel, error) {
	out := &lines{reader: p.reader(), settled: make(chan struct{})}
	cmd := command(bin, p.args(target))
	held, err := hold(cmd)
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", p.Name, err)
	}
	// One writer for both streams, so exec calls it from one goroutine.
	cmd.Stdout, cmd.Stderr = out, out
	// A grandchild holding the pipe open must not keep Wait from returning.
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", p.Name, err)
	}
	t := &Tunnel{cmd: cmd, held: held, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(t.done)
	}()

	select {
	case <-out.settled:
		url, blocked := out.result()
		if blocked != nil {
			t.Stop()
			return nil, blocked
		}
		t.url = url
		return t, nil
	case <-t.done:
		return nil, out.failure(p.Name + " exited")
	case <-ctx.Done():
		t.Stop()
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, ctx.Err()
		}
		return nil, out.failure(p.Name + " did not connect in time")
	}
}

// maxLine bounds an unfinished line held in memory.
const maxLine = 16 << 10

// lines splits the program's output into lines for its reader. It keeps
// draining after the tunnel is ready, or the program would block.
type lines struct {
	mu      sync.Mutex
	partial []byte
	reader  reader
	settled chan struct{} // closed once ready or blocked
	closed  bool
}

func (l *lines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.partial = append(l.partial, b...)
	for {
		end := bytes.IndexByte(l.partial, '\n')
		if end < 0 {
			break
		}
		l.reader.line(strings.TrimRight(string(l.partial[:end]), "\r"))
		l.partial = l.partial[end+1:]
	}
	if len(l.partial) > maxLine {
		l.partial = nil
	}
	if !l.closed && (l.reader.url() != "" || l.reader.blocked() != nil) {
		l.closed = true
		close(l.settled)
	}
	return len(b), nil
}

func (l *lines) result() (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.reader.url(), l.reader.blocked()
}

func (l *lines) failure(what string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.reader.failure(what)
}
