package store

import (
	"context"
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

// hunkDecisionRow scans a hunk_decisions row; a NULL comment_id is nil.
type hunkDecisionRow struct {
	SessionID string  `db:"session_id"`
	HunkID    string  `db:"hunk_id"`
	Decision  string  `db:"decision"`
	CommentID *string `db:"comment_id"`
	CreatedAt int64   `db:"created_at"`
	UpdatedAt int64   `db:"updated_at"`
}

func (r hunkDecisionRow) decision() HunkDecision {
	h := HunkDecision{
		SessionID: r.SessionID,
		HunkID:    r.HunkID,
		Decision:  r.Decision,
		CreatedAt: time.Unix(r.CreatedAt, 0).UTC(),
		UpdatedAt: time.Unix(r.UpdatedAt, 0).UTC(),
	}
	if r.CommentID != nil {
		h.CommentID = *r.CommentID
	}
	return h
}

const hunkDecisionColumns = `session_id, hunk_id, decision, comment_id, created_at, updated_at`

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
	if _, err := execRows(d.bind(context.Background()), `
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
	row, err := selectRow[hunkDecisionRow](d.bind(context.Background()), `
		SELECT `+hunkDecisionColumns+`
		FROM hunk_decisions WHERE session_id = ? AND hunk_id = ?
	`, sessionID, hunkID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return HunkDecision{}, fmt.Errorf("store: hunk decision %s: %w", hunkID, ErrNotFound)
		}
		return HunkDecision{}, fmt.Errorf("store: get hunk decision: %w", err)
	}
	return row.decision(), nil
}

// ListHunkDecisions returns the session's decisions in hunk id order.
func (d *DB) ListHunkDecisions(sessionID string) ([]HunkDecision, error) {
	rows, err := selectRows[hunkDecisionRow](d.bind(context.Background()), `
		SELECT `+hunkDecisionColumns+`
		FROM hunk_decisions WHERE session_id = ?
		ORDER BY hunk_id
	`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list hunk decisions: %w", err)
	}
	out := make([]HunkDecision, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.decision())
	}
	return out, nil
}

// DeleteHunkDecision clears one decision (undo). A missing row is a no-op.
func (d *DB) DeleteHunkDecision(sessionID, hunkID string) error {
	if _, err := execRows(d.bind(context.Background()),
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
