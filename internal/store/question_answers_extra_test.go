package store

import "testing"

func TestPassACPSessionValidationIsolationAndForeignKey(t *testing.T) {
	db := openAt(t, ":memory:")
	pid, _, err := db.UpsertProject("/repos/acp-extra", "main", ProjectActive)
	if err != nil {
		t.Fatal(err)
	}
	valid := PassACPSession{
		ProjectID: pid, DiffHash: "diff", Pass: "describe",
		Bin: "bin", Model: "m", Reasoning: "r", Cwd: "/cwd", ACPSessionID: "sid",
	}
	bad := []PassACPSession{
		func() PassACPSession { s := valid; s.ProjectID = ""; return s }(),
		func() PassACPSession { s := valid; s.DiffHash = ""; return s }(),
		func() PassACPSession { s := valid; s.Pass = ""; return s }(),
		func() PassACPSession { s := valid; s.ACPSessionID = ""; return s }(),
	}
	for i, s := range bad {
		if err := db.UpsertPassACPSession(s); err == nil {
			t.Fatalf("invalid session %d accepted", i)
		}
	}
	if got, ok, err := db.GetPassACPSession(pid, "diff", "describe"); err != nil || ok || got != (PassACPSession{}) {
		t.Fatalf("invalid upserts stored a row: %+v %v %v", got, ok, err)
	}
	if err := db.UpsertPassACPSession(valid); err != nil {
		t.Fatal(err)
	}
	other := valid
	other.Pass = "review"
	other.ACPSessionID = "sid-review"
	if err := db.UpsertPassACPSession(other); err != nil {
		t.Fatal(err)
	}
	got, ok, err := db.GetPassACPSession(pid, "diff", "describe")
	if err != nil || !ok || got != valid {
		t.Fatalf("describe lookup = %+v, %v, %v", got, ok, err)
	}
	got, ok, err = db.GetPassACPSession(pid, "diff", "review")
	if err != nil || !ok || got != other {
		t.Fatalf("review lookup = %+v, %v, %v", got, ok, err)
	}
	unknown := valid
	unknown.ProjectID = "ghost-project"
	unknown.ACPSessionID = "x"
	if err := db.UpsertPassACPSession(unknown); err == nil {
		t.Fatal("ACP session for unknown project must violate the foreign key")
	}
}

func TestHunkQuestionOutcomeValidationAndIsolation(t *testing.T) {
	db := openAt(t, ":memory:")
	if err := db.SetHunkQuestionOutcome("", HunkQuestionOutcome{Forked: true}); err == nil {
		t.Fatal("empty request id must be rejected")
	}
	if err := db.SetHunkQuestionOutcome("req-a", HunkQuestionOutcome{Forked: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetHunkQuestionOutcome("req-b", HunkQuestionOutcome{Error: "boom"}); err != nil {
		t.Fatal(err)
	}
	a, ok, err := db.GetHunkQuestionOutcome("req-a")
	if err != nil || !ok || !a.Forked || a.Error != "" {
		t.Fatalf("req-a = %+v, %v, %v", a, ok, err)
	}
	b, ok, err := db.GetHunkQuestionOutcome("req-b")
	if err != nil || !ok || b.Forked || b.Error != "boom" {
		t.Fatalf("req-b = %+v, %v, %v", b, ok, err)
	}
	if err := db.SetHunkQuestionOutcome("req-a", HunkQuestionOutcome{Forked: false, Error: "later"}); err != nil {
		t.Fatal(err)
	}
	a, ok, err = db.GetHunkQuestionOutcome("req-a")
	if err != nil || !ok || a.Forked || a.Error != "later" {
		t.Fatalf("req-a after replace = %+v, %v, %v", a, ok, err)
	}
	if got, ok, err := db.GetHunkQuestionOutcome("req-missing"); err != nil || ok || got != (HunkQuestionOutcome{}) {
		t.Fatalf("missing outcome = %+v, %v, %v", got, ok, err)
	}
}
