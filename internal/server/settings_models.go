package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/mohammed-io/letsreview/internal/config"
)

// maxModelSettingsBody bounds the PUT body; a full settings payload is a few
// KB at most.
const maxModelSettingsBody = 64 << 10

// getModelSettings serves GET /api/settings/models: the global model
// settings from ~/.letsreview/config.toml.
func (s *Server) getModelSettings(w http.ResponseWriter, _ *http.Request) {
	settings, err := config.LoadModelSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

// putModelSettings serves PUT /api/settings/models. It replaces the managed
// global keys, then answers with the reloaded settings. Pipeline runs read
// config per run, so the change applies to the next run without a restart.
// The request passes through the same Host/Origin guard as every mutating
// route.
func (s *Server) putModelSettings(w http.ResponseWriter, r *http.Request) {
	var next config.ModelSettings
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxModelSettingsBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&next); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("decode model settings: %w", err))
		return
	}
	if err := config.SaveModelSettings(next); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, config.ErrInvalidModelSettings) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err)
		return
	}
	saved, err := config.LoadModelSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}
