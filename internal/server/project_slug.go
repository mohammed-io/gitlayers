package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mohammed-io/gitlayers/internal/gitdiff"
	"github.com/mohammed-io/gitlayers/internal/store"
)

// A project's ID is the path it has in the browser:
//
//	gh/owner/repo                   default branch of a GitHub checkout
//	gh/owner/repo/tree/feature/x    any other branch
//	gh/owner/repo/pulls/332         a pull request
//	gl/group/repo, bb/owner/repo    GitLab, Bitbucket
//	git/host/path                   any other remote
//	local/folder                    no remote
//
// A second checkout that would get the same ID ends in ~2, ~3 and so on.

var hostPrefixes = map[string]string{"github.com": "gh", "gitlab.com": "gl", "bitbucket.org": "bb"}

// scpRemote matches the short SSH form, git@host:owner/repo.
var scpRemote = regexp.MustCompile(`^(?:[^/@]+@)?([^/:]{2,}):(.+)$`)

var unsafeSlugChars = regexp.MustCompile(`[^A-Za-z0-9._/-]+`)

// projectSlug names the repository at path, checked out on branch.
func projectSlug(ctx context.Context, path, branch string) string {
	if manifest, ok := readPullProjectManifest(path); ok && manifest.Target.Number > 0 {
		return fmt.Sprintf("gh/%s/%s/pulls/%d", manifest.Target.Owner, manifest.Target.Repo, manifest.Target.Number)
	}
	base := remoteSlug(gitdiff.OriginURL(ctx, path))
	if base == "" {
		base = "local/" + cleanSlug(filepath.Base(path))
	}
	if branch == "" || isDefaultBranch(branch, gitdiff.DefaultBranch(ctx, path)) {
		return base
	}
	return base + "/tree/" + cleanSlug(branch)
}

// isDefaultBranch trusts the remote's HEAD and falls back to the usual names
// when the clone does not record one.
func isDefaultBranch(branch, remoteDefault string) bool {
	if remoteDefault != "" {
		return branch == remoteDefault
	}
	return branch == "main" || branch == "master"
}

// remoteSlug turns a clone URL into <host prefix>/<repository path>. It
// returns "" for a missing remote or one that is a folder on this computer.
func remoteSlug(remote string) string {
	host, repoPath := "", ""
	if u, err := url.Parse(remote); err == nil && u.Host != "" {
		host, repoPath = u.Hostname(), u.Path
	} else if m := scpRemote.FindStringSubmatch(remote); m != nil && !strings.Contains(remote, "://") {
		host, repoPath = m[1], m[2]
	}
	repoPath = cleanSlug(strings.TrimSuffix(strings.Trim(repoPath, "/"), ".git"))
	if host == "" || repoPath == "" {
		return ""
	}
	host = strings.ToLower(host)
	if prefix, ok := hostPrefixes[host]; ok {
		return prefix + "/" + repoPath
	}
	return "git/" + cleanSlug(host) + "/" + repoPath
}

// cleanSlug keeps the characters that read well in a URL and drops path
// segments that would change its meaning.
func cleanSlug(raw string) string {
	parts := strings.Split(unsafeSlugChars.ReplaceAllString(raw, "-"), "/")
	parts = slices.DeleteFunc(parts, func(p string) bool { return p == "" || p == "." || p == ".." })
	return strings.Join(parts, "/")
}

// ProjectPath is the browser path of a project's pages, without the page.
// Readable IDs are paths themselves; anything else lives under /project/.
func ProjectPath(id string) string {
	if strings.Contains(id, "/") {
		return "/" + id
	}
	return "/project/" + id
}

// upsertProject registers the repo under its readable ID.
func upsertProject(ctx context.Context, db *store.DB, repoPath, branch, state string) (string, error) {
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return "", err
	}
	id, _, err := db.UpsertProjectAs(projectSlug(ctx, abs, branch), abs, branch, state)
	return id, err
}

// ProjectIDFor returns the ID of the project registered for the repo's
// current branch, or "" when there is none.
func (s *Server) ProjectIDFor(repoPath string) string {
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return ""
	}
	branch := gitdiff.Branch(context.Background(), abs)
	projects, err := s.store.db.ListProjects()
	if err != nil {
		return ""
	}
	for _, p := range projects {
		if p.Path == abs && p.Branch == branch {
			return p.ID
		}
	}
	return ""
}

// projectRoutes are the API prefixes followed by a project ID.
var projectRoutes = []string{"/api/projects/", "/api/pulls/project/"}

// canonicalProjectRequest lets the router read a project ID that contains
// slashes: it percent-encodes the ID into one path segment. It also accepts
// the hash of path and branch that IDs used to be, which old links and the
// CLI's read commands still send. Other requests are returned unchanged.
func (s *Server) canonicalProjectRequest(r *http.Request) *http.Request {
	for _, prefix := range projectRoutes {
		rest, found := strings.CutPrefix(r.URL.Path, prefix)
		if !found || rest == "" {
			continue
		}
		id, tail, ok := s.matchProject(rest)
		if !ok {
			return r
		}
		out := r.Clone(r.Context())
		out.URL.Path = prefix + id + tail
		out.URL.RawPath = prefix + url.PathEscape(id) + (&url.URL{Path: tail}).EscapedPath()
		return out
	}
	return r
}

// matchProject splits rest into a known project's ID and what follows it.
// The longest ID wins, so gh/o/r/tree/x is not read as gh/o/r.
func (s *Server) matchProject(rest string) (id, tail string, ok bool) {
	projects, err := s.store.db.ListProjects()
	if err != nil {
		return "", "", false
	}
	first, after, _ := strings.Cut(rest, "/")
	for _, p := range projects {
		if after, found := strings.CutPrefix(rest, p.ID); found && (after == "" || after[0] == '/') && len(p.ID) > len(id) {
			id, tail, ok = p.ID, after, true
		}
	}
	if ok {
		return id, tail, true
	}
	for _, p := range projects {
		if hash, err := store.ProjectID(p.Path, p.Branch); err == nil && hash == first {
			if after != "" {
				after = "/" + after
			}
			return p.ID, after, true
		}
	}
	return "", "", false
}

func (s *Server) withProjectIDs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, s.canonicalProjectRequest(r))
	})
}
