package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// PR conversation: issue comments, review summaries and inline review
// comments. Read-only. These calls happen only when a reader asks for the
// conversation (POST /api/pulls/conversation or the project-scoped GET);
// nothing is fetched at boot, on resolve/open, or while polling.

const (
	pullConversationMaxPages = 10
	pullConversationPerPage  = 100
)

// PullComment is a top-level PR conversation comment.
type PullComment struct {
	ID        int64      `json:"id"`
	Author    PullUser   `json:"author"`
	Body      string     `json:"body"`
	URL       string     `json:"url,omitempty"`
	CreatedAt *time.Time `json:"createdAt,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// PullReview is a submitted review; its body may be empty (state-only).
type PullReview struct {
	ID          int64      `json:"id"`
	Author      PullUser   `json:"author"`
	State       string     `json:"state"`
	Body        string     `json:"body"`
	URL         string     `json:"url,omitempty"`
	SubmittedAt *time.Time `json:"submittedAt,omitempty"`
	CommitSHA   string     `json:"commitSha,omitempty"`
}

// PullReviewComment is an inline comment anchored to a diff line. Line is nil
// when GitHub no longer maps the comment onto the current diff (outdated);
// OriginalLine keeps the anchor it was written against.
type PullReviewComment struct {
	ID           int64      `json:"id"`
	ReviewID     int64      `json:"reviewId,omitempty"`
	Author       PullUser   `json:"author"`
	Body         string     `json:"body"`
	Path         string     `json:"path"`
	Line         *int       `json:"line,omitempty"`
	StartLine    *int       `json:"startLine,omitempty"`
	OriginalLine *int       `json:"originalLine,omitempty"`
	Side         string     `json:"side,omitempty"`
	StartSide    string     `json:"startSide,omitempty"`
	CommitSHA    string     `json:"commitSha,omitempty"`
	InReplyToID  *int64     `json:"inReplyToId,omitempty"`
	URL          string     `json:"url,omitempty"`
	CreatedAt    *time.Time `json:"createdAt,omitempty"`
	UpdatedAt    *time.Time `json:"updatedAt,omitempty"`
	// Resolved is the review thread's state; false when the thread state could
	// not be read (see the conversation notices).
	Resolved bool `json:"resolved"`
}

// PullConversation is the read-only conversation for one PR.
type PullConversation struct {
	Number         int                 `json:"number"`
	URL            string              `json:"url"`
	Comments       []PullComment       `json:"comments"`
	Reviews        []PullReview        `json:"reviews"`
	ReviewComments []PullReviewComment `json:"reviewComments"`
	Notices        []string            `json:"notices,omitempty"`
}

type ghIssueComment struct {
	ID        int64      `json:"id"`
	Body      string     `json:"body"`
	HTMLURL   string     `json:"html_url"`
	User      *ghUser    `json:"user"`
	CreatedAt *time.Time `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
}

type ghReview struct {
	ID          int64      `json:"id"`
	Body        string     `json:"body"`
	State       string     `json:"state"`
	HTMLURL     string     `json:"html_url"`
	User        *ghUser    `json:"user"`
	SubmittedAt *time.Time `json:"submitted_at"`
	CommitID    string     `json:"commit_id"`
}

type ghReviewComment struct {
	ID                  int64      `json:"id"`
	PullRequestReviewID int64      `json:"pull_request_review_id"`
	Body                string     `json:"body"`
	Path                string     `json:"path"`
	Line                *int       `json:"line"`
	OriginalLine        *int       `json:"original_line"`
	StartLine           *int       `json:"start_line"`
	Side                string     `json:"side"`
	StartSide           string     `json:"start_side"`
	CommitID            string     `json:"commit_id"`
	InReplyToID         *int64     `json:"in_reply_to_id"`
	HTMLURL             string     `json:"html_url"`
	User                *ghUser    `json:"user"`
	CreatedAt           *time.Time `json:"created_at"`
	UpdatedAt           *time.Time `json:"updated_at"`
}

// pullAPIGetter is the GET surface shared by the REST and gh CLI providers.
type pullAPIGetter interface {
	apiGet(ctx context.Context, apiPath string, query url.Values, accept string, max int) ([]byte, error)
}

