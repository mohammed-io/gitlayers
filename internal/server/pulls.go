package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/mohammed-io/gitlayers/internal/legacy"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mohammed-io/gitlayers/internal/gitdiff"
	"github.com/mohammed-io/gitlayers/internal/store"
)

// GitHub pull request browsing and isolated PR review projects. External
// requests happen only when the explicit /api/pulls resolve/open endpoints are
// called; nothing here runs at boot or while polling existing review views.

const pullAPIVersion = "2026-03-10"

const (
	pullStackStatusSupported   = "supported"
	pullStackStatusUnsupported = "unsupported"
	pullStackStatusUnavailable = "unavailable"

	pullMembershipStack        = "github_stack"
	pullMembershipNotInStack   = "not_in_stack"
	pullMembershipUnsupported  = "unsupported"
	pullMembershipUnavailable  = "unavailable"
	pullInferenceReason        = "Inferred from matching base/head branch refs in the same repository; GitHub did not confirm this as a stack."
	pullFixedWorkspaceWarning  = "The PR project is a read-only snapshot of the remote diff; unrelated repository files and full file context are unavailable."
	pullFixedPipelineWarning   = "AI pipeline runs see only changed-file hunk content from the PR diff, not the full repository."
	pullMaxRequestBodyBytes    = 1 << 20
	pullDefaultPerPage         = 100
	pullMaxPerPage             = 100
	pullReadOnlyProjectMessage = "pull request projects are read-only; changes cannot be applied locally"
)

// PullTarget is the parsed form of a supported github.com URL.
type PullTarget struct {
	Kind   string `json:"kind"` // pulls|stacks|pull
	Host   string `json:"host"`
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Number int    `json:"number,omitempty"`
	URL    string `json:"url"`
}

// PullListOptions are repo-level list options passed to providers.
type PullListOptions struct {
	State   string
	Page    int
	PerPage int
}

// PullUser is the author shown on a pull request.
type PullUser struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatarUrl,omitempty"`
	URL       string `json:"url,omitempty"`
}

// PullRef is one side of a pull request (base or head).
type PullRef struct {
	Ref     string `json:"ref"`
	SHA     string `json:"sha,omitempty"`
	Repo    string `json:"repo,omitempty"`
	RepoURL string `json:"repoUrl,omitempty"`
}

