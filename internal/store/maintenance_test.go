package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// Direct coverage for the maintenance and gating methods. The server suites
// drive them through their flows; these pin each method's own contract.

func TestRawOutputAndRunExistence(t *testing.T) {
	db := openFile(t)
	pid, bid := seedProjectBranch(t, db, "/repos/raw", "main")
	if found, err := db.HasRunsForBranch(bid); err != nil || found {
		t.Fatalf("HasRunsForBranch before any run = %v, %v; want false", found, err)
	}
	runRow := seedRun(t, db, pid, bid, "raw-run", time.Now())
	if found, err := db.HasRunsForBranch(bid); err != nil || !found {
		t.Fatalf("HasRunsForBranch after a run = %v, %v; want true", found, err)
	}
	if err := db.AppendPipelineOutput(runRow, "harness says hi"); err != nil {
		t.Fatalf("append output: %v", err)
	}
	raw, err := db.GetRawOutput(runRow)
	if err != nil || raw != "harness says hi" {
		t.Fatalf("GetRawOutput = %q, %v", raw, err)
	}
	if _, err := db.GetRawOutput(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetRawOutput unknown run = %v; want ErrNotFound", err)
	}
}

func TestCountsAndPathListings(t *testing.T) {
	db := openFile(t)
	pid, bid := seedProjectBranch(t, db, "/repos/zeta", "main")
	seedProjectBranch(t, db, "/repos/alpha", "dev")
	seedRun(t, db, pid, bid, "count-run", time.Now())

	runs, projects, err := db.Counts()
	if err != nil || runs != 1 || projects != 2 {
		t.Fatalf("Counts = %d runs, %d projects, %v; want 1, 2", runs, projects, err)
	}
	paths, err := db.ProjectPaths()
	if err != nil || len(paths) != 2 || paths[0].Path != "/repos/alpha" || paths[1].Path != "/repos/zeta" {
		t.Fatalf("ProjectPaths = %+v, %v; want alpha then zeta", paths, err)
	}
	refs, err := db.BranchRefs()
	if err != nil || len(refs) != 2 || refs[0].Name != "dev" || refs[1].Name != "main" {
		t.Fatalf("BranchRefs = %+v, %v; want dev then main", refs, err)
	}
	all, err := db.AllBranches()
	if err != nil || len(all) != 2 {
		t.Fatalf("AllBranches = %+v, %v", all, err)
	}
	projectID, err := db.SessionProjectID("no-such-session")
	if !errors.Is(err, ErrNotFound) || projectID != "" {
		t.Fatalf("SessionProjectID unknown = %q, %v; want ErrNotFound", projectID, err)
	}
}

func TestMetaRoundTripAndEventSeq(t *testing.T) {
	db := openFile(t)
	if got := db.Meta("missing"); got != "" {
		t.Fatalf("Meta of an unset key = %q; want empty", got)
	}
	if err := db.SetMeta("k", "v1"); err != nil {
		t.Fatalf("SetMeta: %v", err)
	}
	if err := db.SetMeta("k", "v2"); err != nil {
		t.Fatalf("SetMeta overwrite: %v", err)
	}
	if got := db.Meta("k"); got != "v2" {
		t.Fatalf("Meta = %q; want v2", got)
	}
	if seq, err := db.MaxEventSeq(); err != nil || seq != 0 {
		t.Fatalf("MaxEventSeq of an empty log = %d, %v; want 0", seq, err)
	}
	pid, bid := seedProjectBranch(t, db, "/repos/events-seq", "main")
	sid := createSession(t, db, pid, bid, "seq-session")
	if _, err := db.PublishEvent(EventReview, pid, sid, nil); err != nil {
		t.Fatalf("publish: %v", err)
	}
	last, err := db.PublishEvent(EventReview, pid, sid, nil)
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if seq, err := db.MaxEventSeq(); err != nil || seq != last {
		t.Fatalf("MaxEventSeq = %d, %v; want %d", seq, err, last)
	}
}

