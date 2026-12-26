package store

import (
	"context"
	"fmt"
	"time"
)

// Comment gating: a comment is sent to the review agent once (sent_at), and
// the agent later reports how it was applied and verified. These reads and
// writes back the server's pending/sent views.

// MarkCommentSent stamps sent_at on one comment. Callers check resolution and
// duplicates first; the write itself does not.
func (d *DB) MarkCommentSent(id string, at time.Time) error {
	_, err := execRows(d.bind(context.Background()),
		`UPDATE comments SET sent_at = ? WHERE id = ?`, at.Unix(), id)
	return err
}

// SentAtBySession maps each of the session's already-sent comment ids to the
// time it was sent.
func (d *DB) SentAtBySession(sessionID string) (map[string]time.Time, error) {
	rows, err := selectRows[sentAtRow](d.bind(context.Background()),
		`SELECT id, sent_at FROM comments WHERE session_id = ? AND sent_at IS NOT NULL`, sessionID)
	if err != nil {
		return nil, err
	}
	sent := make(map[string]time.Time, len(rows))
	for _, r := range rows {
		sent[r.ID] = time.Unix(r.SentAt, 0).UTC()
	}
	return sent, nil
}

type sentAtRow struct {
	ID     string `db:"id"`
	SentAt int64  `db:"sent_at"`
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

type pendingCommentRow struct {
	ID               string `db:"id"`
	FilePath         string `db:"file_name"`
	StartLine        int    `db:"from_line"`
	EndLine          int    `db:"to_line"`
	Body             string `db:"body"`
	CreatedAt        int64  `db:"created_at"`
	SentAt           int64  `db:"sent_at"`
	AppliedNote      string `db:"applied_note"`
	TestEvidence     string `db:"test_evidence"`
	Verification     string `db:"verification"`
	VerificationNote string `db:"verification_note"`
}

// PendingComments returns the session's gated queue: sent, unresolved, in
// creation order.
func (d *DB) PendingComments(sessionID string) ([]PendingComment, error) {
	rows, err := selectRows[pendingCommentRow](d.bind(context.Background()), `
		SELECT id, file_name, from_line, to_line, body, created_at, sent_at,
		       applied_note, test_evidence, verification, verification_note
		FROM comments
		WHERE session_id = ? AND sent_at IS NOT NULL AND resolved = 0
		ORDER BY created_at, rowid
	`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: pending comments of %s: %w", sessionID, err)
	}
	out := make([]PendingComment, 0, len(rows))
	for _, r := range rows {
		out = append(out, PendingComment{
			ID: r.ID, FilePath: r.FilePath, StartLine: r.StartLine, EndLine: r.EndLine,
			Body: r.Body, CreatedAt: time.Unix(r.CreatedAt, 0).UTC(),
			SentAt:      time.Unix(r.SentAt, 0).UTC(),
			AppliedNote: r.AppliedNote, TestEvidence: r.TestEvidence,
			Verification: r.Verification, VerificationNote: r.VerificationNote,
		})
	}
	return out, nil
}

// UnresolvedCountByProject counts unresolved comments per project id.
func (d *DB) UnresolvedCountByProject() (map[string]int, error) {
	rows, err := selectRows[unresolvedCountRow](d.bind(context.Background()), `
		SELECT project_id, COUNT(*) AS n
		FROM comments
		WHERE resolved = 0
		GROUP BY project_id
	`)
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