// PullLabel is one PR label.
type PullLabel struct {
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

// PullCommit is one commit in a pull request.
type PullCommit struct {
	SHA           string     `json:"sha"`
	Message       string     `json:"message"`
	AuthorName    string     `json:"authorName,omitempty"`
	AuthorEmail   string     `json:"authorEmail,omitempty"`
	AuthorLogin   string     `json:"authorLogin,omitempty"`
	AuthoredAt    *time.Time `json:"authoredAt,omitempty"`
	CommittedAt   *time.Time `json:"committedAt,omitempty"`
	URL           string     `json:"url,omitempty"`
	CommitterName string     `json:"committerName,omitempty"`
}

// StackMembership is a single PR's actual GitHub stack state.
type StackMembership struct {
	Status      string `json:"status"` // github_stack|not_in_stack|unsupported|unavailable
	StackID     int    `json:"stackId,omitempty"`
	StackNumber int    `json:"stackNumber,omitempty"`
	Position    int    `json:"position,omitempty"`
	Size        int    `json:"size,omitempty"`
	BaseRef     string `json:"baseRef,omitempty"`
	BaseSHA     string `json:"baseSha,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// StackSupport reports whether GitHub stack data could be read.
type StackSupport struct {
	Status     string `json:"status"` // supported|unsupported|unavailable
	Reason     string `json:"reason,omitempty"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	APIVersion string `json:"apiVersion,omitempty"`
}

// PullSummary is one row in the accessible pull request list.
type PullSummary struct {
	Number    int              `json:"number"`
	Title     string           `json:"title"`
	State     string           `json:"state"`
	Draft     bool             `json:"draft"`
	Merged    bool             `json:"merged"`
	MergedAt  *time.Time       `json:"mergedAt,omitempty"`
	URL       string           `json:"url"`
	Author    string           `json:"author,omitempty"`
	BaseRef   string           `json:"baseRef"`
	BaseSHA   string           `json:"baseSha,omitempty"`
	HeadRef   string           `json:"headRef"`
	HeadSHA   string           `json:"headSha,omitempty"`
	HeadRepo  string           `json:"headRepo,omitempty"`
	CrossFork bool             `json:"crossFork"`
	CreatedAt *time.Time       `json:"createdAt,omitempty"`
	UpdatedAt *time.Time       `json:"updatedAt,omitempty"`
	Stack     *StackMembership `json:"stack,omitempty"`
	// Row enrichment (POST /api/pulls/resolve lists only). Zero when unknown.
	Additions     int             `json:"additions"`
	Deletions     int             `json:"deletions"`
	Comments      int             `json:"comments"`
	Checks        PullCheckRollup `json:"checks"`
	TasksDone     int             `json:"tasksDone"`
	TasksTotal    int             `json:"tasksTotal"`
	StackPosition int             `json:"stackPosition"`
	StackSize     int             `json:"stackSize"`
}

// PullDetail is the metadata, description and commits for one PR.
type PullDetail struct {
	Number          int              `json:"number"`
	NodeID          string           `json:"nodeId,omitempty"`
	Title           string           `json:"title"`
	Description     string           `json:"description"`
	State           string           `json:"state"`
	Draft           bool             `json:"draft"`
	Merged          bool             `json:"merged"`
	MergedAt        *time.Time       `json:"mergedAt,omitempty"`
	CreatedAt       *time.Time       `json:"createdAt,omitempty"`
	UpdatedAt       *time.Time       `json:"updatedAt,omitempty"`
	ClosedAt        *time.Time       `json:"closedAt,omitempty"`
	URL             string           `json:"url"`
	Author          PullUser         `json:"author"`
	Base            PullRef          `json:"base"`
	Head            PullRef          `json:"head"`
	CrossFork       bool             `json:"crossFork"`
	Additions       int              `json:"additions"`
	Deletions       int              `json:"deletions"`
	ChangedFiles    int              `json:"changedFiles"`
	CommitsCount    int              `json:"commitsCount"`
	Commits         []PullCommit     `json:"commits"`
	Labels          []PullLabel      `json:"labels"`
	MergeCommitSHA  string           `json:"mergeCommitSha,omitempty"`
	StackMembership *StackMembership `json:"stackMembership,omitempty"`
}

// PullStackEntry is one ordered PR in a stack or inferred chain.
type PullStackEntry struct {
	Position int        `json:"position"`
	Number   int        `json:"number"`
	Title    string     `json:"title,omitempty"`
	State    string     `json:"state,omitempty"`
	Draft    bool       `json:"draft,omitempty"`
	MergedAt *time.Time `json:"mergedAt,omitempty"`
	HeadRef  string     `json:"headRef,omitempty"`
	HeadSHA  string     `json:"headSha,omitempty"`
	URL      string     `json:"url,omitempty"`
	Author   string     `json:"author,omitempty"`
}

// PullStack is an actual GitHub pull request stack (bottom to top).
type PullStack struct {
	Kind         string           `json:"kind"`   // always github_stack
	Source       string           `json:"source"` // always github
	ID           int              `json:"id,omitempty"`
	Number       int              `json:"number"`
	URL          string           `json:"url,omitempty"`
	BaseRef      string           `json:"baseRef"`
	Open         bool             `json:"open"`
	CreatedAt    *time.Time       `json:"createdAt,omitempty"`
	PullRequests []PullStackEntry `json:"pullRequests"`
}

// InferredChain is a branch-ref inference, never an actual GitHub stack.
type InferredChain struct {
	Kind         string           `json:"kind"`   // always inferred_chain
	Source       string           `json:"source"` // always inferred
	Confirmed    bool             `json:"confirmed"`
	Reason       string           `json:"reason"`
	BaseRef      string           `json:"baseRef,omitempty"`
	PullRequests []PullStackEntry `json:"pullRequests"`
}

// PullPagination echoes repo listing pagination.
type PullPagination struct {
	Page    int `json:"page"`
	PerPage int `json:"perPage"`
}

// PullResolveResult is the union response for /api/pulls/resolve.
type PullResolveResult struct {
	Kind            string           `json:"kind"`
	Target          PullTarget       `json:"target"`
	Provider        string           `json:"provider"`
	PullRequests    []PullSummary    `json:"pullRequests"`
	Stacks          []PullStack      `json:"stacks"`
	InferredChains  []InferredChain  `json:"inferredChains"`
	StackSupport    StackSupport     `json:"stackSupport"`
	Pull            *PullDetail      `json:"pull,omitempty"`
	Stack           *PullStack       `json:"stack,omitempty"`
	StackMembership *StackMembership `json:"stackMembership,omitempty"`
	InferredChain   *InferredChain   `json:"inferredChain,omitempty"`
	Pagination      *PullPagination  `json:"pagination,omitempty"`
	Counts          PullListCounts   `json:"counts"`
	Notices         []string         `json:"notices,omitempty"`
}

// PullLocalInfo describes the stored snapshot returned by /open.
type PullLocalInfo struct {
	Isolated        bool   `json:"isolated"`
	Synthetic       bool   `json:"synthetic"`
	ReusedCheckout  bool   `json:"reusedCheckout"`
	ReusedSession   bool   `json:"reusedSession"`
	WorkspacePath   string `json:"workspacePath"`
	Branch          string `json:"branch"`
	RemoteDiffBytes int    `json:"remoteDiffBytes"`
	RemoteDiffHash  string `json:"remoteDiffHash"`
}

// PullOpenResult is returned by POST /api/pulls/open.
type PullOpenResult struct {
	Project         Project         `json:"project"`
	Session         Session         `json:"session"`
	Pull            PullDetail      `json:"pull"`
	Stack           *PullStack      `json:"stack,omitempty"`
	StackMembership StackMembership `json:"stackMembership"`
	StackSupport    StackSupport    `json:"stackSupport"`
	Provider        string          `json:"provider"`
	Local           PullLocalInfo   `json:"local"`
	Warnings        []string        `json:"warnings"`
	Notices         []string        `json:"notices,omitempty"`
}

// PullProvider is the mocked/injectable GitHub read surface.
type PullProvider interface {
	Name() string
	ListPullRequests(ctx context.Context, owner, repo string, opts PullListOptions) ([]PullSummary, error)
	GetPullRequest(ctx context.Context, owner, repo string, number int) (PullDetail, error)
	ListPullCommits(ctx context.Context, owner, repo string, number int) ([]PullCommit, error)
	GetPullDiff(ctx context.Context, owner, repo string, number int) (string, error)
	ListStacks(ctx context.Context, owner, repo string, opts PullListOptions) ([]PullStack, error)
	GetStack(ctx context.Context, owner, repo string, stackNumber int) (PullStack, error)
	// Conversation reads (read-only, on demand). Each returns every page up to
	// the conversation page cap.
	ListIssueComments(ctx context.Context, owner, repo string, number int) ([]PullComment, error)
	ListReviews(ctx context.Context, owner, repo string, number int) ([]PullReview, error)
	ListReviewComments(ctx context.Context, owner, repo string, number int) ([]PullReviewComment, error)
	// UpdatePullDescription replaces the PR body on GitHub and returns the body
	// GitHub stored. It is the only write call on the provider surface.
	UpdatePullDescription(ctx context.Context, owner, repo string, number int, body string) (string, error)
}

// PullProviderError is a typed provider/client error that handlers map to HTTP.
type PullProviderError struct {
	Status  int
	Code    string
	Message string
}

func (e *PullProviderError) Error() string { return e.Message }

func newPullClientError(status int, code, message string) *PullProviderError {
	return &PullProviderError{Status: status, Code: code, Message: message}
}

func writePullError(err error) *web.Response {
	var pe *PullProviderError
	if errors.As(err, &pe) {
		status := pe.Status
		if status == 0 {
			status = http.StatusBadGateway
		}
		if pe.Code == "rate_limit" && status == http.StatusForbidden {
			status = http.StatusTooManyRequests
		}
		if pe.Code == "gh_missing" {
			status = http.StatusServiceUnavailable
		}
		if pe.Code == "unavailable" && status >= 500 && status != http.StatusServiceUnavailable {
			status = http.StatusBadGateway
		}
		code := pe.Code
		if code == "" {
			code = "error"
		}
		return jsonResponse(status, map[string]string{"error": pe.Message, "code": code})
	}
	return jsonResponse(http.StatusInternalServerError, map[string]string{"error": err.Error(), "code": "internal_error"})
}

type pullState struct {
	mu            sync.Mutex
	provider      PullProvider
	workspaceRoot string
	routesOnce    sync.Once
}

var pullStates sync.Map // map[*Server]*pullState

func pullStateFor(s *Server) *pullState {
	if v, ok := pullStates.Load(s); ok {
		return v.(*pullState)
	}
	actual, _ := pullStates.LoadOrStore(s, &pullState{})
	return actual.(*pullState)
}

// WithPullProvider injects a mocked or custom GitHub provider (tests).
func WithPullProvider(p PullProvider) Option {
	return func(s *Server) {
		st := pullStateFor(s)
		st.mu.Lock()
		st.provider = p
		st.mu.Unlock()
	}
}

// WithPullWorkspaceRoot overrides the isolated PR workspace directory (tests).
func WithPullWorkspaceRoot(root string) Option {
	return func(s *Server) {
		st := pullStateFor(s)
		st.mu.Lock()
		st.workspaceRoot = root
		st.mu.Unlock()
	}
}

// registerPullRoutes wires the pull request endpoints. Idempotent per server.
func (s *Server) registerPullRoutes() {
	st := pullStateFor(s)
	st.routesOnce.Do(func() {
		s.mux.HandleFunc("POST /api/pulls/resolve", s.handlePullResolve)
		s.mux.HandleFunc("POST /api/pulls/open", s.handlePullOpen)
		s.mux.HandleFunc("GET /api/pulls/project/{projectID}", s.handlePullProject)
		s.mux.HandleFunc("PATCH /api/pulls/description", s.handlePullDescription)
		s.mux.HandleFunc("POST /api/pulls/conversation", s.handlePullConversation)
		s.mux.HandleFunc("GET /api/pulls/project/{projectID}/conversation", s.handlePullProjectConversation)
		s.mux.HandleFunc("POST /api/pulls/detail", s.handlePullDetail)
		s.mux.HandleFunc("POST /api/pulls/options", s.handlePullOptions)
		s.mux.HandleFunc("POST /api/pulls/action", s.handlePullAction)
		registerLargePullRoutes(s)
	})
}

var (
	pullOwnerRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	pullRepoRe  = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

func validPullName(re *regexp.Regexp, name string) bool {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return false
	}
	return re.MatchString(name)
}

func validPullOwner(name string) bool {
	return validPullName(pullOwnerRe, name) && !strings.HasPrefix(name, ".")
}

func validPullRepo(name string) bool {
	return validPullName(pullRepoRe, name) && !strings.HasSuffix(name, ".git")
}

// parsePullTarget accepts github.com/{owner}/{repo}/pulls, /stacks, or /pull/N.
func parsePullTarget(raw string) (PullTarget, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "url is required")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "invalid pull request URL")
	}
	if u.User != nil || u.Port() != "" {
		return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "credentials and ports are not allowed in pull request URLs")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "only github.com URLs are supported")
	}
	if strings.ToLower(u.Hostname()) != "github.com" {
		return PullTarget{}, newPullClientError(http.StatusBadRequest, "unsupported_host", "only github.com URLs are supported")
	}
	trimmed := strings.Trim(u.Path, "/")
	if trimmed == "" {
		return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "expected github.com/{owner}/{repo}/pulls, /stacks, or /pull/{number}")
	}
	segments := strings.Split(trimmed, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "invalid path segment in pull request URL")
		}
	}
	if len(segments) < 3 {
		return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "expected github.com/{owner}/{repo}/pulls, /stacks, or /pull/{number}")
	}
	owner, repo, section := segments[0], segments[1], segments[2]
	if !validPullOwner(owner) {
		return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "invalid GitHub owner in URL")
	}
	if !validPullRepo(repo) {
		return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "invalid GitHub repository in URL")
	}
	base := fmt.Sprintf("https://github.com/%s/%s", owner, repo)
	switch {
	case section == "pulls" && len(segments) == 3:
		return PullTarget{Kind: "pulls", Host: "github.com", Owner: owner, Repo: repo, URL: base + "/pulls"}, nil
	case section == "stacks" && len(segments) == 3:
		return PullTarget{Kind: "stacks", Host: "github.com", Owner: owner, Repo: repo, URL: base + "/stacks"}, nil
	case section == "pull" && len(segments) >= 4:
		number, err := strconv.Atoi(segments[3])
		if err != nil || number <= 0 {
			return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "pull request number must be a positive integer")
		}
		return PullTarget{Kind: "pull", Host: "github.com", Owner: owner, Repo: repo, Number: number, URL: fmt.Sprintf("%s/pull/%d", base, number)}, nil
	default:
		return PullTarget{}, newPullClientError(http.StatusBadRequest, "invalid_url", "expected github.com/{owner}/{repo}/pulls, /stacks, or /pull/{number}")
	}
}

