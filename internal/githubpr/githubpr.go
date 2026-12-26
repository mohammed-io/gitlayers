// Package githubpr talks to GitHub pull requests for letsreview's explicit
// "post inline comments" action. It supports the GitHub CLI (default, using
// the user's existing gh auth) and the REST API with a token from the
// server process environment. No tokens are stored by this package.
package githubpr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Attribution is the exact visible attribution line appended to every
// comment letsreview posts.
const Attribution = "comment by letsreview"

// Delivery marker is embedded as a hidden HTML comment at the end of every
// posted body.
const (
	deliveryMarkerPrefix = "<!-- letsreview:delivery:"
	deliveryMarkerSuffix = " -->"
)

// Side values accepted by the GitHub review-comment API.
const (
	SideLeft  = "LEFT"
	SideRight = "RIGHT"
)

// Transport names accepted by NewBackend.
const (
	TransportGH  = "gh"
	TransportAPI = "api"
)

// Repo identifies a GitHub repository.
type Repo struct {
	Host  string `json:"host"`
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// FullName returns "owner/repo".
func (r Repo) FullName() string {
	if r.Owner == "" || r.Name == "" {
		return ""
	}
	return r.Owner + "/" + r.Name
}

// EqualRepo compares owner/repo case-insensitively (GitHub is
// case-insensitive for repository names). Host is compared when both set.
func (r Repo) EqualRepo(other Repo) bool {
	if !strings.EqualFold(r.Owner, other.Owner) || !strings.EqualFold(r.Name, other.Name) {
		return false
	}
	if r.Host != "" && other.Host != "" {
		return strings.EqualFold(r.Host, other.Host)
	}
	return true
}

// PullRef is the parsed request "pr" field: a number and an optional repo
// when a full pull request URL was supplied.
type PullRef struct {
	Number int
	Repo   *Repo
}

// PullRequest is the subset of GitHub PR metadata used for verification.
type PullRequest struct {
	Number   int
	HTMLURL  string
	State    string
	Merged   bool
	HeadSHA  string
	HeadRef  string
	BaseSHA  string
	BaseRef  string
	BaseRepo Repo
}

// ChangedFile is one file in a pull request's diff.
type ChangedFile struct {
	Filename         string
	PreviousFilename string
	Status           string
	Patch            string
}

// DraftComment is one inline review comment ready to POST.
type DraftComment struct {
	CommitID  string
	Path      string
	Body      string
	Line      int
	Side      string
	StartLine int
	StartSide string
}

// PostedComment is the created GitHub review comment.
type PostedComment struct {
	ID      int64
	HTMLURL string
}

// Backend is the GitHub transport used by one delivery request.
type Backend interface {
	GetPullRequest(ctx context.Context, repo Repo, number int) (PullRequest, error)
	ListPullRequestFiles(ctx context.Context, repo Repo, number int) ([]ChangedFile, error)
	CreateReviewComment(ctx context.Context, repo Repo, number int, draft DraftComment) (PostedComment, error)
}

// ErrGHNotFound is returned when the gh executable is not available.
var ErrGHNotFound = errors.New("github CLI (gh) not found")

// ErrTokenMissing is returned when API transport is selected without a
// token environment variable.
var ErrTokenMissing = errors.New("GITHUB_TOKEN (or GH_TOKEN) is not set")

// ErrTransportUnavailable wraps transport prerequisite failures.
var ErrTransportUnavailable = errors.New("github transport unavailable")

// ParseRemoteURL extracts host and owner/repo from a git remote URL.
func ParseRemoteURL(raw string) (Repo, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return Repo{}, errors.New("empty git remote URL")
	}
	var host, path string
	if strings.Contains(value, "://") {
		parsed, err := url.Parse(value)
		if err != nil || parsed.Host == "" {
			return Repo{}, errors.New("invalid git remote URL")
		}
		host = parsed.Hostname()
		path = parsed.Path
	} else {
		// scp-like syntax: git@github.com:owner/repo.git
		at := strings.LastIndex(value, "@")
		colon := strings.Index(value, ":")
		if colon <= 0 {
			return Repo{}, errors.New("invalid git remote URL")
		}
		host = value[:colon]
		if at >= 0 {
			host = value[at+1 : colon]
		}
		path = value[colon+1:]
	}
	path = strings.Trim(path, "/")
	path = strings.TrimSuffix(path, ".git")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || strings.TrimSpace(host) == "" || parts[0] == "" || parts[1] == "" {
		return Repo{}, errors.New("git remote URL is not a GitHub owner/repo")
	}
	return Repo{Host: host, Owner: parts[0], Name: parts[1]}, nil
}

