package store

import (
	"sort"
	"testing"
	"time"
)

func TestRecoverOrphanRunsStampsUTCAndReturnsZeroWhenClean(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/orphan-extra", "main")
	at := time.Date(2026, 6, 7, 8, 9, 10, 0, time.FixedZone("x", -3*3600))
	if n, err := db.RecoverOrphanRuns("none", at); err != nil || n != 0 {
		t.Fatalf("RecoverOrphanRuns on clean store = %d, %v; want 0", n, err)
	}
	id := seedRun(t, db, pid, bid, "orphan-extra", base)
	if n, err := db.RecoverOrphanRuns("boom", at); err != nil || n != 1 {
		t.Fatalf("RecoverOrphanRuns = %d, %v; want 1", n, err)
	}
	got, err := db.GetPipelineRun(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.ErroredAt == nil || !got.ErroredAt.Equal(time.Unix(at.Unix(), 0).UTC()) {
		t.Fatalf("errored_at = %v, want %v", got.ErroredAt, time.Unix(at.Unix(), 0).UTC())
	}
	if got.ErrorMessage != "boom" || got.PID != 0 || got.State != RunErrored {
		t.Fatalf("recovered run = %+v", got)
	}
}

func TestMaintenanceListingsOrdering(t *testing.T) {
	db := openAt(t, ":memory:")
	pidA, _, err := db.UpsertProject("/repos/list-zeta", "main", ProjectActive)
	if err != nil {
		t.Fatal(err)
	}
	pidB, _, err := db.UpsertProject("/repos/list-alpha", "main", ProjectActive)
	if err != nil {
		t.Fatal(err)
	}
	z, err := db.UpsertBranch(pidA, "zeta")
	if err != nil {
		t.Fatal(err)
	}
	a2, err := db.UpsertBranch(pidA, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	a1, err := db.UpsertBranch(pidB, "beta")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertBranch(pidB, "alpha"); err != nil {
		t.Fatal(err)
	}

	paths, err := db.ProjectPaths()
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || paths[0].Path != "/repos/list-alpha" || paths[1].Path != "/repos/list-zeta" ||
		paths[0].ID != pidB || paths[1].ID != pidA {
		t.Fatalf("ProjectPaths = %+v", paths)
	}
	refs, err := db.BranchRefs()
	if err != nil {
		t.Fatal(err)
	}
	wantRefs := [][2]string{
		{"/repos/list-alpha", "alpha"},
		{"/repos/list-alpha", "beta"},
		{"/repos/list-zeta", "alpha"},
		{"/repos/list-zeta", "zeta"},
	}
	if len(refs) != len(wantRefs) {
		t.Fatalf("BranchRefs = %+v", refs)
	}
	for i, want := range wantRefs {
		if refs[i].Path != want[0] || refs[i].Name != want[1] {
			t.Fatalf("BranchRefs[%d] = %s/%s, want %s/%s", i, refs[i].Path, refs[i].Name, want[0], want[1])
		}
	}
	all, err := db.AllBranches()
	if err != nil {
		t.Fatal(err)
	}
	wantAll := []Branch{z, a2, a1}
	// Add the second project's alpha branch to verify ordering by project_id.
	branchAlpha2, err := db.GetBranch(pidB, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	wantAll = append(wantAll, branchAlpha2)
	sort.Slice(wantAll, func(i, j int) bool {
		if wantAll[i].ProjectID != wantAll[j].ProjectID {
			return wantAll[i].ProjectID < wantAll[j].ProjectID
		}
		return wantAll[i].Name < wantAll[j].Name
	})
	if len(all) != len(wantAll) {
		t.Fatalf("AllBranches len = %d, want %d", len(all), len(wantAll))
	}
	for i := range wantAll {
		if all[i].ID != wantAll[i].ID || all[i].ProjectID != wantAll[i].ProjectID || all[i].Name != wantAll[i].Name {
			t.Fatalf("AllBranches[%d] = %+v, want %+v", i, all[i], wantAll[i])
		}
	}
}

func TestBranchDependentsCountsAndSessionProjectID(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/dep-extra", "main")
	otherPID, otherBID := seedProjectBranch(t, db, "/repos/dep-other", "main")
	runRow := seedRun(t, db, pid, bid, "dep-extra-run", base)
	sid := createSession(t, db, pid, bid, "dep-extra-session")
	otherSID := createSession(t, db, otherPID, otherBID, "dep-other-session")

	if err := db.DeleteBranch(999); err != nil {
		t.Fatalf("DeleteBranch unknown = %v, want nil", err)
	}
	empty, err := db.CountBranchDependents(999)
	if err != nil || empty != (BranchDependents{}) {
		t.Fatalf("CountBranchDependents unknown = %+v, %v; want zero", empty, err)
	}

	// Comments anchored by branch, by session, and by run; one anchored by
	// all three must still count once.
	for _, c := range []Comment{
		{ID: "dep-branch", BranchID: bid, ProjectID: pid, FilePath: "a", StartLine: 1, EndLine: 1, Body: "b", CreatedAt: base},
		{ID: "dep-session", SessionID: sid, ProjectID: pid, FilePath: "a", StartLine: 1, EndLine: 1, Body: "s", CreatedAt: base},
		{ID: "dep-run", PipelineRunID: runRow, ProjectID: pid, FilePath: "a", StartLine: 1, EndLine: 1, Body: "r", CreatedAt: base},
		{ID: "dep-all", SessionID: sid, BranchID: bid, PipelineRunID: runRow, ProjectID: pid, FilePath: "a", StartLine: 1, EndLine: 1, Body: "a", CreatedAt: base},
		{ID: "dep-other", SessionID: otherSID, BranchID: otherBID, ProjectID: otherPID, FilePath: "a", StartLine: 1, EndLine: 1, Body: "o", CreatedAt: base},
	} {
		if _, err := db.AddComment(c); err != nil {
			t.Fatalf("add %s: %v", c.ID, err)
		}
	}
	dep, err := db.CountBranchDependents(bid)
	if err != nil {
		t.Fatal(err)
	}
	if dep.Runs != 1 || dep.Sessions != 1 || dep.CommentsKept != 4 {
		t.Fatalf("CountBranchDependents = %+v, want 1/1/4", dep)
	}
	if got, err := db.SessionProjectID(sid); err != nil || got != pid {
		t.Fatalf("SessionProjectID = %q, %v; want %q", got, err, pid)
	}
}

func TestPruneRunsCutoffBoundaryAndKeepEdges(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/prune-extra", "main")
	old := base
	boundary := base.Add(1000 * time.Second)
	newer := base.Add(2000 * time.Second)
	for i, created := range []time.Time{old, boundary, newer} {
		seedRun(t, db, pid, bid, "prune-edge-"+string(rune('a'+i)), created)
	}
	cutoff := boundary.Unix()

	// cutoff is strict: the run created exactly at cutoff survives even when
	// keep=0; the older run is the only candidate.
	dry, err := db.PruneRuns(pid, cutoff, 0, false)
	if err != nil || dry.Runs != 3 || dry.Pruned != 1 {
		t.Fatalf("dry prune keep=0 = %+v, %v; want 3 runs, 1 pruned", dry, err)
	}
	if n := mustCount(t, db, `SELECT COUNT(*) FROM pipeline_runs`); n != 3 {
		t.Fatalf("dry prune deleted rows: %d", n)
	}
	live, err := db.PruneRuns(pid, cutoff, 0, true)
	if err != nil || live.Pruned != 1 {
		t.Fatalf("live prune keep=0 = %+v, %v", live, err)
	}
	if n := mustCount(t, db, `SELECT COUNT(*) FROM pipeline_runs`); n != 2 {
		t.Fatalf("after live prune rows = %d, want 2", n)
	}

	// A negative keep behaves like SQLite's negative LIMIT (unlimited
	// subquery rows), so every run is among the newest kept and none prune.
	dry, err = db.PruneRuns(pid, newer.Unix()+1000, -1, false)
	if err != nil || dry.Pruned != 0 {
		t.Fatalf("prune keep=-1 = %+v, %v; want 0 pruned", dry, err)
	}

	// Counts reports empty-store zeros.
	emptyDB := openAt(t, ":memory:")
	runs, projects, err := emptyDB.Counts()
	if err != nil || runs != 0 || projects != 0 {
		t.Fatalf("Counts on empty = %d/%d, %v; want 0/0", runs, projects, err)
	}
}
