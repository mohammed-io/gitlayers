package server

import (
	"context"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/mohammed-io/letsreview/internal/layergen"
)

// installHarnessAdapter installs a provider's ACP adapter with npm. The
// package comes from a fixed table, never from the request, and only a
// loopback client may ask: it runs code on this machine.
func (s *Server) installHarnessAdapter(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		http.Error(w, "Adapters can only be installed from this computer", http.StatusForbidden)
		return
	}
	pkg, ok := layergen.AdapterPackages[r.PathValue("id")]
	if !ok {
		http.Error(w, "This provider has no installable adapter", http.StatusNotFound)
		return
	}
	// Not tied to the request: closing the tab must not leave a half install.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "npm", "install", "-g", pkg).CombinedOutput()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		tail := strings.Join(lines[max(0, len(lines)-4):], "\n")
		http.Error(w, strings.TrimSpace("npm install failed: "+err.Error()+"\n"+tail), http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
