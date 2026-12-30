package store

import (
	"context"
	"errors"
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/model"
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
	ctx := d.bind(context.Background())
	_, err := db.Table("pass_acp_sessions").UpsertSet(ctx,
		[]db.Values{{
			"project_id": s.ProjectID, "diff_hash": s.DiffHash, "pass": s.Pass,
			"bin": s.Bin, "model": s.Model, "reasoning": s.Reasoning,
			"cwd": s.Cwd, "acp_session_id": s.ACPSessionID,
		}},
		[]string{"project_id", "diff_hash", "pass"},
		db.Values{
			"bin":            db.Excluded("bin"),
			"model":          db.Excluded("model"),
			"reasoning":      db.Excluded("reasoning"),
			"cwd":            db.Excluded("cwd"),
			"acp_session_id": db.Excluded("acp_session_id"),
			"created_at":     db.Raw("unixepoch()"),
		},
	)
	if err != nil {
		return fmt.Errorf("store: upsert pass acp session: %w", err)
	}
	return nil
}

// GetPassACPSession returns the saved session for (project, diff, pass).
// ok is false when none was recorded.
func (d *DB) GetPassACPSession(projectID, diffHash, pass string) (PassACPSession, bool, error) {
	row, err := db.Table("pass_acp_sessions").
		Select("project_id", "diff_hash", "pass", "bin", "model", "reasoning", "cwd", "acp_session_id").
		Where("project_id", "=", projectID).
		Where("diff_hash", "=", diffHash).
		Where("pass", "=", pass).
		First[PassACPSession](d.bind(context.Background()))
	if db.IsNotFound(err) {
		return PassACPSession{}, false, nil
	}
	if err != nil {
		return PassACPSession{}, false, fmt.Errorf("store: get pass acp session: %w", err)
	}
	return row, true, nil
}

// HunkQuestionOutcome is how the server-side answer for one explanation
// request ended: whether it forked the pass session and any failure.
type HunkQuestionOutcome struct {
	Forked bool
	Error  string
}

// hunkQuestionAnswerModel is the Laravel model of a hunk_question_answers row.
type hunkQuestionAnswerModel struct {
	model.Model
	ID        string `db:"request_id"`
	Forked    int    `db:"forked"`
	Error     string `db:"error"`
	UpdatedAt int64  `db:"updated_at"`
}

func (hunkQuestionAnswerModel) TableName() string { return "hunk_question_answers" }

// SetHunkQuestionOutcome upserts the outcome for one explanation request.
func (d *DB) SetHunkQuestionOutcome(requestID string, o HunkQuestionOutcome) error {
	if requestID == "" {
		return errors.New("store: set hunk question outcome: request id required")
	}
	forked := 0
	if o.Forked {
		forked = 1
	}
	ctx := d.bind(context.Background())
	_, err := db.Table("hunk_question_answers").UpsertSet(ctx,
		[]db.Values{{"request_id": requestID, "forked": forked, "error": o.Error}},
		[]string{"request_id"},
		db.Values{
			"forked":     db.Excluded("forked"),
			"error":      db.Excluded("error"),
			"updated_at": db.Raw("unixepoch()"),
		},
	)
	if err != nil {
		return fmt.Errorf("store: set hunk question outcome: %w", err)
	}
	return nil
}

// GetHunkQuestionOutcome returns the stored outcome; ok is false when the
// request has never been answered by the server.
func (d *DB) GetHunkQuestionOutcome(requestID string) (HunkQuestionOutcome, bool, error) {
	row, err := model.Query[hunkQuestionAnswerModel]().
		Where("request_id", "=", requestID).
		First(d.bind(context.Background()))
	if db.IsNotFound(err) {
		return HunkQuestionOutcome{}, false, nil
	}
	if err != nil {
		return HunkQuestionOutcome{}, false, fmt.Errorf("store: get hunk question outcome: %w", err)
	}
	return HunkQuestionOutcome{Forked: row.Forked == 1, Error: row.Error}, true, nil
}
