package store

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// GitHubDelivery is one inline review comment posted to a GitHub pull request.
// DedupKey names the comment's identity, so a posted comment is never posted
// twice. A pending row whose attempt has gone stale may be claimed again.
type GitHubDelivery struct {
	DedupKey        string    `db:"dedup_key"`
	ProjectID       string    `db:"project_id"`
	SessionID       string    `db:"session_id"`
	CommentID       string    `db:"comment_id"`
	RepoFullName    string    `db:"repo_full_name"`
	PRNumber        int       `db:"pr_number"`
	CommitID        string    `db:"commit_id"`
	Path            string    `db:"path"`
	Side            string    `db:"side"`
	StartLine       int       `db:"start_line"`
	Line            int       `db:"line"`
	Body            string    `db:"body"`
	Status          string    `db:"status"`
	GitHubCommentID string    `db:"github_comment_id"`
	HTMLURL         string    `db:"html_url"`
	Error           string    `db:"error"`
	Attempts        int       `db:"attempts"`
	CreatedAt       time.Time `db:"-"`
	UpdatedAt       time.Time `db:"-"`
}

// GitHubClaim is the outcome of ClaimGitHubDelivery.
type GitHubClaim int

const (
	// GitHubClaimAcquired: this caller owns the posting attempt.
	GitHubClaimAcquired GitHubClaim = iota
	// GitHubClaimAlreadyPosted: the comment was posted before.
	GitHubClaimAlreadyPosted
	// GitHubClaimInProgress: another attempt holds a fresh pending claim.
	GitHubClaimInProgress
)

// githubDeliveryModel is the Laravel model of a github_comment_deliveries
// row; timestamps are Unix seconds.
type githubDeliveryModel struct {
	model.Model
	ID              string `db:"dedup_key"`
	ProjectID       string `db:"project_id"`
	SessionID       string `db:"session_id"`
	CommentID       string `db:"comment_id"`
	RepoFullName    string `db:"repo_full_name"`
	PRNumber        int    `db:"pr_number"`
	CommitID        string `db:"commit_id"`
	Path            string `db:"path"`
	Side            string `db:"side"`
	StartLine       int    `db:"start_line"`
	Line            int    `db:"line"`
	Body            string `db:"body"`
	Status          string `db:"status"`
	GitHubCommentID string `db:"github_comment_id"`
	HTMLURL         string `db:"html_url"`
	Error           string `db:"error"`
	Attempts        int    `db:"attempts"`
	CreatedAt       int64  `db:"created_at"`
	UpdatedAt       int64  `db:"updated_at"`
}

func (githubDeliveryModel) TableName() string { return "github_comment_deliveries" }

func (r githubDeliveryModel) delivery() GitHubDelivery {
	return GitHubDelivery{
		DedupKey:        r.ID,
		ProjectID:       r.ProjectID,
		SessionID:       r.SessionID,
		CommentID:       r.CommentID,
		RepoFullName:    r.RepoFullName,
		PRNumber:        r.PRNumber,
		CommitID:        r.CommitID,
		Path:            r.Path,
		Side:            r.Side,
		StartLine:       r.StartLine,
		Line:            r.Line,
		Body:            r.Body,
		Status:          r.Status,
		GitHubCommentID: r.GitHubCommentID,
		HTMLURL:         r.HTMLURL,
		Error:           r.Error,
		Attempts:        r.Attempts,
		CreatedAt:       time.Unix(r.CreatedAt, 0).UTC(),
		UpdatedAt:       time.Unix(r.UpdatedAt, 0).UTC(),
	}
}

