package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// PR list enrichment. A list page is enriched with one batched GraphQL query
// (aliased per PR number), one repo-counts query and, for a scoped list, one
// search request. Enrichment failures never fail the list: the affected
// fields stay empty and a notice says so.

// PullListCounts are the open and closed pull requests in the list's scope.
type PullListCounts struct {
	Open   int `json:"open"`
	Closed int `json:"closed"`
}

// PullCheckRollup summarizes the head commit's checks for one list row.
type PullCheckRollup struct {
	Passed  int         `json:"passed"`
	Failed  int         `json:"failed"`
	Pending int         `json:"pending"`
	Total   int         `json:"total"`
	Items   []PullCheck `json:"items"`
}

// PullListFacts are the per-row facts GraphQL adds to a list entry.
type PullListFacts struct {
	BaseRef    string
	BaseSHA    string
	HeadRef    string
	HeadSHA    string
	HeadRepo   string
	CrossFork  bool
	Additions  int
	Deletions  int
	Comments   int
	Checks     PullCheckRollup
	TasksDone  int
	TasksTotal int
}

// PullSearchItem is one hit from the scoped pull request search.
type PullSearchItem struct {
	Number    int
	Title     string
	State     string
	Draft     bool
	URL       string
	Author    string
	MergedAt  *time.Time
	CreatedAt *time.Time
	UpdatedAt *time.Time
}

// PullSearchResult is one search page with the total match count.
type PullSearchResult struct {
	Total int
	Items []PullSearchItem
}

// PullListProvider is the optional list surface. Providers without it list
// without enrichment and cannot serve scoped lists.
type PullListProvider interface {
	ListPullFacts(ctx context.Context, owner, repo string, numbers []int) (map[int]PullListFacts, error)
	ListRepoPullCounts(ctx context.Context, owner, repo string) (PullListCounts, error)
	SearchPulls(ctx context.Context, query string, page, perPage int) (PullSearchResult, error)
}

// pullListing is one list page ready for the response.
type pullListing struct {
	Pulls   []PullSummary
	Counts  PullListCounts
	Notices []string
}

// ---------------------------------------------------------------------------
// Scope and search
// ---------------------------------------------------------------------------

var pullScopeQualifiers = map[string]string{
	"authored":         "author:@me",
	"assigned":         "assignee:@me",
	"involves":         "involves:@me",
	"review-requested": "review-requested:@me",
}

// pullScopeQualifier maps a list scope to its search qualifier. An empty
// scope means the whole repository list.
func pullScopeQualifier(scope string) (string, error) {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		return "", nil
	}
	qualifier, ok := pullScopeQualifiers[scope]
	if !ok {
		return "", newPullClientError(http.StatusBadRequest, "invalid_scope", "scope must be one of: authored, assigned, involves, review-requested")
	}
	return qualifier, nil
}

// pullSearchQuery builds a search for one repository's pull requests. Owner
// and repo come from a validated pull request URL, so the text is safe.
func pullSearchQuery(owner, repo, state, qualifier string) string {
	parts := []string{"repo:" + owner + "/" + repo, "is:pr"}
	if state == "open" || state == "closed" {
		parts = append(parts, "is:"+state)
	}
	if qualifier != "" {
		parts = append(parts, qualifier)
	}
	return strings.Join(parts, " ")
}

var pullTaskItemRe = regexp.MustCompile(`(?m)^\s*[-*+]\s+\[([ xX])\]`)

// taskCounts counts Markdown task-list items in a PR body and how many are
// checked.
func taskCounts(body string) (done, total int) {
	for _, m := range pullTaskItemRe.FindAllStringSubmatch(body, -1) {
		total++
		if m[1] != " " {
			done++
		}
	}
	return done, total
}

func rollupChecks(items []PullCheck) PullCheckRollup {
	rollup := PullCheckRollup{Items: items, Total: len(items)}
	for _, item := range items {
		switch item.State {
		case "success":
			rollup.Passed++
		case "failure":
			rollup.Failed++
		case "pending":
			rollup.Pending++
		}
	}
	if rollup.Items == nil {
		rollup.Items = []PullCheck{}
	}
	return rollup
}

// ---------------------------------------------------------------------------
// GraphQL reads
// ---------------------------------------------------------------------------