type pullResolveRequest struct {
	URL     string `json:"url"`
	State   string `json:"state"`
	Scope   string `json:"scope"`
	Page    int    `json:"page"`
	PerPage int    `json:"perPage"`
}

type pullOpenRequest struct {
	URL string `json:"url"`
}

type pullStateRule struct{}

func (pullStateRule) Implicit() bool { return true }

func (pullStateRule) Validate(_ context.Context, f validation.Field) error {
	state, _ := f.Value.(string)
	state = strings.ToLower(strings.TrimSpace(state))
	if state == "" {
		state = "open"
	}
	if state != "open" && state != "closed" && state != "all" {
		return f.Fail("state must be open, closed, or all")
	}
	return nil
}

type pullScopeRule struct {
	targetKind string
}

func (pullScopeRule) Implicit() bool { return true }

func (r pullScopeRule) Validate(_ context.Context, f validation.Field) error {
	scope, _ := f.Value.(string)
	if _, err := pullScopeQualifier(scope); err != nil {
		return f.Fail(err.Error())
	}
	if r.targetKind == "stacks" && strings.TrimSpace(scope) != "" {
		return f.Fail("scope applies to pull request lists only")
	}
	return nil
}

func validatePullResolveRequest(ctx context.Context, req *pullResolveRequest, targetKind string) error {
	failure, err := validateBoundFields(ctx, req, rule.Field(&req.State, pullStateRule{}))
	if err != nil {
		return err
	}
	if failure != nil {
		return newPullClientError(http.StatusBadRequest, "invalid_state", failure.Messages[0])
	}
	failure, err = validateBoundFields(ctx, req,
		rule.Field(&req.Page, nonNegativeIntRule{message: "page must be >= 1 and perPage must be between 1 and 100"}),
		rule.Field(&req.PerPage, intRangeRule{
			min:     0,
			max:     pullMaxPerPage,
			message: "page must be >= 1 and perPage must be between 1 and 100",
		}),
	)
	if err != nil {
		return err
	}
	if failure != nil {
		return newPullClientError(http.StatusBadRequest, "invalid_pagination", failure.Messages[0])
	}
	failure, err = validateBoundFields(ctx, req, rule.Field(&req.Scope, pullScopeRule{targetKind: targetKind}))
	if err != nil {
		return err
	}
	if failure != nil {
		return newPullClientError(http.StatusBadRequest, "invalid_scope", failure.Messages[0])
	}
	return nil
}

