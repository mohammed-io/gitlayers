package server

import (
	"errors"
	"fmt"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"net/http"

	"github.com/mohammed-io/letsreview/internal/config"
)

// maxModelSettingsBody bounds the PUT body; a full settings payload is a few
// KB at most.
const maxModelSettingsBody = 64 << 10

// getModelSettings serves GET /api/settings/models: the global model
// settings from ~/.letsreview/config.toml.
func (s *Server) getModelSettings(_ *web.Request) *web.Response {
	settings, err := config.LoadModelSettings()
	if err != nil {
		return errorResponse(http.StatusInternalServerError, err)
	}
	return jsonResponse(http.StatusOK, settings)
}

// putModelSettings serves PUT /api/settings/models. It replaces the managed
// global keys, then answers with the reloaded settings. Pipeline runs read
// config per run, so the change applies to the next run without a restart.
// The request passes through the same Host/Origin guard as every mutating
// route.
func (s *Server) putModelSettings(r *web.Request) *web.Response {
	var next config.ModelSettings
	err := validateJSON(r, maxModelSettingsBody, &next,
		rule.Field(&next.DefaultProvider, unknownModelSettingsFieldsRule{}))
	if err != nil {
		return errorResponse(http.StatusBadRequest, fmt.Errorf("decode model settings: %w", err))
	}
	if err := config.SaveModelSettings(next); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, config.ErrInvalidModelSettings) {
			status = http.StatusBadRequest
		}
		return errorResponse(status, err)
	}
	saved, err := config.LoadModelSettings()
	if err != nil {
		return errorResponse(http.StatusInternalServerError, err)
	}
	return jsonResponse(http.StatusOK, saved)
}
