package store

import (
	"testing"
	"time"
)

func TestPassInputsFileOrderMissingBlobAndForeignKeys(t *testing.T) {
	db := openFile(t)
	pid, bid := seedProjectBranch(t, db, t.TempDir(), "main")
	rowID := seedRun(t, db, pid, bid, "inputs-extra", time.Now())

	if err := db.AppendPassInputs(999, "layers", PassInputs{Invocation: 1, Prompt: "x"}); err == nil {
		t.Fatal("inputs for unknown run must violate the foreign key")
	}

	if err := db.AppendPassInputs(rowID, "layers", PassInputs{
		Invocation: 1,
		Prompt:     "ordered",
		Files: []PassInputFile{
			{Name: "z-first.json", Size: 1, Content: "a"},
			{Name: "a-second.md", Size: 2, Content: "bb"},
			{Name: "m-third.diff", Size: 3, Content: "ccc"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetPassInputs(rowID, "layers")
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"z-first.json", "a-second.md", "m-third.diff"}
	if len(got[0].Files) != len(wantNames) {
		t.Fatalf("files = %+v", got[0].Files)
	}
	for i, name := range wantNames {
		if got[0].Files[i].Name != name {
			t.Fatalf("files[%d].Name = %q, want %q (staging order)", i, got[0].Files[i].Name, name)
		}
	}
	if got[0].Args == nil || len(got[0].Args) != 0 {
		t.Fatalf("nil args did not round-trip as empty non-nil slice: %#v", got[0].Args)
	}

	// A file row whose blob is missing reads back with empty content.
	if _, err := db.Exec(`DELETE FROM pipeline_input_blobs WHERE run_row_id = ? AND content = 'bb'`, rowID); err != nil {
		t.Fatal(err)
	}
	got, err = db.GetPassInputs(rowID, "layers")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Files[1].Name != "a-second.md" || got[0].Files[1].Content != "" || got[0].Files[1].Size != 2 {
		t.Fatalf("file with missing blob = %+v, want empty content and original size", got[0].Files[1])
	}
}