func TestRecoverOrphanRunsErrorsOnlyRunningRows(t *testing.T) {
	db := openFile(t)
	pid, bid := seedProjectBranch(t, db, "/repos/orphans", "main")
	running := seedRunWithState(t, db, pid, bid, "orphan-running", RunRunning, 4242)
	done := seedRunWithState(t, db, pid, bid, "orphan-done", RunSuccessful, 0)

	n, err := db.RecoverOrphanRuns("interrupted by restart", time.Now())
	if err != nil || n != 1 {
		t.Fatalf("RecoverOrphanRuns = %d, %v; want 1", n, err)
	}
	got, err := db.GetPipelineRun(running)
	if err != nil || got.State != RunErrored || got.ErrorMessage != "interrupted by restart" || got.PID != 0 || got.ErroredAt == nil {
		t.Fatalf("orphan after recovery = %+v, %v", got, err)
	}
	if done, err := db.GetPipelineRun(done); err != nil || done.State != RunSuccessful {
		t.Fatalf("finished run changed by recovery: %+v, %v", done, err)
	}
}

func TestBranchDependentsDeleteAndProjectRemoval(t *testing.T) {
	db := openFile(t)
	pid, bid := seedProjectBranch(t, db, "/repos/dependents", "feature")
	seedRun(t, db, pid, bid, "dep-run", time.Now())
	sid := createSession(t, db, pid, bid, "dep-session")
	addComment(t, db, "dep-comment", sid, pid, "body", time.Now())

	dep, err := db.CountBranchDependents(bid)
	if err != nil || dep.Runs != 1 || dep.Sessions != 1 || dep.CommentsKept != 1 {
		t.Fatalf("CountBranchDependents = %+v, %v; want 1 run, 1 session, 1 comment", dep, err)
	}
	if err := db.DeleteBranch(bid); err != nil {
		t.Fatalf("DeleteBranch: %v", err)
	}
	c, err := db.GetComment("dep-comment")
	if err != nil || c.SessionID != "" || c.BranchName != "" {
		t.Fatalf("comment after branch delete = %+v, %v; want detached", c, err)
	}

	removed, err := db.DeleteProject(pid)
	if err != nil || !removed {
		t.Fatalf("DeleteProject = %v, %v; want true", removed, err)
	}
	removed, err = db.DeleteProject(pid)
	if err != nil || removed {
		t.Fatalf("second DeleteProject = %v, %v; want false", removed, err)
	}
}

func TestPruneRunsCountsAndDeletesOnlyOutsideTheWindow(t *testing.T) {
	db := openFile(t)
	pid, bid := seedProjectBranch(t, db, "/repos/prune", "main")
	now := time.Now().UTC()
	old := now.AddDate(0, 0, -90)
	for i, created := range []time.Time{old, old, old, now} {
		seedRun(t, db, pid, bid, "prune-"+string(rune('a'+i)), created)
	}
	cutoff := now.AddDate(0, 0, -30).Unix()

	dry, err := db.PruneRuns(pid, cutoff, 1, false)
	if err != nil || dry.Runs != 4 || dry.Pruned != 3 {
		t.Fatalf("dry PruneRuns = %+v, %v; want 4 runs, 3 pruned (the newest is kept)", dry, err)
	}
	if n := mustCount(t, db, `SELECT COUNT(*) FROM pipeline_runs`); n != 4 {
		t.Fatalf("dry run deleted rows: %d left, want 4", n)
	}
	live, err := db.PruneRuns(pid, cutoff, 1, true)
	if err != nil || live.Pruned != 3 {
		t.Fatalf("live PruneRuns = %+v, %v; want 3 pruned", live, err)
	}
	if n := mustCount(t, db, `SELECT COUNT(*) FROM pipeline_runs`); n != 1 {
		t.Fatalf("live run left %d rows, want 1", n)
	}
}

