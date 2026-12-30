package githubpr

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
	"strings"
	"time"
)

const githubAPIVersion = "2022-11-28"
const maxAPIResponseBytes = 4 << 20
const maxGHOutputBytes = 8 << 20
const filesPerPage = 100
const maxFilePages = 100

// NormalizeTransport validates the optional request transport, defaulting
// to the gh CLI.
func NormalizeTransport(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", TransportGH:
		return TransportGH, nil
	case TransportAPI:
		return TransportAPI, nil
	default:
		return "", fmt.Errorf("transport must be %q or %q", TransportGH, TransportAPI)
	}
}

// CommandRunner executes an external command and returns stdout/stderr.
type CommandRunner interface {
	Run(ctx context.Context, stdin []byte, args ...string) (stdout []byte, stderr []byte, err error)
}

// ExecRunner runs the real gh binary from PATH.
type ExecRunner struct{}

// Run implements CommandRunner.
func (ExecRunner) Run(ctx context.Context, stdin []byte, args ...string) ([]byte, []byte, error) {
	if _, err := exec.LookPath("gh"); err != nil {
		return nil, nil, ErrGHNotFound
	}
	res, err := proc.Run(ctx, "gh", args, proc.Options{Stdin: stdin})
	out := res.Stdout
	errOut := res.Stderr
	if len(out) > maxGHOutputBytes {
		out = out[:maxGHOutputBytes]
	}
	if len(errOut) > maxGHOutputBytes {
		errOut = errOut[:maxGHOutputBytes]
	}
	return out, errOut, err
}

// NewBackend builds the requested transport. env defaults to os.Getenv.
// Tokens are read only from the process environment and never persisted.
func NewBackend(transport string, env func(string) string, host string) (Backend, error) {
	if env == nil {
		env = os.Getenv
	}
	mode, err := NormalizeTransport(transport)
	if err != nil {
		return nil, err
	}
	if mode == TransportGH {
		secrets := []string{}
		for _, key := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
			if value := strings.TrimSpace(env(key)); value != "" {
				secrets = append(secrets, value)
			}
		}
		return NewGHBackend(ExecRunner{}, host, secrets...), nil
	}
	token := strings.TrimSpace(env("GITHUB_TOKEN"))
	if token == "" {
		token = strings.TrimSpace(env("GH_TOKEN"))
	}
	if token == "" {
		return nil, fmt.Errorf("%w: %w", ErrTransportUnavailable, ErrTokenMissing)
	}
	baseURL := strings.TrimSpace(env("GITHUB_API_URL"))
	if baseURL == "" {
		if host == "" || strings.EqualFold(host, "github.com") {
			baseURL = "https://api.github.com"
		} else {
			baseURL = "https://" + host + "/api/v3"
		}
	}
	return NewRESTBackend(baseURL, token, nil), nil
}

// ---------------------------------------------------------------------------
// gh CLI backend

// GHBackend shells out to `gh api`, using the user's existing gh auth.
type GHBackend struct {
	runner  CommandRunner
	host    string
	secrets []string
}

// NewGHBackend builds a gh CLI backend. host is only passed to gh when it
// is a GitHub Enterprise host. Any provided secret strings are redacted
// from CLI error output.
func NewGHBackend(runner CommandRunner, host string, secrets ...string) *GHBackend {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &GHBackend{runner: runner, host: strings.TrimSpace(host), secrets: secrets}
}

func (b *GHBackend) ghArgs(endpoint string, method string) []string {
	args := []string{"api"}
	if b.host != "" && !strings.EqualFold(b.host, "github.com") {
		args = append(args, "--hostname", b.host)
	}
	if method != "" && !strings.EqualFold(method, http.MethodGet) {
		args = append(args, "--method", method)
	}
	if method != "" && !strings.EqualFold(method, http.MethodGet) {
		args = append(args, "--input", "-")
	}
	args = append(args, endpoint)
	return args
}

