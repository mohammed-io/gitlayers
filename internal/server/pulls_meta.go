package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
)

// PR detail metadata: reviewers, checks, linked issues and the other facts the
// PR preview shows beyond PullDetail. Read on demand (POST /api/pulls/detail)
// and again after each write action. Facts that need token scopes GitHub
// withholds (projects) come back empty rather than as errors.

// PullMetaUser is a GitHub account as the PR UI shows it.
type PullMetaUser struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatarUrl"`
}

// PullReviewer is one requested or reviewing account. State is the reviewer's
// current standing: requested, approved, changes_requested or commented.
type PullReviewer struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatarUrl"`
	State     string `json:"state"`
}

// PullMilestone is a repository milestone.
type PullMilestone struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// PullProjectRef is a Projects board that holds this PR.
type PullProjectRef struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// PullLinkedIssue is an issue this PR closes when merged.
type PullLinkedIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
}

// PullDeployment is the latest known state of one environment for the head commit.
type PullDeployment struct {
	Environment string `json:"environment"`
	State       string `json:"state"`
	URL         string `json:"url"`
}

// PullCheck is one CI check or commit status on the head commit. State is
// success, failure, pending or neutral.
type PullCheck struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"`
	URL    string `json:"url"`
}

// PullMeta is the metadata response for POST /api/pulls/detail.
type PullMeta struct {
	Title             string            `json:"title"`
	HeadSHA           string            `json:"headSha"`
	BaseRef           string            `json:"baseRef"`
	HeadRef           string            `json:"headRef"`
	State             string            `json:"state"`
	IsDraft           bool              `json:"isDraft"`
	Locked            bool              `json:"locked"`
	Mergeable         string            `json:"mergeable"`
	MergeState        string            `json:"mergeState"`
	ReviewDecision    string            `json:"reviewDecision"`
	RequiredApprovals int               `json:"requiredApprovals"`
	HeadBranchExists  bool              `json:"headBranchExists"`
	MergedBy          *PullMetaUser     `json:"mergedBy"`
	MergedAt          string            `json:"mergedAt"`
	MergeCommitSHA    string            `json:"mergeCommitSha"`
	MergeCommitURL    string            `json:"mergeCommitUrl"`
	Author            PullMetaUser      `json:"author"`
	Reviewers         []PullReviewer    `json:"reviewers"`
	Assignees         []PullMetaUser    `json:"assignees"`
	Labels            []PullLabel       `json:"labels"`
	Milestone         *PullMilestone    `json:"milestone"`
	Projects          []PullProjectRef  `json:"projects"`
	LinkedIssues      []PullLinkedIssue `json:"linkedIssues"`
	Deployments       []PullDeployment  `json:"deployments"`
	Participants      []PullMetaUser    `json:"participants"`
	Checks            []PullCheck       `json:"checks"`
	Commits           int               `json:"commits"`
	ForcePushes       int               `json:"forcePushes"`
	Comments          int               `json:"comments"`
	Approvals         int               `json:"approvals"`
	ViewerLogin       string            `json:"viewerLogin"`
	CanWrite          bool              `json:"canWrite"`
	MergeMethods      []string          `json:"mergeMethods"`

	// Not part of the response. nodeID is needed for GraphQL mutations;
	// crossRepo means the head branch lives in a fork.
	nodeID    string
	crossRepo bool
}

// PullOptions lists what a PR can be assigned, labelled or milestoned with.
type PullOptions struct {
	Users      []PullMetaUser  `json:"users"`
	Labels     []PullLabel     `json:"labels"`
	Milestones []PullMilestone `json:"milestones"`
}

// PullMetaProvider is the metadata read and write surface. Only the REST and
// gh providers implement it; the handlers type-assert and 501 otherwise.
type PullMetaProvider interface {
	GetPullMeta(ctx context.Context, owner, repo string, number int) (PullMeta, error)
	ListPullOptions(ctx context.Context, owner, repo string) (PullOptions, error)
	ApplyPullAction(ctx context.Context, owner, repo string, number int, act PullAction) (PullActionResult, error)
}

