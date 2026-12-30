package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/mohammed-io/letsreview/internal/proc"
	"go.laravel.com/httpclient"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxPullDiffBytes       = 16 << 20
	maxPullJSONBytes       = 8 << 20
	pullDefaultHTTPTimeout = 30 * time.Second
	pullDiffAccept         = "application/vnd.github.v3.diff"
	pullJSONAccept         = "application/vnd.github+json"
)

func findGHBinary() (string, error) { return exec.LookPath("gh") }

func pullTokenFromEnv() string {
	if token := strings.TrimSpace(os.Getenv("GH_TOKEN")); token != "" {
		return token
	}
	return strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
}

// ---------------------------------------------------------------------------
// GitHub wire shapes (shared by the API and gh providers)
// ---------------------------------------------------------------------------

type ghUser struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url"`
	HTMLURL   string `json:"html_url"`
}

type ghRepo struct {
	FullName string `json:"full_name"`
	Name     string `json:"name"`
	HTMLURL  string `json:"html_url"`
}

type ghRef struct {
	Ref  string  `json:"ref"`
	SHA  string  `json:"sha"`
	Repo *ghRepo `json:"repo"`
}

type ghLabel struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type ghPull struct {
	Number         int             `json:"number"`
	NodeID         string          `json:"node_id"`
	Title          string          `json:"title"`
	Body           string          `json:"body"`
	State          string          `json:"state"`
	Draft          bool            `json:"draft"`
	Merged         bool            `json:"merged"`
	MergedAt       *time.Time      `json:"merged_at"`
	CreatedAt      *time.Time      `json:"created_at"`
	UpdatedAt      *time.Time      `json:"updated_at"`
	ClosedAt       *time.Time      `json:"closed_at"`
	HTMLURL        string          `json:"html_url"`
	User           *ghUser         `json:"user"`
	Base           ghRef           `json:"base"`
	Head           ghRef           `json:"head"`
	Additions      int             `json:"additions"`
	Deletions      int             `json:"deletions"`
	ChangedFiles   int             `json:"changed_files"`
	Commits        int             `json:"commits"`
	MergeCommitSHA string          `json:"merge_commit_sha"`
	Labels         []ghLabel       `json:"labels"`
	Stack          json.RawMessage `json:"stack"`
}

type ghCommitAuthor struct {
	Name  string     `json:"name"`
	Email string     `json:"email"`
	Date  *time.Time `json:"date"`
}

type ghCommit struct {
	SHA     string `json:"sha"`
	HTMLURL string `json:"html_url"`
	Commit  struct {
		Message   string         `json:"message"`
		Author    ghCommitAuthor `json:"author"`
		Committer ghCommitAuthor `json:"committer"`
	} `json:"commit"`
	Author *ghUser `json:"author"`
}

type ghStackPR struct {
	Number   int        `json:"number"`
	NodeID   string     `json:"node_id"`
	Title    string     `json:"title"`
	State    string     `json:"state"`
	Draft    bool       `json:"draft"`
	MergedAt *time.Time `json:"merged_at"`
	HTMLURL  string     `json:"html_url"`
	Head     struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"base"`
	User *ghUser `json:"user"`
}

type ghStack struct {
	ID      int    `json:"id"`
	Number  int    `json:"number"`
	NodeID  string `json:"node_id"`
	URL     string `json:"url"`
	HTMLURL string `json:"html_url"`
	Base    struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"base"`
	Open         bool        `json:"open"`
	CreatedAt    *time.Time  `json:"created_at"`
	PullRequests []ghStackPR `json:"pull_requests"`
}

func ghRefRepo(ref ghRef) string {
	if ref.Repo == nil {
		return ""
	}
	if ref.Repo.FullName != "" {
		return ref.Repo.FullName
	}
	return ref.Repo.Name
}

func ghRefRepoURL(ref ghRef) string {
	if ref.Repo == nil {
		return ""
	}
	return ref.Repo.HTMLURL
}