// ClaimGitHubDelivery atomically claims rec's dedup key for a posting attempt.
// A posted key is never claimed again; a fresh pending claim reports in
// progress; failed or stale pending claims are re-claimed (attempts bump).
// staleBefore is the cutoff below which a pending claim counts as abandoned.
func (d *DB) ClaimGitHubDelivery(rec GitHubDelivery, staleBefore time.Time) (GitHubDelivery, GitHubClaim, error) {
	ctx := d.bind(context.Background())
	// Kept as raw SQL: the claim is one atomic upsert whose DO UPDATE has a
	// conditional WHERE (posted keys are skipped, fresh pending claims are
	// left alone), which Laravel's Upsert/UpsertSet cannot express.
	affected, err := execRows(ctx, `
		INSERT INTO github_comment_deliveries (
			dedup_key, project_id, session_id, comment_id, repo_full_name, pr_number,
			commit_id, path, side, start_line, line, body, status, github_comment_id,
			html_url, error, attempts, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', '', '', '', 1, ?, ?)
		ON CONFLICT(dedup_key) DO UPDATE SET
			project_id = excluded.project_id,
			session_id = excluded.session_id,
			comment_id = excluded.comment_id,
			repo_full_name = excluded.repo_full_name,
			pr_number = excluded.pr_number,
			commit_id = excluded.commit_id,
			path = excluded.path,
			side = excluded.side,
			start_line = excluded.start_line,
			line = excluded.line,
			body = excluded.body,
			status = 'pending',
			error = '',
			attempts = github_comment_deliveries.attempts + 1,
			updated_at = excluded.updated_at
		WHERE github_comment_deliveries.status != 'posted'
			AND (github_comment_deliveries.status != 'pending' OR github_comment_deliveries.updated_at <= ?)`,
		rec.DedupKey, rec.ProjectID, rec.SessionID, rec.CommentID, rec.RepoFullName, rec.PRNumber,
		rec.CommitID, rec.Path, rec.Side, rec.StartLine, rec.Line, rec.Body,
		rec.CreatedAt.Unix(), rec.UpdatedAt.Unix(), staleBefore.Unix(),
	)
	if err != nil {
		return GitHubDelivery{}, GitHubClaimAcquired, err
	}
	if affected > 0 {
		return GitHubDelivery{}, GitHubClaimAcquired, nil
	}
	existing, err := d.GetGitHubDelivery(rec.DedupKey)
	if err != nil {
		return GitHubDelivery{}, GitHubClaimAcquired, err
	}
	if existing.Status == "posted" {
		return existing, GitHubClaimAlreadyPosted, nil
	}
	return existing, GitHubClaimInProgress, nil
}

// GetGitHubDelivery returns the delivery for dedupKey, or ErrNotFound.
func (d *DB) GetGitHubDelivery(dedupKey string) (GitHubDelivery, error) {
	row, err := model.Query[githubDeliveryModel]().
		Where("dedup_key", "=", dedupKey).
		First(d.bind(context.Background()))
	if db.IsNotFound(err) {
		return GitHubDelivery{}, ErrNotFound
	}
	if err != nil {
		return GitHubDelivery{}, err
	}
	return row.delivery(), nil
}

// MarkGitHubDeliveryPosted records the GitHub comment a successful post created.
func (d *DB) MarkGitHubDeliveryPosted(dedupKey, githubCommentID, htmlURL string, at time.Time) error {
	_, err := model.Query[githubDeliveryModel]().
		Where("dedup_key", "=", dedupKey).
		Update(d.bind(context.Background()), db.Values{
			"status": "posted", "github_comment_id": githubCommentID,
			"html_url": htmlURL, "error": "", "updated_at": at.Unix(),
		})
	return err
}

// MarkGitHubDeliveryFailed records a failed post attempt. It only applies to a
// pending claim, so a posted comment is never downgraded.
func (d *DB) MarkGitHubDeliveryFailed(dedupKey, message string, at time.Time) error {
	_, err := model.Query[githubDeliveryModel]().
		Where("dedup_key", "=", dedupKey).
		Where("status", "=", "pending").
		Update(d.bind(context.Background()), db.Values{
			"status": "failed", "error": message, "updated_at": at.Unix(),
		})
	return err
}