const pullListFragment = `fragment listFields on PullRequest {
  baseRefName baseRefOid headRefName headRefOid
  headRepository { nameWithOwner }
  isCrossRepository additions deletions totalCommentsCount bodyText
  commits(last: 1) {
    nodes {
      commit {
        statusCheckRollup {
          contexts(first: 100) {
            nodes {
              __typename
              ... on CheckRun { name status conclusion title detailsUrl }
              ... on StatusContext { context state description targetUrl }
            }
          }
        }
      }
    }
  }
}`

const pullCountsQuery = `query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    open: pullRequests(states: [OPEN]) { totalCount }
    closed: pullRequests(states: [CLOSED, MERGED]) { totalCount }
  }
}`

type gqlListPR struct {
	BaseRefName    string `json:"baseRefName"`
	BaseRefOid     string `json:"baseRefOid"`
	HeadRefName    string `json:"headRefName"`
	HeadRefOid     string `json:"headRefOid"`
	HeadRepository *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"headRepository"`
	IsCrossRepository  bool                         `json:"isCrossRepository"`
	Additions          int                          `json:"additions"`
	Deletions          int                          `json:"deletions"`
	TotalCommentsCount int                          `json:"totalCommentsCount"`
	BodyText           string                       `json:"bodyText"`
	Commits            gqlConnection[gqlHeadCommit] `json:"commits"`
}

// pullListFactsQuery aliases one pullRequest per number (p<number>). The
// numbers are integers GitHub returned, never request text.
func pullListFactsQuery(numbers []int) string {
	var b strings.Builder
	b.WriteString("query($owner: String!, $name: String!) {\n  repository(owner: $owner, name: $name) {\n")
	for _, n := range numbers {
		fmt.Fprintf(&b, "    p%d: pullRequest(number: %d) { ...listFields }\n", n, n)
	}
	b.WriteString("  }\n}\n")
	b.WriteString(pullListFragment)
	return b.String()
}

func listFactsFromNode(n gqlListPR) PullListFacts {
	repoName := ""
	if n.HeadRepository != nil {
		repoName = n.HeadRepository.NameWithOwner
	}
	done, total := taskCounts(n.BodyText)
	return PullListFacts{
		BaseRef:    n.BaseRefName,
		BaseSHA:    n.BaseRefOid,
		HeadRef:    n.HeadRefName,
		HeadSHA:    n.HeadRefOid,
		HeadRepo:   repoName,
		CrossFork:  n.IsCrossRepository,
		Additions:  n.Additions,
		Deletions:  n.Deletions,
		Comments:   n.TotalCommentsCount,
		Checks:     rollupChecks(mapHeadChecks(n.Commits.Nodes)),
		TasksDone:  done,
		TasksTotal: total,
	}
}

func readPullListFacts(ctx context.Context, c pullAPIClient, owner, repo string, numbers []int) (map[int]PullListFacts, error) {
	out := map[int]PullListFacts{}
	if len(numbers) == 0 {
		return out, nil
	}
	var data struct {
		Repository map[string]*gqlListPR `json:"repository"`
	}
	vars := map[string]any{"owner": owner, "name": repo}
	if err := pullGraphQL(ctx, c, pullListFactsQuery(numbers), vars, false, &data); err != nil {
		return nil, err
	}
	for alias, node := range data.Repository {
		number, err := strconv.Atoi(strings.TrimPrefix(alias, "p"))
		if err != nil || node == nil {
			continue
		}
		out[number] = listFactsFromNode(*node)
	}
	return out, nil
}

func readRepoPullCounts(ctx context.Context, c pullAPIClient, owner, repo string) (PullListCounts, error) {
	var data struct {
		Repository *struct {
			Open   gqlTotal `json:"open"`
			Closed gqlTotal `json:"closed"`
		} `json:"repository"`
	}
	vars := map[string]any{"owner": owner, "name": repo}
	if err := pullGraphQL(ctx, c, pullCountsQuery, vars, false, &data); err != nil {
		return PullListCounts{}, err
	}
	if data.Repository == nil {
		return PullListCounts{}, newPullClientError(http.StatusNotFound, "not_found", "repository not found")
	}
	return PullListCounts{Open: data.Repository.Open.TotalCount, Closed: data.Repository.Closed.TotalCount}, nil
}

// ---------------------------------------------------------------------------
// REST search
// ---------------------------------------------------------------------------

type ghSearchItem struct {
	Number    int        `json:"number"`
	Title     string     `json:"title"`
	State     string     `json:"state"`
	Draft     bool       `json:"draft"`
	HTMLURL   string     `json:"html_url"`
	User      *ghUser    `json:"user"`
	CreatedAt *time.Time `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
	PullReq   *struct {
		MergedAt *time.Time `json:"merged_at"`
	} `json:"pull_request"`
}

