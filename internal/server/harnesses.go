package server

import (
	"go.laravel.com/web"
	"net/http"

	"github.com/mohammed-io/letsreview/internal/layergen"
)

// handleHarnesses reports the supported ACP harnesses and their setup
// status for the settings/providers page.
func (s *Server) handleHarnesses(r *web.Request) *web.Response {
	return jsonResponse(http.StatusOK, map[string]any{
		"harnesses": layergen.InspectHarnesses(r.Context()),
	})
}
