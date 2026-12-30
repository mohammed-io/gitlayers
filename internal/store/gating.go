package store

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Comment gating: a comment is sent to the review agent once (sent_at), and
// the agent later reports how it was applied and verified. These reads and
// writes back the server's pending/sent views.

// MarkCommentSent stamps sent_at on one comment. Callers check resolution and
// duplicates first; the write itself does not.
func (d *DB) MarkCommentSent(id string, at time.Time) error {
	_, err := model.Query[commentModel]().Where("id", "=", id).
		Update(d.bind(context.Background()), db.Values{"sent_at": at.Unix()})
	return err
}

// SentAtBySession maps each of the session's already-sent comment ids to the
// time it was sent.
func (d *DB) SentAtBySession(sessionID string) (map[string]time.Time, error) {
	rows, err := model.Query[commentModel]().
		Where("session_id", "=", sessionID).
		WhereNotNull("sent_at").
		Get(d.bind(context.Background()))
	if err != nil {
		return nil, err
	}
	sent := make(map[string]time.Time, len(rows))
	for _, r := range rows {
		if r.SentAt == nil {
			continue
		}
		sent[r.ID] = time.Unix(*r.SentAt, 0).UTC()
	}
	return sent, nil
}

// PendingComment is a sent, unresolved comment waiting on the agent, with the
// agent's apply and verification notes when it has reported them.
type PendingComment struct {
	ID               string
	FilePath         string
	StartLine        int
	EndLine          int
	Body             string
	CreatedAt        time.Time
	SentAt           time.Time
	AppliedNote      string
	TestEvidence     string
	Verification     string
	VerificationNote string
}

// PendingComments returns the session's gated queue: sent, unresolved, in
// creation order.
func (d *DB) PendingComments(sessionID string) ([]PendingComment, error) {
	rows, err := model.Query[commentModel]().
		Where("session_id", "=", sessionID).
		WhereNotNull("sent_at").
		Where("resolved", "=", 0).
		OrderBy("created_at").
		OrderByRaw("rowid").
		Get(d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("store: pending comments of %s: %w", sessionID, err)
	}
	out := make([]PendingComment, 0, len(rows))
	for _, r := range rows {
		var sentAt int64
		if r.SentAt != nil {
			sentAt = *r.SentAt
		}
		out = append(out, PendingComment{
			ID: r.ID, FilePath: r.FileName, StartLine: r.FromLine, EndLine: r.ToLine,
			Body: r.Body, CreatedAt: time.Unix(r.CreatedAt, 0).UTC(),
			SentAt:      time.Unix(sentAt, 0).UTC(),
			AppliedNote: r.AppliedNote, TestEvidence: r.TestEvidence,
			Verification: r.Verification, VerificationNote: r.VerificationNote,
		})
	}
	return out, nil
}

// UnresolvedCountByProject counts unresolved comments per project id.
func (d *DB) UnresolvedCountByProject() (map[string]int, error) {
	rows, err := db.Table("comments").
		Select("project_id").
		SelectRaw("COUNT(*) AS n").
		Where("resolved", "=", 0).
		GroupBy("project_id").
		Get[unresolvedCountRow](d.bind(context.Background()))
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, r := range rows {
		out[r.ProjectID] = r.N
	}
	return out, nil
}

type unresolvedCountRow struct {
	ProjectID string `db:"project_id"`
	N         int    `db:"n"`
}