// pullAPIClient is the transport both providers share: REST GETs for reads
// and generic calls for writes and GraphQL.
type pullAPIClient interface {
	pullAPIGetter
	apiCall(ctx context.Context, method, apiPath string, query url.Values, accept string, max int, body []byte) ([]byte, error)
}

// ---------------------------------------------------------------------------
// GitHub wire shapes for metadata
// ---------------------------------------------------------------------------

type ghMilestone struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

type ghPullMeta struct {
	NodeID             string       `json:"node_id"`
	Title              string       `json:"title"`
	State              string       `json:"state"`
	Draft              bool         `json:"draft"`
	Merged             bool         `json:"merged"`
	Locked             bool         `json:"locked"`
	Comments           int          `json:"comments"`
	Commits            int          `json:"commits"`
	Head               ghRef        `json:"head"`
	Base               ghRef        `json:"base"`
	User               *ghUser      `json:"user"`
	Labels             []ghLabel    `json:"labels"`
	Assignees          []ghUser     `json:"assignees"`
	Milestone          *ghMilestone `json:"milestone"`
	RequestedReviewers []ghUser     `json:"requested_reviewers"`
}

type gqlConnection[T any] struct {
	Nodes []T `json:"nodes"`
}

type gqlTotal struct {
	TotalCount int `json:"totalCount"`
}

type gqlActor struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatarUrl"`
}

type gqlIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
}

type gqlProject struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

type gqlProjectItem struct {
	Project *gqlProject `json:"project"`
}

type gqlDeploymentStatus struct {
	State          string `json:"state"`
	EnvironmentURL string `json:"environmentUrl"`
	LogURL         string `json:"logUrl"`
}

type gqlDeployment struct {
	Environment  string               `json:"environment"`
	LatestStatus *gqlDeploymentStatus `json:"latestStatus"`
}

