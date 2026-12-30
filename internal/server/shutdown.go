package server

import (
	"context"
	"sync"
	"time"
)

// lifetime ties background work and long-lived streams to the server: stop
// cancels their context, and wait lets their tool processes exit before the
// process does. The zero value is ready to use.
type lifetime struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	running sync.WaitGroup
}

func (l *lifetime) context() context.Context {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.init()
	return l.ctx
}

func (l *lifetime) init() {
	if l.ctx == nil {
		l.ctx, l.cancel = context.WithCancel(context.Background())
	}
}

// run starts f in the background. Work started after stop sees a cancelled
// context and is not waited for.
func (l *lifetime) run(f func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.init()
	if l.ctx.Err() != nil {
		go f()
		return
	}
	l.running.Add(1)
	go func() {
		defer l.running.Done()
		f()
	}()
}

func (l *lifetime) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.init()
	l.cancel()
}

func (l *lifetime) wait(timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		l.running.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		Log.Warn("shutdown proceeding with background work still finishing")
	}
}

// WithShutdownProgress reports each step of a graceful shutdown as it starts.
func WithShutdownProgress(report func(step string)) Option {
	return func(s *Server) { s.shutdownProgress = report }
}

func (s *Server) shutdownStep(step string) {
	if s.shutdownProgress != nil {
		s.shutdownProgress(step)
	}
}