// ParsePullRef parses a PR number or full PR URL.
func ParsePullRef(raw string) (PullRef, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return PullRef{}, errors.New("pr is required")
	}
	if n, err := strconv.Atoi(value); err == nil {
		if n <= 0 {
			return PullRef{}, errors.New("pr number must be positive")
		}
		return PullRef{Number: n}, nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return PullRef{}, errors.New("pr must be a positive number or a GitHub pull request URL")
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) < 4 || parts[0] == "" || parts[1] == "" || parts[2] != "pull" {
		return PullRef{}, errors.New("pr URL must look like https://github.com/owner/repo/pull/123")
	}
	number, err := strconv.Atoi(parts[3])
	if err != nil || number <= 0 {
		return PullRef{}, errors.New("pr URL has an invalid pull request number")
	}
	repo := Repo{
		Host:  parsed.Hostname(),
		Owner: parts[0],
		Name:  strings.TrimSuffix(parts[1], ".git"),
	}
	return PullRef{Number: number, Repo: &repo}, nil
}

// ParsePullField parses the JSON "pr" field, accepting either a string or a
// JSON number.
func ParsePullField(raw json.RawMessage) (PullRef, error) {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return PullRef{}, errors.New("pr is required")
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return PullRef{}, errors.New("pr is invalid")
		}
		return ParsePullRef(s)
	}
	if raw[0] == '-' || (raw[0] >= '0' && raw[0] <= '9') {
		n, err := strconv.Atoi(string(raw))
		if err != nil || n <= 0 {
			return PullRef{}, errors.New("pr must be a positive number or a GitHub pull request URL")
		}
		return PullRef{Number: n}, nil
	}
	return PullRef{}, errors.New("pr must be a number or string")
}

// ComposeBody builds the posted comment body: trimmed reviewer text, the
// exact visible attribution line, and a hidden delivery marker.
func ComposeBody(reviewerBody, dedupKey string) string {
	body := strings.TrimSpace(reviewerBody)
	if !strings.Contains(body, Attribution) {
		if body == "" {
			body = Attribution
		} else {
			body += "\n\n" + Attribution
		}
	}
	return body + "\n\n" + deliveryMarkerPrefix + dedupKey + deliveryMarkerSuffix
}

// DedupKey hashes every input that changes the posted comment: session,
// comment, PR identity + commit, resolved GitHub coordinates and body.
func DedupKey(sessionID, commentID string, repo Repo, prNumber int, commitID string, draft DraftComment, reviewerBody string) string {
	h := sha256.New()
	write := func(parts ...string) {
		for _, p := range parts {
			h.Write([]byte(p))
			h.Write([]byte{0})
		}
	}
	write(
		sessionID,
		commentID,
		strings.ToLower(repo.FullName()),
		strconv.Itoa(prNumber),
		strings.ToLower(strings.TrimSpace(commitID)),
		draft.Path,
		draft.Side,
		strconv.Itoa(draft.StartLine),
		strconv.Itoa(draft.Line),
		strings.TrimSpace(reviewerBody),
	)
	return hex.EncodeToString(h.Sum(nil))
}

var (
	tokenLikeRe = regexp.MustCompile(`(?i)\b(?:gh[pousr]_[A-Za-z0-9_]{16,}|github_pat_[A-Za-z0-9_]{16,}|Bearer\s+[A-Za-z0-9._~+/=-]+|token=[^\s&]+)`)
	spaceRe     = regexp.MustCompile(`\s+`)
)

// SanitizeError strips control characters, token-like strings, and known
// secret values from an error message, collapsing it to one bounded line.
func SanitizeError(message string, secrets ...string) string {
	out := message
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if secret != "" {
			out = strings.ReplaceAll(out, secret, "[redacted]")
		}
	}
	out = tokenLikeRe.ReplaceAllString(out, "[redacted]")
	out = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, out)
	out = strings.TrimSpace(spaceRe.ReplaceAllString(out, " "))
	if runes := []rune(out); len(runes) > 400 {
		out = string(runes[:400]) + "…"
	}
	return out
}

func validateRepo(repo Repo) error {
	if strings.TrimSpace(repo.Owner) == "" || strings.TrimSpace(repo.Name) == "" {
		return fmt.Errorf("github repo owner/name is required")
	}
	return nil
}