func TestCommentSendGateAndPendingQueue(t *testing.T) {
	db := openFile(t)
	pid, bid := seedProjectBranch(t, db, "/repos/gate", "main")
	sid := createSession(t, db, pid, bid, "gate-session")
	addComment(t, db, "gate-a", sid, pid, "first", time.Now().Add(-time.Minute))
	addComment(t, db, "gate-b", sid, pid, "second", time.Now())

	if counts, err := db.UnresolvedCountByProject(); err != nil || counts[pid] != 2 {
		t.Fatalf("unresolved before gate = %v, %v; want 2", counts, err)
	}
	sentAt := time.Now().UTC().Truncate(time.Second)
	if err := db.MarkCommentSent("gate-a", sentAt); err != nil {
		t.Fatalf("MarkCommentSent: %v", err)
	}
	sent, err := db.SentAtBySession(sid)
	if err != nil || len(sent) != 1 || !sent["gate-a"].Equal(sentAt) {
		t.Fatalf("SentAtBySession = %v, %v", sent, err)
	}
	pending, err := db.PendingComments(sid)
	if err != nil || len(pending) != 1 || pending[0].ID != "gate-a" || !pending[0].SentAt.Equal(sentAt) {
		t.Fatalf("PendingComments = %+v, %v; want only gate-a", pending, err)
	}
	if err := db.ResolveComment("gate-a", time.Now()); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if pending, err := db.PendingComments(sid); err != nil || len(pending) != 0 {
		t.Fatalf("resolved comment still pending: %+v, %v", pending, err)
	}
}

func TestGitHubDeliveryGetAndMarks(t *testing.T) {
	db := openFile(t)
	pid, bid := seedProjectBranch(t, db, "/repos/gh", "main")
	sid := createSession(t, db, pid, bid, "gh-session")
	now := time.Now().UTC().Truncate(time.Second)
	rec := GitHubDelivery{
		DedupKey: "gh-key", ProjectID: pid, SessionID: sid, CommentID: "gh-c",
		RepoFullName: "acme/widgets", PRNumber: 9, CommitID: "abc", Path: "a.go",
		Side: "RIGHT", Line: 3, Body: "text", CreatedAt: now, UpdatedAt: now,
	}
	if _, err := db.GetGitHubDelivery("gh-key"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetGitHubDelivery before claim = %v; want ErrNotFound", err)
	}
	if _, claim, err := db.ClaimGitHubDelivery(rec, now.Add(-time.Minute)); err != nil || claim != GitHubClaimAcquired {
		t.Fatalf("first claim = %v, %v", claim, err)
	}
	if err := db.MarkGitHubDeliveryPosted("gh-key", "777", "https://example.test/777", now); err != nil {
		t.Fatalf("MarkGitHubDeliveryPosted: %v", err)
	}
	got, err := db.GetGitHubDelivery("gh-key")
	if err != nil || got.Status != "posted" || got.GitHubCommentID != "777" || got.HTMLURL != "https://example.test/777" || got.Attempts != 1 {
		t.Fatalf("delivery after post = %+v, %v", got, err)
	}
	if err := db.MarkGitHubDeliveryFailed("gh-key", "too late", now); err != nil {
		t.Fatalf("MarkGitHubDeliveryFailed: %v", err)
	}
	if after, _ := db.GetGitHubDelivery("gh-key"); after.Status != "posted" {
		t.Fatalf("a posted delivery was downgraded to %q", after.Status)
	}
}

func TestVacuumAndCheckpointRunOnAFileStore(t *testing.T) {
	db := openFile(t, filepath.Join("maint", "x.db"))
	if err := db.Checkpoint(); err != nil {
		t.Fatalf("Checkpoint: %v", err)
	}
	if err := db.Vacuum(); err != nil {
		t.Fatalf("Vacuum: %v", err)
	}
}
