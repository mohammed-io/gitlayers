package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"go.laravel.com/web"
)

// diagramTimeout bounds one on-demand draw, which no request cancels.
const diagramTimeout = 30 * time.Minute

// diagramJob is the state of one layer's latest draw, as the UI reads it.
type diagramJob struct {
	Drawing bool   `json:"drawing"`
	Count   *int   `json:"count,omitempty"`
	Error   string `json:"error,omitempty"`
	cancel  context.CancelFunc
}

// diagramJobs tracks draws in memory, so a page that was left or reloaded
// can still show that one is running and how it ended.
type diagramJobs struct {
	mu   sync.Mutex
	jobs map[string]diagramJob
}

// start registers a draw and returns its context, detached from the request.
// ok is false while the same layer is already being drawn.
func (d *diagramJobs) start(parent context.Context, key string) (context.Context, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.jobs[key].Drawing {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), diagramTimeout)
	if d.jobs == nil {
		d.jobs = map[string]diagramJob{}
	}
	d.jobs[key] = diagramJob{Drawing: true, cancel: cancel}
	return ctx, true
}

func (d *diagramJobs) finish(key string, count int, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.jobs[key].cancel()
	done := diagramJob{Count: &count}
	if err != nil {
		done = diagramJob{Error: err.Error()}
	}
	d.jobs[key] = done
}

func (d *diagramJobs) get(key string) diagramJob {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.jobs[key]
}

// cancelAll stops running draws so their tools do not outlive the server.
func (d *diagramJobs) cancelAll() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, job := range d.jobs {
		if job.cancel != nil {
			job.cancel()
		}
	}
}

func diagramJobKey(projectID string, layerID int) string {
	return fmt.Sprintf("%s/%d", projectID, layerID)
}

// projectLayerDiagramsStatus serves GET .../change-stack/layers/{id}/diagrams:
// whether that layer is being drawn, and the outcome of its last draw.
func (s *Server) projectLayerDiagramsStatus(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	if _, ok := s.project(projectID); !ok {
		return errorResponse(http.StatusNotFound, errors.New("project not found"))
	}
	layerID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		return errorResponse(http.StatusBadRequest, errors.New("layer id must be a number"))
	}
	return jsonResponse(http.StatusOK, s.diagramJobs.get(diagramJobKey(projectID, layerID)))
}
