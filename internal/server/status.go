package server

import (
	"go.laravel.com/web"
	"net/http"
	"time"

	"github.com/mohammed-io/letsreview/internal/store"
	"github.com/mohammed-io/letsreview/internal/version"
)

// GET /api/status is the read-only operations summary behind
// `letsreview status`: the server version plus one row per project with
// its branches, latest pipeline run and unresolved comment count. The
// per-project endpoints each cover one concern for one project; a
// multi-project overview would need N+ requests, so the composition runs
// here against the already-open store (single-owner lock) instead.

type statusBranch struct {
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
}

type statusRun struct {
	RunID        string     `json:"runId"`
	State        string     `json:"state"`
	ErrorMessage string     `json:"errorMessage,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	StartedAt    *time.Time `json:"startedAt,omitempty"`
	FinishedAt   *time.Time `json:"finishedAt,omitempty"`
}

type statusProject struct {
	ID                 string         `json:"id"`
	Path               string         `json:"path"`
	State              string         `json:"state"`
	CreatedAt          time.Time      `json:"createdAt"`
	LastPing           time.Time      `json:"lastPing"`
	Branches           []statusBranch `json:"branches"`
	LatestRun          *statusRun     `json:"latestRun"`
	UnresolvedComments int            `json:"unresolvedComments"`
}

type statusResponse struct {
	Version  string          `json:"version"`
	Projects []statusProject `json:"projects"`
}

func (s *Server) status(r *web.Request) *web.Response {
	return jsonResponse(http.StatusOK, s.buildStatus())
}

// buildStatus assembles the summary. Every query is best-effort like the
// rest of the read paths: a failing branch/counts query logs and yields
// an empty section instead of failing the whole report.
func (s *Server) buildStatus() statusResponse {
	resp := statusResponse{Version: version.Version, Projects: []statusProject{}}

	projects, err := s.statusProjects()
	if err != nil {
		Log.Error("status: list projects", "err", err)
		return resp
	}
	branches, err := s.statusBranches()
	if err != nil {
		Log.Error("status: list branches", "err", err)
		branches = map[string][]statusBranch{}
	}
	unresolved, err := s.statusUnresolvedComments()
	if err != nil {
		Log.Error("status: count unresolved comments", "err", err)
		unresolved = map[string]int{}
	}

	for _, p := range projects {
		row := statusProject{
			ID:                 p.ID,
			Path:               p.Path,
			State:              p.State,
			CreatedAt:          p.CreatedAt,
			LastPing:           p.LastPing,
			Branches:           branches[p.ID],
			UnresolvedComments: unresolved[p.ID],
		}
		if row.Branches == nil {
			row.Branches = []statusBranch{}
		}
		runs, err := s.store.db.ListRuns(p.ID, 1)
		if err != nil {
			Log.Error("status: latest run", "project", p.ID, "err", err)
		} else if len(runs) > 0 {
			row.LatestRun = statusRunOf(runs[0])
		}
		resp.Projects = append(resp.Projects, row)
	}
	return resp
}

// statusProjects reads the project rows including the state column the
// wire Project shape does not carry.
func (s *Server) statusProjects() ([]statusProject, error) {
	projects, err := s.store.db.ListProjects()
	if err != nil {
		return nil, err
	}
	out := make([]statusProject, 0, len(projects))
	for _, p := range projects {
		out = append(out, statusProject{
			ID: p.ID, Path: p.Path, State: p.State,
			CreatedAt: p.CreatedAt, LastPing: p.LastPing,
		})
	}
	return out, nil
}

// statusBranches groups every branch row by project id, ordered by name.
func (s *Server) statusBranches() (map[string][]statusBranch, error) {
	branches, err := s.store.db.AllBranches()
	if err != nil {
		return nil, err
	}
	out := map[string][]statusBranch{}
	for _, b := range branches {
		out[b.ProjectID] = append(out[b.ProjectID], statusBranch{
			Name: b.Name, CreatedAt: b.CreatedAt, LastSeenAt: b.LastSeenAt,
		})
	}
	return out, nil
}

// statusUnresolvedComments counts resolved = 0 comments per project (the
// partial index idx_comments_unresolved makes this a cheap scan).
func (s *Server) statusUnresolvedComments() (map[string]int, error) {
	return s.store.db.UnresolvedCountByProject()
}

// statusRunOf converts a store run row into the summary shape: finishedAt
// is whichever terminal timestamp the state machine stamped (success_at,
// else errored_at; 'ready' has none).
func statusRunOf(run store.PipelineRun) *statusRun {
	out := &statusRun{
		RunID:        run.RunID,
		State:        run.State,
		ErrorMessage: run.ErrorMessage,
		CreatedAt:    run.CreatedAt,
		StartedAt:    run.StartedAt,
	}
	if run.SuccessAt != nil {
		out.FinishedAt = run.SuccessAt
	} else {
		out.FinishedAt = run.ErroredAt
	}
	return out
}
