package store

// Schema §2 (reviews): sessions, summaries, comments, explanations,
// explanation requests, and the global review event log. The types below
// mirror the server's in-memory review model; JSON tags match the server's
// existing wire shapes field-for-field where one exists (Comment ↔
// server.Feedback, Explanation, ExplanationRequest, ReviewEvent), so the
// server adapter can marshal store rows directly.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Session modes (schema §2, sessions.mode). The column has no CHECK bound;
// these are the values the server adapter uses.
const (
	SessionModeWorking = "working"
	SessionModeStaged  = "staged"
	SessionModeRefs    = "refs"
)

// Summary severities (schema §2 CHECK).
const (
	SeverityInfo     = "info"
	SeverityTrivial  = "trivial"
	SeverityMinor    = "minor"
	SeverityMajor    = "major"
	SeverityCritical = "critical"
)

// Summary kinds (schema §2 CHECK).
const (
	SummaryKindFile     = "file"
	SummaryKindHunk     = "hunk"
	SummaryKindOverview = "overview"
)

// Comment sources (schema §2 CHECK).
const (
	CommentSourceHuman = "human"
	CommentSourceAgent = "agent"
)

// Review event types stored in events.type; each names the shape carried in
// events.payload.
const (
	EventReview             = "review"
	EventExplanationRequest = "explanation_request"
	EventExplanation        = "explanation"
)

// Session mirrors schema §2 sessions: one review session anchored to a
// project branch, holding the raw unified diff it was created against plus
// the AI summary. Stats/Meta round-trip as the JSON objects stored in the
// stats/meta columns.
type Session struct {
	ID        string            `json:"id"`
	ProjectID string            `json:"projectID"`
	BranchID  int64             `json:"branchID"`
	Title     string            `json:"title"`
	Mode      string            `json:"mode"`
	BaseRef   string            `json:"baseRef"`
	HeadRef   string            `json:"headRef"`
	Diff      string            `json:"diff"`
	Summary   string            `json:"summary"`
	Stats     map[string]int    `json:"stats"`
	Meta      map[string]string `json:"meta"`
	CreatedAt time.Time         `json:"createdAt"`
}

// Summary mirrors schema §2 summaries: one AI observation anchored to a
// pipeline run and a file range. Severity and Kind are CHECK-bound values
// from the Severity*/SummaryKind* constants.
type Summary struct {
	ID            int64     `json:"id"`
	PipelineRunID int64     `json:"pipelineRunID"`
	ProjectID     string    `json:"projectID"`
	FileName      string    `json:"fileName"`
	FromLine      int       `json:"fromLine"`
	ToLine        int       `json:"toLine"`
	Severity      string    `json:"severity"`
	Text          string    `json:"text"`
	Kind          string    `json:"kind"`
	CreatedAt     time.Time `json:"createdAt"`
}

// Comment mirrors schema §2 comments and the server's Feedback wire shape
// ({id,sessionId,filePath,startLine,endLine,body,createdAt,resolved,
// resolvedAt}); the columns file_name/from_line/to_line map those wire
// fields. Anchoring context beyond the session (branch id, run id) is
// optional: 0 stores NULL, and BranchName is the plain-text snapshot that
// keeps history displayable after the branch (and its sessions) is deleted.
type Comment struct {
	ID            string     `json:"id"`
	SessionID     string     `json:"sessionId"`
	BranchID      int64      `json:"branchId,omitempty"`
	BranchName    string     `json:"branchName,omitempty"`
	PipelineRunID int64      `json:"pipelineRunId,omitempty"`
	ProjectID     string     `json:"projectId,omitempty"`
	FilePath      string     `json:"filePath"`
	StartLine     int        `json:"startLine"`
	EndLine       int        `json:"endLine"`
	Body          string     `json:"body"`
	Source        string     `json:"source"`
	CreatedAt     time.Time  `json:"createdAt"`
	Resolved      bool       `json:"resolved"`
	ResolvedAt    *time.Time `json:"resolvedAt,omitempty"`
	// Agent apply record + human verification (review canvas).
	AppliedAt        *time.Time `json:"appliedAt,omitempty"`
	AppliedNote      string     `json:"appliedNote,omitempty"`
	TestEvidence     string     `json:"testEvidence,omitempty"`
	Verification     string     `json:"verification,omitempty"`
	VerificationNote string     `json:"verificationNote,omitempty"`
	VerifiedAt       *time.Time `json:"verifiedAt,omitempty"`
}