func decodePullJSON(r *web.Request, dst any) error {
	if err := bindJSON(r, pullMaxRequestBodyBytes, dst); err != nil {
		return newPullClientError(http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
	}
	return nil
}

func (s *Server) pullProvider() (PullProvider, error) {
	st := pullStateFor(s)
	st.mu.Lock()
	injected := st.provider
	st.mu.Unlock()
	if injected != nil {
		return injected, nil
	}
	source := strings.ToLower(strings.TrimSpace(os.Getenv("GITLAYERS_GITHUB_SOURCE")))
	switch source {
	case "api", "env", "token":
		return newGitHubAPIProviderFromEnv(), nil
	case "", "gh":
		if source == "" {
			if _, err := findGHBinary(); err != nil && pullTokenFromEnv() != "" {
				return newGitHubAPIProviderFromEnv(), nil
			}
		}
		return newGHCLIProvider(), nil
	default:
		return nil, newPullClientError(http.StatusInternalServerError, "config_error", "invalid GITLAYERS_GITHUB_SOURCE: use gh or api")
	}
}

func normalizeListOptions(opts PullListOptions, defaultState string) PullListOptions {
	if opts.Page < 1 {
		opts.Page = 1
	}
	if opts.PerPage < 1 {
		opts.PerPage = pullDefaultPerPage
	}
	if opts.PerPage > pullMaxPerPage {
		opts.PerPage = pullMaxPerPage
	}
	opts.State = strings.ToLower(strings.TrimSpace(opts.State))
	if opts.State == "" {
		opts.State = defaultState
	}
	return opts
}

func (s *Server) handlePullResolve(r *web.Request) *web.Response {
	var req pullResolveRequest
	if err := decodePullJSON(r, &req); err != nil {
		return writePullError(err)
	}
	target, err := parsePullTarget(req.URL)
	if err != nil {
		return writePullError(err)
	}
	provider, err := s.pullProvider()
	if err != nil {
		return writePullError(err)
	}
	switch target.Kind {
	case "pulls", "stacks":
		if err := validatePullResolveRequest(r.Context(), &req, target.Kind); err != nil {
			return writePullError(err)
		}
		state := strings.ToLower(strings.TrimSpace(req.State))
		if state == "" {
			state = "open"
		}
		opts := normalizeListOptions(PullListOptions{State: state, Page: req.Page, PerPage: req.PerPage}, "open")
		result, err := resolvePullRepo(r.Context(), provider, target, opts, req.Scope)
		if err != nil {
			return writePullError(err)
		}
		return jsonResponse(http.StatusOK, result)
	case "pull":
		result, err := resolvePullDetail(r.Context(), provider, target)
		if err != nil {
			return writePullError(err)
		}
		return jsonResponse(http.StatusOK, result)
	default:
		return writePullError(newPullClientError(http.StatusBadRequest, "invalid_url", "unsupported pull request URL"))
	}
}

func newPullResolveResult(target PullTarget, providerName string) PullResolveResult {
	return PullResolveResult{
		Kind:           target.Kind,
		Target:         target,
		Provider:       providerName,
		PullRequests:   []PullSummary{},
		Stacks:         []PullStack{},
		InferredChains: []InferredChain{},
	}
}

func resolvePullRepo(ctx context.Context, provider PullProvider, target PullTarget, opts PullListOptions, scope string) (PullResolveResult, error) {
	result := newPullResolveResult(target, provider.Name())
	listing, err := listPullSummaries(ctx, provider, target, opts, scope)
	if err != nil {
		return result, err
	}
	pulls := listing.Pulls
	result.Counts = listing.Counts
	result.Notices = append(result.Notices, listing.Notices...)
	result.Pagination = &PullPagination{Page: opts.Page, PerPage: opts.PerPage}

	stackOpts := normalizeListOptions(PullListOptions{Page: opts.Page, PerPage: opts.PerPage}, "open")
	stacks, stackErr := provider.ListStacks(ctx, target.Owner, target.Repo, stackOpts)
	result.StackSupport = stackSupportFromError(stackErr)
	official := map[int]bool{}
	if stackErr != nil {
		result.Stacks = []PullStack{}
		result.Notices = append(result.Notices, "GitHub stack data unavailable: "+result.StackSupport.Reason)
	} else {
		if stacks == nil {
			stacks = []PullStack{}
		}
		stacks = enrichPullStacks(stacks, pulls)
		result.Stacks = stacks
		for _, st := range stacks {
			for _, entry := range st.PullRequests {
				official[entry.Number] = true
			}
		}
	}
	for _, pr := range pulls {
		if pr.Stack != nil && pr.Stack.Status == pullMembershipStack {
			official[pr.Number] = true
		}
	}
	pulls = applyStackPositions(pulls, result.Stacks)
	result.PullRequests = pulls
	result.InferredChains = inferPullChains(pulls, official)
	return result, nil
}

func resolvePullDetail(ctx context.Context, provider PullProvider, target PullTarget) (PullResolveResult, error) {
	result := newPullResolveResult(target, provider.Name())
	detail, err := provider.GetPullRequest(ctx, target.Owner, target.Repo, target.Number)
	if err != nil {
		return result, err
	}
	if detail.URL == "" {
		detail.URL = target.URL
	}
	commits, err := provider.ListPullCommits(ctx, target.Owner, target.Repo, target.Number)
	if err != nil {
		return result, err
	}
	if commits == nil {
		commits = []PullCommit{}
	}
	detail.Commits = commits
	if detail.CommitsCount == 0 {
		detail.CommitsCount = len(commits)
	}
	if detail.StackMembership == nil {
		detail.StackMembership = &StackMembership{
			Status: pullMembershipUnsupported,
			Reason: "GitHub response did not include stack metadata",
		}
	}
	membership := *detail.StackMembership
	support := StackSupport{Status: pullStackStatusSupported, APIVersion: pullAPIVersion}

	var stack *PullStack
	switch membership.Status {
	case pullMembershipStack:
		if membership.StackNumber > 0 {
			got, err := provider.GetStack(ctx, target.Owner, target.Repo, membership.StackNumber)
			if err != nil {
				support = stackSupportFromError(err)
				result.Notices = append(result.Notices, fmt.Sprintf("GitHub stack #%d details unavailable: %s", membership.StackNumber, pullErrorMessage(err)))
			} else {
				if got.PullRequests == nil {
					got.PullRequests = []PullStackEntry{}
				}
				stack = &got
			}
		}
	case pullMembershipUnsupported:
		support = StackSupport{Status: pullStackStatusUnsupported, Reason: membership.Reason, APIVersion: pullAPIVersion}
	case pullMembershipUnavailable:
		support = StackSupport{Status: pullStackStatusUnavailable, Reason: membership.Reason, APIVersion: pullAPIVersion}
	}
	if detail.CrossFork && membership.Status != pullMembershipStack {
		result.Notices = append(result.Notices, "Cross-fork pull requests cannot belong to GitHub stacks.")
	}

	var inferred *InferredChain
	if membership.Status != pullMembershipStack {
		list, listErr := provider.ListPullRequests(ctx, target.Owner, target.Repo, PullListOptions{State: "open", Page: 1, PerPage: pullDefaultPerPage})
		if listErr != nil {
			result.Notices = append(result.Notices, "Inferred chain unavailable: "+pullErrorMessage(listErr))
		} else {
			found := false
			official := map[int]bool{}
			for _, pr := range list {
				if pr.Number == detail.Number {
					found = true
				}
				if pr.Stack != nil && pr.Stack.Status == pullMembershipStack {
					official[pr.Number] = true
				}
			}
			if !found {
				list = append(list, pullSummaryFromDetail(detail, membership))
			}
			chains := inferPullChains(list, official)
			for i := range chains {
				if stackChainHasNumber(chains[i], detail.Number) {
					chain := chains[i]
					inferred = &chain
					break
				}
			}
		}
	}

	result.Pull = &detail
	result.Stack = stack
	result.StackMembership = &membership
	result.StackSupport = support
	result.InferredChain = inferred
	return result, nil
}

func pullSummaryFromDetail(detail PullDetail, membership StackMembership) PullSummary {
	m := membership
	return PullSummary{
		Number:    detail.Number,
		Title:     detail.Title,
		State:     detail.State,
		Draft:     detail.Draft,
		Merged:    detail.Merged,
		MergedAt:  detail.MergedAt,
		URL:       detail.URL,
		Author:    detail.Author.Login,
		BaseRef:   detail.Base.Ref,
		BaseSHA:   detail.Base.SHA,
		HeadRef:   detail.Head.Ref,
		HeadSHA:   detail.Head.SHA,
		HeadRepo:  detail.Head.Repo,
		CrossFork: detail.CrossFork,
		CreatedAt: detail.CreatedAt,
		UpdatedAt: detail.UpdatedAt,
		Stack:     &m,
	}
}

func stackChainHasNumber(chain InferredChain, number int) bool {
	for _, e := range chain.PullRequests {
		if e.Number == number {
			return true
		}
	}
	return false
}

// enrichPullStacks fills minimal stack rows (GitHub's list endpoint omits
// titles/URLs) from the repo's listed PRs when available.
func enrichPullStacks(stacks []PullStack, pulls []PullSummary) []PullStack {
	byNumber := make(map[int]PullSummary, len(pulls))
	for _, pr := range pulls {
		byNumber[pr.Number] = pr
	}
	out := make([]PullStack, len(stacks))
	for i, st := range stacks {
		entries := make([]PullStackEntry, len(st.PullRequests))
		for j, e := range st.PullRequests {
			if pr, ok := byNumber[e.Number]; ok {
				if e.Title == "" {
					e.Title = pr.Title
				}
				if e.State == "" {
					e.State = pr.State
				}
				if e.URL == "" {
					e.URL = pr.URL
				}
				if e.Author == "" {
					e.Author = pr.Author
				}
				if e.HeadRef == "" {
					e.HeadRef = pr.HeadRef
				}
				if e.HeadSHA == "" {
					e.HeadSHA = pr.HeadSHA
				}
				if e.MergedAt == nil {
					e.MergedAt = pr.MergedAt
				}
			}
			entries[j] = e
		}
		st.PullRequests = entries
		out[i] = st
	}
	return out
}

// inferPullChains links same-repo PRs whose base ref equals another PR's head
// ref. It only emits linear, unambiguous components and excludes confirmed
// GitHub stack members. Results are labelled inferred/unconfirmed.
func inferPullChains(pulls []PullSummary, official map[int]bool) []InferredChain {
	candidates := make([]PullSummary, 0, len(pulls))
	byNumber := map[int]PullSummary{}
	headRefs := map[string][]int{}
	for _, pr := range pulls {
		if pr.Number == 0 || pr.CrossFork || official[pr.Number] {
			continue
		}
		if pr.HeadRef == "" {
			continue
		}
		candidates = append(candidates, pr)
		byNumber[pr.Number] = pr
		headRefs[pr.HeadRef] = append(headRefs[pr.HeadRef], pr.Number)
	}

	prev := map[int]int{}
	next := map[int]int{}
	for _, child := range candidates {
		if child.BaseRef == "" {
			continue
		}
		var parents []int
		for _, n := range headRefs[child.BaseRef] {
			if n != child.Number {
				parents = append(parents, n)
			}
		}
		if len(parents) != 1 {
			continue // none or ambiguous
		}
		parent := byNumber[parents[0]]
		if parent.Number == child.Number {
			continue
		}
		childrenOfParent := 0
		for _, other := range candidates {
			if other.BaseRef == "" {
				continue
			}
			if other.BaseRef == parent.HeadRef && other.Number != parent.Number {
				childrenOfParent++
			}
		}
		if childrenOfParent != 1 {
			continue // branching relation — not a linear chain
		}
		if _, exists := next[parent.Number]; exists {
			continue
		}
		if _, exists := prev[child.Number]; exists {
			continue
		}
		prev[child.Number] = parent.Number
		next[parent.Number] = child.Number
	}

	starts := make([]int, 0, len(candidates))
	for _, pr := range candidates {
		if _, hasPrev := prev[pr.Number]; hasPrev {
			continue
		}
		if _, hasNext := next[pr.Number]; hasNext {
			starts = append(starts, pr.Number)
		}
	}
	sort.Ints(starts)
	chains := []InferredChain{}
	used := map[int]bool{}
	for _, start := range starts {
		if used[start] {
			continue
		}
		var numbers []int
		seen := map[int]bool{}
		cur := start
		for {
			if seen[cur] {
				numbers = nil // cyclic: do not claim a chain
				break
			}
			seen[cur] = true
			numbers = append(numbers, cur)
			n, ok := next[cur]
			if !ok {
				break
			}
			cur = n
		}
		if len(numbers) < 2 {
			continue
		}
		for _, n := range numbers {
			used[n] = true
		}
		entries := make([]PullStackEntry, 0, len(numbers))
		for i, n := range numbers {
			pr := byNumber[n]
			entries = append(entries, PullStackEntry{
				Position: i + 1,
				Number:   pr.Number,
				Title:    pr.Title,
				State:    pr.State,
				Draft:    pr.Draft,
				MergedAt: pr.MergedAt,
				HeadRef:  pr.HeadRef,
				HeadSHA:  pr.HeadSHA,
				URL:      pr.URL,
				Author:   pr.Author,
			})
		}
		bottom := byNumber[numbers[0]]
		chains = append(chains, InferredChain{
			Kind:         "inferred_chain",
			Source:       "inferred",
			Confirmed:    false,
			Reason:       pullInferenceReason,
			BaseRef:      bottom.BaseRef,
			PullRequests: entries,
		})
	}
	return chains
}

func stackSupportFromError(err error) StackSupport {
	if err == nil {
		return StackSupport{Status: pullStackStatusSupported, APIVersion: pullAPIVersion}
	}
	var pe *PullProviderError
	if errors.As(err, &pe) {
		reason := pe.Message
		if reason == "" {
			reason = "GitHub stacks API is unavailable"
		}
		switch pe.Status {
		case http.StatusNotFound, http.StatusUnprocessableEntity:
			return StackSupport{Status: pullStackStatusUnsupported, Reason: reason, HTTPStatus: pe.Status, APIVersion: pullAPIVersion}
		case http.StatusForbidden:
			low := strings.ToLower(reason)
			if strings.Contains(low, "stack") && (strings.Contains(low, "not enabled") || strings.Contains(low, "not available") || strings.Contains(low, "disabled") || strings.Contains(low, "unsupported")) {
				return StackSupport{Status: pullStackStatusUnsupported, Reason: reason, HTTPStatus: pe.Status, APIVersion: pullAPIVersion}
			}
		}
		return StackSupport{Status: pullStackStatusUnavailable, Reason: reason, HTTPStatus: pe.Status, APIVersion: pullAPIVersion}
	}
	return StackSupport{Status: pullStackStatusUnavailable, Reason: err.Error(), APIVersion: pullAPIVersion}
}

func pullErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (s *Server) handlePullOpen(r *web.Request) *web.Response {
	var req pullOpenRequest
	if err := decodePullJSON(r, &req); err != nil {
		return writePullError(err)
	}
	target, err := parsePullTarget(req.URL)
	if err != nil {
		return writePullError(err)
	}
	if target.Kind != "pull" {
		return writePullError(newPullClientError(http.StatusBadRequest, "invalid_url", "open requires a pull request URL (github.com/{owner}/{repo}/pull/{number})"))
	}
	provider, err := s.pullProvider()
	if err != nil {
		return writePullError(err)
	}
	ctx := r.Context()
	detail, err := provider.GetPullRequest(ctx, target.Owner, target.Repo, target.Number)
	if err != nil {
		return writePullError(err)
	}
	if detail.URL == "" {
		detail.URL = target.URL
	}
	commits, err := provider.ListPullCommits(ctx, target.Owner, target.Repo, target.Number)
	if err != nil {
		return writePullError(err)
	}
	if commits == nil {
		commits = []PullCommit{}
	}
	detail.Commits = commits
	if detail.CommitsCount == 0 {
		detail.CommitsCount = len(commits)
	}
	if detail.StackMembership == nil {
		detail.StackMembership = &StackMembership{Status: pullMembershipUnsupported, Reason: "GitHub response did not include stack metadata"}
	}
	membership := *detail.StackMembership
	var stack *PullStack
	support := StackSupport{Status: pullStackStatusSupported, APIVersion: pullAPIVersion}
	notices := []string{}
	if membership.Status == pullMembershipStack && membership.StackNumber > 0 {
		got, err := provider.GetStack(ctx, target.Owner, target.Repo, membership.StackNumber)
		if err != nil {
			support = stackSupportFromError(err)
			notices = append(notices, fmt.Sprintf("GitHub stack #%d details unavailable: %s", membership.StackNumber, pullErrorMessage(err)))
		} else {
			if got.PullRequests == nil {
				got.PullRequests = []PullStackEntry{}
			}
			stack = &got
		}
	} else if membership.Status == pullMembershipUnsupported {
		support = StackSupport{Status: pullStackStatusUnsupported, Reason: membership.Reason, APIVersion: pullAPIVersion}
	} else if membership.Status == pullMembershipUnavailable {
		support = StackSupport{Status: pullStackStatusUnavailable, Reason: membership.Reason, APIVersion: pullAPIVersion}
	}
	rawDiff, jobID, err := s.readPullOpenDiff(ctx, largePullOpen{
		Provider:   provider,
		Target:     target,
		Detail:     detail,
		Membership: membership,
		Stack:      stack,
		Support:    support,
	})
	if err != nil {
		return writePullError(err)
	}
	if jobID != "" {
		return jsonResponse(http.StatusAccepted, map[string]string{"jobId": jobID})
	}
	if strings.TrimSpace(rawDiff) == "" {
		return writePullError(newPullClientError(http.StatusUnprocessableEntity, "empty_diff", "pull request has no reviewable diff"))
	}
	if len(rawDiff) > maxPullDiffBytes {
		return writePullError(newPullClientError(http.StatusRequestEntityTooLarge, "diff_too_large", "pull request diff is too large"))
	}
	remoteHash := sha256String(rawDiff)
	root, err := s.pullWorkspaceRoot()
	if err != nil {
		return writePullError(newPullClientError(http.StatusInternalServerError, "workspace_error", err.Error()))
	}
	fetchedAt := time.Now().UTC()
	workspace, branch, reusedCheckout, err := ensurePullWorkspace(pullWorkspaceRequest{
		Root:            root,
		Target:          target,
		Provider:        provider.Name(),
		Pull:            detail,
		Stack:           stack,
		StackMembership: membership,
		StackSupport:    support,
		RemoteDiff:      rawDiff,
		FetchedAt:       fetchedAt,
	})
	if err != nil {
		return writePullError(err)
	}
	row, err := s.registerProjectRow(ctx, workspace, store.ProjectPinned)
	if err != nil {
		return writePullError(newPullClientError(http.StatusInternalServerError, "project_error", "register pull project: "+err.Error()))
	}
	project := storeProject(row)
	// The stored snapshot is the review input; it is never regenerated from git.
	raw := rawDiff
	session, reusedSession, err := s.ensurePullSession(ctx, project.ID, workspace, detail, raw, provider.Name())
	if err != nil {
		return writePullError(err)
	}
	// The snapshot is in place: generation may start now, in the background.
	s.autoGenerateInBackground(project.ID, true)
	warnings := mergePullWarnings()
	result := PullOpenResult{
		Project:         project,
		Session:         session,
		Pull:            detail,
		Stack:           stack,
		StackMembership: membership,
		StackSupport:    support,
		Provider:        provider.Name(),
		Local: PullLocalInfo{
			Isolated:        true,
			Synthetic:       false,
			ReusedCheckout:  reusedCheckout,
			ReusedSession:   reusedSession,
			WorkspacePath:   workspace,
			Branch:          branch,
			RemoteDiffBytes: len(rawDiff),
			RemoteDiffHash:  remoteHash,
		},
		Warnings: warnings,
		Notices:  notices,
	}
	return jsonResponse(http.StatusOK, result)
}

func sha256String(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func mergePullWarnings() []string {
	return []string{pullFixedWorkspaceWarning, pullFixedPipelineWarning}
}

var pullSessionLocks sync.Map // map[string]*sync.Mutex

func lockPullSession(projectID string) func() {
	v, _ := pullSessionLocks.LoadOrStore(projectID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (s *Server) ensurePullSession(ctx context.Context, projectID, workspace string, detail PullDetail, raw, providerName string) (Session, bool, error) {
	unlock := lockPullSession(projectID)
	defer unlock()
	existing, err := s.store.db.ListSessions(projectID)
	if err == nil && len(existing) > 0 {
		latest := existing[0]
		if latest.Diff == raw && latest.Meta["pullUrl"] == detail.URL && latest.Meta["pullNumber"] == strconv.Itoa(detail.Number) {
			if session, ok := s.session(projectID, latest.ID); ok {
				return session, true, nil
			}
			return wireSession(latest, workspace), true, nil
		}
	}
	files := gitdiff.ParseUnified(raw)
	branch := s.upsertBranchRow(ctx, projectID, workspace)
	if branch.ID == 0 {
		return Session{}, false, newPullClientError(http.StatusInternalServerError, "session_error", "register pull branch failed")
	}
	hunks := sessionReviewHunks(raw)
	hunkIDs := make([]string, 0, len(hunks))
	for _, h := range hunks {
		hunkIDs = append(hunkIDs, h.id)
	}
	title := strings.TrimSpace(detail.Title)
	if title == "" {
		title = fmt.Sprintf("Pull request #%d", detail.Number)
	} else {
		title = fmt.Sprintf("PR #%d: %s", detail.Number, title)
	}
	meta := map[string]string{
		"repo":         filepath.Base(workspace),
		"projectID":    projectID,
		"pullUrl":      detail.URL,
		"pullOwner":    "",
		"pullRepo":     "",
		"pullNumber":   strconv.Itoa(detail.Number),
		"pullHeadSha":  detail.Head.SHA,
		"pullBaseRef":  detail.Base.Ref,
		"pullHeadRef":  detail.Head.Ref,
		"pullProvider": providerName,
		"pullMode":     "snapshot",
	}
	if parsed, ok := parsePullTarget(detail.URL); ok == nil {
		meta["pullOwner"] = parsed.Owner
		meta["pullRepo"] = parsed.Repo
	}
	row, err := s.store.db.CreateSessionWithHunks(store.Session{
		ID:        newID(),
		ProjectID: projectID,
		BranchID:  branch.ID,
		Title:     title,
		Mode:      string(gitdiff.ModeWorking),
		BaseRef:   detail.Base.Ref,
		HeadRef:   "",
		Diff:      raw,
		Summary:   gitdiff.Summary(files),
		Stats:     stats(files),
		Meta:      meta,
		CreatedAt: time.Now().UTC(),
	}, hunkIDs)
	if err != nil {
		return Session{}, false, newPullClientError(http.StatusInternalServerError, "session_error", "create pull session: "+err.Error())
	}
	if session, ok := s.session(projectID, row.ID); ok {
		return session, false, nil
	}
	return wireSession(row, workspace), false, nil
}

func (s *Server) handlePullProject(r *web.Request) *web.Response {
	projectID := r.PathValue("projectID")
	manifest, ok := s.pullProjectManifest(projectID)
	if !ok {
		return writePullError(newPullClientError(http.StatusNotFound, "not_pull_project", "project is not a pull request project"))
	}
	return jsonResponse(http.StatusOK, struct {
		ProjectID string `json:"projectId"`
		pullProjectManifest
	}{
		ProjectID:           projectID,
		pullProjectManifest: manifest,
	})
}

// isPullProject reports whether projectID is backed by our isolated PR
// checkout marker. Optional hook for read-only guards in existing handlers.
func (s *Server) isPullProject(projectID string) bool {
	_, ok := s.pullProjectManifest(projectID)
	return ok
}

func (s *Server) pullProjectManifest(projectID string) (pullProjectManifest, bool) {
	project, ok := s.project(projectID)
	if !ok {
		return pullProjectManifest{}, false
	}
	return readPullProjectManifest(project.RepoPath)
}

// pullWorkspaceRoot resolves the isolated workspace base directory.
func (s *Server) pullWorkspaceRoot() (string, error) {
	st := pullStateFor(s)
	st.mu.Lock()
	root := st.workspaceRoot
	st.mu.Unlock()
	if root != "" {
		return filepath.Abs(root)
	}
	if env := strings.TrimSpace(os.Getenv("GITLAYERS_PULLS_DIR")); env != "" {
		return filepath.Abs(env)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve user cache directory for pull workspace: %w", err)
	}
	return filepath.Join(legacy.Dir(cache), "pulls"), nil
}
