package store

import (
	"bytes"
	"testing"
)

func TestDiagramsScopedPerRunAndDeleteCascadesChildren(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/diagram-extra", "main")
	run1 := seedRun(t, db, pid, bid, "diag-extra-1", base)
	run2 := seedRun(t, db, pid, bid, "diag-extra-2", base)

	one := []DiagramDetail{diagramOf("Run one", []string{"A", "B"}, msg(0, 1, "One"))}
	two := []DiagramDetail{diagramOf("Run two", []string{"C", "D"}, selfMsg(0, 0, "Two"))}
	if err := db.SaveDiagrams(run1, 0, one); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDiagrams(run2, 0, two); err != nil {
		t.Fatal(err)
	}
	got1, err := db.LoadLayerDiagrams(run1, 0)
	if err != nil || !bytes.Equal(mustJSON(t, one), mustJSON(t, got1)) {
		t.Fatalf("run1 diagrams = %+v, %v", got1, err)
	}
	got2, err := db.LoadLayerDiagrams(run2, 0)
	if err != nil || !bytes.Equal(mustJSON(t, two), mustJSON(t, got2)) {
		t.Fatalf("run2 diagrams = %+v, %v", got2, err)
	}

	if err := db.DeleteDiagramsForRun(run1); err != nil {
		t.Fatal(err)
	}
	if n := mustCount(t, db, `SELECT COUNT(*) FROM diagrams WHERE pipeline_run_id = ?`, run1); n != 0 {
		t.Fatalf("run1 diagrams left = %d", n)
	}
	if n := mustCount(t, db, `SELECT COUNT(*) FROM diagram_participants`); n != 2 {
		t.Fatalf("participants left = %d, want only run2's 2", n)
	}
	if n := mustCount(t, db, `SELECT COUNT(*) FROM diagram_messages`); n != 1 {
		t.Fatalf("messages left = %d, want only run2's 1", n)
	}
	got2, err = db.LoadLayerDiagrams(run2, 0)
	if err != nil || !bytes.Equal(mustJSON(t, two), mustJSON(t, got2)) {
		t.Fatalf("run2 diagrams after run1 delete = %+v, %v", got2, err)
	}
}

func TestSaveDiagramsRejectsWhitespaceTitle(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, bid := seedProjectBranch(t, db, "/repos/diagram-title", "main")
	run := seedRun(t, db, pid, bid, "diag-title", base)
	err := db.SaveDiagrams(run, 0, []DiagramDetail{
		diagramOf("   ", []string{"A", "B"}, msg(0, 1, "Ping")),
	})
	if err == nil {
		t.Fatal("whitespace-only title must be rejected")
	}
	if n := mustCount(t, db, `SELECT COUNT(*) FROM diagrams`); n != 0 {
		t.Fatalf("rejected diagram wrote %d rows", n)
	}
}
