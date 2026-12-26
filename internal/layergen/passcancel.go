package layergen

import "context"

// runPass runs one pass under its own cancelable child of the run's
// context, so CancelPass can stop that pass alone: its harness process
// group is killed through the pass's context while sibling passes keep
// running. The run's context still cancels every pass (CancelProject).
func (p *Pipeline) runPass(ctx context.Context, name PassName, env passEnv) error {
	passCtx, cancel := context.WithCancel(ctx)
	p.mu.Lock()
	if p.passCancels == nil {
		p.passCancels = map[PassName]context.CancelFunc{}
	}
	p.passCancels[name] = cancel
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.passCancels, name)
		p.mu.Unlock()
		cancel()
	}()
	return p.pass(name).Run(passCtx, env)
}

// CancelPass stops one pass that is in flight and reports whether there was
// one. The pass fails with the cancellation; the other passes of the run
// are untouched and keep their results.
func (p *Pipeline) CancelPass(name PassName) bool {
	p.mu.Lock()
	cancel, ok := p.passCancels[name]
	p.mu.Unlock()
	if ok {
		cancel()
	}
	return ok
}
