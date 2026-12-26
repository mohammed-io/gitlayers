package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Diagram persistence bounds mirror internal/layergen's DecodeDiagrams
// validation so a stored row set can never violate what the generator
// enforces. Counts only: text-length semantics stay in layergen; the store
// checks structure and emptiness.
const (
	maxDiagramsPerCall = 3
	maxDiagramParts    = 8
	maxDiagramMessages = 16
)

// DiagramDetail mirrors the wire JSON of one sequence diagram
// (changestack.DiagramDetailIn) without importing it: this package stays
// dependency-free and the server adapter converts at the boundary.
type DiagramDetail struct {
	Title        string           `json:"title"`
	Participants []string         `json:"participants"`
	Messages     []DiagramMessage `json:"messages"`
}

// DiagramMessage mirrors the wire JSON of one arrow in a sequence diagram
// (changestack.DiagramMessageIn). From/To index into the owning diagram's
// Participants; Self marks a reflexive arrow and is omitted when false,
// matching the frontend's optional `self` field.
type DiagramMessage struct {
	From  int    `json:"from"`
	To    int    `json:"to"`
	Label string `json:"label"`
	Self  bool   `json:"self,omitempty"`
}

// validateDiagramSet enforces the generator caps before anything is written:
// 1-3 diagrams per call, 2-8 participants, 1-16 messages, in-range message
// indexes, non-empty titles.
func validateDiagramSet(diagrams []DiagramDetail) error {
	if len(diagrams) == 0 {
		return errors.New("store: save diagrams: empty diagrams set")
	}
	if len(diagrams) > maxDiagramsPerCall {
		return fmt.Errorf("store: save diagrams: %d diagrams per call (max %d)", len(diagrams), maxDiagramsPerCall)
	}
	for _, dia := range diagrams {
		if strings.TrimSpace(dia.Title) == "" {
			return fmt.Errorf("store: save diagrams: empty diagram title")
		}
		if len(dia.Participants) < 2 || len(dia.Participants) > maxDiagramParts {
			return fmt.Errorf("store: save diagrams: diagram %q needs 2-%d participants, got %d",
				dia.Title, maxDiagramParts, len(dia.Participants))
		}
		if len(dia.Messages) == 0 || len(dia.Messages) > maxDiagramMessages {
			return fmt.Errorf("store: save diagrams: diagram %q needs 1-%d messages, got %d",
				dia.Title, maxDiagramMessages, len(dia.Messages))
		}
		for _, msg := range dia.Messages {
			if msg.From < 0 || msg.From >= len(dia.Participants) || msg.To < 0 || msg.To >= len(dia.Participants) {
				return fmt.Errorf("store: save diagrams: diagram %q message indexes out of range", dia.Title)
			}
		}
	}
	return nil
}

// SaveDiagrams stores one layer's sequence diagrams for a pipeline run.
//
// The generator caps are enforced first, so a rejected call writes nothing;
// then the call is an idempotent REPLACE per (pipeline run, layer): existing
// rows for that pair are deleted (participants and messages follow via
// cascade) and the slice is inserted fresh with sort_order = slice index.
// Unknown run rows are ErrNotFound.
func (d *DB) SaveDiagrams(runRowID int64, layerID int, diagrams []DiagramDetail) error {
	if err := validateDiagramSet(diagrams); err != nil {
		return err
	}

	return d.inTx(func(ctx context.Context) error {
		if _, err := selectRow[int64](ctx, `SELECT 1 FROM pipeline_runs WHERE id = ?`, runRowID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return fmt.Errorf("store: run row %d: %w", runRowID, ErrNotFound)
			}
			return fmt.Errorf("store: read run row %d: %w", runRowID, err)
		}

		if _, err := execRows(ctx, `DELETE FROM diagrams WHERE pipeline_run_id = ? AND layer_id = ?`,
			runRowID, layerID); err != nil {
			return fmt.Errorf("store: clear diagrams of run %d layer %d: %w", runRowID, layerID, err)
		}

		for i, dia := range diagrams {
			diagramID, err := execInsertID(ctx, `
				INSERT INTO diagrams (pipeline_run_id, layer_id, title, sort_order)
				VALUES (?, ?, ?, ?)
			`, runRowID, layerID, dia.Title, i)
			if err != nil {
				return fmt.Errorf("store: insert diagram %q: %w", dia.Title, err)
			}
			for j, name := range dia.Participants {
				if _, err := execRows(ctx, `
					INSERT INTO diagram_participants (diagram_id, name, sort_order)
					VALUES (?, ?, ?)
				`, diagramID, name, j); err != nil {
					return fmt.Errorf("store: insert participant %q: %w", name, err)
				}
			}
			for j, msg := range dia.Messages {
				self := 0
				if msg.Self {
					self = 1
				}
				if _, err := execRows(ctx, `
					INSERT INTO diagram_messages (diagram_id, from_idx, to_idx, label, self, sort_order)
					VALUES (?, ?, ?, ?, ?, ?)
				`, diagramID, msg.From, msg.To, msg.Label, self, j); err != nil {
					return fmt.Errorf("store: insert message %q: %w", msg.Label, err)
				}
			}
		}
		return nil
	})
}

