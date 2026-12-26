package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mohammed-io/letsreview/internal/gitdiff"
	"github.com/mohammed-io/letsreview/internal/layergen"
)

const pullMultiHunkTestDiff = `diff --git a/app.go b/app.go
index 1111111..2222222 100644
--- a/app.go
+++ b/app.go
@@ -1,7 +1,7 @@
 line1
 line2
 line3
-line4
+line4 changed
 line5
 line6
 line7
@@ -13,7 +13,7 @@
 line13
 line14
 line15
-line16
+line16 changed
 line17
 line18
 line19
`

func snapshotRequest(root, diff string) pullWorkspaceRequest {
	return pullWorkspaceRequest{
		Root:       root,
		Target:     PullTarget{Kind: "pull", Owner: "acme", Repo: "widget", Number: 7},
		Provider:   "gh",
		Pull:       PullDetail{Number: 7, Head: PullRef{SHA: "head-sha"}},
		RemoteDiff: diff,
		FetchedAt:  time.Unix(1, 0).UTC(),
	}
}

func TestPullSnapshotServesRemoteDiffVerbatim(t *testing.T) {
	cases := map[string]string{
		"modified-added": pullTestDiff,
		"multi-hunk":     pullMultiHunkTestDiff,
		"rename-only": `diff --git a/old.go b/new.go
similarity index 100%
rename from old.go
rename to new.go
`,
		"mode-only": `diff --git a/run.sh b/run.sh
old mode 100644
new mode 100755
`,
		"binary": `diff --git a/logo.png b/logo.png
index 1111111..2222222 100644
Binary files a/logo.png and b/logo.png differ
`,
		"symlink": `diff --git a/link b/link
new file mode 120000
index 0000000..1111111
--- /dev/null
+++ b/link
@@ -0,0 +1 @@
+target
`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			ws, branch, reused, err := ensurePullWorkspace(snapshotRequest(root, raw))
			if err != nil {
				t.Fatalf("ensure snapshot: %v", err)
			}
			if reused || branch != "pull-7" {
				t.Fatalf("first build reused=%v branch=%q", reused, branch)
			}
			got, err := rawDiffForProject(context.Background(), ws, gitdiff.Request{})
			if err != nil {
				t.Fatalf("read snapshot diff: %v", err)
			}
			if got != raw {
				t.Fatalf("snapshot diff differs from remote diff:\nwant %q\ngot  %q", raw, got)
			}
			if _, err := os.Stat(filepath.Join(ws, ".git")); !os.IsNotExist(err) {
				t.Fatalf("snapshot must not contain a git directory, stat err: %v", err)
			}
		})
	}
}

func TestPullSnapshotReusedOnlyForIdenticalRemoteDiff(t *testing.T) {
	root := t.TempDir()
	ws, _, reused, err := ensurePullWorkspace(snapshotRequest(root, pullTestDiff))
	if err != nil || reused {
		t.Fatalf("first build reused=%v err=%v", reused, err)
	}
	_, _, reused, err = ensurePullWorkspace(snapshotRequest(root, pullTestDiff))
	if err != nil || !reused {
		t.Fatalf("identical remote diff should reuse snapshot: reused=%v err=%v", reused, err)
	}
	_, _, reused, err = ensurePullWorkspace(snapshotRequest(root, pullMultiHunkTestDiff))
	if err != nil || reused {
		t.Fatalf("changed remote diff must rebuild: reused=%v err=%v", reused, err)
	}
	got, err := rawDiffForProject(context.Background(), ws, gitdiff.Request{})
	if err != nil || got != pullMultiHunkTestDiff {
		t.Fatalf("rebuilt snapshot = %q err=%v", got, err)
	}
}

