package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// HunkDecision is one human review decision on a session hunk (review
// canvas). Decisions are human-only: the HTTP UI is the only writer.
type HunkDecision struct {
	SessionID string    `json:"-"`
	HunkID    string    `json:"hunkId"`
	Decision  string    `json:"decision"`
	CommentID string    `json:"commentId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// UpsertHunkDecision records or replaces a human hunk decision. commentID may
// be empty (stored NULL); selecting an existing comment links it.
func (d *DB) UpsertHunkDecision(sessionID, hunkID, decision, commentID string, ts time.Time) (HunkDecision, error) {
	if sessionID == "" || hunkID == "" {
		return HunkDecision{}, errors.New("store: hunk decision: session and hunk ids required")
	}
	if decision != "approve" && decision != "reject" {
		return HunkDecision{}, fmt.Errorf("store: hunk decision: invalid decision %q", decision)
	}
	ts = stampTS(ts)
	if _, err := d.Exec(`
		INSERT INTO hunk_decisions (session_id, hunk_id, decision, comment_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (session_id, hunk_id) DO UPDATE SET
			decision = excluded.decision,
			comment_id = excluded.comment_id,
			updated_at = excluded.updated_at
	`, sessionID, hunkID, decision, nullableText(commentID), ts.Unix(), ts.Unix()); err != nil {
		return HunkDecision{}, fmt.Errorf("store: upsert hunk decision: %w", err)
	}
	got, err := d.GetHunkDecision(sessionID, hunkID)
	if err != nil {
		return HunkDecision{}, err
	}
	return got, nil
}

// GetHunkDecision returns one stored hunk decision or ErrNotFound.
func (d *DB) GetHunkDecision(sessionID, hunkID string) (HunkDecision, error) {
	var h HunkDecision
	var commentID sql.NullString
	var created, updated int64
	err := d.QueryRow(`
		SELECT session_id, hunk_id, decision, comment_id, created_at, updated_at
		FROM hunk_decisions WHERE session_id = ? AND hunk_id = ?
	`, sessionID, hunkID).Scan(&h.SessionID, &h.HunkID, &h.Decision, &commentID, &created, &updated)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return HunkDecision{}, fmt.Errorf("store: hunk decision %s: %w", hunkID, ErrNotFound)
	case err != nil:
		return HunkDecision{}, fmt.Errorf("store: get hunk decision: %w", err)
	}
	h.CommentID = commentID.String
	h.CreatedAt = time.Unix(created, 0).UTC()
	h.UpdatedAt = time.Unix(updated, 0).UTC()
	return h, nil
}

// ListHunkDecisions returns the session's decisions in hunk id order.
func (d *DB) ListHunkDecisions(sessionID string) ([]HunkDecision, error) {
	rows, err := d.Query(`
		SELECT session_id, hunk_id, decision, comment_id, created_at, updated_at
		FROM hunk_decisions WHERE session_id = ?
		ORDER BY hunk_id
	`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list hunk decisions: %w", err)
	}
	defer rows.Close()

	out := []HunkDecision{}
	for rows.Next() {
		var h HunkDecision
		var commentID sql.NullString
		var created, updated int64
		if err := rows.Scan(&h.SessionID, &h.HunkID, &h.Decision, &commentID, &created, &updated); err != nil {
			return nil, fmt.Errorf("store: scan hunk decision: %w", err)
		}
		h.CommentID = commentID.String
		h.CreatedAt = time.Unix(created, 0).UTC()
		h.UpdatedAt = time.Unix(updated, 0).UTC()
		out = append(out, h)
	}
	return out, rows.Err()
}

// DeleteHunkDecision clears one decision (undo). A missing row is a no-op.
func (d *DB) DeleteHunkDecision(sessionID, hunkID string) error {
	if _, err := d.Exec(
		`DELETE FROM hunk_decisions WHERE session_id = ? AND hunk_id = ?`, sessionID, hunkID,
	); err != nil {
		return fmt.Errorf("store: delete hunk decision: %w", err)
	}
	return nil
}

// UpdateCommentBody replaces one human comment's body.
func (d *DB) UpdateCommentBody(id, body string) error {
	return updateOne(d, "update comment body",
		`UPDATE comments SET body = ? WHERE id = ?`, body, id)
}

// SetCommentApplied records the agent's apply note + test evidence on the
// comment, marks it resolved and puts it in pending human verification.
func (d *DB) SetCommentApplied(id, note, testEvidence string, ts time.Time) error {
	ts = stampTS(ts)
	return updateOne(d, "record comment applied", `
		UPDATE comments
		SET applied_at = ?, applied_note = ?, test_evidence = ?,
		    verification = 'pending', verification_note = '', verified_at = NULL,
		    resolved = 1, resolved_at = COALESCE(resolved_at, ?)
		WHERE id = ?
	`, ts.Unix(), note, testEvidence, ts.Unix(), id)
}

// VerifyComment records the reviewer's verification verdict on an applied
// comment: verified keeps it resolved; reopened reopens it for the agent.
func (d *DB) VerifyComment(id, status, note string, ts time.Time) error {
	ts = stampTS(ts)
	var err error
	switch status {
	case "verified":
		err = updateOne(d, "verify comment", `
			UPDATE comments
			SET verification = 'verified', verification_note = ?, verified_at = ?,
			    resolved = 1, resolved_at = COALESCE(resolved_at, ?)
			WHERE id = ?
		`, note, ts.Unix(), ts.Unix(), id)
	case "reopened":
		err = updateOne(d, "reopen comment", `
			UPDATE comments
			SET verification = 'reopened', verification_note = ?, verified_at = NULL,
			    resolved = 0, resolved_at = NULL
			WHERE id = ?
		`, note, id)
	default:
		err = fmt.Errorf("store: verify comment: invalid status %q", status)
	}
	return err
}
