package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"go.laravel.com/db"
)

// MaxInputFileBytes mirrors the layergen capture cap: a payload file's
// stored content is at most this many bytes, with the full size kept in
// the size column and a truncated flag marking a cut.
const MaxInputFileBytes = 512 << 10

// PassInputFile is one staged prompt payload of a captured invocation.
// Size is the payload's full byte length; Content holds at most
// MaxInputFileBytes of it, with Truncated marking a cut.
type PassInputFile struct {
	Name      string `json:"name"`
	Size      int    `json:"size"`
	Truncated bool   `json:"truncated"`
	Content   string `json:"content"`
}

// PassInputs is one harness invocation's captured inputs (QALAMIO-65).
// Invocation is 1-based per pass per run; Bin/Args/Dir describe the
// launched subprocess (empty for test fakes); Files are the staged (or
// inlined) prompt payloads in staging order.
type PassInputs struct {
	Invocation int             `json:"invocation"`
	Bin        string          `json:"bin"`
	Args       []string        `json:"args"`
	Dir        string          `json:"dir"`
	Prompt     string          `json:"prompt"`
	Files      []PassInputFile `json:"files"`
}

// AppendPassInputs persists one invocation's captured inputs, replacing
// any prior capture for the same (run, pass, invocation) — a retried pass
// overwrites its inputs exactly like AppendPassLog overwrites its log.
// Payload content is deduped per run by sha256. The whole capture lands in
// one transaction: a reader never sees an invocation with half its files.
func (d *DB) AppendPassInputs(runRowID int64, pass string, inv PassInputs) error {
	const op = "store: append pass inputs"
	if inv.Args == nil {
		inv.Args = []string{}
	}
	argsJSON, err := json.Marshal(inv.Args)
	if err != nil {
		return fmt.Errorf("%s: encode args: %w", op, err)
	}
	return d.inTx(func(ctx context.Context) error {
		return appendPassInputs(ctx, op, runRowID, pass, inv, argsJSON)
	})
}

// appendPassInputs writes one capture inside the transaction ctx carries.
func appendPassInputs(ctx context.Context, op string, runRowID int64, pass string, inv PassInputs, argsJSON []byte) error {
	_, err := db.Table("pipeline_pass_inputs").UpsertSet(ctx,
		[]db.Values{{
			"run_row_id": runRowID, "pass": pass, "invocation": inv.Invocation,
			"prompt": inv.Prompt, "bin": inv.Bin, "args": string(argsJSON),
			"dir": inv.Dir, "created_at": time.Now().Unix(),
		}},
		[]string{"run_row_id", "pass", "invocation"},
		db.Values{
			"prompt":     db.Excluded("prompt"),
			"bin":        db.Excluded("bin"),
			"args":       db.Excluded("args"),
			"dir":        db.Excluded("dir"),
			"created_at": db.Excluded("created_at"),
		},
	)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	for _, f := range inv.Files {
		content := f.Content
		truncated := 0
		if f.Truncated {
			truncated = 1
		}
		sum := sha256.Sum256([]byte(content))
		sha := hex.EncodeToString(sum[:])
		if _, err := db.Table("pipeline_input_blobs").UpsertSet(ctx,
			[]db.Values{{"run_row_id": runRowID, "sha256": sha, "content": content}},
			[]string{"run_row_id", "sha256"},
			db.Values{},
		); err != nil {
			return fmt.Errorf("%s: blob %s: %w", op, f.Name, err)
		}
		if _, err := db.Table("pipeline_pass_input_files").UpsertSet(ctx,
			[]db.Values{{
				"run_row_id": runRowID, "pass": pass, "invocation": inv.Invocation,
				"name": f.Name, "size": f.Size, "truncated": truncated, "sha256": sha,
			}},
			[]string{"run_row_id", "pass", "invocation", "name"},
			db.Values{
				"size":      db.Excluded("size"),
				"truncated": db.Excluded("truncated"),
				"sha256":    db.Excluded("sha256"),
			},
		); err != nil {
			return fmt.Errorf("%s: file %s: %w", op, f.Name, err)
		}
	}
	return nil
}

// GetPassInputs returns one pass's captured invocations of one run,
// ordered by invocation, or ErrNotFound when the pass never started
// (mirrors GetPassLog). File content resolves through the per-run blob
// dedupe.
func (d *DB) GetPassInputs(runRowID int64, pass string) ([]PassInputs, error) {
	const op = "store: get pass inputs"
	ctx := d.bind(context.Background())
	rows, err := db.Table("pipeline_pass_inputs").
		Select("invocation", "bin", "args", "dir", "prompt").
		Where("run_row_id", "=", runRowID).
		Where("pass", "=", pass).
		OrderBy("invocation").
		Get[passInputRow](ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	var out []PassInputs
	for _, r := range rows {
		inv := PassInputs{Invocation: r.Invocation, Bin: r.Bin, Dir: r.Dir, Prompt: r.Prompt, Args: []string{}}
		if err := json.Unmarshal([]byte(r.Args), &inv.Args); err != nil {
			return nil, fmt.Errorf("%s: decode args: %w", op, err)
		}
		files, err := d.passInputFiles(runRowID, pass, inv.Invocation)
		if err != nil {
			return nil, err
		}
		inv.Files = files
		out = append(out, inv)
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}

// passInputFiles resolves one invocation's payload files with their
// deduped content, in staging order.
func (d *DB) passInputFiles(runRowID int64, pass string, invocation int) ([]PassInputFile, error) {
	const op = "store: get pass input files"
	rows, err := db.Table("pipeline_pass_input_files as f").
		LeftJoinOn("pipeline_input_blobs as b", func(q *db.Query) *db.Query {
			return q.WhereColumn("b.run_row_id", "=", "f.run_row_id").
				WhereColumn("b.sha256", "=", "f.sha256")
		}).
		Select("f.name", "f.size", "f.truncated").
		SelectRaw("COALESCE(b.content, '') AS content").
		Where("f.run_row_id", "=", runRowID).
		Where("f.pass", "=", pass).
		Where("f.invocation", "=", invocation).
		OrderByRaw("f.rowid").
		Get[passInputFileRow](d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	files := make([]PassInputFile, 0, len(rows))
	for _, r := range rows {
		files = append(files, PassInputFile{Name: r.Name, Size: r.Size, Truncated: r.Truncated != 0, Content: r.Content})
	}
	return files, nil
}

// passInputRow scans a pipeline_pass_inputs row.
type passInputRow struct {
	Invocation int    `db:"invocation"`
	Bin        string `db:"bin"`
	Args       string `db:"args"`
	Dir        string `db:"dir"`
	Prompt     string `db:"prompt"`
}

// passInputFileRow scans one payload file joined with its deduped content.
type passInputFileRow struct {
	Name      string `db:"name"`
	Size      int    `db:"size"`
	Truncated int    `db:"truncated"`
	Content   string `db:"content"`
}
