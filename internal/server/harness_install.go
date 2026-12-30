package server

import (
	"bytes"
	"context"
	"go.laravel.com/web"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
	"github.com/mohammed-io/letsreview/internal/proc"
)

// installHarnessAdapter installs a provider's ACP adapter with npm. The
// package comes from a fixed table, never from the request, and only a
// loopback client may ask: it runs code on this machine.
func (s *Server) installHarnessAdapter(r *web.Request) *web.Response {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		return textResponse(http.StatusForbidden, "Adapters can only be installed from this computer")
	}
	pkg, ok := layergen.AdapterPackages[r.PathValue("id")]
	if !ok {
		return textResponse(http.StatusNotFound, "This provider has no installable adapter")
	}
	// Not tied to the request: closing the tab must not leave a half install.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
	defer cancel()
	var out bytes.Buffer
	_, err = proc.Run(ctx, "npm", []string{"install", "-g", pkg}, proc.Options{Stdout: &out, Stderr: &out})
	if err != nil {
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		tail := strings.Join(lines[max(0, len(lines)-4):], "\n")
		return textResponse(http.StatusBadGateway, strings.TrimSpace("npm install failed: "+err.Error()+"\n"+tail))
	}
	return web.NoContent()
}