func (b *GHBackend) do(ctx context.Context, endpoint, method string, body []byte, out any) error {
	args := b.ghArgs(endpoint, method)
	stdout, stderr, err := b.runner.Run(ctx, body, args...)
	if err != nil {
		if errors.Is(err, ErrGHNotFound) {
			return fmt.Errorf("%w: %w", ErrTransportUnavailable, ErrGHNotFound)
		}
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = strings.TrimSpace(string(stdout))
		}
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("gh api %s failed: %s", endpoint, SanitizeError(msg, b.secrets...))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(stdout, out); err != nil {
		return fmt.Errorf("gh api %s returned invalid JSON: %s", endpoint, SanitizeError(string(stdout), b.secrets...))
	}
	return nil
}

func repoEndpoint(repo Repo) string {
	return "repos/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name)
}

// GetPullRequest implements Backend.
func (b *GHBackend) GetPullRequest(ctx context.Context, repo Repo, number int) (PullRequest, error) {
	if err := validateRepo(repo); err != nil {
		return PullRequest{}, err
	}
	if number <= 0 {
		return PullRequest{}, errors.New("pull request number must be positive")
	}
	var wire pullAPI
	endpoint := fmt.Sprintf("%s/pulls/%d", repoEndpoint(repo), number)
	if err := b.do(ctx, endpoint, http.MethodGet, nil, &wire); err != nil {
		return PullRequest{}, err
	}
	return pullFromAPI(wire, number), nil
}

// ListPullRequestFiles implements Backend.
func (b *GHBackend) ListPullRequestFiles(ctx context.Context, repo Repo, number int) ([]ChangedFile, error) {
	if err := validateRepo(repo); err != nil {
		return nil, err
	}
	if number <= 0 {
		return nil, errors.New("pull request number must be positive")
	}
	var all []ChangedFile
	for page := 1; page <= maxFilePages; page++ {
		endpoint := fmt.Sprintf("%s/pulls/%d/files?per_page=%d&page=%d", repoEndpoint(repo), number, filesPerPage, page)
		var wire []fileAPI
		if err := b.do(ctx, endpoint, http.MethodGet, nil, &wire); err != nil {
			return nil, err
		}
		for _, f := range wire {
			all = append(all, ChangedFile{
				Filename:         f.Filename,
				PreviousFilename: f.PreviousFilename,
				Status:           f.Status,
				Patch:            f.Patch,
			})
		}
		if len(wire) < filesPerPage {
			break
		}
	}
	return all, nil
}

// CreateReviewComment implements Backend.
func (b *GHBackend) CreateReviewComment(ctx context.Context, repo Repo, number int, draft DraftComment) (PostedComment, error) {
	if err := validateRepo(repo); err != nil {
		return PostedComment{}, err
	}
	if number <= 0 {
		return PostedComment{}, errors.New("pull request number must be positive")
	}
	payload, err := json.Marshal(commentPayload(draft))
	if err != nil {
		return PostedComment{}, err
	}
	var wire postedAPI
	endpoint := fmt.Sprintf("%s/pulls/%d/comments", repoEndpoint(repo), number)
	if err := b.do(ctx, endpoint, http.MethodPost, payload, &wire); err != nil {
		return PostedComment{}, err
	}
	return PostedComment{ID: wire.ID, HTMLURL: wire.HTMLURL}, nil
}

// ---------------------------------------------------------------------------
// REST API backend

// RESTBackend calls the GitHub REST API with a token from the environment.
type RESTBackend struct {
	baseURL string
	token   string
	client  *http.Client
}