func mapGHUser(user *ghUser) PullUser {
	if user == nil {
		return PullUser{}
	}
	return PullUser{Login: user.Login, AvatarURL: user.AvatarURL, URL: user.HTMLURL}
}

func mapGHIssueComment(c ghIssueComment) PullComment {
	return PullComment{
		ID:        c.ID,
		Author:    mapGHUser(c.User),
		Body:      c.Body,
		URL:       c.HTMLURL,
		CreatedAt: c.CreatedAt,
		UpdatedAt: c.UpdatedAt,
	}
}

func mapGHReview(r ghReview) PullReview {
	return PullReview{
		ID:          r.ID,
		Author:      mapGHUser(r.User),
		State:       r.State,
		Body:        r.Body,
		URL:         r.HTMLURL,
		SubmittedAt: r.SubmittedAt,
		CommitSHA:   r.CommitID,
	}
}

func mapGHReviewComment(c ghReviewComment) PullReviewComment {
	return PullReviewComment{
		ID:           c.ID,
		ReviewID:     c.PullRequestReviewID,
		Author:       mapGHUser(c.User),
		Body:         c.Body,
		Path:         c.Path,
		Line:         c.Line,
		StartLine:    c.StartLine,
		OriginalLine: c.OriginalLine,
		Side:         c.Side,
		StartSide:    c.StartSide,
		CommitSHA:    c.CommitID,
		InReplyToID:  c.InReplyToID,
		URL:          c.HTMLURL,
		CreatedAt:    c.CreatedAt,
		UpdatedAt:    c.UpdatedAt,
	}
}

// collectPullPages reads pages until a short page or the page cap. The cap
// keeps one request from fanning out into unbounded GitHub calls.
func collectPullPages[T any](fetch func(page int) ([]T, error)) ([]T, error) {
	out := []T{}
	for page := 1; page <= pullConversationMaxPages; page++ {
		batch, err := fetch(page)
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
		if len(batch) < pullConversationPerPage {
			break
		}
	}
	return out, nil
}

// fetchPullPages decodes every page of one GitHub list endpoint into T.
func fetchPullPages[W any, T any](ctx context.Context, g pullAPIGetter, apiPath string, mapOne func(W) T) ([]T, error) {
	return collectPullPages(func(page int) ([]T, error) {
		q := url.Values{}
		q.Set("per_page", strconv.Itoa(pullConversationPerPage))
		q.Set("page", strconv.Itoa(page))
		data, err := g.apiGet(ctx, apiPath, q, pullJSONAccept, maxPullJSONBytes)
		if err != nil {
			return nil, err
		}
		var raw []W
		if err := unmarshalPullJSON(data, &raw); err != nil {
			return nil, err
		}
		out := make([]T, 0, len(raw))
		for _, item := range raw {
			out = append(out, mapOne(item))
		}
		return out, nil
	})
}

// pullConversationPaths returns the three GitHub list endpoints for one PR.
// Issue comments live under /issues; reviews and review comments under /pulls.
func pullConversationPaths(owner, repo string, number int) (comments, reviews, reviewComments string) {
	base := fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(repo))
	return fmt.Sprintf("%s/issues/%d/comments", base, number),
		fmt.Sprintf("%s/pulls/%d/reviews", base, number),
		fmt.Sprintf("%s/pulls/%d/comments", base, number)
}

func (p *gitHubAPIProvider) ListIssueComments(ctx context.Context, owner, repo string, number int) ([]PullComment, error) {
	path, _, _ := pullConversationPaths(owner, repo, number)
	return fetchPullPages(ctx, p, path, mapGHIssueComment)
}

func (p *gitHubAPIProvider) ListReviews(ctx context.Context, owner, repo string, number int) ([]PullReview, error) {
	_, path, _ := pullConversationPaths(owner, repo, number)
	return fetchPullPages(ctx, p, path, mapGHReview)
}

func (p *gitHubAPIProvider) ListReviewComments(ctx context.Context, owner, repo string, number int) ([]PullReviewComment, error) {
	_, _, path := pullConversationPaths(owner, repo, number)
	return fetchPullPages(ctx, p, path, mapGHReviewComment)
}