// Explanation mirrors schema §2 explanations and the server's Explanation
// wire shape. SessionID is the row's owner link, kept out of the JSON
// because the wire shape carries no session field.
type Explanation struct {
	ID        string    `json:"id"`
	SessionID string    `json:"-"`
	FilePath  string    `json:"filePath"`
	StartLine int       `json:"startLine"`
	EndLine   int       `json:"endLine"`
	Body      string    `json:"body"`
	HunkID    string    `json:"hunkId,omitempty"`
	RequestID string    `json:"requestId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// ExplanationRequest mirrors schema §2 explanation_requests and the server's
// ExplanationRequest wire shape (id/filePath/startLine/endLine/createdAt/
// resolved).
type ExplanationRequest struct {
	ID        string    `json:"id"`
	SessionID string    `json:"-"`
	FilePath  string    `json:"filePath"`
	StartLine int       `json:"startLine"`
	EndLine   int       `json:"endLine"`
	HunkID    string    `json:"hunkId,omitempty"`
	Question  string    `json:"question,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	Resolved  bool      `json:"resolved"`
}

// ReviewEvent mirrors schema §2 events: one entry of the project-global
// review log. Payload is the raw JSON of a review, explanation_request, or
// explanation event; the server adapter decodes it into the wire pointers
// its ReviewEvent shape carries. Seq is global (AUTOINCREMENT) and replaces
// the in-memory server's per-store nextEventSeq.
type ReviewEvent struct {
	Seq       int64           `json:"seq"`
	Type      string          `json:"type"`
	ProjectID string          `json:"projectID"`
	SessionID string          `json:"sessionId"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"createdAt"`
}

// ReviewSubmission is one atomic agent review: the comment rows and the
// single review event announcing them are written in one transaction, so a
// failure partway through the batch leaves neither.
type ReviewSubmission struct {
	// SessionID and ProjectID anchor both the event and every comment;
	// they are copied onto each comment.
	SessionID string
	ProjectID string
	// EventType and Payload describe the single events row.
	EventType string
	Payload   json.RawMessage
	// Comments carry per-comment identity (ID) and anchor
	// (FilePath/StartLine/EndLine/Body); SessionID, ProjectID and Source
	// are forced to the submission's values and CommentSourceAgent.
	Comments []Comment
}

// stampTS normalizes a timestamp for storage: UTC, whole seconds. A zero
// time becomes the current time.
func stampTS(ts time.Time) time.Time {
	if ts.IsZero() {
		ts = time.Now()
	}
	return ts.UTC().Truncate(time.Second)
}

// nullableText maps an empty optional reference to SQL NULL.
func nullableText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// stringPtr maps an empty optional text column to a nil pointer (SQL NULL).
func stringPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// int64Ptr maps a zero optional id to a nil pointer (SQL NULL).
func int64Ptr(v int64) *int64 {
	if v == 0 {
		return nil
	}
	return &v
}

// unixPtr stores a nullable timestamp as a pointer to Unix seconds.
func unixPtr(ts *time.Time) *int64 {
	if ts == nil {
		return nil
	}
	v := ts.UTC().Truncate(time.Second).Unix()
	return &v
}