// LoadLayerDiagrams returns one layer's stored diagrams with participants
// and messages ordered by sort_order. A run+layer pair with no stored
// diagrams yields an empty, non-nil slice and a nil error: lookups here are
// by content, not row identity, and layers legitimately have zero diagrams,
// so JSON consumers get [] rather than a miss.
func (d *DB) LoadLayerDiagrams(runRowID int64, layerID int) ([]DiagramDetail, error) {
	ctx := d.bind(context.Background())
	found, err := selectRows[diagramRow](ctx, `
		SELECT id, title
		FROM diagrams
		WHERE pipeline_run_id = ? AND layer_id = ?
		ORDER BY sort_order
	`, runRowID, layerID)
	if err != nil {
		return nil, fmt.Errorf("store: load diagrams of run %d layer %d: %w", runRowID, layerID, err)
	}
	out := make([]DiagramDetail, 0, len(found))
	for _, dr := range found {
		dia := DiagramDetail{Title: dr.Title}
		dia.Participants, err = loadDiagramParticipants(ctx, dr.ID)
		if err != nil {
			return nil, err
		}
		dia.Messages, err = loadDiagramMessages(ctx, dr.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, dia)
	}
	return out, nil
}

// diagramRow scans a diagrams row.
type diagramRow struct {
	ID    int64  `db:"id"`
	Title string `db:"title"`
}

// diagramMessageRow scans a diagram_messages row.
type diagramMessageRow struct {
	From  int    `db:"from_idx"`
	To    int    `db:"to_idx"`
	Label string `db:"label"`
	Self  int64  `db:"self"`
}

func loadDiagramParticipants(ctx context.Context, diagramID int64) ([]string, error) {
	names, err := selectRows[string](ctx, `
		SELECT name
		FROM diagram_participants
		WHERE diagram_id = ?
		ORDER BY sort_order
	`, diagramID)
	if err != nil {
		return nil, fmt.Errorf("store: load participants of diagram %d: %w", diagramID, err)
	}
	if names == nil {
		names = []string{}
	}
	return names, nil
}

func loadDiagramMessages(ctx context.Context, diagramID int64) ([]DiagramMessage, error) {
	rows, err := selectRows[diagramMessageRow](ctx, `
		SELECT from_idx, to_idx, label, self
		FROM diagram_messages
		WHERE diagram_id = ?
		ORDER BY sort_order
	`, diagramID)
	if err != nil {
		return nil, fmt.Errorf("store: load messages of diagram %d: %w", diagramID, err)
	}
	messages := make([]DiagramMessage, 0, len(rows))
	for _, r := range rows {
		messages = append(messages, DiagramMessage{From: r.From, To: r.To, Label: r.Label, Self: r.Self != 0})
	}
	return messages, nil
}

// DeleteDiagramsForRun removes every diagram (with its participants and
// messages, via cascade) stored for the run. Deleting a run row itself
// cascades already; this is for clearing a run's diagrams while the run
// survives. No rows deleted is ErrNotFound, like the other delete helpers.
func (d *DB) DeleteDiagramsForRun(runRowID int64) error {
	return deleteOne(d, "delete diagrams",
		`DELETE FROM diagrams WHERE pipeline_run_id = ?`, runRowID)
}
