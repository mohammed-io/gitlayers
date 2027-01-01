package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mohammed-io/gitlayers/internal/store"
)

func TestRemoteSlug(t *testing.T) {
	for remote, want := range map[string]string{
		"git@github.com:acme/api.git":            "gh/acme/api",
		"https://github.com/acme/api":            "gh/acme/api",
		"ssh://git@gitlab.com:22/group/sub/repo": "gl/group/sub/repo",
		"https://user:token@git.corp.io/a/b.git": "git/git.corp.io/a/b",
		"/srv/repos/api.git":                     "",
		"file:///srv/repos/api.git":              "",
		`C:\repos\api`:                           "",
		"":                                       "",
	} {
		if got := remoteSlug(remote); got != want {
			t.Errorf("remoteSlug(%q) = %q, want %q", remote, got, want)
		}
	}
}

func slugRepo(t *testing.T, name, remote, branch string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", branch, dir)
	run("-C", dir, "-c", "user.email=a@b.c", "-c", "user.name=a", "commit", "-q", "--allow-empty", "-m", "i")
	if remote != "" {
		run("-C", dir, "remote", "add", "origin", remote)
	}
	return dir
}

func TestRegistrationGivesReadableIDs(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	register := func(repo, branch string) string {
		t.Helper()
		id, err := upsertProject(ctx, db, repo, branch, store.ProjectActive)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}

	const remote = "git@github.com:acme/api.git"
	first := slugRepo(t, "api", remote, "main")
	for got, want := range map[string]string{
		register(first, "main"):                            "gh/acme/api",
		register(slugRepo(t, "x", remote, "main"), "main"): "gh/acme/api~2",
		register(first, "feature/a#1"):                     "gh/acme/api/tree/feature/a-1",
		register(slugRepo(t, "notes", "", "main"), "main"): "local/notes",
	} {
		if got != want {
			t.Errorf("id = %q, want %q", got, want)
		}
	}
	if again := register(first, "main"); again != "gh/acme/api" {
		t.Errorf("registering again changed the id to %q", again)
	}
}

// The API accepts the slash ID as written, percent-encoded, and the old hash.
func TestProjectRoutesAcceptReadableAndHashedIDs(t *testing.T) {
	repo := slugRepo(t, "api", "https://github.com/acme/api", "main")
	app, err := New(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	hash, err := store.ProjectID(repo, "main")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{
		"/api/projects/gh/acme/api/sessions":            http.StatusOK,
		"/api/projects/gh%2Facme%2Fapi/sessions":        http.StatusOK,
		"/api/projects/" + hash + "/sessions":           http.StatusOK,
		"/api/projects/gh/acme/nope/sessions":           http.StatusNotFound,
		"/gh/acme/my.api/overview":                      http.StatusOK,
		"/gh/acme/api/tree/release/1.2/files?file=a.go": http.StatusOK,
	} {
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("GET %s = %d, want %d: %s", path, rec.Code, want, rec.Body)
		}
	}
}