// gqlCheckNode is either a CheckRun or a legacy StatusContext; __typename says which.
type gqlCheckNode struct {
	Typename    string `json:"__typename"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Conclusion  string `json:"conclusion"`
	Title       string `json:"title"`
	DetailsURL  string `json:"detailsUrl"`
	Context     string `json:"context"`
	State       string `json:"state"`
	Description string `json:"description"`
	TargetURL   string `json:"targetUrl"`
}

// gqlHeadCommit is the PR's head commit: its deployments and check rollup.
type gqlHeadCommit struct {
	Commit struct {
		Deployments       gqlConnection[gqlDeployment] `json:"deployments"`
		StatusCheckRollup *struct {
			Contexts gqlConnection[gqlCheckNode] `json:"contexts"`
		} `json:"statusCheckRollup"`
	} `json:"commit"`
}

type gqlBranchRef struct {
	Name string `json:"name"`
}

type gqlPullRequest struct {
	Mergeable        string    `json:"mergeable"`
	MergeStateStatus string    `json:"mergeStateStatus"`
	ReviewDecision   string    `json:"reviewDecision"`
	MergedAt         string    `json:"mergedAt"`
	MergedBy         *gqlActor `json:"mergedBy"`
	MergeCommit      *struct {
		OID string `json:"oid"`
		URL string `json:"url"`
	} `json:"mergeCommit"`
	HeadRef *gqlBranchRef `json:"headRef"`
	BaseRef *struct {
		BranchProtectionRule *struct {
			RequiredApprovingReviewCount *int `json:"requiredApprovingReviewCount"`
		} `json:"branchProtectionRule"`
	} `json:"baseRef"`
	IsCrossRepository bool                         `json:"isCrossRepository"`
	Participants      gqlConnection[gqlActor]      `json:"participants"`
	ForcePushes       gqlTotal                     `json:"timelineItems"`
	LinkedIssues      gqlConnection[gqlIssue]      `json:"closingIssuesReferences"`
	HeadCommits       gqlConnection[gqlHeadCommit] `json:"commits"`
}

type gqlRepository struct {
	ViewerPermission   string          `json:"viewerPermission"`
	MergeCommitAllowed bool            `json:"mergeCommitAllowed"`
	SquashMergeAllowed bool            `json:"squashMergeAllowed"`
	RebaseMergeAllowed bool            `json:"rebaseMergeAllowed"`
	PullRequest        *gqlPullRequest `json:"pullRequest"`
}

type pullMetaGraphQLData struct {
	Viewer struct {
		Login string `json:"login"`
	} `json:"viewer"`
	Repository *gqlRepository `json:"repository"`
}

// pullMetaQuery reads everything in one call. It deliberately avoids fields
// that need extra token scopes (project titles); those live in
// pullProjectsQuery. Deployments hang off the head commit: PullRequest has no
// deployments connection.
const pullMetaQuery = `query($owner: String!, $name: String!, $number: Int!) {
  viewer { login }
  repository(owner: $owner, name: $name) {
    viewerPermission
    mergeCommitAllowed
    squashMergeAllowed
    rebaseMergeAllowed
    pullRequest(number: $number) {
      mergeable
      mergeStateStatus
      reviewDecision
      mergedAt
      mergedBy { login avatarUrl }
      mergeCommit { oid url }
      headRef { name }
      baseRef { branchProtectionRule { requiredApprovingReviewCount } }
      isCrossRepository
      participants(first: 100) { nodes { login avatarUrl } }
      timelineItems(first: 100, itemTypes: [HEAD_REF_FORCE_PUSHED_EVENT]) { totalCount }
      closingIssuesReferences(first: 50) { nodes { number title url } }
      commits(last: 1) {
        nodes {
          commit {
            deployments(last: 20) { nodes { environment latestStatus { state environmentUrl logUrl } } }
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
    }
  }
}`

type pullProjectsGraphQLData struct {
	Repository *struct {
		PullRequest *struct {
			ProjectItems gqlConnection[gqlProjectItem] `json:"projectItems"`
		} `json:"pullRequest"`
	} `json:"repository"`
}

// pullProjectsQuery needs the read:project scope. Failure leaves projects empty.
const pullProjectsQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      projectItems(first: 50) { nodes { project { title url } } }
    }
  }
}`

// ---------------------------------------------------------------------------
// GraphQL transport
// ---------------------------------------------------------------------------

type pullGraphQLEnvelope struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// pullGraphQL posts one GraphQL document through the shared transport.
// Reads tolerate per-field errors (a field the token cannot see is null).
// Mutations are strict: GraphQL reports their failures with HTTP 200.
func pullGraphQL(ctx context.Context, c pullAPIClient, query string, vars map[string]any, strict bool, dst any) error {
	payload, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return newPullClientError(http.StatusInternalServerError, "encode_error", "encode GraphQL request: "+err.Error())
	}
	data, err := c.apiCall(ctx, http.MethodPost, "/graphql", nil, pullJSONAccept, maxPullJSONBytes, payload)
	if err != nil {
		return err
	}
	var env pullGraphQLEnvelope
	if err := unmarshalPullJSON(data, &env); err != nil {
		return err
	}
	if len(env.Errors) > 0 && (strict || len(env.Data) == 0 || string(env.Data) == "null") {
		status := http.StatusBadGateway
		if strict {
			status = http.StatusUnprocessableEntity
		}
		return newPullClientError(status, "graphql_error", briefGitHubMessage(env.Errors[0].Message))
	}
	if dst == nil || len(env.Data) == 0 {
		return nil
	}
	return unmarshalPullJSON(env.Data, dst)
}

// ---------------------------------------------------------------------------
// Read model
// ---------------------------------------------------------------------------

// readPullMeta gathers PR metadata from REST (pull, reviews), one GraphQL
// query (checks, state, merge facts, linked issues) and a tolerant projects
// query.
func readPullMeta(ctx context.Context, c pullAPIClient, owner, repo string, number int) (PullMeta, error) {
	pullPath := fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(repo), number)
	data, err := c.apiGet(ctx, pullPath, nil, pullJSONAccept, maxPullJSONBytes)
	if err != nil {
		return PullMeta{}, err
	}
	var raw ghPullMeta
	if err := unmarshalPullJSON(data, &raw); err != nil {
		return PullMeta{}, err
	}
	_, reviewsPath, _ := pullConversationPaths(owner, repo, number)
	reviews, err := fetchPullPages(ctx, c, reviewsPath, mapGHReview)
	if err != nil {
		return PullMeta{}, err
	}
	var gql pullMetaGraphQLData
	vars := map[string]any{"owner": owner, "name": repo, "number": number}
	if err := pullGraphQL(ctx, c, pullMetaQuery, vars, false, &gql); err != nil {
		return PullMeta{}, err
	}
	if gql.Repository == nil || gql.Repository.PullRequest == nil {
		return PullMeta{}, newPullClientError(http.StatusNotFound, "not_found", "pull request not found")
	}
	meta := buildPullMeta(raw, reviews, gql)
	meta.Projects = readPullProjects(ctx, c, vars)
	return meta, nil
}

// readPullProjects returns the Projects boards for the PR. Any failure, most
// often a token without read:project, yields an empty list.
func readPullProjects(ctx context.Context, c pullAPIClient, vars map[string]any) []PullProjectRef {
	var data pullProjectsGraphQLData
	if err := pullGraphQL(ctx, c, pullProjectsQuery, vars, false, &data); err != nil {
		return []PullProjectRef{}
	}
	if data.Repository == nil || data.Repository.PullRequest == nil {
		return []PullProjectRef{}
	}
	return mapProjects(data.Repository.PullRequest.ProjectItems.Nodes)
}

func buildPullMeta(raw ghPullMeta, reviews []PullReview, gql pullMetaGraphQLData) PullMeta {
	repo := gql.Repository
	pr := repo.PullRequest
	reviewers := pullReviewers(raw.RequestedReviewers, reviews)
	meta := PullMeta{
		Title:             raw.Title,
		HeadSHA:           raw.Head.SHA,
		BaseRef:           raw.Base.Ref,
		HeadRef:           raw.Head.Ref,
		State:             pullStateName(raw),
		IsDraft:           raw.Draft,
		Locked:            raw.Locked,
		Mergeable:         mergeableName(pr.Mergeable),
		MergeState:        mergeStateName(pr.MergeStateStatus),
		ReviewDecision:    reviewDecisionName(pr.ReviewDecision),
		RequiredApprovals: requiredApprovals(pr),
		HeadBranchExists:  pr.HeadRef != nil,
		MergedBy:          mergedByUser(pr.MergedBy),
		MergedAt:          pr.MergedAt,
		MergeCommitSHA:    mergeCommitField(pr.MergeCommit, func(m *gqlMergeCommit) string { return m.OID }),
		MergeCommitURL:    mergeCommitField(pr.MergeCommit, func(m *gqlMergeCommit) string { return m.URL }),
		Author:            metaUser(raw.User),
		Reviewers:         reviewers,
		Assignees:         mapMetaUsers(raw.Assignees),
		Labels:            mapPullLabels(raw.Labels),
		Milestone:         mapMilestone(raw.Milestone),
		Projects:          []PullProjectRef{},
		LinkedIssues:      mapLinkedIssues(pr.LinkedIssues.Nodes),
		Deployments:       mapDeployments(headDeployments(pr.HeadCommits.Nodes)),
		Participants:      mapActors(pr.Participants.Nodes),
		Checks:            mapHeadChecks(pr.HeadCommits.Nodes),
		Commits:           raw.Commits,
		ForcePushes:       pr.ForcePushes.TotalCount,
		Comments:          raw.Comments,
		Approvals:         countReviewersIn(reviewers, "approved"),
		ViewerLogin:       gql.Viewer.Login,
		CanWrite:          canWriteRepo(repo.ViewerPermission),
		MergeMethods:      mergeMethodNames(repo),
		nodeID:            raw.NodeID,
		crossRepo:         pr.IsCrossRepository,
	}
	return meta
}

type gqlMergeCommit = struct {
	OID string `json:"oid"`
	URL string `json:"url"`
}

func mergeCommitField(m *gqlMergeCommit, pick func(*gqlMergeCommit) string) string {
	if m == nil {
		return ""
	}
	return pick(m)
}

func mergedByUser(actor *gqlActor) *PullMetaUser {
	if actor == nil {
		return nil
	}
	return &PullMetaUser{Login: actor.Login, AvatarURL: actor.AvatarURL}
}

func requiredApprovals(pr *gqlPullRequest) int {
	if pr.BaseRef == nil || pr.BaseRef.BranchProtectionRule == nil {
		return 0
	}
	count := pr.BaseRef.BranchProtectionRule.RequiredApprovingReviewCount
	if count == nil {
		return 0
	}
	return *count
}

func reviewDecisionName(decision string) string {
	switch decision {
	case "APPROVED":
		return "approved"
	case "CHANGES_REQUESTED":
		return "changes_requested"
	case "REVIEW_REQUIRED":
		return "review_required"
	default:
		return ""
	}
}

func mergeStateName(state string) string {
	switch state {
	case "CLEAN", "HAS_HOOKS":
		return "clean"
	case "UNSTABLE":
		return "unstable"
	case "BLOCKED":
		return "blocked"
	case "BEHIND":
		return "behind"
	case "DIRTY":
		return "dirty"
	case "DRAFT":
		return "draft"
	default:
		return "unknown"
	}
}

func pullStateName(raw ghPullMeta) string {
	switch {
	case raw.Merged:
		return "merged"
	case raw.State == "closed":
		return "closed"
	default:
		return "open"
	}
}

func mergeableName(state string) string {
	switch state {
	case "MERGEABLE":
		return "mergeable"
	case "CONFLICTING":
		return "conflicting"
	default:
		return "unknown"
	}
}

func canWriteRepo(permission string) bool {
	switch permission {
	case "ADMIN", "MAINTAIN", "WRITE":
		return true
	default:
		return false
	}
}

func mergeMethodNames(repo *gqlRepository) []string {
	methods := []string{}
	if repo.SquashMergeAllowed {
		methods = append(methods, "squash")
	}
	if repo.MergeCommitAllowed {
		methods = append(methods, "merge")
	}
	if repo.RebaseMergeAllowed {
		methods = append(methods, "rebase")
	}
	return methods
}

func metaUser(u *ghUser) PullMetaUser {
	if u == nil {
		return PullMetaUser{}
	}
	return PullMetaUser{Login: u.Login, AvatarURL: u.AvatarURL}
}

func mapMetaUsers(users []ghUser) []PullMetaUser {
	out := make([]PullMetaUser, 0, len(users))
	for _, u := range users {
		out = append(out, metaUser(&u))
	}
	return out
}

func mapPullLabels(labels []ghLabel) []PullLabel {
	out := make([]PullLabel, 0, len(labels))
	for _, l := range labels {
		out = append(out, PullLabel{Name: l.Name, Color: l.Color})
	}
	return out
}

func mapMilestone(m *ghMilestone) *PullMilestone {
	if m == nil {
		return nil
	}
	return &PullMilestone{Number: m.Number, Title: m.Title}
}

func mapProjects(items []gqlProjectItem) []PullProjectRef {
	out := make([]PullProjectRef, 0, len(items))
	for _, item := range items {
		if item.Project != nil {
			out = append(out, PullProjectRef{Title: item.Project.Title, URL: item.Project.URL})
		}
	}
	return out
}

func mapLinkedIssues(issues []gqlIssue) []PullLinkedIssue {
	out := make([]PullLinkedIssue, 0, len(issues))
	for _, i := range issues {
		out = append(out, PullLinkedIssue{Number: i.Number, Title: i.Title, URL: i.URL})
	}
	return out
}

// headDeployments flattens the deployments of the head commit.
func headDeployments(commits []gqlHeadCommit) []gqlDeployment {
	out := []gqlDeployment{}
	for _, c := range commits {
		out = append(out, c.Commit.Deployments.Nodes...)
	}
	return out
}

func mapDeployments(deployments []gqlDeployment) []PullDeployment {
	out := make([]PullDeployment, 0, len(deployments))
	for _, d := range deployments {
		entry := PullDeployment{Environment: d.Environment, State: "unknown"}
		if s := d.LatestStatus; s != nil {
			entry.State = strings.ToLower(firstNonEmpty(s.State, "unknown"))
			entry.URL = firstNonEmpty(s.EnvironmentURL, s.LogURL)
		}
		out = append(out, entry)
	}
	return out
}

func mapActors(actors []gqlActor) []PullMetaUser {
	out := make([]PullMetaUser, 0, len(actors))
	for _, a := range actors {
		out = append(out, PullMetaUser{Login: a.Login, AvatarURL: a.AvatarURL})
	}
	return out
}

func mapHeadChecks(commits []gqlHeadCommit) []PullCheck {
	out := []PullCheck{}
	for _, c := range commits {
		if c.Commit.StatusCheckRollup == nil {
			continue
		}
		for _, node := range c.Commit.StatusCheckRollup.Contexts.Nodes {
			out = append(out, mapCheckNode(node))
		}
	}
	return out
}

func mapCheckNode(n gqlCheckNode) PullCheck {
	if n.Typename == "StatusContext" {
		return PullCheck{Name: n.Context, State: statusContextState(n.State), Detail: n.Description, URL: n.TargetURL}
	}
	return PullCheck{
		Name:   n.Name,
		State:  checkRunState(n.Status, n.Conclusion),
		Detail: firstNonEmpty(n.Title, n.Conclusion, n.Status),
		URL:    n.DetailsURL,
	}
}

func checkRunState(status, conclusion string) string {
	switch conclusion {
	case "SUCCESS":
		return "success"
	case "NEUTRAL", "SKIPPED", "STALE":
		return "neutral"
	case "":
		return "pending"
	default:
		if status != "" && status != "COMPLETED" {
			return "pending"
		}
		return "failure"
	}
}

func statusContextState(state string) string {
	switch state {
	case "SUCCESS":
		return "success"
	case "PENDING", "EXPECTED", "":
		return "pending"
	default:
		return "failure"
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// reviewerStep folds one review into a reviewer's standing. A later COMMENTED
// review does not clear an approval or change request; DISMISSED clears it.
func reviewerStep(prev, reviewState string) string {
	switch reviewState {
	case "APPROVED":
		return "approved"
	case "CHANGES_REQUESTED":
		return "changes_requested"
	case "COMMENTED":
		if prev != "" {
			return prev
		}
		return "commented"
	case "DISMISSED":
		return ""
	default:
		return prev
	}
}

func pullReviewers(requested []ghUser, reviews []PullReview) []PullReviewer {
	latest := map[string]string{}
	avatars := map[string]string{}
	for _, r := range sortReviewsByTime(reviews) {
		login := r.Author.Login
		if login == "" {
			continue
		}
		avatars[login] = r.Author.AvatarURL
		if next := reviewerStep(latest[login], r.State); next != "" {
			latest[login] = next
		} else {
			delete(latest, login)
		}
	}
	for _, u := range requested {
		avatars[u.Login] = u.AvatarURL
		latest[u.Login] = "requested"
	}
	out := []PullReviewer{}
	for _, login := range slices.Sorted(maps.Keys(latest)) {
		out = append(out, PullReviewer{Login: login, AvatarURL: avatars[login], State: latest[login]})
	}
	return out
}

func sortReviewsByTime(reviews []PullReview) []PullReview {
	sorted := slices.Clone(reviews)
	sort.SliceStable(sorted, func(i, j int) bool {
		return timeOrZero(sorted[i].SubmittedAt).Before(timeOrZero(sorted[j].SubmittedAt))
	})
	return sorted
}

func countReviewersIn(reviewers []PullReviewer, state string) int {
	count := 0
	for _, r := range reviewers {
		if r.State == state {
			count++
		}
	}
	return count
}

// ---------------------------------------------------------------------------
// Options (assignable users, labels, open milestones)
// ---------------------------------------------------------------------------

func readPullOptions(ctx context.Context, c pullAPIClient, owner, repo string) (PullOptions, error) {
	base := fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(repo))
	users, err := fetchPullPages(ctx, c, base+"/assignees", func(u ghUser) PullMetaUser { return metaUser(&u) })
	if err != nil {
		return PullOptions{}, err
	}
	labels, err := fetchPullPages(ctx, c, base+"/labels", func(l ghLabel) PullLabel {
		return PullLabel{Name: l.Name, Color: l.Color}
	})
	if err != nil {
		return PullOptions{}, err
	}
	milestones, err := fetchPullPages(ctx, c, base+"/milestones", func(m ghMilestone) PullMilestone {
		return PullMilestone{Number: m.Number, Title: m.Title}
	})
	if err != nil {
		return PullOptions{}, err
	}
	return PullOptions{Users: users, Labels: labels, Milestones: milestones}, nil
}

// pullBriefMessageMax caps GitHub error text shown to the UI.
const pullBriefMessageMax = 300

// briefGitHubMessage keeps the first line of a GitHub error, capped for the UI.
func briefGitHubMessage(msg string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(msg), "\n")
	runes := []rune(first)
	if len(runes) > pullBriefMessageMax {
		return string(runes[:pullBriefMessageMax]) + "…"
	}
	return first
}

// briefPullError shortens the message of a provider error and leaves other
// errors alone.
func briefPullError(err error) error {
	var pe *PullProviderError
	if errors.As(err, &pe) {
		return &PullProviderError{Status: pe.Status, Code: pe.Code, Message: briefGitHubMessage(pe.Message)}
	}
	return err
}

func (p *gitHubAPIProvider) GetPullMeta(ctx context.Context, owner, repo string, number int) (PullMeta, error) {
	return readPullMeta(ctx, p, owner, repo, number)
}

func (p *gitHubAPIProvider) ListPullOptions(ctx context.Context, owner, repo string) (PullOptions, error) {
	return readPullOptions(ctx, p, owner, repo)
}

func (p *gitHubAPIProvider) ApplyPullAction(ctx context.Context, owner, repo string, number int, act PullAction) (PullActionResult, error) {
	return applyPullAction(ctx, p, owner, repo, number, act)
}

func (p *ghCLIProvider) GetPullMeta(ctx context.Context, owner, repo string, number int) (PullMeta, error) {
	return readPullMeta(ctx, p, owner, repo, number)
}

func (p *ghCLIProvider) ListPullOptions(ctx context.Context, owner, repo string) (PullOptions, error) {
	return readPullOptions(ctx, p, owner, repo)
}

func (p *ghCLIProvider) ApplyPullAction(ctx context.Context, owner, repo string, number int, act PullAction) (PullActionResult, error) {
	return applyPullAction(ctx, p, owner, repo, number, act)
}
