package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"go.laravel.com/web"

	"github.com/mohammed-io/gitlayers/internal/tunnel"
)

const installTunnelTimeout = 5 * time.Minute

type tunnelStatus struct {
	State     string           `json:"state"`
	Provider  string           `json:"provider,omitempty"`
	URL       string           `json:"url,omitempty"`
	Error     string           `json:"error,omitempty"`
	Providers []tunnelProvider `json:"providers"`
}

type tunnelProvider struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	About          string `json:"about"`
	Private        bool   `json:"private"`
	Installed      bool   `json:"installed"`
	InstallCommand string `json:"installCommand,omitempty"`
	DownloadURL    string `json:"downloadUrl"`
}

func (s *Server) tunnelSnapshot(scope string) tunnelStatus {
	state := s.share.state(scope)
	status := tunnelStatus{State: state.State, Provider: state.Provider, URL: state.URL, Error: state.Error}
	for _, p := range tunnel.Providers() {
		installed := s.share.start != nil // tests supply their own tunnel
		if !installed {
			_, err := p.Find()
			installed = err == nil
		}
		status.Providers = append(status.Providers, tunnelProvider{
			ID: p.ID, Name: p.Name, About: p.About, Private: p.Private, DownloadURL: p.DownloadURL,
			Installed: installed, InstallCommand: p.InstallCommand(),
		})
	}
	return status
}

// fromThisComputer guards the routes that expose or change this machine.
func fromThisComputer(r *web.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return err == nil && ip != nil && ip.IsLoopback()
}

var errNotThisComputer = errors.New("this can only be done from the computer running gitlayers")

// tunnelRequest checks a request and reads which project the link is for.
func (s *Server) tunnelRequest(r *web.Request) (scope string, refused *web.Response) {
	if !fromThisComputer(r) { // the answers carry the key
		return "", errorResponse(http.StatusForbidden, errNotThisComputer)
	}
	scope = r.URL.Query().Get("project")
	if scope != "" {
		if _, ok := s.project(scope); !ok {
			return "", errorResponse(http.StatusNotFound, errors.New("project not found"))
		}
	}
	return scope, nil
}

func (s *Server) getTunnel(r *web.Request) *web.Response {
	scope, refused := s.tunnelRequest(r)
	if refused != nil {
		return refused
	}
	return jsonResponse(http.StatusOK, s.tunnelSnapshot(scope))
}

// startTunnel answers once the tunnel is up, so the page never polls for it.
func (s *Server) startTunnel(r *web.Request) *web.Response {
	scope, refused := s.tunnelRequest(r)
	if refused != nil {
		return refused
	}
	provider, ok := tunnel.Get(r.URL.Query().Get("provider"))
	if !ok {
		return errorResponse(http.StatusBadRequest, errors.New("unknown tunnel provider"))
	}
	guard := s.guard.Load()
	if guard == nil {
		return errorResponse(http.StatusConflict, errors.New("the server is not listening yet"))
	}
	local := net.JoinHostPort("localhost", guard.bindPort)
	err := s.share.open(s.lifetime.context(), provider, func() (*shareGate, error) {
		return newShareGate(s.Handler(), local, s.canonicalProjectRequest)
	})
	switch {
	case errors.Is(err, errShareCooldown), errors.Is(err, tunnel.ErrRateLimited):
		return errorResponse(http.StatusTooManyRequests, err)
	case errors.Is(err, tunnel.ErrNotInstalled):
		return errorResponse(http.StatusConflict, err)
	case err != nil && !errors.Is(err, context.Canceled):
		return errorResponse(http.StatusBadGateway, err)
	}
	return jsonResponse(http.StatusOK, s.tunnelSnapshot(scope))
}

func (s *Server) stopTunnel(r *web.Request) *web.Response {
	scope, refused := s.tunnelRequest(r)
	if refused != nil {
		return refused
	}
	s.share.stop()
	return jsonResponse(http.StatusOK, s.tunnelSnapshot(scope))
}

// installTunnel installs a provider's program after the person agreed in the
// dialog. The command is fixed; the request only picks a listed provider.
func (s *Server) installTunnel(r *web.Request) *web.Response {
	scope, refused := s.tunnelRequest(r)
	if refused != nil {
		return refused
	}
	provider, ok := tunnel.Get(r.URL.Query().Get("provider"))
	if !ok {
		return errorResponse(http.StatusBadRequest, errors.New("unknown tunnel provider"))
	}
	// Not tied to the request: closing the tab must not leave a half install.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), installTunnelTimeout)
	defer cancel()
	if err := provider.Install(ctx); err != nil {
		return errorResponse(http.StatusBadGateway, err)
	}
	return jsonResponse(http.StatusOK, s.tunnelSnapshot(scope))
}