func ghPullCrossFork(pr ghPull) bool {
	baseRepo := ghRefRepo(pr.Base)
	if baseRepo == "" {
		return false
	}
	headRepo := ghRefRepo(pr.Head)
	if headRepo == "" {
		return true
	}
	return !strings.EqualFold(baseRepo, headRepo)
}

func parseGHStackMembership(raw json.RawMessage, crossFork bool) *StackMembership {
	if len(raw) == 0 {
		return &StackMembership{
			Status: pullMembershipUnsupported,
			Reason: "GitHub response did not include stack metadata (stacks may be unsupported by this API version or repository)",
		}
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "null" || trimmed == "" {
		reason := ""
		if crossFork {
			reason = "Cross-fork pull requests cannot belong to GitHub stacks"
		}
		return &StackMembership{Status: pullMembershipNotInStack, Reason: reason}
	}
	var wire struct {
		ID       int `json:"id"`
		Number   int `json:"number"`
		Size     int `json:"size"`
		Position int `json:"position"`
		Base     struct {
			Ref string `json:"ref"`
			SHA string `json:"sha"`
		} `json:"base"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return &StackMembership{Status: pullMembershipUnsupported, Reason: "GitHub stack metadata could not be parsed"}
	}
	return &StackMembership{
		Status:      pullMembershipStack,
		StackID:     wire.ID,
		StackNumber: wire.Number,
		Position:    wire.Position,
		Size:        wire.Size,
		BaseRef:     wire.Base.Ref,
		BaseSHA:     wire.Base.SHA,
	}
}

func pullWebURL(htmlURL, owner, repo string, number int) string {
	if strings.TrimSpace(htmlURL) != "" {
		return htmlURL
	}
	return fmt.Sprintf("https://github.com/%s/%s/pull/%d", owner, repo, number)
}

func mapGHPullSummary(pr ghPull, owner, repo string) PullSummary {
	crossFork := ghPullCrossFork(pr)
	summary := PullSummary{
		Number:    pr.Number,
		Title:     pr.Title,
		State:     pr.State,
		Draft:     pr.Draft,
		Merged:    pr.Merged,
		MergedAt:  pr.MergedAt,
		URL:       pullWebURL(pr.HTMLURL, owner, repo, pr.Number),
		BaseRef:   pr.Base.Ref,
		BaseSHA:   pr.Base.SHA,
		HeadRef:   pr.Head.Ref,
		HeadSHA:   pr.Head.SHA,
		HeadRepo:  ghRefRepo(pr.Head),
		CrossFork: crossFork,
		CreatedAt: pr.CreatedAt,
		UpdatedAt: pr.UpdatedAt,
	}
	if pr.User != nil {
		summary.Author = pr.User.Login
	}
	if len(pr.Stack) > 0 {
		summary.Stack = parseGHStackMembership(pr.Stack, crossFork)
	}
	return summary
}

func mapGHPullDetail(pr ghPull, owner, repo string) PullDetail {
	crossFork := ghPullCrossFork(pr)
	detail := PullDetail{
		Number:      pr.Number,
		NodeID:      pr.NodeID,
		Title:       pr.Title,
		Description: pr.Body,
		State:       pr.State,
		Draft:       pr.Draft,
		Merged:      pr.Merged,
		MergedAt:    pr.MergedAt,
		CreatedAt:   pr.CreatedAt,
		UpdatedAt:   pr.UpdatedAt,
		ClosedAt:    pr.ClosedAt,
		URL:         pullWebURL(pr.HTMLURL, owner, repo, pr.Number),
		Base: PullRef{
			Ref:     pr.Base.Ref,
			SHA:     pr.Base.SHA,
			Repo:    ghRefRepo(pr.Base),
			RepoURL: ghRefRepoURL(pr.Base),
		},
		Head: PullRef{
			Ref:     pr.Head.Ref,
			SHA:     pr.Head.SHA,
			Repo:    ghRefRepo(pr.Head),
			RepoURL: ghRefRepoURL(pr.Head),
		},
		CrossFork:       crossFork,
		Additions:       pr.Additions,
		Deletions:       pr.Deletions,
		ChangedFiles:    pr.ChangedFiles,
		CommitsCount:    pr.Commits,
		Commits:         []PullCommit{},
		Labels:          []PullLabel{},
		MergeCommitSHA:  pr.MergeCommitSHA,
		StackMembership: parseGHStackMembership(pr.Stack, crossFork),
	}
	if pr.User != nil {
		detail.Author = PullUser{
			Login:     pr.User.Login,
			AvatarURL: pr.User.AvatarURL,
			URL:       pr.User.HTMLURL,
		}
	}
	for _, l := range pr.Labels {
		detail.Labels = append(detail.Labels, PullLabel{Name: l.Name, Color: l.Color})
	}
	return detail
}

func mapGHCommits(raw []ghCommit) []PullCommit {
	out := make([]PullCommit, 0, len(raw))
	for _, c := range raw {
		pc := PullCommit{
			SHA:           c.SHA,
			Message:       c.Commit.Message,
			AuthorName:    c.Commit.Author.Name,
			AuthorEmail:   c.Commit.Author.Email,
			AuthoredAt:    c.Commit.Author.Date,
			CommittedAt:   c.Commit.Committer.Date,
			URL:           c.HTMLURL,
			CommitterName: c.Commit.Committer.Name,
		}
		if c.Author != nil {
			pc.AuthorLogin = c.Author.Login
		}
		out = append(out, pc)
	}
	return out
}

func mapGHStack(st ghStack, owner, repo string) PullStack {
	entries := make([]PullStackEntry, 0, len(st.PullRequests))
	for i, pr := range st.PullRequests {
		entry := PullStackEntry{
			Position: i + 1,
			Number:   pr.Number,
			Title:    pr.Title,
			State:    pr.State,
			Draft:    pr.Draft,
			MergedAt: pr.MergedAt,
			HeadRef:  pr.Head.Ref,
			HeadSHA:  pr.Head.SHA,
			URL:      pullWebURL(pr.HTMLURL, owner, repo, pr.Number),
		}
		if pr.User != nil {
			entry.Author = pr.User.Login
		}
		entries = append(entries, entry)
	}
	webURL := strings.TrimSpace(st.HTMLURL)
	if webURL == "" {
		webURL = strings.TrimSpace(st.URL)
	}
	if !strings.HasPrefix(webURL, "https://github.com/") {
		if st.Number > 0 {
			webURL = fmt.Sprintf("https://github.com/%s/%s/stack/%d", owner, repo, st.Number)
		} else {
			webURL = ""
		}
	}
	return PullStack{
		Kind:         "github_stack",
		Source:       "github",
		ID:           st.ID,
		Number:       st.Number,
		URL:          webURL,
		BaseRef:      st.Base.Ref,
		Open:         st.Open,
		CreatedAt:    st.CreatedAt,
		PullRequests: entries,
	}
}

func unmarshalPullJSON(data []byte, dst any) error {
	if err := json.Unmarshal(data, dst); err != nil {
		return newPullClientError(http.StatusBadGateway, "bad_upstream", "GitHub returned invalid JSON: "+err.Error())
	}
	return nil
}

// ---------------------------------------------------------------------------
// GitHub REST API provider (env token)
// ---------------------------------------------------------------------------

type gitHubAPIProvider struct {
	baseURL    string
	token      string
	client     *http.Client
	apiVersion string
}

func newGitHubAPIProviderFromEnv() *gitHubAPIProvider {
	base := strings.TrimSpace(os.Getenv("GITHUB_API_URL"))
	if base == "" {
		base = "https://api.github.com"
	}
	return &gitHubAPIProvider{
		baseURL:    strings.TrimRight(base, "/"),
		token:      pullTokenFromEnv(),
		client:     &http.Client{Timeout: pullDefaultHTTPTimeout},
		apiVersion: pullAPIVersion,
	}
}

func (p *gitHubAPIProvider) Name() string { return "api" }

func (p *gitHubAPIProvider) apiGet(ctx context.Context, apiPath string, query url.Values, accept string, max int) ([]byte, error) {
	return p.apiCall(ctx, http.MethodGet, apiPath, query, accept, max, nil)
}

func (p *gitHubAPIProvider) apiCall(ctx context.Context, method, apiPath string, query url.Values, accept string, max int, body []byte) ([]byte, error) {
	if p.token == "" {
		return nil, newPullClientError(http.StatusUnauthorized, "auth_missing", "GitHub API token missing: set GH_TOKEN or GITHUB_TOKEN, or use gh auth")
	}
	full := strings.TrimRight(p.baseURL, "/") + apiPath
	if len(query) > 0 {
		full += "?" + query.Encode()
	}
	if _, err := url.Parse(full); err != nil {
		return nil, newPullClientError(http.StatusBadRequest, "invalid_request", "build GitHub request: "+err.Error())
	}
	version := p.apiVersion
	if version == "" {
		version = pullAPIVersion
	}
	base := p.client
	if base == nil {
		base = &http.Client{Timeout: pullDefaultHTTPTimeout}
	}
	client := httpclient.New(httpclient.Options{}).
		Transport(base.Transport).
		CheckRedirect(base.CheckRedirect).
		Timeout(base.Timeout).
		Header("Accept", accept).
		Header("Authorization", "Bearer "+p.token).
		Header("X-GitHub-Api-Version", version).
		Header("User-Agent", "letsreview")
	if body != nil {
		client = client.Body(body, "application/json")
	}
	reqCtx := ctx
	if base.Timeout > 0 {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(ctx, base.Timeout)
		defer cancel()
	}
	resp, err := client.Stream(reqCtx, method, full)
	if err != nil {
		return nil, &PullProviderError{Status: http.StatusBadGateway, Code: "unavailable", Message: "GitHub API request failed: " + redactPullSecret(err.Error(), p.token)}
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, int64(max)+1))
	if readErr != nil {
		return nil, &PullProviderError{Status: http.StatusBadGateway, Code: "unavailable", Message: "read GitHub API response: " + redactPullSecret(readErr.Error(), p.token)}
	}
	if len(data) > max {
		return nil, newPullClientError(http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("GitHub response exceeded %d bytes", max))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := redactPullSecret(githubErrorMessage(data), p.token)
		rateLimited := resp.StatusCode == http.StatusTooManyRequests || resp.Header.Get("X-RateLimit-Remaining") == "0"
		if message == "" {
			message = fmt.Sprintf("GitHub API request failed (HTTP %d)", resp.StatusCode)
		}
		return nil, newPullProviderError(resp.StatusCode, message, rateLimited)
	}
	return data, nil
}

func redactPullSecret(message, token string) string {
	if token = strings.TrimSpace(token); token != "" {
		message = strings.ReplaceAll(message, token, "[redacted]")
	}
	return message
}

func githubErrorMessage(data []byte) string {
	var obj struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &obj) == nil && strings.TrimSpace(obj.Message) != "" {
		return strings.TrimSpace(obj.Message)
	}
	msg := strings.TrimSpace(string(data))
	if len(msg) > 400 {
		msg = msg[:400]
	}
	return msg
}

var pullHTTPStatusRe = regexp.MustCompile(`(?i)HTTP ([0-9]{3})`)

func newPullProviderError(status int, message string, rateLimited bool) *PullProviderError {
	message = strings.TrimSpace(message)
	if message == "" {
		message = fmt.Sprintf("GitHub request failed (HTTP %d)", status)
	}
	low := strings.ToLower(message)
	code := "http_error"
	switch {
	case rateLimited || status == http.StatusTooManyRequests || (status == http.StatusForbidden && (strings.Contains(low, "rate limit") || strings.Contains(low, "abuse"))):
		code = "rate_limit"
	case status == http.StatusUnauthorized || strings.Contains(low, "bad credentials") || strings.Contains(low, "requires authentication"):
		if status == 0 || status == http.StatusForbidden {
			status = http.StatusUnauthorized
		}
		code = "unauthorized"
	case status == http.StatusForbidden:
		code = "forbidden"
	case status == http.StatusNotFound:
		code = "not_found"
	case status == http.StatusUnprocessableEntity:
		code = "validation"
	case status == http.StatusRequestEntityTooLarge:
		code = "too_large"
	case status >= 500:
		code = "unavailable"
	}
	if status == 0 {
		status = http.StatusBadGateway
	}
	return &PullProviderError{Status: status, Code: code, Message: message}
}

func (p *gitHubAPIProvider) ListPullRequests(ctx context.Context, owner, repo string, opts PullListOptions) ([]PullSummary, error) {
	opts = normalizeListOptions(opts, "open")
	q := url.Values{}
	q.Set("state", opts.State)
	q.Set("per_page", strconv.Itoa(opts.PerPage))
	q.Set("page", strconv.Itoa(opts.Page))
	data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/pulls", url.PathEscape(owner), url.PathEscape(repo)), q, pullJSONAccept, maxPullJSONBytes)
	if err != nil {
		return nil, err
	}
	var raw []ghPull
	if err := unmarshalPullJSON(data, &raw); err != nil {
		return nil, err
	}
	out := make([]PullSummary, 0, len(raw))
	for _, pr := range raw {
		out = append(out, mapGHPullSummary(pr, owner, repo))
	}
	return out, nil
}

func (p *gitHubAPIProvider) GetPullRequest(ctx context.Context, owner, repo string, number int) (PullDetail, error) {
	data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(repo), number), nil, pullJSONAccept, maxPullJSONBytes)
	if err != nil {
		return PullDetail{}, err
	}
	var raw ghPull
	if err := unmarshalPullJSON(data, &raw); err != nil {
		return PullDetail{}, err
	}
	return mapGHPullDetail(raw, owner, repo), nil
}

const pullCommitsMaxPages = 10

// collectPullCommits reads up to 10 pages of PR commits (1000 commits).
func collectPullCommits(fetch func(page int) ([]PullCommit, error)) ([]PullCommit, error) {
	out := []PullCommit{}
	for page := 1; page <= pullCommitsMaxPages; page++ {
		batch, err := fetch(page)
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
		if len(batch) < 100 {
			break
		}
	}
	return out, nil
}

func (p *gitHubAPIProvider) ListPullCommits(ctx context.Context, owner, repo string, number int) ([]PullCommit, error) {
	return collectPullCommits(func(page int) ([]PullCommit, error) {
		q := url.Values{}
		q.Set("per_page", "100")
		q.Set("page", strconv.Itoa(page))
		data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/pulls/%d/commits", url.PathEscape(owner), url.PathEscape(repo), number), q, pullJSONAccept, maxPullJSONBytes)
		if err != nil {
			return nil, err
		}
		var raw []ghCommit
		if err := unmarshalPullJSON(data, &raw); err != nil {
			return nil, err
		}
		return mapGHCommits(raw), nil
	})
}

func (p *gitHubAPIProvider) GetPullDiff(ctx context.Context, owner, repo string, number int) (string, error) {
	data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(repo), number), nil, pullDiffAccept, maxPullDiffBytes)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (p *gitHubAPIProvider) ListStacks(ctx context.Context, owner, repo string, opts PullListOptions) ([]PullStack, error) {
	opts = normalizeListOptions(opts, "open")
	q := url.Values{}
	q.Set("per_page", strconv.Itoa(opts.PerPage))
	q.Set("page", strconv.Itoa(opts.Page))
	data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/stacks", url.PathEscape(owner), url.PathEscape(repo)), q, pullJSONAccept, maxPullJSONBytes)
	if err != nil {
		return nil, err
	}
	var raw []ghStack
	if err := unmarshalPullJSON(data, &raw); err != nil {
		return nil, err
	}
	out := make([]PullStack, 0, len(raw))
	for _, st := range raw {
		out = append(out, mapGHStack(st, owner, repo))
	}
	return out, nil
}

func (p *gitHubAPIProvider) GetStack(ctx context.Context, owner, repo string, stackNumber int) (PullStack, error) {
	data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/stacks/%d", url.PathEscape(owner), url.PathEscape(repo), stackNumber), nil, pullJSONAccept, maxPullJSONBytes)
	if err != nil {
		return PullStack{}, err
	}
	var raw ghStack
	if err := unmarshalPullJSON(data, &raw); err != nil {
		return PullStack{}, err
	}
	return mapGHStack(raw, owner, repo), nil
}

// ---------------------------------------------------------------------------
// gh CLI provider (default auth path)
// ---------------------------------------------------------------------------

type ghCLIProvider struct {
	run      func(ctx context.Context, args ...string) (stdout, stderr []byte, err error)
	runStdin func(ctx context.Context, stdin []byte, args ...string) (stdout, stderr []byte, err error)
}

func newGHCLIProvider() *ghCLIProvider { return &ghCLIProvider{} }

func (p *ghCLIProvider) Name() string { return "gh" }

func runGHCommand(ctx context.Context, args ...string) ([]byte, []byte, error) {
	return runGHCommandWithStdin(ctx, nil, args...)
}

// runGHCommandWithStdin pipes stdin (JSON bodies for `gh api --input -`) so
// PR text never appears in the process argument list.
func runGHCommandWithStdin(ctx context.Context, stdin []byte, args ...string) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, pullDefaultHTTPTimeout)
	defer cancel()
	res, err := proc.Run(ctx, "gh", args, proc.Options{Stdin: stdin})
	return res.Stdout, res.Stderr, err
}

func (p *ghCLIProvider) exec(ctx context.Context, stdin []byte, args ...string) ([]byte, []byte, error) {
	if p.runStdin != nil {
		return p.runStdin(ctx, stdin, args...)
	}
	if p.run != nil {
		return p.run(ctx, args...)
	}
	return runGHCommandWithStdin(ctx, stdin, args...)
}

func (p *ghCLIProvider) apiGet(ctx context.Context, apiPath string, query url.Values, accept string, max int) ([]byte, error) {
	return p.apiCall(ctx, http.MethodGet, apiPath, query, accept, max, nil)
}

func (p *ghCLIProvider) apiCall(ctx context.Context, method, apiPath string, query url.Values, accept string, max int, body []byte) ([]byte, error) {
	endpoint := strings.TrimPrefix(apiPath, "/")
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	args := []string{
		"api",
		"--hostname", "github.com",
		"--method", method,
		"-H", "Accept: " + accept,
		"-H", "X-GitHub-Api-Version: " + pullAPIVersion,
	}
	if body != nil {
		args = append(args, "-H", "Content-Type: application/json", "--input", "-")
	}
	args = append(args, endpoint)
	stdout, stderr, err := p.exec(ctx, body, args...)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, &PullProviderError{
				Status:  http.StatusServiceUnavailable,
				Code:    "gh_missing",
				Message: "gh CLI not found; install gh or set LETSREVIEW_GITHUB_SOURCE=api with GH_TOKEN/GITHUB_TOKEN",
			}
		}
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = err.Error()
		}
		return nil, ghErrorFromMessage(msg)
	}
	if len(stdout) > max {
		return nil, newPullClientError(http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("GitHub response exceeded %d bytes", max))
	}
	return stdout, nil
}

func ghErrorFromMessage(message string) *PullProviderError {
	message = strings.TrimSpace(message)
	low := strings.ToLower(message)
	if m := pullHTTPStatusRe.FindStringSubmatch(message); len(m) == 2 {
		status, _ := strconv.Atoi(m[1])
		return newPullProviderError(status, message, false)
	}
	if strings.Contains(low, "not logged into") || strings.Contains(low, "gh auth login") || strings.Contains(low, "authentication") || strings.Contains(low, "bad credentials") {
		return newPullProviderError(http.StatusUnauthorized, message, false)
	}
	if strings.Contains(low, "not found") {
		return newPullProviderError(http.StatusNotFound, message, false)
	}
	if strings.Contains(low, "rate limit") {
		return newPullProviderError(http.StatusForbidden, message, true)
	}
	return &PullProviderError{Status: http.StatusBadGateway, Code: "gh_error", Message: message}
}

func (p *ghCLIProvider) ListPullRequests(ctx context.Context, owner, repo string, opts PullListOptions) ([]PullSummary, error) {
	opts = normalizeListOptions(opts, "open")
	q := url.Values{}
	q.Set("state", opts.State)
	q.Set("per_page", strconv.Itoa(opts.PerPage))
	q.Set("page", strconv.Itoa(opts.Page))
	data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/pulls", url.PathEscape(owner), url.PathEscape(repo)), q, pullJSONAccept, maxPullJSONBytes)
	if err != nil {
		return nil, err
	}
	var raw []ghPull
	if err := unmarshalPullJSON(data, &raw); err != nil {
		return nil, err
	}
	out := make([]PullSummary, 0, len(raw))
	for _, pr := range raw {
		out = append(out, mapGHPullSummary(pr, owner, repo))
	}
	return out, nil
}

func (p *ghCLIProvider) GetPullRequest(ctx context.Context, owner, repo string, number int) (PullDetail, error) {
	data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(repo), number), nil, pullJSONAccept, maxPullJSONBytes)
	if err != nil {
		return PullDetail{}, err
	}
	var raw ghPull
	if err := unmarshalPullJSON(data, &raw); err != nil {
		return PullDetail{}, err
	}
	return mapGHPullDetail(raw, owner, repo), nil
}

func (p *ghCLIProvider) ListPullCommits(ctx context.Context, owner, repo string, number int) ([]PullCommit, error) {
	return collectPullCommits(func(page int) ([]PullCommit, error) {
		q := url.Values{}
		q.Set("per_page", "100")
		q.Set("page", strconv.Itoa(page))
		data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/pulls/%d/commits", url.PathEscape(owner), url.PathEscape(repo), number), q, pullJSONAccept, maxPullJSONBytes)
		if err != nil {
			return nil, err
		}
		var raw []ghCommit
		if err := unmarshalPullJSON(data, &raw); err != nil {
			return nil, err
		}
		return mapGHCommits(raw), nil
	})
}

func (p *ghCLIProvider) GetPullDiff(ctx context.Context, owner, repo string, number int) (string, error) {
	data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(repo), number), nil, pullDiffAccept, maxPullDiffBytes)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (p *ghCLIProvider) ListStacks(ctx context.Context, owner, repo string, opts PullListOptions) ([]PullStack, error) {
	opts = normalizeListOptions(opts, "open")
	q := url.Values{}
	q.Set("per_page", strconv.Itoa(opts.PerPage))
	q.Set("page", strconv.Itoa(opts.Page))
	data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/stacks", url.PathEscape(owner), url.PathEscape(repo)), q, pullJSONAccept, maxPullJSONBytes)
	if err != nil {
		return nil, err
	}
	var raw []ghStack
	if err := unmarshalPullJSON(data, &raw); err != nil {
		return nil, err
	}
	out := make([]PullStack, 0, len(raw))
	for _, st := range raw {
		out = append(out, mapGHStack(st, owner, repo))
	}
	return out, nil
}

func (p *ghCLIProvider) GetStack(ctx context.Context, owner, repo string, stackNumber int) (PullStack, error) {
	data, err := p.apiGet(ctx, fmt.Sprintf("/repos/%s/%s/stacks/%d", url.PathEscape(owner), url.PathEscape(repo), stackNumber), nil, pullJSONAccept, maxPullJSONBytes)
	if err != nil {
		return PullStack{}, err
	}
	var raw ghStack
	if err := unmarshalPullJSON(data, &raw); err != nil {
		return PullStack{}, err
	}
	return mapGHStack(raw, owner, repo), nil
}
