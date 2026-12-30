package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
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

var hunkDecisionColumns = []string{
	"session_id", "hunk_id", "decision", "comment_id", "created_at", "updated_at",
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
	ctx := d.bind(context.Background())
	if _, err := db.Table("hunk_decisions").UpsertSet(ctx,
		[]db.Values{{
			"session_id": sessionID, "hunk_id": hunkID, "decision": decision,
			"comment_id": nullableText(commentID),
			"created_at": ts.Unix(), "updated_at": ts.Unix(),
		}},
		[]string{"session_id", "hunk_id"},
		db.Values{
			"decision":   db.Excluded("decision"),
			"comment_id": db.Excluded("comment_id"),
			"updated_at": db.Excluded("updated_at"),
		},
	); err != nil {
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
	row, err := db.Table("hunk_decisions").
		Select(hunkDecisionColumns...).
		Where("session_id", "=", sessionID).
		Where("hunk_id", "=", hunkID).
		First[hunkDecisionRow](d.bind(context.Background()))
	if err != nil {
		if db.IsNotFound(err) {
			return HunkDecision{}, fmt.Errorf("store: hunk decision %s: %w", hunkID, ErrNotFound)
		}
		return HunkDecision{}, fmt.Errorf("store: get hunk decision: %w", err)
	}
	return row.decision(), nil
}

// ListHunkDecisions returns the session's decisions in hunk id order.
func (d *DB) ListHunkDecisions(sessionID string) ([]HunkDecision, error) {
	rows, err := db.Table("hunk_decisions").
		Select(hunkDecisionColumns...).
		Where("session_id", "=", sessionID).
		OrderBy("hunk_id").
		Get[hunkDecisionRow](d.bind(context.Background()))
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
	if _, err := db.Table("hunk_decisions").
		Where("session_id", "=", sessionID).
		Where("hunk_id", "=", hunkID).
		Delete(d.bind(context.Background())); err != nil {
		return fmt.Errorf("store: delete hunk decision: %w", err)
	}
	return nil
}

// UpdateCommentBody replaces one human comment's body.
func (d *DB) UpdateCommentBody(id, body string) error {
	n, err := model.Query[commentModel]().Where("id", "=", id).
		Update(d.bind(context.Background()), db.Values{"body": body})
	return checkedUpdate("update comment body", n, err)
}

// SetCommentApplied records the agent's apply note + test evidence on the
// comment, marks it resolved and puts it in pending human verification.
func (d *DB) SetCommentApplied(id, note, testEvidence string, ts time.Time) error {
	ts = stampTS(ts)
	n, err := model.Query[commentModel]().Where("id", "=", id).
		Update(d.bind(context.Background()), db.Values{
			"applied_at":        ts.Unix(),
			"applied_note":      note,
			"test_evidence":     testEvidence,
			"verification":      "pending",
			"verification_note": "",
			"verified_at":       nil,
			"resolved":          1,
			"resolved_at":       db.Raw("COALESCE(resolved_at, ?)", ts.Unix()),
		})
	return checkedUpdate("record comment applied", n, err)
}

// VerifyComment records the reviewer's verification verdict on an applied
// comment: verified keeps it resolved; reopened reopens it for the agent.
func (d *DB) VerifyComment(id, status, note string, ts time.Time) error {
	ts = stampTS(ts)
	switch status {
	case "verified":
		n, err := model.Query[commentModel]().Where("id", "=", id).
			Update(d.bind(context.Background()), db.Values{
				"verification":      "verified",
				"verification_note": note,
				"verified_at":       ts.Unix(),
				"resolved":          1,
				"resolved_at":       db.Raw("COALESCE(resolved_at, ?)", ts.Unix()),
			})
		return checkedUpdate("verify comment", n, err)
	case "reopened":
		n, err := model.Query[commentModel]().Where("id", "=", id).
			Update(d.bind(context.Background()), db.Values{
				"verification":      "reopened",
				"verification_note": note,
				"verified_at":       nil,
				"resolved":          0,
				"resolved_at":       nil,
			})
		return checkedUpdate("reopen comment", n, err)
	default:
		return fmt.Errorf("store: verify comment: invalid status %q", status)
	}
}