// NewRESTBackend builds a REST backend. baseURL defaults to
// https://api.github.com; client defaults to a 30s-timeout client.
func NewRESTBackend(baseURL, token string, client *http.Client) *RESTBackend {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.github.com"
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if parsed, err := url.Parse(baseURL); err == nil && parsed.User != nil {
		parsed.User = nil
		baseURL = strings.TrimRight(parsed.String(), "/")
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &RESTBackend{
		baseURL: baseURL,
		token:   strings.TrimSpace(token),
		client:  client,
	}
}

type apiErrorPayload struct {
	Message string `json:"message"`
	Errors  []struct {
		Message  string `json:"message"`
		Code     string `json:"code"`
		Field    string `json:"field"`
		Resource string `json:"resource"`
	} `json:"errors"`
}

func (b *RESTBackend) do(ctx context.Context, method, path string, body any, out any) error {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	full := b.baseURL + path
	if _, err := url.Parse(full); err != nil {
		return err
	}
	base := b.client
	if base == nil {
		base = &http.Client{Timeout: 30 * time.Second}
	}
	client := httpclient.New(httpclient.Options{}).
		Transport(base.Transport).
		CheckRedirect(base.CheckRedirect).
		Timeout(base.Timeout).
		Header("Accept", "application/vnd.github+json").
		Header("X-GitHub-Api-Version", githubAPIVersion).
		Header("User-Agent", "letsreview")
	if body != nil {
		client = client.Body(payload, "application/json")
	}
	if b.token != "" {
		client = client.Header("Authorization", "Bearer "+b.token)
	}
	reqCtx := ctx
	if base.Timeout > 0 {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(ctx, base.Timeout)
		defer cancel()
	}
	resp, err := client.Stream(reqCtx, method, full)
	if err != nil {
		return fmt.Errorf("GitHub API request failed: %s", SanitizeError(err.Error(), b.token))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIResponseBytes))
	if err != nil {
		return fmt.Errorf("read GitHub API response: %s", SanitizeError(err.Error(), b.token))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &githubAPIError{Status: resp.StatusCode, Message: apiErrorMessage(resp.StatusCode, raw, b.token)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("GitHub API returned invalid JSON: %s", SanitizeError(err.Error(), b.token))
	}
	return nil
}

type githubAPIError struct {
	Status  int
	Message string
}

func (e *githubAPIError) Error() string {
	return e.Message
}

func apiErrorMessage(status int, raw []byte, token string) string {
	var payload apiErrorPayload
	if json.Unmarshal(raw, &payload) == nil && strings.TrimSpace(payload.Message) != "" {
		msg := strings.TrimSpace(payload.Message)
		for _, detail := range payload.Errors {
			part := strings.TrimSpace(detail.Message)
			if part == "" {
				part = strings.TrimSpace(detail.Code)
			}
			if part != "" {
				msg += ": " + part
			}
		}
		return SanitizeError(fmt.Sprintf("GitHub API error (%d): %s", status, msg), token)
	}
	fallback := strings.TrimSpace(string(raw))
	if fallback == "" {
		fallback = http.StatusText(status)
	}
	return SanitizeError(fmt.Sprintf("GitHub API error (%d): %s", status, fallback), token)
}

// GetPullRequest implements Backend.
func (b *RESTBackend) GetPullRequest(ctx context.Context, repo Repo, number int) (PullRequest, error) {
	if err := validateRepo(repo); err != nil {
		return PullRequest{}, err
	}
	if number <= 0 {
		return PullRequest{}, errors.New("pull request number must be positive")
	}
	var wire pullAPI
	path := fmt.Sprintf("/%s/pulls/%d", repoEndpoint(repo), number)
	if err := b.do(ctx, http.MethodGet, path, nil, &wire); err != nil {
		return PullRequest{}, err
	}
	return pullFromAPI(wire, number), nil
}

// ListPullRequestFiles implements Backend.
func (b *RESTBackend) ListPullRequestFiles(ctx context.Context, repo Repo, number int) ([]ChangedFile, error) {
	if err := validateRepo(repo); err != nil {
		return nil, err
	}
	if number <= 0 {
		return nil, errors.New("pull request number must be positive")
	}
	var all []ChangedFile
	for page := 1; page <= maxFilePages; page++ {
		var wire []fileAPI
		path := fmt.Sprintf("/%s/pulls/%d/files?per_page=%d&page=%d", repoEndpoint(repo), number, filesPerPage, page)
		if err := b.do(ctx, http.MethodGet, path, nil, &wire); err != nil {
			return nil, err
		}
		for _, f := range wire {
			all = append(all, ChangedFile{
				Filename:         f.Filename,
				PreviousFilename: f.PreviousFilename,
				Status:           f.Status,
				Patch:            f.Patch,
			})
		}
		if len(wire) < filesPerPage {
			break
		}
	}
	return all, nil
}

// CreateReviewComment implements Backend.
func (b *RESTBackend) CreateReviewComment(ctx context.Context, repo Repo, number int, draft DraftComment) (PostedComment, error) {
	if err := validateRepo(repo); err != nil {
		return PostedComment{}, err
	}
	if number <= 0 {
		return PostedComment{}, errors.New("pull request number must be positive")
	}
	var wire postedAPI
	path := fmt.Sprintf("/%s/pulls/%d/comments", repoEndpoint(repo), number)
	if err := b.do(ctx, http.MethodPost, path, commentPayload(draft), &wire); err != nil {
		return PostedComment{}, err
	}
	return PostedComment{ID: wire.ID, HTMLURL: wire.HTMLURL}, nil
}

// ---------------------------------------------------------------------------
// Wire shapes shared by gh and REST API (gh api returns REST JSON).

type pullAPI struct {
	Number   int        `json:"number"`
	HTMLURL  string     `json:"html_url"`
	State    string     `json:"state"`
	Merged   bool       `json:"merged"`
	MergedAt *time.Time `json:"merged_at"`
	Head     struct {
		SHA string `json:"sha"`
		Ref string `json:"ref"`
	} `json:"head"`
	Base struct {
		SHA  string  `json:"sha"`
		Ref  string  `json:"ref"`
		Repo apiRepo `json:"repo"`
	} `json:"base"`
}

type apiRepo struct {
	FullName string `json:"full_name"`
	Name     string `json:"name"`
	Owner    struct {
		Login string `json:"login"`
	} `json:"owner"`
}

type fileAPI struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previous_filename"`
	Status           string `json:"status"`
	Patch            string `json:"patch"`
}

