package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// PassACPSession is the ACP session a pipeline pass ran in. Cwd is the
// directory the session was created under: ACP adapters key persisted
// sessions by cwd, so a fork must use the same one.
type PassACPSession struct {
	ProjectID    string
	DiffHash     string
	Pass         string
	Bin          string
	Model        string
	Reasoning    string
	Cwd          string
	ACPSessionID string
}

// UpsertPassACPSession records the ACP session for (project, diff, pass).
// A later run of the same pass on the same diff replaces the earlier one.
func (d *DB) UpsertPassACPSession(s PassACPSession) error {
	if s.ProjectID == "" || s.DiffHash == "" || s.Pass == "" || s.ACPSessionID == "" {
		return errors.New("store: upsert pass acp session: project, diff hash, pass and session id required")
	}
	_, err := d.Exec(`
		INSERT INTO pass_acp_sessions
			(project_id, diff_hash, pass, bin, model, reasoning, cwd, acp_session_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, unixepoch())
		ON CONFLICT (project_id, diff_hash, pass) DO UPDATE SET
			bin = excluded.bin,
			model = excluded.model,
			reasoning = excluded.reasoning,
			cwd = excluded.cwd,
			acp_session_id = excluded.acp_session_id,
			created_at = excluded.created_at`,
		s.ProjectID, s.DiffHash, s.Pass, s.Bin, s.Model, s.Reasoning, s.Cwd, s.ACPSessionID)
	if err != nil {
		return fmt.Errorf("store: upsert pass acp session: %w", err)
	}
	return nil
}

// GetPassACPSession returns the saved session for (project, diff, pass).
// ok is false when none was recorded.
func (d *DB) GetPassACPSession(projectID, diffHash, pass string) (PassACPSession, bool, error) {
	var s PassACPSession
	err := d.QueryRow(`
		SELECT project_id, diff_hash, pass, bin, model, reasoning, cwd, acp_session_id
		FROM pass_acp_sessions
		WHERE project_id = ? AND diff_hash = ? AND pass = ?`,
		projectID, diffHash, pass).Scan(
		&s.ProjectID, &s.DiffHash, &s.Pass, &s.Bin, &s.Model, &s.Reasoning, &s.Cwd, &s.ACPSessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return PassACPSession{}, false, nil
	}
	if err != nil {
		return PassACPSession{}, false, fmt.Errorf("store: get pass acp session: %w", err)
	}
	return s, true, nil
}

// HunkQuestionOutcome is how the server-side answer for one explanation
// request ended: whether it forked the pass session and any failure.
type HunkQuestionOutcome struct {
	Forked bool
	Error  string
}

// SetHunkQuestionOutcome upserts the outcome for one explanation request.
func (d *DB) SetHunkQuestionOutcome(requestID string, o HunkQuestionOutcome) error {
	if requestID == "" {
		return errors.New("store: set hunk question outcome: request id required")
	}
	forked := 0
	if o.Forked {
		forked = 1
	}
	_, err := d.Exec(`
		INSERT INTO hunk_question_answers (request_id, forked, error, updated_at)
		VALUES (?, ?, ?, unixepoch())
		ON CONFLICT (request_id) DO UPDATE SET
			forked = excluded.forked,
			error = excluded.error,
			updated_at = excluded.updated_at`,
		requestID, forked, o.Error)
	if err != nil {
		return fmt.Errorf("store: set hunk question outcome: %w", err)
	}
	return nil
}

// GetHunkQuestionOutcome returns the stored outcome; ok is false when the
// request has never been answered by the server.
func (d *DB) GetHunkQuestionOutcome(requestID string) (HunkQuestionOutcome, bool, error) {
	var forked int
	var o HunkQuestionOutcome
	err := d.QueryRow(`SELECT forked, error FROM hunk_question_answers WHERE request_id = ?`, requestID).
		Scan(&forked, &o.Error)
	if errors.Is(err, sql.ErrNoRows) {
		return HunkQuestionOutcome{}, false, nil
	}
	if err != nil {
		return HunkQuestionOutcome{}, false, fmt.Errorf("store: get hunk question outcome: %w", err)
	}
	o.Forked = forked == 1
	return o, true, nil
}
