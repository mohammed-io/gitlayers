package store

import (
	"errors"
	"testing"
	"time"
)

func TestLatestRunArtifactOrderingAndMissing(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/artifact-extra", "main")

	if _, _, err := db.LatestRunArtifact(pid, ArtifactLayers); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LatestRunArtifact with no runs = %v, want ErrNotFound", err)
	}

	oldRun := seedRun(t, db, pid, bid, "art-old", base)
	tieRun1 := seedRun(t, db, pid, bid, "art-tie1", base.Add(10*time.Second))
	tieRun2 := seedRun(t, db, pid, bid, "art-tie2", base.Add(10*time.Second))
	if _, err := db.Exec(`UPDATE pipeline_runs SET state = ? WHERE id = ?`, RunErrored, oldRun); err != nil {
		t.Fatal(err)
	}
	if err := db.SetRunArtifact(oldRun, ArtifactLayers, []byte(`old`)); err != nil {
		t.Fatal(err)
	}
	if err := db.SetRunArtifact(tieRun1, ArtifactLayers, []byte(`tie1`)); err != nil {
		t.Fatal(err)
	}
	if err := db.SetRunArtifact(tieRun2, ArtifactLayers, []byte(`tie2`)); err != nil {
		t.Fatal(err)
	}
	if err := db.SetRunArtifact(tieRun1, ArtifactFindings, []byte(`findings-only`)); err != nil {
		t.Fatal(err)
	}

	run, content, err := db.LatestRunArtifact(pid, ArtifactLayers)
	if err != nil {
		t.Fatalf("latest layers: %v", err)
	}
	if run.ID != tieRun2 || run.RunID != "art-tie2" || string(content) != "tie2" {
		t.Fatalf("latest layers = run %d (%s) %q, want tie2 winner", run.ID, run.RunID, content)
	}
	if run.ProjectID != pid || run.BranchID != bid || !run.CreatedAt.Equal(base.Add(10*time.Second)) {
		t.Fatalf("latest artifact run fields incomplete: %+v", run)
	}

	// A newer run with only another kind does not hide the layers artifact.
	newer := seedRun(t, db, pid, bid, "art-newer", base.Add(20*time.Second))
	if err := db.SetRunArtifact(newer, ArtifactFindings, []byte(`new-findings`)); err != nil {
		t.Fatal(err)
	}
	run, content, err = db.LatestRunArtifact(pid, ArtifactLayers)
	if err != nil || run.ID != tieRun2 || string(content) != "tie2" {
		t.Fatalf("latest layers after findings-only run = %+v %q %v", run, content, err)
	}
	run, content, err = db.LatestRunArtifact(pid, ArtifactFindings)
	if err != nil || run.ID != newer || string(content) != "new-findings" {
		t.Fatalf("latest findings = %+v %q %v", run, content, err)
	}

	// Errored runs still serve their partial artifacts.
	if err := db.SetRunArtifact(9999, ArtifactLayers, []byte(`x`)); err == nil {
		t.Fatal("artifact for an unknown run must violate the foreign key")
	}
}
