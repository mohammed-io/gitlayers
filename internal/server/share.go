package server

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/mohammed-io/gitlayers/internal/tunnel"
)

// Sharing with a phone: one tunnel, from any provider in internal/tunnel,
// that reaches only the gate in share_gate.go, never the server's listener.

const (
	shareOff      = "off"
	shareStarting = "starting"
	shareOn       = "on"

	shareStartTimeout = 45 * time.Second
	// Providers limit how often tunnels can be made, so starts are spaced
	// out, and much further apart once one has said no.
	shareCooldown    = 10 * time.Second
	shareRateBackoff = 5 * time.Minute
)

var errShareCooldown = errors.New("a tunnel was started a moment ago; wait a few seconds and try again")

// liveTunnel is what sharing needs from a running tunnel.
type liveTunnel interface {
	URL() string
	Done() <-chan struct{}
	Stop()
}

type tunnelStarter func(ctx context.Context, p tunnel.Provider, target string) (liveTunnel, error)

func startTunnelProgram(ctx context.Context, p tunnel.Provider, target string) (liveTunnel, error) {
	bin, err := p.Find()
	if err != nil {
		return nil, err
	}
	t, err := tunnel.Start(ctx, p, bin, target)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// shareAttempt is one start, shared by every caller that asks while it runs.
type shareAttempt struct {
	provider string
	cancel   context.CancelFunc
	done     chan struct{}
	err      error
}

// share holds the one tunnel. The zero value is off and ready to use.
type share struct {
	mu        sync.Mutex
	start     tunnelStarter // nil means the provider's program
	now       func() time.Time
	attempt   *shareAttempt
	tun       liveTunnel
	provider  string // of tun
	gate      *shareGate
	lastErr   string
	notBefore map[string]time.Time // by provider
}

type shareState struct {
	State    string
	Provider string // when starting or on
	URL      string // the pairing link for the scope asked, only when on
	Error    string
}

// state reports sharing, with the link that opens scope: a project id, or ""
// for every project.
func (s *share) state(scope string) shareState {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.tun != nil:
		return shareState{State: shareOn, Provider: s.provider, URL: s.gate.pairURL(s.tun.URL(), scope)}
	case s.attempt != nil:
		return shareState{State: shareStarting, Provider: s.attempt.provider}
	default:
		return shareState{State: shareOff, Error: s.lastErr}
	}
}

func (s *share) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// open starts sharing and returns when the tunnel is up or has failed. life
// is the server's lifetime. A tunnel already up or starting is kept, whatever
// provider was asked for.
func (s *share) open(life context.Context, p tunnel.Provider, newGate func() (*shareGate, error)) error {
	s.mu.Lock()
	if s.tun != nil {
		s.mu.Unlock()
		return nil
	}
	if a := s.attempt; a != nil {
		s.mu.Unlock()
		<-a.done
		return a.err
	}
	if s.clock().Before(s.notBefore[p.ID]) {
		s.mu.Unlock()
		return errShareCooldown
	}
	ctx, cancel := context.WithTimeout(life, shareStartTimeout)
	defer cancel()
	a := &shareAttempt{provider: p.ID, cancel: cancel, done: make(chan struct{})}
	s.attempt, s.lastErr = a, ""
	s.wait(p.ID, shareCooldown)
	start := s.start
	if start == nil {
		start = startTunnelProgram
	}
	s.mu.Unlock()

	gate, err := newGate()
	var tun liveTunnel
	if err == nil {
		tun, err = start(ctx, p, gate.target())
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	defer close(a.done)
	// Stop was asked while this was starting.
	stopped := s.attempt != a
	if !stopped {
		s.attempt = nil
	}
	if err == nil && stopped {
		tun.Stop()
		err = context.Canceled
	}
	if err != nil {
		if gate != nil {
			gate.close()
		}
		if errors.Is(err, tunnel.ErrRateLimited) {
			s.wait(p.ID, shareRateBackoff)
		}
		if !stopped && !errors.Is(err, context.Canceled) {
			s.lastErr = err.Error()
		}
		a.err = err
		return err
	}
	gate.setPublicURL(tun.URL())
	s.tun, s.gate, s.provider = tun, gate, p.ID
	go s.watch(tun)
	return nil
}

// wait holds off the next start of a provider. The caller holds the lock.
func (s *share) wait(provider string, d time.Duration) {
	if s.notBefore == nil {
		s.notBefore = map[string]time.Time{}
	}
	s.notBefore[provider] = s.clock().Add(d)
}

// watch closes the gate when the tunnel dies on its own.
func (s *share) watch(tun liveTunnel) {
	<-tun.Done()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tun != tun {
		return
	}
	s.gate.close()
	s.tun, s.gate = nil, nil
	s.lastErr = "The tunnel stopped. Start it again."
}

// stop ends sharing, or the start in progress. It reports whether there was
// anything to stop.
func (s *share) stop() bool {
	s.mu.Lock()
	tun, gate, a := s.tun, s.gate, s.attempt
	s.tun, s.gate, s.attempt, s.lastErr = nil, nil, nil, ""
	s.mu.Unlock()
	if a != nil {
		a.cancel()
		<-a.done
	}
	if gate != nil {
		gate.close()
	}
	if tun != nil {
		tun.Stop()
	}
	return tun != nil || a != nil
}