type postedAPI struct {
	ID      int64  `json:"id"`
	HTMLURL string `json:"html_url"`
}

func pullFromAPI(wire pullAPI, requested int) PullRequest {
	number := wire.Number
	if number == 0 {
		number = requested
	}
	baseRepo := repoFromAPIRepo(wire.Base.Repo)
	return PullRequest{
		Number:   number,
		HTMLURL:  wire.HTMLURL,
		State:    strings.ToLower(strings.TrimSpace(wire.State)),
		Merged:   wire.Merged || wire.MergedAt != nil,
		HeadSHA:  strings.TrimSpace(wire.Head.SHA),
		HeadRef:  wire.Head.Ref,
		BaseSHA:  strings.TrimSpace(wire.Base.SHA),
		BaseRef:  wire.Base.Ref,
		BaseRepo: baseRepo,
	}
}

func repoFromAPIRepo(api apiRepo) Repo {
	full := strings.TrimSpace(api.FullName)
	if full != "" {
		parts := strings.Split(full, "/")
		if len(parts) == 2 {
			return Repo{Owner: parts[0], Name: parts[1]}
		}
	}
	if api.Name != "" && api.Owner.Login != "" {
		return Repo{Owner: api.Owner.Login, Name: api.Name}
	}
	return Repo{}
}

func commentPayload(draft DraftComment) map[string]any {
	payload := map[string]any{
		"body":      draft.Body,
		"commit_id": draft.CommitID,
		"path":      draft.Path,
		"line":      draft.Line,
		"side":      draft.Side,
	}
	if draft.StartLine > 0 {
		payload["start_line"] = draft.StartLine
		payload["start_side"] = draft.StartSide
	}
	return payload
}