func boolInt64(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

// timeOrNil converts a nullable Unix-seconds column to a UTC time pointer.
func timeOrNil(v *int64) *time.Time {
	if v == nil {
		return nil
	}
	t := time.Unix(*v, 0).UTC()
	return &t
}

// ---------------------------------------------------------------------------
// Sessions
// ---------------------------------------------------------------------------

// sessionModel is the Laravel model of a sessions row; stats and meta are
// JSON objects stored as text and created_at is Unix seconds.
type sessionModel struct {
	model.Model
	ID        string `db:"id"`
	ProjectID string `db:"project_id"`
	BranchID  int64  `db:"branch_id"`
	Title     string `db:"title"`
	Mode      string `db:"mode"`
	BaseRef   string `db:"base_ref"`
	HeadRef   string `db:"head_ref"`
	Diff      string `db:"diff"`
	Summary   string `db:"summary"`
	Stats     string `db:"stats"`
	Meta      string `db:"meta"`
	CreatedAt int64  `db:"created_at"`
}

func (sessionModel) TableName() string { return "sessions" }

func (r sessionModel) session() (Session, error) {
	s := Session{
		ID: r.ID, ProjectID: r.ProjectID, BranchID: r.BranchID, Title: r.Title,
		Mode: r.Mode, BaseRef: r.BaseRef, HeadRef: r.HeadRef, Diff: r.Diff,
		Summary: r.Summary, CreatedAt: time.Unix(r.CreatedAt, 0).UTC(),
	}
	if err := json.Unmarshal([]byte(r.Stats), &s.Stats); err != nil {
		return Session{}, fmt.Errorf("store: scan session stats: %w", err)
	}
	if err := json.Unmarshal([]byte(r.Meta), &s.Meta); err != nil {
		return Session{}, fmt.Errorf("store: scan session meta: %w", err)
	}
	return s, nil
}

// CreateSession inserts s and returns it with store-side defaults applied
// (mode working, empty stats/meta objects, created_at now). The caller
// supplies the id; an empty one is an error. Unknown projects or branches
// violate foreign keys and error.
func (d *DB) CreateSession(s Session) (Session, error) {
	return d.CreateSessionWithHunks(s, nil)
}

// CreateSessionWithHunks carries decisions only from the immediately preceding
// snapshot of the same comparison. Old feedback stays on its original session.
func (d *DB) CreateSessionWithHunks(s Session, hunkIDs []string) (Session, error) {
	if s.ID == "" {
		return Session{}, errors.New("store: create session: id required")
	}
	if s.Mode == "" {
		s.Mode = SessionModeWorking
	}
	if s.Stats == nil {
		s.Stats = map[string]int{}
	}
	if s.Meta == nil {
		s.Meta = map[string]string{}
	}
	s.CreatedAt = stampTS(s.CreatedAt)
	stats, err := json.Marshal(s.Stats)
	if err != nil {
		return Session{}, fmt.Errorf("store: create session %s: stats: %w", s.ID, err)
	}
	meta, err := json.Marshal(s.Meta)
	if err != nil {
		return Session{}, fmt.Errorf("store: create session %s: meta: %w", s.ID, err)
	}
	err = d.inTx(func(ctx context.Context) error {
		sm := sessionModel{
			ID: s.ID, ProjectID: s.ProjectID, BranchID: s.BranchID, Title: s.Title,
			Mode: s.Mode, BaseRef: s.BaseRef, HeadRef: s.HeadRef, Diff: s.Diff,
			Summary: s.Summary, Stats: string(stats), Meta: string(meta),
			CreatedAt: s.CreatedAt.Unix(),
		}
		if err := model.Create(ctx, &sm); err != nil {
			return fmt.Errorf("store: create session %s: %w", s.ID, err)
		}
		if len(hunkIDs) == 0 {
			return nil
		}
		ids, err := json.Marshal(hunkIDs)
		if err != nil {
			return err
		}
		previous := db.Table("sessions").
			Select("id").
			Where("project_id", "=", s.ProjectID).
			Where("branch_id", "=", s.BranchID).
			Where("mode", "=", s.Mode).
			Where("base_ref", "=", s.BaseRef).
			Where("head_ref", "=", s.HeadRef).
			Where("id", "<>", s.ID).
			OrderByDesc("created_at").
			OrderByRaw("rowid DESC").
			Limit(1)
		carry := db.Table("hunk_decisions").
			SelectRaw("? AS session_id", s.ID).
			Select("hunk_id", "decision", "created_at", "updated_at").
			Where("session_id", "=", previous).
			WhereRaw("hunk_id IN (SELECT value FROM json_each(?))", string(ids))
		if _, err := db.Table("hunk_decisions").InsertUsing(ctx,
			[]string{"session_id", "hunk_id", "decision", "created_at", "updated_at"}, carry,
		); err != nil {
			return fmt.Errorf("carry review decisions: %w", err)
		}
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	return s, nil
}

// GetSession returns the session with id, or ErrNotFound.
func (d *DB) GetSession(id string) (Session, error) {
	row, err := model.Query[sessionModel]().Where("id", "=", id).First(d.bind(context.Background()))
	if err != nil {
		if db.IsNotFound(err) {
			return Session{}, fmt.Errorf("store: session %s: %w", id, ErrNotFound)
		}
		return Session{}, fmt.Errorf("store: get session %s: %w", id, err)
	}
	return row.session()
}

// ListSessions returns the project's sessions newest-first (created_at
// DESC, insertion order as the same-second tiebreak).
func (d *DB) ListSessions(projectID string) ([]Session, error) {
	rows, err := model.Query[sessionModel]().
		Where("project_id", "=", projectID).
		OrderByDesc("created_at").
		OrderByRaw("rowid DESC").
		Get(d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("store: list sessions of %s: %w", projectID, err)
	}
	out := make([]Session, 0, len(rows))
	for _, r := range rows {
		s, err := r.session()
		if err != nil {
			return nil, fmt.Errorf("store: list sessions of %s: %w", projectID, err)
		}
		out = append(out, s)
	}
	return out, nil
}

// UpdateSessionDiff replaces a session's diff identity: the raw unified
// diff text plus the base/head refs it was captured against. (Sessions
// carry no separate hash column; pipeline_runs.diff_hash is the harness
// side's identity for the same content.) Unknown sessions are ErrNotFound.
func (d *DB) UpdateSessionDiff(id, diff, baseRef, headRef string) error {
	n, err := model.Query[sessionModel]().Where("id", "=", id).
		Update(d.bind(context.Background()), db.Values{"diff": diff, "base_ref": baseRef, "head_ref": headRef})
	return checkedUpdate("update session diff", n, err)
}

// DeleteSession removes the session row. Explanations, explanation
// requests, and events cascade; comments survive detached (session_id set
// NULL). Unknown sessions are ErrNotFound.
func (d *DB) DeleteSession(id string) error {
	n, err := model.Query[sessionModel]().Where("id", "=", id).Delete(d.bind(context.Background()))
	return checkedDelete("delete session", n, err)
}

// ---------------------------------------------------------------------------
// Comments
// ---------------------------------------------------------------------------

// commentModel is the Laravel model of a comments row. Optional links and
// timestamps are nil while NULL; null timestamps are Unix seconds.
type commentModel struct {
	model.Model
	ID               string  `db:"id"`
	SessionID        *string `db:"session_id"`
	BranchID         *int64  `db:"branch_id"`
	BranchName       string  `db:"branch_name"`
	PipelineRunID    *int64  `db:"pipeline_run_id"`
	ProjectID        string  `db:"project_id"`
	FileName         string  `db:"file_name"`
	FromLine         int     `db:"from_line"`
	ToLine           int     `db:"to_line"`
	Body             string  `db:"body"`
	Source           string  `db:"source"`
	CreatedAt        int64   `db:"created_at"`
	Resolved         int64   `db:"resolved"`
	ResolvedAt       *int64  `db:"resolved_at"`
	SentAt           *int64  `db:"sent_at"`
	AppliedAt        *int64  `db:"applied_at"`
	AppliedNote      string  `db:"applied_note"`
	TestEvidence     string  `db:"test_evidence"`
	Verification     string  `db:"verification"`
	VerificationNote string  `db:"verification_note"`
	VerifiedAt       *int64  `db:"verified_at"`
}

func (commentModel) TableName() string { return "comments" }

func (r commentModel) comment() Comment {
	c := Comment{
		ID:               r.ID,
		BranchName:       r.BranchName,
		ProjectID:        r.ProjectID,
		FilePath:         r.FileName,
		StartLine:        r.FromLine,
		EndLine:          r.ToLine,
		Body:             r.Body,
		Source:           r.Source,
		CreatedAt:        time.Unix(r.CreatedAt, 0).UTC(),
		Resolved:         r.Resolved != 0,
		ResolvedAt:       timeOrNil(r.ResolvedAt),
		AppliedAt:        timeOrNil(r.AppliedAt),
		AppliedNote:      r.AppliedNote,
		TestEvidence:     r.TestEvidence,
		Verification:     r.Verification,
		VerificationNote: r.VerificationNote,
		VerifiedAt:       timeOrNil(r.VerifiedAt),
	}
	if r.SessionID != nil {
		c.SessionID = *r.SessionID
	}
	if r.BranchID != nil {
		c.BranchID = *r.BranchID
	}
	if r.PipelineRunID != nil {
		c.PipelineRunID = *r.PipelineRunID
	}
	return c
}

// AddComment inserts one comment row and returns it with store-side defaults
// applied (source human, created_at now). The caller supplies the id and any
// anchoring context; a zero BranchID/PipelineRunID or empty SessionID stores
// NULL for that link. Unknown sessions, branches, runs, or projects violate
// foreign keys and error.
func (d *DB) AddComment(c Comment) (Comment, error) {
	stored, err := insertComment(d.bind(context.Background()), c)
	if err != nil {
		return Comment{}, fmt.Errorf("store: add comment: %w", err)
	}
	return stored, nil
}

func insertComment(ctx context.Context, c Comment) (Comment, error) {
	if c.ID == "" {
		return Comment{}, errors.New("comment id required")
	}
	if c.Source == "" {
		c.Source = CommentSourceHuman
	}
	c.CreatedAt = stampTS(c.CreatedAt)
	cm := commentModel{
		ID: c.ID, SessionID: stringPtr(c.SessionID), BranchID: int64Ptr(c.BranchID),
		BranchName: c.BranchName, PipelineRunID: int64Ptr(c.PipelineRunID),
		ProjectID: c.ProjectID, FileName: c.FilePath, FromLine: c.StartLine,
		ToLine: c.EndLine, Body: c.Body, Source: c.Source,
		CreatedAt: c.CreatedAt.Unix(), Resolved: boolInt64(c.Resolved),
		ResolvedAt: unixPtr(c.ResolvedAt), AppliedAt: unixPtr(c.AppliedAt),
		AppliedNote: c.AppliedNote, TestEvidence: c.TestEvidence,
		Verification: c.Verification, VerificationNote: c.VerificationNote,
		VerifiedAt: unixPtr(c.VerifiedAt),
	}
	if err := model.Create(ctx, &cm); err != nil {
		return Comment{}, err
	}
	return c, nil
}

// GetComment returns the comment with id, or ErrNotFound.
func (d *DB) GetComment(id string) (Comment, error) {
	row, err := model.Query[commentModel]().Where("id", "=", id).First(d.bind(context.Background()))
	if err != nil {
		if db.IsNotFound(err) {
			return Comment{}, fmt.Errorf("store: comment %s: %w", id, ErrNotFound)
		}
		return Comment{}, fmt.Errorf("store: get comment %s: %w", id, err)
	}
	return row.comment(), nil
}

// ListComments returns the session's comments chronologically (created_at
// ASC, insertion order as the same-second tiebreak).
func (d *DB) ListComments(sessionID string) ([]Comment, error) {
	return d.listComments(model.Query[commentModel]().
		Where("session_id", "=", sessionID).
		OrderBy("created_at").
		OrderByRaw("rowid"))
}

// ListUnresolvedComments returns the session's comments with resolved = 0,
// in ListComments order.
func (d *DB) ListUnresolvedComments(sessionID string) ([]Comment, error) {
	return d.listComments(model.Query[commentModel]().
		Where("session_id", "=", sessionID).
		Where("resolved", "=", 0).
		OrderBy("created_at").
		OrderByRaw("rowid"))
}

// ListCommentsByProject returns every comment ever made on the project —
// including rows detached from deleted sessions/branches — newest-first
// (created_at DESC, insertion order as the same-second tiebreak).
func (d *DB) ListCommentsByProject(projectID string) ([]Comment, error) {
	return d.listComments(model.Query[commentModel]().
		Where("project_id", "=", projectID).
		OrderByDesc("created_at").
		OrderByRaw("rowid DESC"))
}

func (d *DB) listComments(q *model.Builder[commentModel]) ([]Comment, error) {
	rows, err := q.Get(d.bind(context.Background()))
	if err != nil {
		return nil, err
	}
	out := make([]Comment, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.comment())
	}
	return out, nil
}

// ResolveComment marks the comment resolved and stamps resolved_at with ts
// (zero = now). Unknown comments are ErrNotFound.
func (d *DB) ResolveComment(id string, ts time.Time) error {
	n, err := model.Query[commentModel]().Where("id", "=", id).
		Update(d.bind(context.Background()), db.Values{"resolved": 1, "resolved_at": stampTS(ts).Unix()})
	return checkedUpdate("resolve comment", n, err)
}

// DeleteComment removes the comment row. Unknown comments are ErrNotFound.
func (d *DB) DeleteComment(id string) error {
	n, err := model.Query[commentModel]().Where("id", "=", id).Delete(d.bind(context.Background()))
	return checkedDelete("delete comment", n, err)
}

// ---------------------------------------------------------------------------
// Summaries
// ---------------------------------------------------------------------------

// summaryModel is the Laravel model of a summaries row.
type summaryModel struct {
	model.Model
	ID            int64  `db:"id"`
	PipelineRunID int64  `db:"pipeline_run_id"`
	ProjectID     string `db:"project_id"`
	FileName      string `db:"file_name"`
	FromLine      int    `db:"from_line"`
	ToLine        int    `db:"to_line"`
	Severity      string `db:"severity"`
	Text          string `db:"text"`
	Kind          string `db:"kind"`
	CreatedAt     int64  `db:"created_at"`
}

func (summaryModel) TableName() string { return "summaries" }

func (r summaryModel) summary() Summary {
	return Summary{
		ID: r.ID, PipelineRunID: r.PipelineRunID, ProjectID: r.ProjectID,
		FileName: r.FileName, FromLine: r.FromLine, ToLine: r.ToLine,
		Severity: r.Severity, Text: r.Text, Kind: r.Kind,
		CreatedAt: time.Unix(r.CreatedAt, 0).UTC(),
	}
}

// AddSummary inserts one summary row and returns it with the generated id
// and store-side defaults applied (severity info, kind hunk, created_at
// now). Unknown runs or projects violate foreign keys and error; explicit
// severity/kind values outside the schema CHECK lists are rejected by
// SQLite.
func (d *DB) AddSummary(s Summary) (Summary, error) {
	if s.Severity == "" {
		s.Severity = SeverityInfo
	}
	if s.Kind == "" {
		s.Kind = SummaryKindHunk
	}
	s.CreatedAt = stampTS(s.CreatedAt)
	m := summaryModel{
		PipelineRunID: s.PipelineRunID, ProjectID: s.ProjectID, FileName: s.FileName,
		FromLine: s.FromLine, ToLine: s.ToLine, Severity: s.Severity,
		Text: s.Text, Kind: s.Kind, CreatedAt: s.CreatedAt.Unix(),
	}
	if err := model.Create(d.bind(context.Background()), &m); err != nil {
		return Summary{}, fmt.Errorf("store: add summary: %w", err)
	}
	s.ID = m.ID
	return s, nil
}

// ListSummariesByRun returns the run's summaries in generation order (row
// id ASC).
func (d *DB) ListSummariesByRun(pipelineRunID int64) ([]Summary, error) {
	return d.listSummaries(model.Query[summaryModel]().
		Where("pipeline_run_id", "=", pipelineRunID).
		OrderBy("id"))
}

// ListSummariesByProject returns every summary anchored to the project's
// runs, newest-first (created_at DESC, row id DESC as tiebreak).
func (d *DB) ListSummariesByProject(projectID string) ([]Summary, error) {
	return d.listSummaries(model.Query[summaryModel]().
		Where("project_id", "=", projectID).
		OrderByDesc("created_at").
		OrderByDesc("id"))
}

func (d *DB) listSummaries(q *model.Builder[summaryModel]) ([]Summary, error) {
	rows, err := q.Get(d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("store: list summaries: %w", err)
	}
	out := make([]Summary, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.summary())
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Explanations
// ---------------------------------------------------------------------------

// explanationModel is the Laravel model of an explanations row.
type explanationModel struct {
	model.Model
	ID        string `db:"id"`
	SessionID string `db:"session_id"`
	FileName  string `db:"file_name"`
	FromLine  int    `db:"from_line"`
	ToLine    int    `db:"to_line"`
	Body      string `db:"body"`
	HunkID    string `db:"hunk_id"`
	RequestID string `db:"request_id"`
	CreatedAt int64  `db:"created_at"`
}

func (explanationModel) TableName() string { return "explanations" }

// AddExplanation inserts one explanation and returns it with created_at
// applied. The caller supplies the id; an empty one is an error. Unknown
// sessions violate the foreign key and error.
func (d *DB) AddExplanation(e Explanation) (Explanation, error) {
	if e.ID == "" {
		return Explanation{}, errors.New("store: add explanation: id required")
	}
	e.CreatedAt = stampTS(e.CreatedAt)
	m := explanationModel{
		ID: e.ID, SessionID: e.SessionID, FileName: e.FilePath,
		FromLine: e.StartLine, ToLine: e.EndLine, Body: e.Body,
		HunkID: e.HunkID, RequestID: e.RequestID, CreatedAt: e.CreatedAt.Unix(),
	}
	if err := model.Create(d.bind(context.Background()), &m); err != nil {
		return Explanation{}, fmt.Errorf("store: add explanation %s: %w", e.ID, err)
	}
	return e, nil
}

// ListExplanations returns the session's explanations chronologically
// (created_at ASC, insertion order as the same-second tiebreak).
func (d *DB) ListExplanations(sessionID string) ([]Explanation, error) {
	rows, err := model.Query[explanationModel]().
		Where("session_id", "=", sessionID).
		OrderBy("created_at").
		OrderByRaw("rowid").
		Get(d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("store: list explanations of %s: %w", sessionID, err)
	}
	out := make([]Explanation, 0, len(rows))
	for _, r := range rows {
		out = append(out, Explanation{
			ID: r.ID, SessionID: r.SessionID, FilePath: r.FileName,
			StartLine: r.FromLine, EndLine: r.ToLine, Body: r.Body,
			HunkID: r.HunkID, RequestID: r.RequestID,
			CreatedAt: time.Unix(r.CreatedAt, 0).UTC(),
		})
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Explanation requests
// ---------------------------------------------------------------------------

// explanationRequestModel is the Laravel model of an explanation_requests
// row.
type explanationRequestModel struct {
	model.Model
	ID        string `db:"id"`
	SessionID string `db:"session_id"`
	FileName  string `db:"file_name"`
	FromLine  int    `db:"from_line"`
	ToLine    int    `db:"to_line"`
	Resolved  int64  `db:"resolved"`
	HunkID    string `db:"hunk_id"`
	Question  string `db:"question"`
	CreatedAt int64  `db:"created_at"`
}

func (explanationRequestModel) TableName() string { return "explanation_requests" }

// AddExplanationRequest inserts one explanation request and returns it with
// created_at applied. The caller supplies the id; an empty one is an error.
// Unknown sessions violate the foreign key and error.
func (d *DB) AddExplanationRequest(r ExplanationRequest) (ExplanationRequest, error) {
	if r.ID == "" {
		return ExplanationRequest{}, errors.New("store: add explanation request: id required")
	}
	r.CreatedAt = stampTS(r.CreatedAt)
	m := explanationRequestModel{
		ID: r.ID, SessionID: r.SessionID, FileName: r.FilePath,
		FromLine: r.StartLine, ToLine: r.EndLine, Resolved: boolInt64(r.Resolved),
		HunkID: r.HunkID, Question: r.Question, CreatedAt: r.CreatedAt.Unix(),
	}
	if err := model.Create(d.bind(context.Background()), &m); err != nil {
		return ExplanationRequest{}, fmt.Errorf("store: add explanation request %s: %w", r.ID, err)
	}
	return r, nil
}

// ListExplanationRequests returns the session's explanation requests
// chronologically (created_at ASC, insertion order as the same-second
// tiebreak).
func (d *DB) ListExplanationRequests(sessionID string) ([]ExplanationRequest, error) {
	rows, err := model.Query[explanationRequestModel]().
		Where("session_id", "=", sessionID).
		OrderBy("created_at").
		OrderByRaw("rowid").
		Get(d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("store: list explanation requests of %s: %w", sessionID, err)
	}
	out := make([]ExplanationRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, ExplanationRequest{
			ID: r.ID, SessionID: r.SessionID, FilePath: r.FileName,
			StartLine: r.FromLine, EndLine: r.ToLine, HunkID: r.HunkID,
			Question: r.Question, CreatedAt: time.Unix(r.CreatedAt, 0).UTC(),
			Resolved: r.Resolved != 0,
		})
	}
	return out, nil
}

// ResolveExplanationRequest marks the request resolved. The schema has no
// resolved_at column for requests, so only the flag flips. Unknown
// requests are ErrNotFound.
func (d *DB) ResolveExplanationRequest(id string) error {
	n, err := model.Query[explanationRequestModel]().Where("id", "=", id).
		Update(d.bind(context.Background()), db.Values{"resolved": 1})
	return checkedUpdate("resolve explanation request", n, err)
}

// ---------------------------------------------------------------------------
// Events
// ---------------------------------------------------------------------------

// eventModel is the Laravel model of an events row; the AUTOINCREMENT key
// column seq is the model's ID.
type eventModel struct {
	model.Model
	ID        int64  `db:"seq"`
	Type      string `db:"type"`
	ProjectID string `db:"project_id"`
	SessionID string `db:"session_id"`
	Payload   string `db:"payload"`
	CreatedAt int64  `db:"created_at"`
}

func (eventModel) TableName() string { return "events" }

// PublishEvent appends one review event and returns its global sequence
// number. Payload must be valid JSON; an empty payload stores the empty
// object. Unknown projects or sessions violate foreign keys and error.
func (d *DB) PublishEvent(eventType, projectID, sessionID string, payload json.RawMessage) (int64, error) {
	if eventType == "" {
		return 0, errors.New("store: publish event: type required")
	}
	payload, err := normalizePayload(payload)
	if err != nil {
		return 0, fmt.Errorf("store: publish event: %w", err)
	}
	seq, err := insertEvent(d.bind(context.Background()), eventType, projectID, sessionID, payload, time.Time{})
	if err != nil {
		return 0, fmt.Errorf("store: publish event %s: %w", eventType, err)
	}
	return seq, nil
}

// ListEvents returns the project's events with seq > afterSeq in sequence
// order. afterSeq 0 returns the whole log. This is the restart-safe replay
// read: the same call after reopen yields the identical rows.
func (d *DB) ListEvents(projectID string, afterSeq int64) ([]ReviewEvent, error) {
	return d.listEvents(model.Query[eventModel]().
		Where("project_id", "=", projectID).
		Where("seq", ">", afterSeq).
		OrderBy("seq"))
}

// ListEventsBySession returns one session's events with seq > afterSeq in
// sequence order.
func (d *DB) ListEventsBySession(sessionID string, afterSeq int64) ([]ReviewEvent, error) {
	return d.listEvents(model.Query[eventModel]().
		Where("session_id", "=", sessionID).
		Where("seq", ">", afterSeq).
		OrderBy("seq"))
}

func (d *DB) listEvents(q *model.Builder[eventModel]) ([]ReviewEvent, error) {
	rows, err := q.Get(d.bind(context.Background()))
	if err != nil {
		return nil, fmt.Errorf("store: list events: %w", err)
	}
	out := make([]ReviewEvent, 0, len(rows))
	for _, r := range rows {
		out = append(out, ReviewEvent{
			Seq: r.ID, Type: r.Type, ProjectID: r.ProjectID, SessionID: r.SessionID,
			Payload:   json.RawMessage(r.Payload),
			CreatedAt: time.Unix(r.CreatedAt, 0).UTC(),
		})
	}
	return out, nil
}

func insertEvent(ctx context.Context, eventType, projectID, sessionID string, payload json.RawMessage, ts time.Time) (int64, error) {
	ts = stampTS(ts)
	m := eventModel{
		Type: eventType, ProjectID: projectID, SessionID: sessionID,
		Payload: string(payload), CreatedAt: ts.Unix(),
	}
	if err := model.Create(ctx, &m); err != nil {
		return 0, err
	}
	return m.ID, nil
}

// normalizePayload applies the payload column's JSON contract: empty
// becomes the empty object, anything else must already be valid JSON.
func normalizePayload(payload json.RawMessage) (json.RawMessage, error) {
	if len(payload) == 0 {
		return json.RawMessage("{}"), nil
	}
	if !json.Valid(payload) {
		return nil, errors.New("payload: not valid JSON")
	}
	return payload, nil
}

// ---------------------------------------------------------------------------
// Atomic review submission
// ---------------------------------------------------------------------------

// SubmitReview inserts the submission's comments plus its single review
// event in one transaction and returns the event's sequence number. Any
// failure — including one partway through the comment batch, such as a
// duplicate comment id — rolls back everything: zero comments and zero
// events are written.
func (d *DB) SubmitReview(sub ReviewSubmission) (int64, error) {
	if sub.EventType == "" {
		return 0, errors.New("store: submit review: event type required")
	}
	payload, err := normalizePayload(sub.Payload)
	if err != nil {
		return 0, fmt.Errorf("store: submit review: %w", err)
	}

	var seq int64
	err = d.inTx(func(ctx context.Context) error {
		now := time.Now().UTC().Truncate(time.Second)
		for _, c := range sub.Comments {
			c.SessionID = sub.SessionID
			c.ProjectID = sub.ProjectID
			c.Source = CommentSourceAgent
			if c.CreatedAt.IsZero() {
				c.CreatedAt = now
			}
			if _, err := insertComment(ctx, c); err != nil {
				return fmt.Errorf("store: submit review: comment %s: %w", c.ID, err)
			}
		}
		id, err := insertEvent(ctx, sub.EventType, sub.ProjectID, sub.SessionID, payload, now)
		if err != nil {
			return fmt.Errorf("store: submit review: event: %w", err)
		}
		seq = id
		return nil
	})
	if err != nil {
		return 0, err
	}
	return seq, nil
}