func TestPullSnapshotTamperedDiffIsNotServedAndIsRebuilt(t *testing.T) {
	root := t.TempDir()
	ws, _, _, err := ensurePullWorkspace(snapshotRequest(root, pullTestDiff))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pullDiffPath(ws), []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDiffForProject(context.Background(), ws, gitdiff.Request{}); !errors.Is(err, errPullSnapshotTampered) {
		t.Fatalf("tampered snapshot must not be served, err = %v", err)
	}
	_, _, reused, err := ensurePullWorkspace(snapshotRequest(root, pullTestDiff))
	if err != nil || reused {
		t.Fatalf("tampered snapshot must be rebuilt, not reused: reused=%v err=%v", reused, err)
	}
	got, err := rawDiffForProject(context.Background(), ws, gitdiff.Request{})
	if err != nil || got != pullTestDiff {
		t.Fatalf("rebuilt snapshot = %q err=%v", got, err)
	}
}

func TestPullSnapshotRejectsUnparseableRemoteDiff(t *testing.T) {
	_, _, _, err := ensurePullWorkspace(snapshotRequest(t.TempDir(), "not a unified diff\n"))
	var pe *PullProviderError
	if !errors.As(err, &pe) || pe.Status != http.StatusUnprocessableEntity || pe.Code != "unsupported_diff" {
		t.Fatalf("unparseable diff error = %#v", err)
	}
}

func TestReadPullProjectManifestRejectsNonMarker(t *testing.T) {
	dir := t.TempDir()
	if _, ok := readPullProjectManifest(dir); ok {
		t.Fatal("empty dir must not be a pull project")
	}
	if err := writePullFileAtomic(pullManifestPath(dir), []byte(`{"kind":"other","version":2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := readPullProjectManifest(dir); ok {
		t.Fatal("foreign manifest marker must be rejected")
	}
}

func TestWithSnapshotDiffFilePointsPipelineAtVerifiedDiff(t *testing.T) {
	ws, _, _, err := ensurePullWorkspace(snapshotRequest(t.TempDir(), pullTestDiff))
	if err != nil {
		t.Fatal(err)
	}
	got, err := withSnapshotDiffFile(ws, layergen.Options{RepoPath: ws})
	if err != nil || got.DiffFile != pullDiffPath(ws) {
		t.Fatalf("snapshot pipeline DiffFile = %q err=%v, want stored diff", got.DiffFile, err)
	}

	if err := os.WriteFile(pullDiffPath(ws), []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := withSnapshotDiffFile(ws, layergen.Options{RepoPath: ws}); !errors.Is(err, errPullSnapshotTampered) {
		t.Fatalf("tampered snapshot must not feed the pipeline, err = %v", err)
	}

	plain := t.TempDir()
	plainOpts, err := withSnapshotDiffFile(plain, layergen.Options{RepoPath: plain})
	if err != nil || plainOpts.DiffFile != "" {
		t.Fatal("non-snapshot project must keep git-rendered diff input")
	}
}

func TestPublishSourceForSnapshotUsesManifestNotGit(t *testing.T) {
	ws, _, _, err := ensurePullWorkspace(snapshotRequest(t.TempDir(), pullTestDiff))
	if err != nil {
		t.Fatal(err)
	}
	repo, head, srcErr := publishSourceFor(context.Background(), ws)
	if srcErr != nil {
		t.Fatalf("snapshot publish source: %+v", *srcErr)
	}
	if repo.FullName() != "acme/widget" || head != "head-sha" {
		t.Fatalf("publish source = %s @ %q", repo.FullName(), head)
	}
	if _, err := os.Stat(filepath.Join(ws, ".git")); !os.IsNotExist(err) {
		t.Fatalf("publishing must not create git state, stat err: %v", err)
	}

	plain := t.TempDir()
	_, _, srcErr = publishSourceFor(context.Background(), plain)
	if srcErr == nil || srcErr.Reason != "local_repo_unavailable" || !strings.Contains(srcErr.Error, "origin") {
		t.Fatalf("plain directory publish source = %+v", srcErr)
	}
}