type ghSearchResponse struct {
	TotalCount int            `json:"total_count"`
	Items      []ghSearchItem `json:"items"`
}

func searchPulls(ctx context.Context, c pullAPIClient, query string, page, perPage int) (PullSearchResult, error) {
	q := url.Values{}
	q.Set("q", query)
	q.Set("sort", "created")
	q.Set("order", "desc")
	q.Set("page", strconv.Itoa(page))
	q.Set("per_page", strconv.Itoa(perPage))
	data, err := c.apiGet(ctx, "/search/issues", q, pullJSONAccept, maxPullJSONBytes)
	if err != nil {
		return PullSearchResult{}, err
	}
	var raw ghSearchResponse
	if err := unmarshalPullJSON(data, &raw); err != nil {
		return PullSearchResult{}, err
	}
	out := PullSearchResult{Total: raw.TotalCount, Items: make([]PullSearchItem, 0, len(raw.Items))}
	for _, it := range raw.Items {
		item := PullSearchItem{
			Number:    it.Number,
			Title:     it.Title,
			State:     it.State,
			Draft:     it.Draft,
			URL:       it.HTMLURL,
			CreatedAt: it.CreatedAt,
			UpdatedAt: it.UpdatedAt,
		}
		if it.User != nil {
			item.Author = it.User.Login
		}
		if it.PullReq != nil {
			item.MergedAt = it.PullReq.MergedAt
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (p *gitHubAPIProvider) ListPullFacts(ctx context.Context, owner, repo string, numbers []int) (map[int]PullListFacts, error) {
	return readPullListFacts(ctx, p, owner, repo, numbers)
}

func (p *gitHubAPIProvider) ListRepoPullCounts(ctx context.Context, owner, repo string) (PullListCounts, error) {
	return readRepoPullCounts(ctx, p, owner, repo)
}

func (p *gitHubAPIProvider) SearchPulls(ctx context.Context, query string, page, perPage int) (PullSearchResult, error) {
	return searchPulls(ctx, p, query, page, perPage)
}

func (p *ghCLIProvider) ListPullFacts(ctx context.Context, owner, repo string, numbers []int) (map[int]PullListFacts, error) {
	return readPullListFacts(ctx, p, owner, repo, numbers)
}

func (p *ghCLIProvider) ListRepoPullCounts(ctx context.Context, owner, repo string) (PullListCounts, error) {
	return readRepoPullCounts(ctx, p, owner, repo)
}

func (p *ghCLIProvider) SearchPulls(ctx context.Context, query string, page, perPage int) (PullSearchResult, error) {
	return searchPulls(ctx, p, query, page, perPage)
}

// ---------------------------------------------------------------------------
// Listing
// ---------------------------------------------------------------------------

// listPullSummaries reads one page of the PR list for the scope and enriches it.
func listPullSummaries(ctx context.Context, provider PullProvider, target PullTarget, opts PullListOptions, scope string) (pullListing, error) {
	qualifier, err := pullScopeQualifier(scope)
	if err != nil {
		return pullListing{}, err
	}
	lister, hasLister := provider.(PullListProvider)
	if qualifier == "" {
		return listRepoPulls(ctx, provider, lister, hasLister, target, opts)
	}
	if !hasLister {
		return pullListing{}, newPullClientError(http.StatusNotImplemented, "unsupported", "scoped pull request lists are not available from provider "+provider.Name())
	}
	return listScopedPulls(ctx, lister, target, opts, qualifier)
}

func listRepoPulls(ctx context.Context, provider PullProvider, lister PullListProvider, hasLister bool, target PullTarget, opts PullListOptions) (pullListing, error) {
	pulls, err := provider.ListPullRequests(ctx, target.Owner, target.Repo, opts)
	if err != nil {
		return pullListing{}, err
	}
	if pulls == nil {
		pulls = []PullSummary{}
	}
	if !hasLister {
		return pullListing{Pulls: applyPullFacts(pulls, nil)}, nil
	}
	facts, factsErr := lister.ListPullFacts(ctx, target.Owner, target.Repo, pullNumbers(pulls))
	counts, countsErr := lister.ListRepoPullCounts(ctx, target.Owner, target.Repo)
	return pullListing{
		Pulls:   applyPullFacts(pulls, facts),
		Counts:  counts,
		Notices: listEnrichmentNotices(factsErr, countsErr),
	}, nil
}

func listScopedPulls(ctx context.Context, lister PullListProvider, target PullTarget, opts PullListOptions, qualifier string) (pullListing, error) {
	page, err := lister.SearchPulls(ctx, pullSearchQuery(target.Owner, target.Repo, opts.State, qualifier), opts.Page, opts.PerPage)
	if err != nil {
		return pullListing{}, err
	}
	pulls := make([]PullSummary, 0, len(page.Items))
	for _, it := range page.Items {
		pulls = append(pulls, pullSummaryFromSearch(it))
	}
	facts, factsErr := lister.ListPullFacts(ctx, target.Owner, target.Repo, pullNumbers(pulls))
	open, openErr := lister.SearchPulls(ctx, pullSearchQuery(target.Owner, target.Repo, "open", qualifier), 1, 1)
	closed, closedErr := lister.SearchPulls(ctx, pullSearchQuery(target.Owner, target.Repo, "closed", qualifier), 1, 1)
	counts := PullListCounts{Open: open.Total, Closed: closed.Total}
	countsErr := firstError(openErr, closedErr)
	return pullListing{
		Pulls:   applyPullFacts(pulls, facts),
		Counts:  counts,
		Notices: listEnrichmentNotices(factsErr, countsErr),
	}, nil
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func pullSummaryFromSearch(it PullSearchItem) PullSummary {
	return PullSummary{
		Number:    it.Number,
		Title:     it.Title,
		State:     it.State,
		Draft:     it.Draft,
		Merged:    it.MergedAt != nil,
		MergedAt:  it.MergedAt,
		URL:       it.URL,
		Author:    it.Author,
		CreatedAt: it.CreatedAt,
		UpdatedAt: it.UpdatedAt,
	}
}

func pullNumbers(pulls []PullSummary) []int {
	out := make([]int, 0, len(pulls))
	for _, p := range pulls {
		out = append(out, p.Number)
	}
	return out
}

// applyPullFacts adds GraphQL facts to each row. Rows without facts keep
// empty counts and an empty checks list rather than null.
func applyPullFacts(pulls []PullSummary, facts map[int]PullListFacts) []PullSummary {
	out := make([]PullSummary, 0, len(pulls))
	for _, p := range pulls {
		f := facts[p.Number]
		p.BaseRef = firstNonEmpty(f.BaseRef, p.BaseRef)
		p.BaseSHA = firstNonEmpty(f.BaseSHA, p.BaseSHA)
		p.HeadRef = firstNonEmpty(f.HeadRef, p.HeadRef)
		p.HeadSHA = firstNonEmpty(f.HeadSHA, p.HeadSHA)
		p.HeadRepo = firstNonEmpty(f.HeadRepo, p.HeadRepo)
		p.CrossFork = p.CrossFork || f.CrossFork
		p.Additions = f.Additions
		p.Deletions = f.Deletions
		p.Comments = f.Comments
		p.Checks = f.Checks
		if p.Checks.Items == nil {
			p.Checks.Items = []PullCheck{}
		}
		p.TasksDone = f.TasksDone
		p.TasksTotal = f.TasksTotal
		out = append(out, p)
	}
	return out
}

// applyStackPositions sets stackPosition and stackSize from GitHub stacks.
// Rows outside every stack keep 0 and 0.
func applyStackPositions(pulls []PullSummary, stacks []PullStack) []PullSummary {
	type slot struct{ position, size int }
	slots := map[int]slot{}
	for _, st := range stacks {
		for _, entry := range st.PullRequests {
			slots[entry.Number] = slot{position: entry.Position, size: len(st.PullRequests)}
		}
	}
	out := make([]PullSummary, 0, len(pulls))
	for _, p := range pulls {
		if s, ok := slots[p.Number]; ok {
			p.StackPosition = s.position
			p.StackSize = s.size
		}
		out = append(out, p)
	}
	return out
}

func listEnrichmentNotices(factsErr, countsErr error) []string {
	var notices []string
	if factsErr != nil {
		notices = append(notices, "Check results, line counts, comments and task progress are unavailable for this list: "+pullErrorMessage(factsErr))
	}
	if countsErr != nil {
		notices = append(notices, "Open and closed counts are unavailable: "+pullErrorMessage(countsErr))
	}
	return notices
}
