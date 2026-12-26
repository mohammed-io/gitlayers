package store

import (
	"testing"
)

// The describe pass's ACP session must round-trip per (project, diff, pass),
// a later run on the same diff replaces it, and an unknown diff finds nothing.
func TestPassACPSessionUpsertAndLookup(t *testing.T) {
	db := openFile(t, nil)
	projectID, _ := seedProjectBranch(t, db, t.TempDir(), "main")

	if _, ok, err := db.GetPassACPSession(projectID, "diff-1", "describe"); err != nil || ok {
		t.Fatalf("empty lookup: ok=%v err=%v, want not found", ok, err)
	}

	first := PassACPSession{ProjectID: projectID, DiffHash: "diff-1", Pass: "describe",
		Bin: "claude-agent-acp", Model: "m1", Reasoning: "high", Cwd: "/runs/a", ACPSessionID: "sess-a"}
	if err := db.UpsertPassACPSession(first); err != nil {
		t.Fatalf("upsert first: %v", err)
	}
	second := first
	second.Cwd, second.ACPSessionID = "/runs/b", "sess-b"
	if err := db.UpsertPassACPSession(second); err != nil {
		t.Fatalf("upsert second: %v", err)
	}

	got, ok, err := db.GetPassACPSession(projectID, "diff-1", "describe")
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if got != second {
		t.Fatalf("got %+v, want %+v", got, second)
	}
	if _, ok, _ := db.GetPassACPSession(projectID, "diff-2", "describe"); ok {
		t.Fatal("other diff must not match")
	}
	if _, ok, _ := db.GetPassACPSession(projectID, "diff-1", "review"); ok {
		t.Fatal("other pass must not match")
	}
}

// The answer outcome persists per explanation request: forked flag and
// failure message survive a re-read, and a later write replaces them.
func TestHunkQuestionOutcomeRoundTrip(t *testing.T) {
	db := openFile(t, nil)
	if _, ok, err := db.GetHunkQuestionOutcome("req-1"); err != nil || ok {
		t.Fatalf("empty lookup: ok=%v err=%v", ok, err)
	}
	if err := db.SetHunkQuestionOutcome("req-1", HunkQuestionOutcome{Forked: true}); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := db.SetHunkQuestionOutcome("req-1", HunkQuestionOutcome{Error: "fork: boom"}); err != nil {
		t.Fatalf("set replace: %v", err)
	}
	got, ok, err := db.GetHunkQuestionOutcome("req-1")
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if got.Forked || got.Error != "fork: boom" {
		t.Fatalf("got %+v", got)
	}
}