func (p *ghCLIProvider) ListIssueComments(ctx context.Context, owner, repo string, number int) ([]PullComment, error) {
	path, _, _ := pullConversationPaths(owner, repo, number)
	return fetchPullPages(ctx, p, path, mapGHIssueComment)
}

func (p *ghCLIProvider) ListReviews(ctx context.Context, owner, repo string, number int) ([]PullReview, error) {
	_, path, _ := pullConversationPaths(owner, repo, number)
	return fetchPullPages(ctx, p, path, mapGHReview)
}

func (p *ghCLIProvider) ListReviewComments(ctx context.Context, owner, repo string, number int) ([]PullReviewComment, error) {
	_, _, path := pullConversationPaths(owner, repo, number)
	return fetchPullPages(ctx, p, path, mapGHReviewComment)
}

// loadPullConversation reads the three lists for one PR and orders each by
// time so the client renders without re-sorting. Each list is a separate
// GitHub call; any failure fails the whole read rather than showing a partial
// conversation as complete.
func loadPullConversation(ctx context.Context, provider PullProvider, target PullTarget) (PullConversation, error) {
	comments, err := provider.ListIssueComments(ctx, target.Owner, target.Repo, target.Number)
	if err != nil {
		return PullConversation{}, err
	}
	reviews, err := provider.ListReviews(ctx, target.Owner, target.Repo, target.Number)
	if err != nil {
		return PullConversation{}, err
	}
	reviewComments, err := provider.ListReviewComments(ctx, target.Owner, target.Repo, target.Number)
	if err != nil {
		return PullConversation{}, err
	}
	threads, threadsTruncated, threadsErr := loadReviewThreadResolution(ctx, provider, target)
	reviewComments = applyThreadResolution(reviewComments, threads)
	sort.SliceStable(comments, func(i, j int) bool {
		return timeOrZero(comments[i].CreatedAt).Before(timeOrZero(comments[j].CreatedAt))
	})
	sort.SliceStable(reviews, func(i, j int) bool {
		return timeOrZero(reviews[i].SubmittedAt).Before(timeOrZero(reviews[j].SubmittedAt))
	})
	sort.SliceStable(reviewComments, func(i, j int) bool {
		return timeOrZero(reviewComments[i].CreatedAt).Before(timeOrZero(reviewComments[j].CreatedAt))
	})
	conversation := PullConversation{
		Number:         target.Number,
		URL:            pullWebURL("", target.Owner, target.Repo, target.Number),
		Comments:       comments,
		Reviews:        reviews,
		ReviewComments: reviewComments,
	}
	const pageCap = pullConversationMaxPages * pullConversationPerPage
	if len(comments) >= pageCap || len(reviews) >= pageCap || len(reviewComments) >= pageCap {
		conversation.Notices = append(conversation.Notices, "GitHub has more items than letsreview loads for this pull request; the list is truncated.")
	}
	if threadsErr != nil {
		conversation.Notices = append(conversation.Notices, "Review thread state could not be read; inline comments show resolved as false.")
	} else if threadsTruncated {
		conversation.Notices = append(conversation.Notices, "More review threads exist than letsreview loads; resolved state may be incomplete.")
	}
	return conversation, nil
}

// PullReviewThreads maps inline comment IDs to their thread's resolved state.
type PullReviewThreads struct {
	Resolved  map[int64]bool
	Truncated bool
}

// pullThreadProvider is the optional thread read. Providers without it leave
// every inline comment unresolved.
type pullThreadProvider interface {
	ListReviewThreads(ctx context.Context, owner, repo string, number int) (PullReviewThreads, error)
}

const pullThreadsQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      reviewThreads(first: 100) {
        pageInfo { hasNextPage }
        nodes { isResolved comments(first: 100) { nodes { fullDatabaseId } } }
      }
    }
  }
}`

type pullThreadsGraphQLData struct {
	Repository *struct {
		PullRequest *struct {
			ReviewThreads struct {
				PageInfo struct {
					HasNextPage bool `json:"hasNextPage"`
				} `json:"pageInfo"`
				Nodes []struct {
					IsResolved bool `json:"isResolved"`
					Comments   gqlConnection[struct {
						FullDatabaseID string `json:"fullDatabaseId"`
					}] `json:"comments"`
				} `json:"nodes"`
			} `json:"reviewThreads"`
		} `json:"pullRequest"`
	} `json:"repository"`
}

// readReviewThreads reads thread resolution with the shared GraphQL transport.
func readReviewThreads(ctx context.Context, c pullAPIClient, owner, repo string, number int) (PullReviewThreads, error) {
	var data pullThreadsGraphQLData
	vars := map[string]any{"owner": owner, "name": repo, "number": number}
	if err := pullGraphQL(ctx, c, pullThreadsQuery, vars, false, &data); err != nil {
		return PullReviewThreads{}, err
	}
	if data.Repository == nil || data.Repository.PullRequest == nil {
		return PullReviewThreads{}, newPullClientError(http.StatusNotFound, "not_found", "pull request not found")
	}
	threads := data.Repository.PullRequest.ReviewThreads
	resolved := map[int64]bool{}
	for _, thread := range threads.Nodes {
		for _, comment := range thread.Comments.Nodes {
			id, err := strconv.ParseInt(comment.FullDatabaseID, 10, 64)
			if err == nil {
				resolved[id] = thread.IsResolved
			}
		}
	}
	return PullReviewThreads{Resolved: resolved, Truncated: threads.PageInfo.HasNextPage}, nil
}

func (p *gitHubAPIProvider) ListReviewThreads(ctx context.Context, owner, repo string, number int) (PullReviewThreads, error) {
	return readReviewThreads(ctx, p, owner, repo, number)
}

func (p *ghCLIProvider) ListReviewThreads(ctx context.Context, owner, repo string, number int) (PullReviewThreads, error) {
	return readReviewThreads(ctx, p, owner, repo, number)
}

// loadReviewThreadResolution asks an optional provider for thread state. A
// provider without thread support is not an error.
func loadReviewThreadResolution(ctx context.Context, provider PullProvider, target PullTarget) (PullReviewThreads, bool, error) {
	tp, ok := provider.(pullThreadProvider)
	if !ok {
		return PullReviewThreads{}, false, nil
	}
	threads, err := tp.ListReviewThreads(ctx, target.Owner, target.Repo, target.Number)
	return threads, threads.Truncated, err
}

// applyThreadResolution copies each inline comment with its thread's state.
func applyThreadResolution(comments []PullReviewComment, threads PullReviewThreads) []PullReviewComment {
	out := make([]PullReviewComment, 0, len(comments))
	for _, c := range comments {
		c.Resolved = threads.Resolved[c.ID]
		out = append(out, c)
	}
	return out
}

func timeOrZero(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// handlePullConversation reads a PR conversation for a github.com PR URL.
// POST is used for the same reason as /api/pulls/resolve: the URL stays out of
// query strings and logs.
func (s *Server) handlePullConversation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := decodePullJSON(r, &req); err != nil {
		writePullError(w, err)
		return
	}
	target, err := parsePullTarget(req.URL)
	if err != nil {
		writePullError(w, err)
		return
	}
	if target.Kind != "pull" {
		writePullError(w, newPullClientError(http.StatusBadRequest, "invalid_url", "conversation reads require a pull request URL: github.com/{owner}/{repo}/pull/{number}"))
		return
	}
	provider, err := s.pullProvider()
	if err != nil {
		writePullError(w, err)
		return
	}
	conversation, err := loadPullConversation(r.Context(), provider, target)
	if err != nil {
		writePullError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conversation)
}

// handlePullProjectConversation reads the conversation for a saved PR project.
// The stored manifest supplies the target, so the client never sends a URL.
func (s *Server) handlePullProjectConversation(w http.ResponseWriter, r *http.Request) {
	manifest, ok := s.pullProjectManifest(r.PathValue("projectID"))
	if !ok {
		writePullError(w, newPullClientError(http.StatusNotFound, "not_pull_project", "project is not a pull request project"))
		return
	}
	provider, err := s.pullProvider()
	if err != nil {
		writePullError(w, err)
		return
	}
	conversation, err := loadPullConversation(r.Context(), provider, manifest.Target)
	if err != nil {
		writePullError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conversation)
}
